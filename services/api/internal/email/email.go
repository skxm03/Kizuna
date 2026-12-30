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

	roomCode := strings.TrimSpace(msg.RoomName)
	nowUTC := time.Now().UTC()
	var icsPayload string
	var gcalURL string
	var formattedWhen string
	var scheduleTextLine string

	if msg.ScheduledFor != nil {
		startUTC := msg.ScheduledFor.UTC()
		endUTC := startUTC.Add(time.Duration(duration) * time.Minute)
		formattedWhen = fmt.Sprintf(
			"%s · %s – %s UTC (%d min)",
			startUTC.Format("Mon, 02 Jan 2006"),
			startUTC.Format("15:04"),
			endUTC.Format("15:04"),
			duration,
		)
		gcalURL = buildGoogleCalendarURL(title, inviter, inviteLink, roomCode, startUTC, endUTC)
		icsPayload = buildICSInvite(icsParams{
			UID:            buildCalendarUID(msg.MeetingID, roomCode, s.domain),
			NowUTC:         nowUTC,
			StartUTC:       startUTC,
			EndUTC:         endUTC,
			Title:          title,
			InviterName:    inviter,
			OrganizerEmail: s.fromAddr.Address,
			AttendeeEmail:  toAddr.Address,
			InviteLink:     inviteLink,
			RoomName:       roomCode,
			Sequence:       msg.Sequence,
		})
		scheduleTextLine = fmt.Sprintf("When: %s\r\nAdd to Google Calendar: %s\r\n\r\n", formattedWhen, gcalURL)
	}

	subject := fmt.Sprintf("Invitation: %s", title)
	encodedSubject := mime.QEncoding.Encode("utf-8", subject)
	messageID := fmt.Sprintf("<%s@%s>", randomHex(16), s.domain)

	roomTextLine := ""
	if roomCode != "" {
		roomTextLine = fmt.Sprintf("\r\nRoom code: %s\r\n", roomCode)
	}
	plainBody := fmt.Sprintf(
		"%s invited you to join \"%s\" on Kizuna.\r\n\r\n%sJoin meeting:\r\n%s\r\n%s",
		inviter, title, scheduleTextLine, inviteLink, roomTextLine,
	)
	htmlBody := renderInviteHTML(inviter, title, inviteLink, roomCode, formattedWhen, gcalURL)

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

