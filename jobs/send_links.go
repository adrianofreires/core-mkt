package jobs

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/queue"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/mails"
)

// A link is worth sending only while the person still waits for it.
var linkOptions = queue.Options{
	Queue:   mails.SecurityQueue,
	Tries:   5,
	Backoff: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute},
}

// SendPasswordReset e-mails a link to choose a new password, if the address belongs to the team. The
// search happens here, not in the request, so the time of the answer tells nothing. The token is
// created here too, so the queue never stores it.
type SendPasswordReset struct {
	TenantID string `json:"tenant_id"`
	Email    string `json:"email"`
	URL      string `json:"url"`
}

func (SendPasswordReset) JobName() string           { return "core.auth.send_password_reset" }
func (SendPasswordReset) JobOptions() queue.Options { return linkOptions }

func (j SendPasswordReset) Handle(ctx context.Context) error {
	pool := db.From(ctx).Pool()
	reset, err := auth.NewSessionStore(pool).IssuePasswordReset(ctx, j.TenantID, j.Email)
	if errors.Is(err, auth.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	return send(ctx, reset.Email, mails.PasswordReset{Reset: reset, URL: j.URL, Own: messages.ForLink(ctx, pool, j.TenantID, messages.Reset, reset.Locale)})
}

// SendInvitation e-mails the link of an invitation that is still open.
type SendInvitation struct {
	TenantID     string `json:"tenant_id"`
	InvitationID string `json:"invitation_id"`
	URL          string `json:"url"`
}

func (SendInvitation) JobName() string           { return "core.auth.send_invitation" }
func (SendInvitation) JobOptions() queue.Options { return linkOptions }

func (j SendInvitation) Handle(ctx context.Context) error {
	pool := db.From(ctx).Pool()
	store := auth.NewSessionStore(pool)
	issued, err := store.IssueInvitation(ctx, j.TenantID, j.InvitationID)
	if errors.Is(err, auth.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	own := messages.ForLink(ctx, pool, j.TenantID, messages.Invitation, issued.Locale)
	if err := send(ctx, issued.Email, mails.Invitation{Invitation: issued, URL: j.URL, Own: own}); err != nil {
		return err
	}

	return store.MarkInvitationSent(ctx, j.TenantID, issued.Token)
}

// send delivers now, because this already runs on the queue.
func send(ctx context.Context, to string, message mail.Mailable) error {
	err := mail.To(mail.Address{Email: to}).Send(ctx, message)
	if refused, ok := errors.AsType[interface {
		error
		Permanent() bool
	}](err); ok && refused.Permanent() {
		return queue.Fail(err)
	}

	return err
}
