import { useEffect, useRef, useState } from 'react';
import { useParams, useNavigate } from 'react-router-dom';
import { useAuth } from '@/features/auth/use-auth';
import { ThemeToggle } from '@/components/ui/theme-toggle';
import {
  Mic,
  MicOff,
  Video,
  VideoOff,
  Share2,
  MessageSquare,
  FileText,
  LogOut,
  Send,
  Copy,
  Check,
  ArrowRight,
  Radio,
  Users,
} from 'lucide-react';

export function RoomPage() {
  const { id: roomId } = useParams();
  const { user } = useAuth();
  const navigate = useNavigate();

  const [lifecycleState, setLifecycleState] = useState('PREJOIN');

  const [micEnabled, setMicEnabled] = useState(true);
  const [camEnabled, setCamEnabled] = useState(true);
  const [isScreenSharing, setIsScreenSharing] = useState(false);
  const [activeTab, setActiveTab] = useState('chat'); // 'chat' | 'minutes'

  const previewVideoRef = useRef(null);
  const [mediaStream, setMediaStream] = useState(null);

  const [messages, setMessages] = useState([
    {
      id: 'msg-1',
      sender: 'System',
      text: `Session #${roomId} opened. Room chat and minutes are live.`,
      time: '18:00',
      isSystem: true,
    },
  ]);
  const [newMessage, setNewMessage] = useState('');

  const [minutesText, setMinutesText] = useState(
    `# Session: ${roomId}\nHost: ${user?.name || 'Organizer'}\nDate: ${new Date().toLocaleDateString()}\n\n## 1. Agenda Items\n- \n\n## 2. Decisions\n- \n\n## 3. Action Items\n- [ ] `
  );
  const [copiedMinutes, setCopiedMinutes] = useState(false);

  const [participants] = useState([
    { id: '1', name: user?.name || 'Host', role: 'Host', isSelf: true },
    { id: '2', name: 'Saksham Saini', role: 'Member', isSelf: false },
    { id: '3', name: 'Elena Rostova', role: 'Member', isSelf: false },
  ]);

  useEffect(() => {
    let localStream = null;

    async function initPreview() {
      try {
        localStream = await navigator.mediaDevices.getUserMedia({
          video: true,
          audio: true,
        });
        setMediaStream(localStream);
        if (previewVideoRef.current) {
          previewVideoRef.current.srcObject = localStream;
        }
      } catch {
        // Fallback when hardware webcam/mic is absent
      }
    }

    if (lifecycleState === 'PREJOIN') {
      initPreview();
    }

    return () => {
      if (localStream) {
        localStream.getTracks().forEach((track) => track.stop());
      }
    };
  }, [lifecycleState]);

  const toggleCam = () => {
    if (mediaStream) {
      mediaStream.getVideoTracks().forEach((track) => {
        track.enabled = !camEnabled;
      });
    }
    setCamEnabled(!camEnabled);
  };

  const toggleMic = () => {
    if (mediaStream) {
      mediaStream.getAudioTracks().forEach((track) => {
        track.enabled = !micEnabled;
      });
    }
    setMicEnabled(!micEnabled);
  };

  const enterRoom = () => {
    setLifecycleState('LIVE');
  };

  const leaveRoom = () => {
    if (mediaStream) {
      mediaStream.getTracks().forEach((t) => t.stop());
    }
    setLifecycleState('ENDED');
  };

  const handleSendMessage = (e) => {
    e.preventDefault();
    if (!newMessage.trim()) return;

    const msg = {
      id: crypto.randomUUID(),
      sender: user?.name || 'Member',
      text: newMessage.trim(),
      time: new Date().toTimeString().slice(0, 5),
      isSystem: false,
    };
    setMessages((prev) => [...prev, msg]);
    setNewMessage('');
  };

  // ----------------------------------------------------
  // STATE 1: PREJOIN DEVICE CHECK & PREVIEW
  // ----------------------------------------------------
  if (lifecycleState === 'PREJOIN') {
    return (
      <div className="flex min-h-screen flex-col justify-between bg-[var(--bg)] p-[var(--m)] text-[var(--ink)]">
        <div className="flex items-center justify-between border-b border-[var(--rule)] pb-4">
          <div className="flex items-baseline gap-3">
            <span className="font-display text-2xl font-bold tracking-tight text-[var(--ink)]">
              Kizuna
            </span>
            <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
            <span className="lbl ml-4 text-[var(--ink2)]">Device Readiness</span>
          </div>
          <ThemeToggle />
        </div>

        <div className="mx-auto my-auto w-full max-w-4xl py-8">
          <div className="grid grid-cols-1 gap-12 lg:grid-cols-12 lg:items-center">
            {/* Video preview tile */}
            <div className="lg:col-span-7">
              <div className="relative aspect-video w-full overflow-hidden border border-[var(--rule-strong)] bg-[var(--s1)]">
                {camEnabled ? (
                  <video
                    ref={previewVideoRef}
                    autoPlay
                    playsInline
                    muted
                    className="h-full w-full object-cover scale-x-[-1]"
                  />
                ) : (
                  <div className="flex h-full w-full flex-col items-center justify-center gap-3 text-[var(--ink2)]">
                    <VideoOff className="h-10 w-10 text-[var(--rule-strong)]" />
                    <span className="lbl text-xs">Camera is Off</span>
                  </div>
                )}

                <div className="absolute bottom-4 left-4 flex gap-2">
                  <button
                    type="button"
                    onClick={toggleMic}
                    className={`flex h-10 w-10 cursor-pointer items-center justify-center rounded-none border border-[var(--rule-strong)] transition-colors ${
                      micEnabled ? 'bg-[var(--bg)] text-[var(--ink)]' : 'bg-[var(--red)] text-white'
                    }`}
                  >
                    {micEnabled ? <Mic className="h-4 w-4" /> : <MicOff className="h-4 w-4" />}
                  </button>
                  <button
                    type="button"
                    onClick={toggleCam}
                    className={`flex h-10 w-10 cursor-pointer items-center justify-center rounded-none border border-[var(--rule-strong)] transition-colors ${
                      camEnabled ? 'bg-[var(--bg)] text-[var(--ink)]' : 'bg-[var(--red)] text-white'
                    }`}
                  >
                    {camEnabled ? <Video className="h-4 w-4" /> : <VideoOff className="h-4 w-4" />}
                  </button>
                </div>
              </div>
            </div>

            {/* Room info and Enter action */}
            <div className="lg:col-span-5 space-y-6">
              <div className="lbl--rule">
                <span className="lbl text-[var(--red-text)]">01 / STAGING</span>
              </div>
              <h2 className="font-display text-[clamp(32px,3.4vw,52px)] font-semibold leading-[1.05] tracking-[-0.02em] text-[var(--ink)]">
                Room #{roomId}
              </h2>
              <div className="text-[15px] leading-relaxed text-[var(--ink2)]">
                Entering as <strong className="text-[var(--ink)] font-semibold">{user?.name || 'Club Member'}</strong>
              </div>

              <div className="border-t border-[var(--rule)] pt-4 text-xs text-[var(--ink2)] space-y-2">
                <div className="flex justify-between">
                  <span>Microphone:</span>
                  <span className="font-mono text-[var(--ink)]">{micEnabled ? 'Active' : 'Muted'}</span>
                </div>
                <div className="flex justify-between">
                  <span>Camera:</span>
                  <span className="font-mono text-[var(--ink)]">{camEnabled ? 'Active' : 'Disabled'}</span>
                </div>
              </div>

              <div className="pt-2">
                <button
                  type="button"
                  onClick={enterRoom}
                  className="group flex min-h-[56px] w-full cursor-pointer items-center justify-between bg-[var(--red)] px-6 font-ui text-[17px] font-bold text-white transition-colors duration-180 hover:bg-[var(--red-hover)] active:bg-[var(--red-active)]"
                >
                  <span>Enter Room</span>
                  <ArrowRight className="h-5 w-5 transition-transform duration-240 group-hover:translate-x-2" />
                </button>
              </div>
            </div>
          </div>
        </div>

        <div className="flex items-center justify-between border-t border-[var(--rule)] pt-4 text-xs text-[var(--ink2)]">
          <span className="lbl">Kizuna 0.1</span>
          <button
            type="button"
            onClick={() => navigate('/')}
            className="cursor-pointer border-0 bg-transparent text-[var(--ink2)] hover:text-[var(--ink)]"
          >
            Return to Hub
          </button>
        </div>
      </div>
    );
  }

  // ----------------------------------------------------
  // STATE 2: ACTIVE LIVE ROOM WITH CHAT & MINUTES
  // ----------------------------------------------------
  if (lifecycleState === 'LIVE') {
    return (
      <div className="flex h-screen flex-col overflow-hidden bg-[var(--bg)] text-[var(--ink)]">
        <header className="flex h-14 shrink-0 items-center justify-between border-b border-[var(--rule)] px-6 bg-[var(--bg)]">
          <div className="flex items-center gap-4">
            <span className="font-display text-xl font-bold text-[var(--ink)]">
              Kizuna
            </span>
            <span className="font-jp text-sm font-bold text-[var(--red)]">絆</span>
            <div className="h-4 w-[1px] bg-[var(--rule)]" />
            <span className="inline-flex items-center gap-2 bg-[var(--red)] px-2.5 py-0.5 text-[10px] font-bold tracking-[0.18em] uppercase text-white">
              <Radio className="h-2.5 w-2.5 animate-pulse" />
              Live #{roomId}
            </span>
          </div>

          <div className="flex items-center gap-4">
            <span className="lbl text-[var(--ink2)] hidden sm:inline-block">
              <Users className="h-3 w-3 inline mr-1" />
              {participants.length} Present
            </span>
            <ThemeToggle />
            <button
              type="button"
              onClick={leaveRoom}
              className="flex items-center gap-1.5 border border-[var(--rule)] bg-[var(--s1)] px-3 py-1.5 text-xs font-semibold text-[var(--red-text)] hover:bg-[var(--red)] hover:text-white transition-colors cursor-pointer"
            >
              <LogOut className="h-3.5 w-3.5" />
              <span>Leave</span>
            </button>
          </div>
        </header>

        <div className="flex flex-1 overflow-hidden">
          {/* Video Grid (Left / 70%) */}
          <div className="flex flex-1 flex-col p-4 bg-[var(--s1)]/40 overflow-y-auto">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4 flex-1 items-center justify-center">
              <div className="relative aspect-video w-full overflow-hidden border border-[var(--rule)] bg-[var(--s1)]">
                {camEnabled ? (
                  <video
                    ref={(el) => {
                      if (el && mediaStream) el.srcObject = mediaStream;
                    }}
                    autoPlay
                    playsInline
                    muted
                    className="h-full w-full object-cover scale-x-[-1]"
                  />
                ) : (
                  <div className="flex h-full w-full flex-col items-center justify-center text-[var(--ink2)]">
                    <div className="flex h-14 w-14 items-center justify-center border border-[var(--rule)] bg-[var(--s2)] font-ui text-xl font-bold text-[var(--ink)]">
                      {user?.name?.[0] || 'U'}
                    </div>
                  </div>
                )}
                <div className="absolute bottom-2 left-2 bg-[var(--bg)]/90 px-2.5 py-1 font-ui text-[11px] font-medium text-[var(--ink)] border border-[var(--rule)]">
                  {user?.name || 'You'} (Host)
                </div>
              </div>

              <div className="relative aspect-video w-full overflow-hidden border border-[var(--rule)] bg-[var(--s1)] flex items-center justify-center">
                <div className="flex flex-col items-center gap-2">
                  <div className="flex h-14 w-14 items-center justify-center border border-[var(--rule)] bg-[var(--s2)] font-ui text-xl font-bold text-[var(--ink)]">
                    S
                  </div>
                  <span className="font-ui text-xs text-[var(--ink2)] font-medium">Saksham Saini</span>
                </div>
                <div className="absolute bottom-2 left-2 bg-[var(--bg)]/90 px-2.5 py-1 font-ui text-[11px] font-medium text-[var(--ink)] border border-[var(--rule)]">
                  Saksham Saini
                </div>
              </div>
            </div>

            {/* Media Controls Strip */}
            <div className="mt-4 flex items-center justify-center gap-3 border-t border-[var(--rule)] pt-4">
              <button
                type="button"
                onClick={toggleMic}
                className={`flex h-11 w-11 cursor-pointer items-center justify-center border border-[var(--rule-strong)] transition-colors ${
                  micEnabled ? 'bg-[var(--bg)] text-[var(--ink)]' : 'bg-[var(--red)] text-white'
                }`}
                title={micEnabled ? 'Mute' : 'Unmute'}
              >
                {micEnabled ? <Mic className="h-4 w-4" /> : <MicOff className="h-4 w-4" />}
              </button>

              <button
                type="button"
                onClick={toggleCam}
                className={`flex h-11 w-11 cursor-pointer items-center justify-center border border-[var(--rule-strong)] transition-colors ${
                  camEnabled ? 'bg-[var(--bg)] text-[var(--ink)]' : 'bg-[var(--red)] text-white'
                }`}
                title={camEnabled ? 'Camera Off' : 'Camera On'}
              >
                {camEnabled ? <Video className="h-4 w-4" /> : <VideoOff className="h-4 w-4" />}
              </button>

              <button
                type="button"
                onClick={() => setIsScreenSharing(!isScreenSharing)}
                className={`flex h-11 w-11 cursor-pointer items-center justify-center border border-[var(--rule-strong)] transition-colors ${
                  isScreenSharing ? 'bg-[var(--red)] text-white' : 'bg-[var(--bg)] text-[var(--ink)]'
                }`}
                title="Share Screen"
              >
                <Share2 className="h-4 w-4" />
              </button>
            </div>
          </div>

          {/* Right Panel: Chat & Minutes (30% width) */}
          <div className="flex w-80 md:w-96 flex-col border-l border-[var(--rule)] bg-[var(--bg)]">
            <div className="grid grid-cols-2 border-b border-[var(--rule)]">
              <button
                type="button"
                onClick={() => setActiveTab('chat')}
                className={`flex items-center justify-center gap-2 py-3.5 text-xs font-bold tracking-[0.14em] uppercase transition-colors cursor-pointer border-b-2 ${
                  activeTab === 'chat'
                    ? 'border-[var(--red)] text-[var(--ink)]'
                    : 'border-transparent text-[var(--ink2)] hover:text-[var(--ink)]'
                }`}
              >
                <MessageSquare className="h-3.5 w-3.5" />
                <span>Chat</span>
              </button>
              <button
                type="button"
                onClick={() => setActiveTab('minutes')}
                className={`flex items-center justify-center gap-2 py-3.5 text-xs font-bold tracking-[0.14em] uppercase transition-colors cursor-pointer border-b-2 ${
                  activeTab === 'minutes'
                    ? 'border-[var(--red)] text-[var(--ink)]'
                    : 'border-transparent text-[var(--ink2)] hover:text-[var(--ink)]'
                }`}
              >
                <FileText className="h-3.5 w-3.5" />
                <span>Minutes</span>
              </button>
            </div>

            {activeTab === 'chat' && (
              <div className="flex flex-1 flex-col justify-between overflow-hidden p-4">
                <div className="flex-1 space-y-3 overflow-y-auto pr-1">
                  {messages.map((m) => (
                    <div
                      key={m.id}
                      className={`text-xs leading-relaxed ${
                        m.isSystem ? 'bg-[var(--s1)] p-3 text-[var(--ink2)] border-l-2 border-[var(--red)]' : ''
                      }`}
                    >
                      {!m.isSystem && (
                        <div className="flex items-baseline justify-between mb-1">
                          <span className="font-semibold text-[var(--ink)]">{m.sender}</span>
                          <span className="font-mono text-[10px] text-[var(--ink2)]">{m.time}</span>
                        </div>
                      )}
                      <p className="text-[var(--ink)]">{m.text}</p>
                    </div>
                  ))}
                </div>

                <form onSubmit={handleSendMessage} className="mt-3 flex gap-2">
                  <input
                    type="text"
                    value={newMessage}
                    onChange={(e) => setNewMessage(e.target.value)}
                    placeholder="Broadcast message..."
                    className="h-10 flex-1 border border-[var(--rule-strong)] bg-[var(--bg)] px-3 font-ui text-xs text-[var(--ink)] focus:outline-none"
                  />
                  <button
                    type="submit"
                    className="flex h-10 w-10 items-center justify-center bg-[var(--red)] text-white hover:bg-[var(--red-hover)] cursor-pointer"
                  >
                    <Send className="h-3.5 w-3.5" />
                  </button>
                </form>
              </div>
            )}

            {activeTab === 'minutes' && (
              <div className="flex flex-1 flex-col overflow-hidden p-4">
                <div className="flex items-center justify-between pb-2 mb-2 border-b border-[var(--rule)]">
                  <span className="lbl text-[10px] text-[var(--ink2)]">Live MoM Scratchpad</span>
                  <button
                    type="button"
                    onClick={() => {
                      navigator.clipboard.writeText(minutesText);
                      setCopiedMinutes(true);
                      setTimeout(() => setCopiedMinutes(false), 2000);
                    }}
                    className="flex items-center gap-1 border border-[var(--rule)] bg-[var(--s1)] px-2.5 py-1 text-[10px] font-medium text-[var(--ink)] cursor-pointer hover:border-[var(--rule-strong)]"
                  >
                    {copiedMinutes ? <Check className="h-3 w-3 text-[var(--ok)]" /> : <Copy className="h-3 w-3" />}
                    <span>{copiedMinutes ? 'Copied' : 'Copy'}</span>
                  </button>
                </div>
                <textarea
                  value={minutesText}
                  onChange={(e) => setMinutesText(e.target.value)}
                  className="w-full flex-1 resize-none border border-[var(--rule)] bg-[var(--bg)] p-3 font-mono text-xs leading-relaxed text-[var(--ink)] focus:outline-none"
                  placeholder="Draft meeting minutes in Markdown format..."
                />
              </div>
            )}
          </div>
        </div>
      </div>
    );
  }

  // ----------------------------------------------------
  // STATE 3: MEETING ENDED SUMMARY
  // ----------------------------------------------------
  return (
    <div className="flex min-h-screen flex-col justify-between bg-[var(--bg)] p-[var(--m)] text-[var(--ink)]">
      <div className="flex items-center justify-between border-b border-[var(--rule)] pb-4">
        <div className="flex items-baseline gap-3">
          <span className="font-display text-2xl font-bold text-[var(--ink)]">
            Kizuna
          </span>
          <span className="font-jp text-base font-bold text-[var(--red)]">絆</span>
          <span className="lbl ml-4 text-[var(--ink2)]">Call Archived</span>
        </div>
        <ThemeToggle />
      </div>

      <div className="mx-auto my-auto w-full max-w-3xl py-12">
        <span className="lbl text-[var(--red-text)] block mb-3">03 / CONCLUDED</span>
        <h1 className="font-display text-[clamp(36px,4.5vw,64px)] font-semibold leading-[0.95] tracking-[-0.03em] text-[var(--ink)]">
          Session #{roomId} Ended
        </h1>
        <p className="mt-4 text-[15px] text-[var(--ink2)]">
          Media broadcast has concluded. The synchronized minutes record is ready for export.
        </p>

        <div className="mt-8 border border-[var(--rule)] bg-[var(--s1)] p-6">
          <div className="flex items-center justify-between pb-3 border-b border-[var(--rule)] mb-4">
            <span className="lbl text-xs text-[var(--ink)]">Finalized Minutes Record</span>
            <button
              type="button"
              onClick={() => {
                navigator.clipboard.writeText(minutesText);
                setCopiedMinutes(true);
                setTimeout(() => setCopiedMinutes(false), 2000);
              }}
              className="flex items-center gap-1.5 border border-[var(--rule)] bg-[var(--bg)] px-3 py-1.5 text-xs font-medium text-[var(--ink)] hover:border-[var(--rule-strong)] cursor-pointer"
            >
              {copiedMinutes ? <Check className="h-3.5 w-3.5 text-[var(--ok)]" /> : <Copy className="h-3.5 w-3.5" />}
              <span>{copiedMinutes ? 'Copied' : 'Copy Markdown'}</span>
            </button>
          </div>
          <pre className="whitespace-pre-wrap font-mono text-xs leading-relaxed text-[var(--ink)]">
            {minutesText}
          </pre>
        </div>

        <div className="mt-8 flex justify-end">
          <button
            type="button"
            onClick={() => navigate('/')}
            className="group flex min-h-[50px] cursor-pointer items-center justify-between gap-4 bg-[var(--red)] px-6 font-ui text-sm font-bold text-white transition-colors hover:bg-[var(--red-hover)]"
          >
            <span>Return to Hub</span>
            <ArrowRight className="h-4 w-4 transition-transform duration-200 group-hover:translate-x-1" />
          </button>
        </div>
      </div>

      <div className="border-t border-[var(--rule)] pt-4 text-xs text-[var(--ink2)]">
        &copy; {new Date().getFullYear()} Kizuna
      </div>
    </div>
  );
}
