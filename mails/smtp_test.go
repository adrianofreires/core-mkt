package mails

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/mail"
)

// server is a small SMTP server that takes one message.
type server struct {
	implicitTLS, noStartTLS, silent bool
	auth                            string
	refuse                          map[string]string // Command to answer.

	transcript []string
	message    string
	encrypted  bool
}

func (s *server) start(t *testing.T) (*SMTP, func()) {
	t.Helper()
	certified := httptest.NewUnstartedServer(nil)
	certified.StartTLS()
	t.Cleanup(certified.Close)
	settings := &tls.Config{Certificates: certified.TLS.Certificates}
	trusted := x509.NewCertPool()
	trusted.AddCert(certified.Certificate())

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		if s.implicitTLS {
			conn, s.encrypted = tls.Server(conn, settings), true
		}
		s.serve(conn, settings)
	}()
	t.Cleanup(func() { listener.Close() })

	return &SMTP{
		Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, Username: "user", Password: "secret",
		Encryption: StartTLS, TLS: &tls.Config{RootCAs: trusted},
	}, func() { <-done }
}

func (s *server) serve(conn net.Conn, settings *tls.Config) {
	if s.silent {
		_, _ = conn.Read(make([]byte, 1)) // Until the client gives up.

		return
	}
	in := bufio.NewReader(conn)
	say := func(text string) { fmt.Fprint(conn, text+"\r\n") }
	read := func() string { line, _ := in.ReadString('\n'); return strings.TrimRight(line, "\r\n") }
	say("220 ready")
	for {
		line := read()
		if line == "" {
			return
		}
		s.transcript = append(s.transcript, line)
		command := strings.ToUpper(strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == ':' })[0])
		if answer, ok := s.refuse[command]; ok {
			say(answer)

			continue
		}
		switch command {
		case "EHLO":
			say("250-hello")
			if !s.encrypted && !s.noStartTLS {
				say("250-STARTTLS")
			}
			say("250 AUTH " + s.auth)
		case "STARTTLS":
			say("220 go on")
			secure := tls.Server(conn, settings)
			conn, in, s.encrypted = secure, bufio.NewReader(secure), true
		case "AUTH":
			if strings.HasPrefix(line, "AUTH LOGIN") {
				for _, question := range []string{"Username:", "Password:"} {
					say("334 " + base64.StdEncoding.EncodeToString([]byte(question)))
					answer, _ := base64.StdEncoding.DecodeString(read())
					s.transcript = append(s.transcript, string(answer))
				}
			}
			say("235 welcome")
		case "DATA":
			say("354 go on")
			for line := read(); line != "."; line = read() {
				s.message += line + "\n"
			}
			if answer, ok := s.refuse["END"]; ok {
				say(answer)

				continue
			}
			say("250 taken")
		case "QUIT":
			say("221 bye")

			return
		default:
			say("250 fine")
		}
	}
}

func email() *mail.Email {
	return &mail.Email{
		ID: "id-1", Subject: "Olá", Text: "Token\n.dot",
		From: mail.Addr("sender@agency.test", "Agência"),
		To:   []mail.Address{mail.Addr("ana@example.test")}, BCC: []mail.Address{mail.Addr("hidden@example.test")},
	}
}

func TestDelivery(t *testing.T) {
	for name, s := range map[string]*server{
		"starttls with plain":          {auth: "LOGIN PLAIN"},
		"starttls with login only":     {auth: "LOGIN"},
		"tls from the start":           {auth: "PLAIN", implicitTLS: true},
		"no encryption, same computer": {auth: "PLAIN", noStartTLS: true},
	} {
		t.Run(name, func(t *testing.T) {
			client, wait := s.start(t)
			switch {
			case s.implicitTLS:
				client.Encryption = TLS
			case s.noStartTLS:
				client.Encryption = NoTLS
			}
			if err := client.Send(t.Context(), email()); err != nil {
				t.Fatal(err)
			}
			wait()

			transcript := strings.Join(s.transcript, "\n")
			for _, want := range []string{"MAIL FROM:<sender@agency.test>", "RCPT TO:<ana@example.test>", "RCPT TO:<hidden@example.test>"} {
				if !strings.Contains(transcript, want) {
					t.Errorf("the server never got %q:\n%s", want, transcript)
				}
			}
			if s.auth == "LOGIN" && !strings.Contains(transcript, "user\nsecret") {
				t.Errorf("LOGIN did not send the credentials:\n%s", transcript)
			}
			if s.encrypted == s.noStartTLS {
				t.Errorf("encrypted = %v", s.encrypted)
			}
			if !strings.Contains(s.message, "To: ana@example.test\n") || strings.Contains(s.message, "hidden@") || !strings.Contains(s.message, "\n..dot") {
				t.Errorf("got the message:\n%s", s.message)
			}
		})
	}
}

func TestThePasswordNeverTravelsInTheClear(t *testing.T) {
	s := &server{auth: "PLAIN", noStartTLS: true}
	client, _ := s.start(t)
	if err := client.Send(t.Context(), email()); err == nil || !strings.Contains(err.Error(), "does not offer STARTTLS") {
		t.Errorf("got %v, want a refusal", err)
	}

	untrusted := &server{auth: "PLAIN"}
	client, _ = untrusted.start(t)
	client.TLS = nil
	if err := client.Send(t.Context(), email()); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("got %v, want a refusal of the unknown certificate", err)
	}
}

func TestFailures(t *testing.T) {
	for name, test := range map[string]struct {
		refuse    map[string]string
		step      string
		permanent bool
	}{
		"wrong password":          {map[string]string{"AUTH": "535 bad credentials"}, "authentication", false},
		"sender not allowed":      {map[string]string{"MAIL": "550 verify the sender"}, "sender", false},
		"no such person":          {map[string]string{"RCPT": "550 <ana@example.test> does not exist"}, "recipient", true},
		"mailbox busy":            {map[string]string{"RCPT": "450 later"}, "recipient", false},
		"message refused as spam": {map[string]string{"END": "554 spam"}, "message", true},
	} {
		t.Run(name, func(t *testing.T) {
			client, _ := (&server{auth: "PLAIN", refuse: test.refuse}).start(t)
			err := client.Send(t.Context(), email())
			failure, ok := errors.AsType[*SMTPError](err)
			if !ok || failure.Step != test.step || failure.Permanent() != test.permanent {
				t.Fatalf("got %#v", err)
			}
			if strings.Contains(err.Error(), "ana@") {
				t.Errorf("the error names the recipient: %v", err)
			}
		})
	}
}

func TestASilentServerDoesNotHoldTheWorker(t *testing.T) {
	client, _ := (&server{silent: true}).start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := client.Send(ctx, email()); err == nil {
		t.Error("got no error")
	}
}

func TestTheSettingsAreChecked(t *testing.T) {
	good := map[string]string{"MAIL_HOST": "smtp.example.test", "MAIL_FROM_ADDRESS": "erp@example.test"}
	with := func(changes map[string]string) (*SMTP, error) { return NewSMTP(config.NewEnv(good).With(changes)) }

	for port, want := range map[string]Encryption{"": StartTLS, "587": StartTLS, "465": TLS} {
		if s, err := with(map[string]string{"MAIL_PORT": port}); err != nil || s.Encryption != want {
			t.Errorf("port %q: got %v, %v", port, s, err)
		}
	}
	for _, bad := range []map[string]string{
		{"MAIL_HOST": ""}, {"MAIL_FROM_ADDRESS": ""}, {"MAIL_USERNAME": "only"}, {"MAIL_ENCRYPTION": "ssl3"},
	} {
		if _, err := with(bad); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}
