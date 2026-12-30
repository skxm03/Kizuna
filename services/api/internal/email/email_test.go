package email_test

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"kizuna/api/internal/email"
)

type capturedSMTP struct {
	mailFrom string
	rcptTo   string
	data     string
}

func sendOverPipeSMTP(t *testing.T, msg email.InviteEmail) capturedSMTP {
	t.Helper()
	var capMsg capturedSMTP
	serverDone := make(chan struct{})

	sender, err := email.NewSMTPSender(email.SMTPConfig{
		Host:    "mailpit",
		Port:    "1025",
		From:    "Kizuna <no-reply@kizuna.local>",
		TLSMode: email.TLSModeNone,
		DialFunc: func(_ context.Context, _ string) (net.Conn, error) {
			clientConn, serverConn := net.Pipe()
			go func() {
				defer close(serverDone)
				defer serverConn.Close()

				rw := bufio.NewReadWriter(bufio.NewReader(serverConn), bufio.NewWriter(serverConn))
				writeLine := func(s string) {
					_, _ = rw.WriteString(s + "\r\n")
					_ = rw.Flush()
				}
				writeLine("220 mailpit.local ESMTP")
				for {
					line, err := rw.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimRight(line, "\r\n")
					switch {
					case strings.HasPrefix(line, "EHLO") || strings.HasPrefix(line, "HELO"):
						writeLine("250-mailpit.local")
						writeLine("250 8BITMIME")
					case strings.HasPrefix(line, "MAIL FROM:"):
						capMsg.mailFrom = line
						writeLine("250 OK")
					case strings.HasPrefix(line, "RCPT TO:"):
						capMsg.rcptTo = line
						writeLine("250 OK")
					case line == "DATA":
						writeLine("354 Go ahead")
						var sb strings.Builder
						for {
							dl, err := rw.ReadString('\n')
							if err != nil {
								return
							}
							if dl == ".\r\n" || dl == ".\n" {
								break
							}
							sb.WriteString(dl)
						}
						capMsg.data = sb.String()
						writeLine("250 Queued")
					case line == "QUIT":
						writeLine("221 Bye")
						return
					default:
						writeLine("250 OK")
					}
				}
			}()
			return clientConn, nil
		},
	})
	if err != nil {
		t.Fatalf("new sender: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := sender.SendMeetingInvite(ctx, msg); err != nil {
		t.Fatalf("SendMeetingInvite failed: %v", err)
	}
	<-serverDone
	return capMsg
}

func TestNewSMTPSender_Validation(t *testing.T) {
	_, err := email.NewSMTPSender(email.SMTPConfig{
		Host:     "smtp.example.com",
		Port:     "587",
		Username: "user",
		Password: "secret",
		From:     "Kizuna <no-reply@example.com>",
		TLSMode:  email.TLSModeNone,
	})
	if err == nil {
		t.Fatal("expected error when credentials are configured with TLSModeNone on non-localhost")
	}

	_, err = email.NewSMTPSender(email.SMTPConfig{
		Host:    "mailpit",
		Port:    "1025",
		From:    "Kizuna <no-reply@kizuna.local>",
		TLSMode: email.TLSModeNone,
	})
	if err != nil {
		t.Fatalf("expected unauthenticated Mailpit config to succeed, got: %v", err)
	}
}

func TestSMTPSender_RejectsHeaderInjection(t *testing.T) {
	sender, err := email.NewSMTPSender(email.SMTPConfig{
		Host:    "mailpit",
		Port:    "1025",
		From:    "Kizuna <no-reply@kizuna.local>",
		TLSMode: email.TLSModeNone,
	})
	if err != nil {
		t.Fatalf("new sender: %v", err)
	}

	cases := []email.InviteEmail{
		{To: "alice@example.com\r\nBcc: evil@example.com", MeetingTitle: "Sync", InviteLink: "https://kizuna.test/invite/abc"},
		{To: "alice@example.com", MeetingTitle: "Sync\r\nBcc: evil@example.com", InviteLink: "https://kizuna.test/invite/abc"},
		{To: "alice@example.com", MeetingTitle: "Sync", InviterName: "Bob\nX-Injected: 1", InviteLink: "https://kizuna.test/invite/abc"},
		{To: "alice@example.com", MeetingTitle: "Sync", InviteLink: "javascript:alert(1)"},
	}
	for i, tc := range cases {
		if err := sender.SendMeetingInvite(context.Background(), tc); err == nil {
			t.Errorf("case %d: expected validation error, got nil", i)
		}
	}
}

func TestSMTPSender_DeliversMultipartSanitizedMessageOverPipe(t *testing.T) {
	got := sendOverPipeSMTP(t, email.InviteEmail{
		To:           "alice@example.com",
		MeetingTitle: "Robotics 絆 <script>alert(1)</script>",
		InviterName:  "Saksham",
		RoomName:     "abc-defg-hij",
		InviteLink:   "http://localhost:5173/invite/tok_12345",
	})

	if !strings.HasPrefix(got.mailFrom, "MAIL FROM:<no-reply@kizuna.local>") {
		t.Errorf("unexpected MAIL FROM: %q", got.mailFrom)
	}
	if got.rcptTo != "RCPT TO:<alice@example.com>" {
		t.Errorf("unexpected RCPT TO: %q", got.rcptTo)
	}
	if !strings.Contains(got.data, "Subject: =?utf-8?q?") {
		t.Errorf("expected UTF-8 Q-encoded Subject header, got:\n%s", got.data)
	}
	if !strings.Contains(got.data, "Message-ID: <") || !strings.Contains(got.data, "MIME-Version: 1.0") {
		t.Errorf("missing required MIME/Message-ID headers:\n%s", got.data)
	}
	if strings.Contains(got.data, "<script>alert(1)</script>") && !strings.Contains(got.data, "&lt;script&gt;") {
		t.Errorf("expected HTML part to escape script tags")
	}
	if !strings.Contains(got.data, "http://localhost:5173/invite/tok_12345") {
		t.Errorf("expected invite link in email body")
	}
	if strings.Contains(got.data, "Room Name:") {
		t.Errorf("expected 'Room code' label instead of 'Room Name:'")
	}
	if !strings.Contains(got.data, "Room code") || !strings.Contains(got.data, "abc-defg-hij") {
		t.Errorf("expected room code in email body")
	}
	if !strings.Contains(got.data, "#F3EEE4") || !strings.Contains(got.data, "#E80C0C") {
		t.Errorf("expected Kizuna brand palette in HTML email")
	}
}

func TestSMTPSender_IncludesICSCalendarInviteWhenScheduled(t *testing.T) {
	scheduled := time.Date(2027, 1, 15, 14, 30, 0, 0, time.UTC)
	got := sendOverPipeSMTP(t, email.InviteEmail{
		To:              "attendee@gmail.com",
		MeetingID:       "11111111-1111-4111-8111-111111111111",
		MeetingTitle:    "Architecture Review",
		InviterName:     "Saksham Saini",
		InviterEmail:    "saksham@gmail.com",
		RoomName:        "abc-defg-hij",
		InviteLink:      "https://kizuna.app/invite/tok_sched",
		ScheduledFor:    &scheduled,
		DurationMinutes: 45,
		Sequence:        2,
	})

	expectedSnippets := []string{
		"Reply-To: <saksham@gmail.com>",
		"Content-Type: multipart/mixed;",
		`text/calendar; charset="utf-8"; method=REQUEST`,
		`Content-Disposition: attachment; filename="invite.ics"`,
		"BEGIN:VCALENDAR",
		"METHOD:REQUEST",
		"DTSTART:20270115T143000Z",
		"DTEND:20270115T151500Z",
		"SUMMARY:Architecture Review",
		"SEQUENCE:2",
		"calendar.google.com/calendar/render",
	}
	for _, want := range expectedSnippets {
		if !strings.Contains(got.data, want) {
			t.Errorf("expected email payload to contain %q, got:\n%s", want, got.data)
		}
	}
}
