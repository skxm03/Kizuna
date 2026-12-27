package harness

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// Env holds endpoint URLs and secrets for real-infrastructure integration & recovery tests.
type Env struct {
	ProxyURL         string
	WSBaseURL        string
	APIURL           string
	MeetingURL       string
	RealtimeURL      string
	MailpitURL       string
	JWTSecret        string
	AllowedOrigin    string
	PostgresUser     string
	PostgresDB       string
	LiveKitAPIKey    string
	LiveKitAPISecret string
	RepoRoot         string
	HTTP             *http.Client
}

// LoadEnv builds test configuration from environment variables (with .env fallback) and Docker Compose defaults.
func LoadEnv(t *testing.T) *Env {
	t.Helper()
	root := findRepoRoot(t)
	dotEnv := readDotEnv(filepath.Join(root, ".env"))
	get := func(k, def string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		if v := strings.TrimSpace(dotEnv[k]); v != "" {
			return v
		}
		return def
	}

	proxyURL := get("KIZUNA_PROXY_URL", "http://localhost:8000")
	wsURL := get("KIZUNA_WS_URL", strings.Replace(proxyURL, "http://", "ws://", 1))

	return &Env{
		ProxyURL:         strings.TrimRight(proxyURL, "/"),
		WSBaseURL:        strings.TrimRight(wsURL, "/"),
		APIURL:           strings.TrimRight(get("KIZUNA_API_URL", "http://localhost:8080"), "/"),
		MeetingURL:       strings.TrimRight(get("KIZUNA_MEETING_URL", "http://localhost:8081"), "/"),
		RealtimeURL:      strings.TrimRight(get("KIZUNA_REALTIME_URL", "http://localhost:8082"), "/"),
		MailpitURL:       strings.TrimRight(get("KIZUNA_MAILPIT_URL", "http://localhost:8025"), "/"),
		JWTSecret:        get("JWT_SECRET", "dev-insecure-jwt-secret-replace-in-production-32-bytes"),
		AllowedOrigin:    get("ALLOWED_ORIGIN", "http://localhost:5173"),
		PostgresUser:     get("POSTGRES_USER", "kizuna"),
		PostgresDB:       get("POSTGRES_DB", "kizuna"),
		LiveKitAPIKey:    get("LIVEKIT_API_KEY", ""),
		LiveKitAPISecret: get("LIVEKIT_API_SECRET", ""),
		RepoRoot:         root,
		HTTP:             &http.Client{Timeout: 10 * time.Second},
	}
}

func readDotEnv(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" {
			out[k] = v
		}
	}
	return out
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "docker-compose.yml")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate docker-compose.yml above %s", dir)
		}
		dir = parent
	}
}

// NewUUID generates an RFC 4122 v4 UUID string.
func NewUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// MintAccessToken creates a valid Kizuna REST access JWT matching services/api/internal/auth.
func (e *Env) MintAccessToken(userID string) string {
	now := time.Now().Unix()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(map[string]any{
		"sub": userID,
		"iat": now,
		"exp": now + 3600,
	})
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	signingInput := header + "." + payload
	mac := hmac.New(sha256.New, []byte(e.JWTSecret))
	mac.Write([]byte(signingInput))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sig
}

// SignLiveKitWebhook produces a bare HS256 JWT with standard-Base64 SHA-256 body checksum.
func (e *Env) SignLiveKitWebhook(body []byte) string {
	now := time.Now().Unix()
	sum := sha256.Sum256(body)
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(map[string]any{
		"iss":    e.LiveKitAPIKey,
		"nbf":    now - 5,
		"exp":    now + 300,
		"sha256": base64.StdEncoding.EncodeToString(sum[:]),
	})
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	signingInput := header + "." + payload
	mac := hmac.New(sha256.New, []byte(e.LiveKitAPISecret))
	mac.Write([]byte(signingInput))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sig
}

