package email

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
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
	"net/url"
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
	To              string
	MeetingID       string
	MeetingTitle    string
	InviterName     string
	InviterEmail    string
	RoomName        string
	InviteLink      string
	ScheduledFor    *time.Time
	DurationMinutes int
	Sequence        int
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
	if hasHeaderBreak(msg.To) || hasHeaderBreak(msg.MeetingID) || hasHeaderBreak(msg.MeetingTitle) || hasHeaderBreak(msg.InviterName) || hasHeaderBreak(msg.InviterEmail) || hasHeaderBreak(msg.RoomName) || hasHeaderBreak(msg.InviteLink) {
		return nil, nil, errors.New("email fields must not contain CR, LF, or NUL bytes")
	}

	toAddr, err := mail.ParseAddress(strings.TrimSpace(msg.To))
	if err != nil || toAddr.Address == "" {
		return nil, nil, fmt.Errorf("invalid recipient email: %w", err)
	}

	var replyToAddr *mail.Address
	if strings.TrimSpace(msg.InviterEmail) != "" {
		if parsed, parseErr := mail.ParseAddress(strings.TrimSpace(msg.InviterEmail)); parseErr == nil && parsed.Address != "" {
			replyToAddr = parsed
		}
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

	duration := msg.DurationMinutes
	if duration <= 0 {
		duration = 60
	}

	nowUTC := time.Now().UTC()
	var icsPayload string
	var gcalURL string
	var scheduleTextLine string
	var scheduleHTMLBlock string

	if msg.ScheduledFor != nil {
		startUTC := msg.ScheduledFor.UTC()
		endUTC := startUTC.Add(time.Duration(duration) * time.Minute)
		formattedWhen := fmt.Sprintf("%s (%d min)", startUTC.Format("Mon, 02 Jan 2006 at 15:04 UTC"), duration)
		gcalURL = buildGoogleCalendarURL(title, inviter, inviteLink, msg.RoomName, startUTC, endUTC)
		icsPayload = buildICSInvite(icsParams{
			UID:            buildCalendarUID(msg.MeetingID, msg.RoomName, s.domain),
			NowUTC:         nowUTC,
			StartUTC:       startUTC,
			EndUTC:         endUTC,
			Title:          title,
			InviterName:    inviter,
			OrganizerEmail: s.fromAddr.Address,
			AttendeeEmail:  toAddr.Address,
			InviteLink:     inviteLink,
			RoomName:       msg.RoomName,
			Sequence:       msg.Sequence,
		})
		scheduleTextLine = fmt.Sprintf("When: %s\r\nAdd to Google Calendar: %s\r\n\r\n", formattedWhen, gcalURL)
		scheduleHTMLBlock = fmt.Sprintf(
			`<p style="margin:12px 0;padding:12px 14px;background:#f7f7f6;border:1px solid #e5e5e2;font-size:14px">`+
				`<strong>When:</strong> %s<br>`+
				`<a href="%s" style="color:#c81e1e;text-decoration:underline">Add to Google Calendar</a>`+
				`</p>`,
			html.EscapeString(formattedWhen),
			html.EscapeString(gcalURL),
		)
	}

	subject := fmt.Sprintf("Invitation: %s", title)
	encodedSubject := mime.QEncoding.Encode("utf-8", subject)
	messageID := fmt.Sprintf("<%s@%s>", randomHex(16), s.domain)

	plainBody := fmt.Sprintf(
		"%s invited you to join the Kizuna meeting \"%s\".\r\n\r\n%sJoin using your invitation link:\r\n%s\r\n\r\nRoom Name: %s\r\n",
		inviter, title, scheduleTextLine, inviteLink, msg.RoomName,
	)
	escapedInviter := html.EscapeString(inviter)
	escapedTitle := html.EscapeString(title)
	escapedLink := html.EscapeString(inviteLink)
	escapedRoom := html.EscapeString(msg.RoomName)
	htmlBody := fmt.Sprintf(
		`<!doctype html><html><body style="font-family:sans-serif;color:#111;line-height:1.5">`+
			`<p><strong>%s</strong> invited you to join <strong>%s</strong> on Kizuna.</p>`+
			`%s`+
			`<p><a href="%s" style="display:inline-block;padding:10px 18px;background:#c81e1e;color:#fff;text-decoration:none;border-radius:4px">Join meeting</a></p>`+
			`<p style="font-size:13px;color:#555">Or open this link: <a href="%s">%s</a><br>Room Name: <code>%s</code></p>`+
			`</body></html>`,
		escapedInviter, escapedTitle, scheduleHTMLBlock, escapedLink, escapedLink, escapedLink, escapedRoom,
	)

	outerContentType, outerBody, err := writeAlternativeParts(plainBody, htmlBody, icsPayload)
	if err != nil {
		return nil, nil, err
	}
	if icsPayload != "" {
		outerContentType, outerBody, err = wrapMixedWithICS(outerContentType, outerBody, icsPayload)
		if err != nil {
			return nil, nil, err
		}
	}

	var full bytes.Buffer
	full.WriteString("From: " + s.fromAddr.String() + "\r\n")
	full.WriteString("To: " + toAddr.String() + "\r\n")
	if replyToAddr != nil {
		full.WriteString("Reply-To: " + replyToAddr.String() + "\r\n")
	}
	full.WriteString("Subject: " + encodedSubject + "\r\n")
	full.WriteString("Date: " + nowUTC.Format(time.RFC1123Z) + "\r\n")
	full.WriteString("Message-ID: " + messageID + "\r\n")
	full.WriteString("MIME-Version: 1.0\r\n")
	full.WriteString("Content-Type: " + outerContentType + "\r\n")
	full.WriteString("\r\n")
	full.Write(outerBody)

	return toAddr, full.Bytes(), nil
}

