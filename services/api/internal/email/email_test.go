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
	var capturedMailFrom, capturedRcptTo, capturedData string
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
						capturedMailFrom = line
						writeLine("250 OK")
					case strings.HasPrefix(line, "RCPT TO:"):
						capturedRcptTo = line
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
						capturedData = sb.String()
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

	err = sender.SendMeetingInvite(ctx, email.InviteEmail{
		To:           "alice@example.com",
		MeetingTitle: "Robotics 絆 <script>alert(1)</script>",
		InviterName:  "Saksham",
		RoomName:     "abc-defg-hij",
		InviteLink:   "http://localhost:5173/invite/tok_12345",
	})
	if err != nil {
		t.Fatalf("SendMeetingInvite failed: %v", err)
	}
	<-serverDone

	if !strings.HasPrefix(capturedMailFrom, "MAIL FROM:<no-reply@kizuna.local>") {
		t.Errorf("unexpected MAIL FROM: %q", capturedMailFrom)
	}
	if capturedRcptTo != "RCPT TO:<alice@example.com>" {
		t.Errorf("unexpected RCPT TO: %q", capturedRcptTo)
	}
	if !strings.Contains(capturedData, "Subject: =?utf-8?q?") {
		t.Errorf("expected UTF-8 Q-encoded Subject header, got:\n%s", capturedData)
	}
	if !strings.Contains(capturedData, "Message-ID: <") || !strings.Contains(capturedData, "MIME-Version: 1.0") {
		t.Errorf("missing required MIME/Message-ID headers:\n%s", capturedData)
	}
	if strings.Contains(capturedData, "<script>alert(1)</script>") && !strings.Contains(capturedData, "&lt;script&gt;") {
		t.Errorf("expected HTML part to escape script tags")
	}
	if !strings.Contains(capturedData, "http://localhost:5173/invite/tok_12345") {
		t.Errorf("expected invite link in email body")
	}
}
