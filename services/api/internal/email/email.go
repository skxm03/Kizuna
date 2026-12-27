package email

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

// TLSMode controls transport security for SMTP delivery.
type TLSMode string

const (
	TLSModeNone     TLSMode = "none"
	TLSModeStartTLS TLSMode = "starttls"
	TLSModeImplicit TLSMode = "tls"
)

// InviteEmail holds the verified fields required to send a meeting invitation email.
type InviteEmail struct {
	To           string
	MeetingTitle string
	InviterName  string
	RoomName     string
	InviteLink   string
}

// Sender defines the seam for delivering invitation and transactional emails.
type Sender interface {
	SendMeetingInvite(ctx context.Context, msg InviteEmail) error
}

// SMTPConfig configures the stdlib net/smtp Sender adapter.
type SMTPConfig struct {
	Host     string
	Port     string
	Username string
	Password string
	From     string
	TLSMode  TLSMode
	// DialFunc optionally overrides network dialing (used in unit tests with net.Pipe).
	DialFunc func(ctx context.Context, addr string) (net.Conn, error)
}

// SMTPSender delivers invitation emails via stdlib net/smtp with context-bounded deadlines.
type SMTPSender struct {
	cfg      SMTPConfig
	fromAddr *mail.Address
	domain   string
}

// NewSMTPSender validates SMTP configuration and constructs an SMTPSender.
func NewSMTPSender(cfg SMTPConfig) (*SMTPSender, error) {
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.Port = strings.TrimSpace(cfg.Port)
	cfg.From = strings.TrimSpace(cfg.From)
	if cfg.Host == "" {
		return nil, errors.New("smtp host is required")
	}
	if cfg.Port == "" {
		return nil, errors.New("smtp port is required")
	}
	if hasHeaderBreak(cfg.From) {
		return nil, errors.New("smtp from header contains invalid line break")
	}
	fromAddr, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("invalid smtp from address: %w", err)
	}
	if cfg.TLSMode == "" {
		cfg.TLSMode = TLSModeStartTLS
	}
	switch cfg.TLSMode {
	case TLSModeNone, TLSModeStartTLS, TLSModeImplicit:
	default:
		return nil, fmt.Errorf("unsupported smtp tls mode: %q", cfg.TLSMode)
	}
	if cfg.Username != "" && cfg.TLSMode == TLSModeNone && !isLocalHost(cfg.Host) {
		return nil, errors.New("smtp credentials require starttls or tls for non-localhost hosts")
	}

	domain := "kizuna.local"
	if _, d, ok := strings.Cut(fromAddr.Address, "@"); ok && d != "" {
		domain = d
	}

	return &SMTPSender{
		cfg:      cfg,
		fromAddr: fromAddr,
		domain:   domain,
	}, nil
}

// SendMeetingInvite formats a sanitized multipart RFC 5322 message and delivers it over SMTP.
func (s *SMTPSender) SendMeetingInvite(ctx context.Context, msg InviteEmail) error {
	toAddr, rawMsg, err := s.buildInviteMessage(msg)
	if err != nil {
		return err
	}

	addr := net.JoinHostPort(s.cfg.Host, s.cfg.Port)
	tlsCfg := &tls.Config{
		ServerName: s.cfg.Host,
		MinVersion: tls.VersionTLS12,
	}

	var conn net.Conn
	if s.cfg.DialFunc != nil {
		conn, err = s.cfg.DialFunc(ctx, addr)
	} else if s.cfg.TLSMode == TLSModeImplicit {
		d := &tls.Dialer{NetDialer: &net.Dialer{}, Config: tlsCfg}
		conn, err = d.DialContext(ctx, "tcp", addr)
	} else {
		var d net.Dialer
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp dial %s: %w", addr, err)
	}

	// Enforce ctx deadline and early cancellation across the full SMTP exchange.
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	defer stop()

	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp new client: %w", err)
	}
	defer client.Close()

	if s.cfg.TLSMode == TLSModeStartTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("smtp server does not advertise STARTTLS")
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}

	if s.cfg.Username != "" {
		if ok, _ := client.Extension("AUTH"); ok {
			auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
			if err := client.Auth(auth); err != nil {
				return fmt.Errorf("smtp auth: %w", err)
			}
		}
	}

	if err := client.Mail(s.fromAddr.Address); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := client.Rcpt(toAddr.Address); err != nil {
		return fmt.Errorf("smtp rcpt to: %w", err)
	}

	wc, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := wc.Write(rawMsg); err != nil {
		_ = wc.Close()
		return fmt.Errorf("smtp write message: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("smtp close data: %w", err)
	}

	if err := client.Quit(); err != nil {
		return fmt.Errorf("smtp quit: %w", err)
	}
	return nil
}