func renderInviteHTML(inviter, title, inviteLink, roomCode, formattedWhen, gcalURL string) string {
	escapedInviter := html.EscapeString(inviter)
	escapedTitle := html.EscapeString(title)
	escapedLink := html.EscapeString(inviteLink)
	escapedRoom := html.EscapeString(roomCode)

	preheader := fmt.Sprintf("%s invited you to %s on Kizuna", inviter, title)
	if roomCode != "" {
		preheader += fmt.Sprintf(" · Room code %s", roomCode)
	}

	var metaRows strings.Builder
	if formattedWhen != "" {
		fmt.Fprintf(&metaRows,
			`<tr>`+
				`<td style="padding:10px 0;border-bottom:1px solid #CFC6B5;font-size:12px;color:#524B43;width:104px;vertical-align:top">When</td>`+
				`<td style="padding:10px 0;border-bottom:1px solid #CFC6B5;font-size:14px;color:#1A1715;vertical-align:top">%s</td>`+
				`</tr>`,
			html.EscapeString(formattedWhen),
		)
	}
	if escapedRoom != "" {
		fmt.Fprintf(&metaRows,
			`<tr>`+
				`<td style="padding:10px 0;border-bottom:1px solid #CFC6B5;font-size:12px;color:#524B43;width:104px;vertical-align:top">Room code</td>`+
				`<td style="padding:10px 0;border-bottom:1px solid #CFC6B5;font-family:'SFMono-Regular',Consolas,'Liberation Mono',Menlo,monospace;font-size:14px;letter-spacing:0.04em;color:#1A1715;vertical-align:top">%s</td>`+
				`</tr>`,
			escapedRoom,
		)
	}

	metaBlock := ""
	if metaRows.Len() > 0 {
		metaBlock = `<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:24px 0 28px 0;border-top:1px solid #CFC6B5;border-collapse:collapse">` +
			metaRows.String() +
			`</table>`
	}

	calendarAction := ""
	if gcalURL != "" {
		calendarAction = fmt.Sprintf(
			`<td style="padding-left:20px;vertical-align:middle">`+
				`<a href="%s" style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:14px;font-weight:500;color:#C10909;text-decoration:underline;text-underline-offset:3px">Add to Google Calendar</a>`+
				`</td>`,
			html.EscapeString(gcalURL),
		)
	}

	return fmt.Sprintf(
		`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"></head>`+
			`<body style="margin:0;padding:0;background-color:#F3EEE4;color:#1A1715;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;-webkit-font-smoothing:antialiased">`+
			`<div style="display:none;max-height:0;overflow:hidden;opacity:0;mso-hide:all">%s</div>`+
			`<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="background-color:#F3EEE4;padding:32px 16px">`+
			`<tr><td align="center">`+
			`<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="max-width:560px;background-color:#FAF7F1;border:1px solid #CFC6B5">`+
			`<tr><td style="padding:24px 32px 18px 32px;border-bottom:1px solid #CFC6B5">`+
			`<span style="font-family:Georgia,'Times New Roman',serif;font-size:20px;font-weight:600;letter-spacing:-0.02em;color:#1A1715">Kizuna</span>`+
			`<span style="font-family:Georgia,'Times New Roman',serif;font-size:18px;font-weight:600;color:#E80C0C;padding-left:6px">絆</span>`+
			`</td></tr>`+
			`<tr><td style="padding:32px 32px 28px 32px">`+
			`<h1 style="margin:0 0 10px 0;font-family:Georgia,'Times New Roman',serif;font-size:28px;line-height:1.15;font-weight:600;letter-spacing:-0.02em;color:#1A1715">%s</h1>`+
			`<p style="margin:0;font-size:15px;line-height:1.6;color:#524B43"><strong style="color:#1A1715;font-weight:600">%s</strong> invited you to join on Kizuna.</p>`+
			`%s`+
			`<table role="presentation" cellpadding="0" cellspacing="0" border="0" style="margin-top:24px"><tr>`+
			`<td><a href="%s" style="display:inline-block;padding:13px 26px;background-color:#E80C0C;color:#FFFFFF;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;font-size:14px;font-weight:600;line-height:1;text-decoration:none;border-radius:0">Join meeting &rarr;</a></td>`+
			`%s`+
			`</tr></table>`+
			`</td></tr>`+
			`<tr><td style="padding:18px 32px 24px 32px;border-top:1px solid #CFC6B5;font-size:12px;line-height:1.6;color:#524B43">`+
			`If the button doesn't open, copy this link into your browser:<br>`+
			`<a href="%s" style="color:#524B43;text-decoration:underline;word-break:break-all">%s</a>`+
			`</td></tr>`+
			`</table>`+
			`</td></tr></table>`+
			`</body></html>`,
		html.EscapeString(preheader),
		escapedTitle,
		escapedInviter,
		metaBlock,
		escapedLink,
		calendarAction,
		escapedLink,
		escapedLink,
	)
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
	details := fmt.Sprintf("%s invited you to join on Kizuna.\nJoin link: %s", inviter, inviteLink)
	if roomName != "" {
		details += fmt.Sprintf("\nRoom code: %s", roomName)
	}
	q := url.Values{}
	q.Set("action", "TEMPLATE")
	q.Set("text", title)
	q.Set("dates", dates)
	q.Set("details", details)
	q.Set("location", inviteLink)
	return "https://calendar.google.com/calendar/render?" + q.Encode()
}

func buildICSInvite(p icsParams) string {
	desc := fmt.Sprintf("%s invited you to join %s on Kizuna.\\nJoin link: %s",
		escapeICSText(p.InviterName),
		escapeICSText(p.Title),
		escapeICSText(p.InviteLink),
	)
	if p.RoomName != "" {
		desc += fmt.Sprintf("\\nRoom code: %s", escapeICSText(p.RoomName))
	}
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