func writeQuotedPrintablePart(w *multipart.Writer, contentType, body string) error {
	headers := textproto.MIMEHeader{}
	headers.Set("Content-Type", contentType)
	headers.Set("Content-Transfer-Encoding", "quoted-printable")
	part, err := w.CreatePart(headers)
	if err != nil {
		return err
	}
	qpw := quotedprintable.NewWriter(part)
	if _, err := qpw.Write([]byte(body)); err != nil {
		return err
	}
	return qpw.Close()
}

func writeAlternativeParts(plainBody, htmlBody, icsPayload string) (string, []byte, error) {
	var altBuf bytes.Buffer
	altWriter := multipart.NewWriter(&altBuf)

	if err := writeQuotedPrintablePart(altWriter, `text/plain; charset="utf-8"`, plainBody); err != nil {
		return "", nil, err
	}
	if err := writeQuotedPrintablePart(altWriter, `text/html; charset="utf-8"`, htmlBody); err != nil {
		return "", nil, err
	}
	if icsPayload != "" {
		// Inline text/calendar part enables Gmail's native interactive calendar RSVP card.
		if err := writeQuotedPrintablePart(altWriter, `text/calendar; charset="utf-8"; method=REQUEST`, icsPayload); err != nil {
			return "", nil, err
		}
	}
	if err := altWriter.Close(); err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("multipart/alternative; boundary=%q", altWriter.Boundary()), altBuf.Bytes(), nil
}

func wrapMixedWithICS(altContentType string, altBody []byte, icsPayload string) (string, []byte, error) {
	var mixedBuf bytes.Buffer
	mixedWriter := multipart.NewWriter(&mixedBuf)

	nestedHeaders := textproto.MIMEHeader{}
	nestedHeaders.Set("Content-Type", altContentType)
	np, err := mixedWriter.CreatePart(nestedHeaders)
	if err != nil {
		return "", nil, err
	}
	if _, err := np.Write(altBody); err != nil {
		return "", nil, err
	}

	attHeaders := textproto.MIMEHeader{}
	attHeaders.Set("Content-Type", `application/ics; name="invite.ics"`)
	attHeaders.Set("Content-Disposition", `attachment; filename="invite.ics"`)
	attHeaders.Set("Content-Transfer-Encoding", "base64")
	ap, err := mixedWriter.CreatePart(attHeaders)
	if err != nil {
		return "", nil, err
	}
	encodedICS := wrapBase64(base64.StdEncoding.EncodeToString([]byte(icsPayload)))
	if _, err := ap.Write([]byte(encodedICS)); err != nil {
		return "", nil, err
	}
	if err := mixedWriter.Close(); err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("multipart/mixed; boundary=%q", mixedWriter.Boundary()), mixedBuf.Bytes(), nil
}

