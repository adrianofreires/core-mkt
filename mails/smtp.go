package mails

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/smtp"
	"net/textproto"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/mail"
)

// smtpTimeout bounds one delivery, from the connection to the server's answer.
const smtpTimeout = 30 * time.Second

// Encryption is how the connection to the SMTP server is protected.
type Encryption string

const (
	StartTLS Encryption = "starttls" // Starts in the clear and refuses to go on without TLS. Port 587.
	TLS      Encryption = "tls"      // TLS from the first byte. Port 465.
	NoTLS    Encryption = "none"     // For a server on the same machine or network, such as Mailpit.
)

// SMTP delivers e-mail through the provider that the operator chose. The framework has no SMTP.
type SMTP struct {
	Host       string
	Port       int
	Username   string
	Password   string
	Encryption Encryption
	// TLS replaces the default TLS settings in tests.
	TLS *tls.Config
}

// NewSMTP reads the MAIL_* variables and reports every mistake at once, so that the application does
// not start with an e-mail service that cannot work.
func NewSMTP(env *config.Env) (*SMTP, error) {
	s := &SMTP{
		Host:     env.String("MAIL_HOST", ""),
		Port:     env.Int("MAIL_PORT", 587),
		Username: env.String("MAIL_USERNAME", ""),
		Password: env.String("MAIL_PASSWORD", ""),
	}
	fallback := StartTLS
	if s.Port == 465 {
		fallback = TLS
	}
	s.Encryption = Encryption(strings.ToLower(env.String("MAIL_ENCRYPTION", string(fallback))))

	var problems []error
	if s.Host == "" {
		problems = append(problems, errors.New("MAIL_MAILER=smtp needs MAIL_HOST"))
	}
	if env.String("MAIL_FROM_ADDRESS", "") == "" {
		problems = append(problems, errors.New("MAIL_MAILER=smtp needs MAIL_FROM_ADDRESS, a sender that the provider accepts"))
	}
	if (s.Username == "") != (s.Password == "") {
		problems = append(problems, errors.New("MAIL_USERNAME and MAIL_PASSWORD go together"))
	}
	if !slices.Contains([]Encryption{StartTLS, TLS, NoTLS}, s.Encryption) {
		problems = append(problems, errors.New("MAIL_ENCRYPTION must be starttls, tls, or none"))
	}

	return s, errors.Join(problems...)
}

// SMTPError is a delivery that failed. Its message never holds a recipient's address, because errors
// go to the log.
type SMTPError struct {
	Step      string
	Message   string
	permanent bool
	err       error
}

func (e *SMTPError) Error() string { return "smtp: " + e.Step + ": " + e.Message }
func (e *SMTPError) Unwrap() error { return e.err }

// Permanent reports that the server refused this very message, so trying again would not help.
func (e *SMTPError) Permanent() bool { return e.permanent }

// Send delivers the e-mail, or returns an [*SMTPError].
func (s *SMTP) Send(ctx context.Context, email *mail.Email) error {
	message, err := email.MIME(ctx)
	if err != nil {
		return err
	}
	var recipients []string
	for _, address := range slices.Concat(email.To, email.CC, email.BCC) {
		recipients = append(recipients, address.Email)
	}
	ctx, cancel := context.WithTimeout(ctx, smtpTimeout)
	defer cancel()

	step, err := s.deliver(ctx, email.From.Email, recipients, message)
	if err == nil {
		return nil
	}
	text := err.Error()
	for _, address := range recipients {
		text = strings.ReplaceAll(text, address, "[recipient]")
	}
	refusal, refused := errors.AsType[*textproto.Error](err)

	return &SMTPError{
		Step:    step,
		Message: text,
		// Refusals before the recipient are about the account, which the operator can fix.
		permanent: refused && refusal.Code >= 500 && (step == "recipient" || step == "message"),
		err:       err,
	}
}

// deliver returns the step that failed with its error.
func (s *SMTP) deliver(ctx context.Context, from string, recipients []string, message []byte) (string, error) {
	settings := &tls.Config{}
	if s.TLS != nil {
		settings = s.TLS.Clone()
	}
	settings.ServerName = s.Host

	var dialer interface {
		DialContext(ctx context.Context, network, address string) (net.Conn, error)
	} = &net.Dialer{}
	if s.Encryption == TLS {
		dialer = &tls.Dialer{Config: settings}
	}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		return "connect", err
	}
	defer conn.Close()
	// Also ends a conversation that the server left hanging.
	defer context.AfterFunc(ctx, func() { conn.Close() })()

	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return "greeting", err
	}
	if _, domain, ok := strings.Cut(from, "@"); ok {
		if err := client.Hello(domain); err != nil {
			return "greeting", err
		}
	}
	if s.Encryption == StartTLS {
		if offered, _ := client.Extension("STARTTLS"); !offered {
			return "encryption", errors.New("the server does not offer STARTTLS")
		}
		if err := client.StartTLS(settings); err != nil {
			return "encryption", err
		}
	}
	if s.Username != "" {
		if err := s.authenticate(client); err != nil {
			return "authentication", err
		}
	}

	if err := client.Mail(from); err != nil {
		return "sender", err
	}
	for _, address := range recipients {
		if err := client.Rcpt(address); err != nil {
			return "recipient", err
		}
	}
	body, err := client.Data()
	if err != nil {
		return "message", err
	}
	if _, err := body.Write(message); err != nil {
		return "message", err
	}
	if err := body.Close(); err != nil {
		return "message", err
	}
	// The server has the message now, so a failure to say goodbye does not matter.
	_ = client.Quit()

	return "", nil
}

func (s *SMTP) authenticate(client *smtp.Client) error {
	offered, mechanisms := client.Extension("AUTH")
	if !offered {
		return errors.New("the server does not offer authentication")
	}
	if names := strings.Fields(strings.ToUpper(mechanisms)); !slices.Contains(names, "PLAIN") && slices.Contains(names, "LOGIN") {
		return client.Auth(&loginAuth{username: s.Username, password: s.Password})
	}

	return client.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host))
}

// loginAuth is the LOGIN mechanism, the only one that some providers offer.
type loginAuth struct{ username, password string }

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	// The same rule as in smtp.PlainAuth: the password never travels in the clear.
	if !server.TLS && !slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, server.Name) {
		return "", nil, errors.New("unencrypted connection")
	}

	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(string(fromServer))) {
	case "username:":
		return []byte(a.username), nil
	case "password:":
		return []byte(a.password), nil
	default:
		return nil, errors.New("unexpected question from the server")
	}
}
