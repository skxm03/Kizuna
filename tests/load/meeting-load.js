import http from 'k6/http';
import crypto from 'k6/crypto';
import encoding from 'k6/encoding';
import { check } from 'k6';
import { WebSocket } from 'k6/websockets';
import { setInterval, setTimeout, clearInterval, clearTimeout } from 'k6/timers';
import { Counter, Rate, Trend } from 'k6/metrics';

const VUS = Number(__ENV.VUS || 10);
const SESSION_MS = Number(__ENV.SESSION_MS || 12000);
const BASE_URL = (__ENV.BASE_URL || 'http://localhost:8000').replace(/\/$/, '');
const WS_URL = (__ENV.WS_URL || BASE_URL.replace(/^http/, 'ws')).replace(/\/$/, '');
const ORIGIN = __ENV.ALLOWED_ORIGIN || 'http://localhost:5173';
const JWT_SECRET = __ENV.JWT_SECRET || 'dev-insecure-jwt-secret-replace-in-production-32-bytes';

const joinDuration = new Trend('join_duration_ms', true);
const chatFanoutLatency = new Trend('chat_fanout_latency_ms', true);
const wsAuthFailureRate = new Rate('ws_auth_failure_rate');
const chatSeqGapCount = new Counter('chat_seq_gap_count');
const chatMessagesDelivered = new Counter('chat_messages_delivered');