type icsParams struct {
	UID            string
	NowUTC         time.Time
	StartUTC       time.Time
	EndUTC         time.Time
	Title          string
	InviterName    string
	OrganizerEmail string
	AttendeeEmail  string
	InviteLink     string
	RoomName       string
	Sequence       int
}

func buildCalendarUID(meetingID, roomName, domain string) string {
	id := strings.TrimSpace(meetingID)
	if id == "" {
		id = strings.TrimSpace(roomName)
	}
	if id == "" {
		id = randomHex(12)
	}
	return fmt.Sprintf("%s@%s", id, domain)
}

func buildGoogleCalendarURL(title, inviter, inviteLink, roomName string, startUTC, endUTC time.Time) string {
	dates := startUTC.Format("20060102T150405Z") + "/" + endUTC.Format("20060102T150405Z")
	details := fmt.Sprintf("%s invited you to join on Kizuna.\nJoin link: %s\nRoom: %s", inviter, inviteLink, roomName)
	q := url.Values{}
	q.Set("action", "TEMPLATE")
	q.Set("text", title)
	q.Set("dates", dates)
	q.Set("details", details)
	q.Set("location", inviteLink)
	return "https://calendar.google.com/calendar/render?" + q.Encode()
}

func buildICSInvite(p icsParams) string {
	desc := fmt.Sprintf("%s invited you to join %s on Kizuna.\\nJoin link: %s\\nRoom: %s",
		escapeICSText(p.InviterName),
		escapeICSText(p.Title),
		escapeICSText(p.InviteLink),
		escapeICSText(p.RoomName),
	)
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//Kizuna//Meetings//EN",
		"CALSCALE:GREGORIAN",
		"METHOD:REQUEST",
		"BEGIN:VEVENT",
		"UID:" + p.UID,
		"DTSTAMP:" + p.NowUTC.Format("20060102T150405Z"),
		"DTSTART:" + p.StartUTC.Format("20060102T150405Z"),
		"DTEND:" + p.EndUTC.Format("20060102T150405Z"),
		"SUMMARY:" + escapeICSText(p.Title),
		"DESCRIPTION:" + desc,
		"LOCATION:" + escapeICSText(p.InviteLink),
		"URL:" + p.InviteLink,
		fmt.Sprintf("ORGANIZER;CN=%s:mailto:%s", quoteICSParam(p.InviterName), p.OrganizerEmail),
		fmt.Sprintf("ATTENDEE;CN=%s;RSVP=TRUE;PARTSTAT=NEEDS-ACTION;ROLE=REQ-PARTICIPANT:mailto:%s", quoteICSParam(p.AttendeeEmail), p.AttendeeEmail),
		"STATUS:CONFIRMED",
		fmt.Sprintf("SEQUENCE:%d", max(0, p.Sequence)),
		"END:VEVENT",
		"END:VCALENDAR",
	}
	var sb strings.Builder
	for _, line := range lines {
		sb.WriteString(foldICSLine(line))
		sb.WriteString("\r\n")
	}
	return sb.String()
}

func escapeICSText(s string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`;`, `\;`,
		`,`, `\,`,
		"\r\n", `\n`,
		"\n", `\n`,
		"\r", `\n`,
	)
	return replacer.Replace(s)
}

func quoteICSParam(s string) string {
	cleaned := strings.NewReplacer(`"`, `'`, "\r", " ", "\n", " ").Replace(strings.TrimSpace(s))
	return `"` + cleaned + `"`
}

func foldICSLine(line string) string {
	const maxOctets = 75
	if len(line) <= maxOctets {
		return line
	}
	var out strings.Builder
	lineLen := 0
	for _, r := range line {
		rs := string(r)
		if lineLen+len(rs) > maxOctets {
			out.WriteString("\r\n ")
			lineLen = 1
		}
		out.WriteString(rs)
		lineLen += len(rs)
	}
	return out.String()
}

func wrapBase64(b64 string) string {
	const width = 76
	var sb strings.Builder
	for i := 0; i < len(b64); i += width {
		end := i + width
		if end > len(b64) {
			end = len(b64)
		}
		sb.WriteString(b64[i:end])
		sb.WriteString("\r\n")
	}
	return sb.String()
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