// WaitForReady polls a service /ready endpoint until HTTP 200 or deadline.
func (e *Env) WaitForReady(t *testing.T, readyURL string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr string
	for time.Now().Before(deadline) {
		resp, err := e.HTTP.Get(readyURL)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
			lastErr = fmt.Sprintf("status %d", resp.StatusCode)
		} else {
			lastErr = err.Error()
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("service %s did not become ready within %s (last: %s)", readyURL, timeout, lastErr)
}

// DoJSON executes an authenticated JSON request with Kizuna CSRF headers.
func (e *Env) DoJSON(t *testing.T, method, fullURL, bearerToken string, body any) (int, []byte, http.Header) {
	t.Helper()
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequest(method, fullURL, bodyReader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Kizuna-Client", "web")
	req.Header.Set("Origin", e.AllowedOrigin)
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}

	resp, err := e.HTTP.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, fullURL, err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, respBody, resp.Header
}

// ExecPSQL runs a SQL statement inside the Docker Compose postgres container.
func (e *Env) ExecPSQL(t *testing.T, sql string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "exec", "-T", "postgres",
		"psql", "-U", e.PostgresUser, "-d", e.PostgresDB, "-tAc", sql)
	cmd.Dir = e.RepoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("psql failed (%v): %s", err, string(out))
	}
	return strings.TrimSpace(string(out))
}

// SeedUser inserts a test user directly into PostgreSQL so FK constraints on invitations succeed.
func (e *Env) SeedUser(t *testing.T, userID, emailAddr, name string) {
	t.Helper()
	escEmail := strings.ReplaceAll(emailAddr, "'", "''")
	escName := strings.ReplaceAll(name, "'", "''")
	sql := fmt.Sprintf(
		`INSERT INTO users (id, email, name) VALUES ('%s', '%s', '%s') ON CONFLICT (id) DO NOTHING;`,
		userID, escEmail, escName,
	)
	e.ExecPSQL(t, sql)
}

// RestartService runs `docker compose restart <service>`.
func (e *Env) RestartService(t *testing.T, service string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "restart", service)
	cmd.Dir = e.RepoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker compose restart %s failed (%v): %s", service, err, string(out))
	}
}

// MailpitMessage is a full Mailpit API v1 message payload.
type MailpitMessage struct {
	ID      string `json:"ID"`
	Subject string `json:"Subject"`
	Text    string `json:"Text"`
	HTML    string `json:"HTML"`
}

// WaitForMailpitEmail polls Mailpit search API until an email to recipient arrives.
func (e *Env) WaitForMailpitEmail(t *testing.T, recipient string, timeout time.Duration) (*MailpitMessage, string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	searchURL := fmt.Sprintf("%s/api/v1/search?query=%s&limit=5",
		e.MailpitURL, url.QueryEscape(fmt.Sprintf(`to:"%s"`, recipient)))

	for time.Now().Before(deadline) {
		resp, err := e.HTTP.Get(searchURL)
		if err == nil {
			var list struct {
				Messages []struct {
					ID string `json:"ID"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&list)
			_ = resp.Body.Close()

			if len(list.Messages) > 0 {
				msgID := list.Messages[0].ID
				msgResp, merr := e.HTTP.Get(fmt.Sprintf("%s/api/v1/message/%s", e.MailpitURL, msgID))
				if merr != nil {
					t.Fatalf("fetch mailpit message: %v", merr)
				}
				var msg MailpitMessage
				_ = json.NewDecoder(msgResp.Body).Decode(&msg)
				_ = msgResp.Body.Close()

				rawResp, rerr := e.HTTP.Get(fmt.Sprintf("%s/api/v1/message/%s/raw", e.MailpitURL, msgID))
				if rerr != nil {
					t.Fatalf("fetch mailpit raw: %v", rerr)
				}
				rawBytes, _ := io.ReadAll(rawResp.Body)
				_ = rawResp.Body.Close()

				return &msg, string(rawBytes)
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for Mailpit email to %s", recipient)
	return nil, ""
}

// ConnectWS opens a WebSocket to /ws/meetings/{room} and performs first-frame auth.
func (e *Env) ConnectWS(roomName, realtimeToken string) (*websocket.Conn, map[string]any, error) {
	headers := http.Header{}
	headers.Set("Origin", e.AllowedOrigin)
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, _, err := dialer.Dial(fmt.Sprintf("%s/ws/meetings/%s", e.WSBaseURL, roomName), headers)
	if err != nil {
		return nil, nil, err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteJSON(map[string]string{
		"type":  "auth",
		"token": realtimeToken,
	}); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	var frame map[string]any
	if err := json.Unmarshal(raw, &frame); err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	_ = conn.SetReadDeadline(time.Time{})
	return conn, frame, nil
}