func (s *SMTPSender) buildInviteMessage(msg InviteEmail) (*mail.Address, []byte, error) {
	if hasHeaderBreak(msg.To) || hasHeaderBreak(msg.MeetingTitle) || hasHeaderBreak(msg.InviterName) || hasHeaderBreak(msg.RoomName) || hasHeaderBreak(msg.InviteLink) {
		return nil, nil, errors.New("email fields must not contain CR, LF, or NUL bytes")
	}

	toAddr, err := mail.ParseAddress(strings.TrimSpace(msg.To))
	if err != nil || toAddr.Address == "" {
		return nil, nil, fmt.Errorf("invalid recipient email: %w", err)
	}

	title := strings.TrimSpace(msg.MeetingTitle)
	if title == "" {
		title = "Kizuna Meeting"
	}
	inviter := strings.TrimSpace(msg.InviterName)
	if inviter == "" {
		inviter = "A Kizuna host"
	}
	inviteLink := strings.TrimSpace(msg.InviteLink)
	if !strings.HasPrefix(inviteLink, "http://") && !strings.HasPrefix(inviteLink, "https://") {
		return nil, nil, errors.New("invite link must use http or https scheme")
	}

	subject := fmt.Sprintf("Invitation: %s", title)
	encodedSubject := mime.QEncoding.Encode("utf-8", subject)
	messageID := fmt.Sprintf("<%s@%s>", randomHex(16), s.domain)

	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)

	// Plain-text part
	textHeaders := textproto.MIMEHeader{}
	textHeaders.Set("Content-Type", `text/plain; charset="utf-8"`)
	textHeaders.Set("Content-Transfer-Encoding", "quoted-printable")
	tp, err := mw.CreatePart(textHeaders)
	if err != nil {
		return nil, nil, err
	}
	qpw := quotedprintable.NewWriter(tp)
	plainBody := fmt.Sprintf(
		"%s invited you to join the Kizuna meeting \"%s\".\r\n\r\nJoin using your invitation link:\r\n%s\r\n\r\nRoom Name: %s\r\n",
		inviter, title, inviteLink, msg.RoomName,
	)
	if _, err := qpw.Write([]byte(plainBody)); err != nil {
		return nil, nil, err
	}
	if err := qpw.Close(); err != nil {
		return nil, nil, err
	}

	// HTML part (all dynamic fields HTML-escaped)
	htmlHeaders := textproto.MIMEHeader{}
	htmlHeaders.Set("Content-Type", `text/html; charset="utf-8"`)
	htmlHeaders.Set("Content-Transfer-Encoding", "quoted-printable")
	hp, err := mw.CreatePart(htmlHeaders)
	if err != nil {
		return nil, nil, err
	}
	qph := quotedprintable.NewWriter(hp)
	escapedInviter := html.EscapeString(inviter)
	escapedTitle := html.EscapeString(title)
	escapedLink := html.EscapeString(inviteLink)
	escapedRoom := html.EscapeString(msg.RoomName)
	htmlBody := fmt.Sprintf(
		`<!doctype html><html><body style="font-family:sans-serif;color:#111;line-height:1.5">`+
			`<p><strong>%s</strong> invited you to join <strong>%s</strong> on Kizuna.</p>`+
			`<p><a href="%s" style="display:inline-block;padding:10px 18px;background:#c81e1e;color:#fff;text-decoration:none;border-radius:4px">Join meeting</a></p>`+
			`<p style="font-size:13px;color:#555">Or open this link: <a href="%s">%s</a><br>Room Name: <code>%s</code></p>`+
			`</body></html>`,
		escapedInviter, escapedTitle, escapedLink, escapedLink, escapedLink, escapedRoom,
	)
	if _, err := qph.Write([]byte(htmlBody)); err != nil {
		return nil, nil, err
	}
	if err := qph.Close(); err != nil {
		return nil, nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, nil, err
	}

	var full bytes.Buffer
	full.WriteString("From: " + s.fromAddr.String() + "\r\n")
	full.WriteString("To: " + toAddr.String() + "\r\n")
	full.WriteString("Subject: " + encodedSubject + "\r\n")
	full.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	full.WriteString("Message-ID: " + messageID + "\r\n")
	full.WriteString("MIME-Version: 1.0\r\n")
	full.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=%q\r\n", mw.Boundary()))
	full.WriteString("\r\n")
	full.Write(bodyBuf.Bytes())

	return toAddr, full.Bytes(), nil
}

// LogSender is a development fallback Sender when SMTP is not configured.
type LogSender struct {
	logger *slog.Logger
}

// NewLogSender constructs a LogSender.
func NewLogSender(logger *slog.Logger) *LogSender {
	if logger == nil {
		logger = slog.Default()
	}
	return &LogSender{logger: logger}
}

// SendMeetingInvite logs the outgoing invitation without making network calls.
func (l *LogSender) SendMeetingInvite(_ context.Context, msg InviteEmail) error {
	if hasHeaderBreak(msg.To) || hasHeaderBreak(msg.MeetingTitle) || hasHeaderBreak(msg.InviteLink) {
		return errors.New("email fields must not contain CR, LF, or NUL bytes")
	}
	parsed, err := mail.ParseAddress(strings.TrimSpace(msg.To))
	if err != nil {
		return fmt.Errorf("invalid recipient email: %w", err)
	}
	recipientDomain := "unknown"
	if _, domainPart, ok := strings.Cut(parsed.Address, "@"); ok && domainPart != "" {
		recipientDomain = domainPart
	}
	l.logger.Info("invitation email logged (SMTP not configured)",
		slog.String("recipient_domain", recipientDomain),
		slog.String("room_name", msg.RoomName),
		slog.String("meeting_title", msg.MeetingTitle),
	)
	return nil
}

func hasHeaderBreak(s string) bool {
	return strings.ContainsAny(s, "\r\n\x00")
}

func isLocalHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