export const options = {
  scenarios: {
    room_participants: {
      executor: 'per-vu-iterations',
      vus: VUS,
      iterations: 1,
      maxDuration: '90s',
      gracefulStop: '15s',
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    join_duration_ms: ['p(95)<500'],
    ws_auth_failure_rate: ['rate==0'],
    chat_fanout_latency_ms: ['p(95)<300'],
    chat_seq_gap_count: ['count==0'],
    chat_messages_delivered: ['count>0'],
  },
};

function makeUUID(seed) {
  const hex = seed.toString(16).padStart(12, '0');
  const runHex = (Date.now() % 0xffffffff).toString(16).padStart(8, '0');
  return `${runHex}-4000-4000-8000-${hex}`;
}

function mintAccessJWT(userId) {
  const now = Math.floor(Date.now() / 1000);
  const header = encoding.b64encode(JSON.stringify({ alg: 'HS256', typ: 'JWT' }), 'rawurl');
  const payload = encoding.b64encode(
    JSON.stringify({ sub: userId, iat: now, exp: now + 3600 }),
    'rawurl'
  );
  const signingInput = `${header}.${payload}`;
  const sig = crypto.hmac('sha256', JWT_SECRET, signingInput, 'base64rawurl');
  return `${signingInput}.${sig}`;
}

export function setup() {
  const hostId = makeUUID(900001);
  const hostToken = mintAccessJWT(hostId);
  const headers = {
    'Content-Type': 'application/json',
    'X-Kizuna-Client': 'web',
    Origin: ORIGIN,
    Authorization: `Bearer ${hostToken}`,
  };

  const createRes = http.post(
    `${BASE_URL}/api/v1/meetings`,
    JSON.stringify({ title: `k6 Load Tier ${VUS}` }),
    { headers, tags: { phase: 'setup_create' } }
  );
  if (createRes.status !== 201) {
    throw new Error(`setup create meeting failed: ${createRes.status} ${createRes.body}`);
  }
  const meeting = createRes.json('meeting');

  const hostJoinRes = http.post(
    `${BASE_URL}/api/v1/meetings/${meeting.room_name}/join`,
    JSON.stringify({ name: 'Load Host' }),
    { headers, tags: { phase: 'setup_host_join' } }
  );
  if (hostJoinRes.status !== 200) {
    throw new Error(`setup host join failed: ${hostJoinRes.status} ${hostJoinRes.body}`);
  }

  const users = [];
  for (let i = 1; i <= VUS; i++) {
    const uid = makeUUID(i);
    users.push({
      id: uid,
      name: `Participant ${i}`,
      token: mintAccessJWT(uid),
    });
  }

  return {
    meetingId: meeting.id,
    roomName: meeting.room_name,
    hostToken,
    users,
  };
}

export default function (data) {
  const idx = (__VU - 1) % data.users.length;
  const participant = data.users[idx];

  const joinRes = http.post(
    `${BASE_URL}/api/v1/meetings/${data.roomName}/join`,
    JSON.stringify({ name: participant.name }),
    {
      headers: {
        'Content-Type': 'application/json',
        'X-Kizuna-Client': 'web',
        Origin: ORIGIN,
        Authorization: `Bearer ${participant.token}`,
      },
      tags: { tier: String(VUS), endpoint: 'join' },
    }
  );

  joinDuration.add(joinRes.timings.duration);
  const joinOK = check(joinRes, {
    'join status is 200': (r) => r.status === 200,
    'join returned realtime_token': (r) => Boolean(r.json('realtime_token')),
  });
  if (!joinOK) {
    wsAuthFailureRate.add(1);
    return;
  }

  const realtimeToken = joinRes.json('realtime_token');
  const ws = new WebSocket(`${WS_URL}/ws/meetings/${data.roomName}`, null, {
    headers: { Origin: ORIGIN },
    tags: { tier: String(VUS) },
  });

  let authed = false;
  let lastSeq = null;
  let sendTimer = null;
  let closeTimer = null;

  ws.onopen = () => {
    ws.send(JSON.stringify({ type: 'auth', token: realtimeToken }));
  };

  ws.onmessage = (event) => {
    let frame;
    try {
      frame = JSON.parse(event.data);
    } catch {
      return;
    }

    if (frame.type === 'auth.ok') {
      authed = true;
      wsAuthFailureRate.add(0);

      // Stagger chat sends so 40 VUs produce steady fanout without hitting per-socket 5/s limit.
      const intervalMs = Math.max(1500, VUS * 60);
      sendTimer = setInterval(() => {
        if (ws.readyState === 1) {
          ws.send(
            JSON.stringify({
              type: 'chat.send',
              content: `[k6 vu=${__VU} ts=${Date.now()}] ping`,
            })
          );
        }
      }, intervalMs);

      // Send one immediate message shortly after auth so even short runs measure cross-VU fanout.
      setTimeout(() => {
        if (ws.readyState === 1) {
          ws.send(
            JSON.stringify({
              type: 'chat.send',
              content: `[k6 vu=${__VU} ts=${Date.now()}] hello`,
            })
          );
        }
      }, 250 + (__VU * 25));

      return;
    }

    if (frame.type === 'error' && !authed) {
      wsAuthFailureRate.add(1);
      return;
    }

    if (frame.type === 'chat.message') {
      chatMessagesDelivered.add(1);

      if (typeof frame.seq === 'number') {
        if (lastSeq !== null && frame.seq !== lastSeq + 1) {
          chatSeqGapCount.add(1);
        }
        lastSeq = frame.seq;
      }

      if (typeof frame.content === 'string') {
        const match = frame.content.match(/ts=(\d+)/);
        if (match) {
          const latency = Date.now() - Number(match[1]);
          if (latency >= 0 && latency < 60000) {
            chatFanoutLatency.add(latency);
          }
        }
      }
    }
  };

  ws.onerror = () => {
    if (!authed) {
      wsAuthFailureRate.add(1);
    }
  };

  ws.onclose = () => {
    if (sendTimer) clearInterval(sendTimer);
    if (closeTimer) clearTimeout(closeTimer);
    if (!authed) {
      wsAuthFailureRate.add(1);
    }
  };

  closeTimer = setTimeout(() => {
    if (sendTimer) clearInterval(sendTimer);
    if (ws.readyState === 1) {
      ws.close(1000);
    }
  }, SESSION_MS);
}

export function teardown(data) {
  if (!data?.meetingId) return;
  http.post(
    `${BASE_URL}/api/v1/meetings/${data.meetingId}/end`,
    null,
    {
      headers: {
        'Content-Type': 'application/json',
        'X-Kizuna-Client': 'web',
        Origin: ORIGIN,
        Authorization: `Bearer ${data.hostToken}`,
      },
      tags: { phase: 'teardown_end' },
    }
  );
}
