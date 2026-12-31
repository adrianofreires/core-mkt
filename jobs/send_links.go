package jobs

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/queue"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// A link is worth sending only while the person still waits for it.
var linkOptions = queue.Options{
	Queue:   mails.SecurityQueue,
	Tries:   5,
	Backoff: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute},
}

// SendPasswordReset e-mails a link to choose a new password, if the address belongs to the team, or to a contact of the portal. The
// search happens here, not in the request, so the time of the answer tells nothing. The token is
// created here too, so the queue never stores it.
type SendPasswordReset struct {
	TenantID string `json:"tenant_id"`
	Email    string `json:"email"`
	URL      string `json:"url"`
	// Portal is for a contact of a client, and the URL that of the portal.
	Portal bool `json:"portal,omitempty"`
}

func (SendPasswordReset) JobName() string           { return "core.auth.send_password_reset" }
func (SendPasswordReset) JobOptions() queue.Options { return linkOptions }

func (j SendPasswordReset) Handle(ctx context.Context) error {
	pool, as := db.From(ctx).Pool(), sdk.ActorAgencyMember
	if j.Portal {
		if as = sdk.ActorClientUser; !services.From(ctx).Portal.Lets(j.Email) {
			return nil
		}
	}
	reset, err := auth.NewSessionStore(pool).IssuePasswordReset(ctx, j.TenantID, j.Email, as)
	if errors.Is(err, auth.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	return send(ctx, reset.Email, mails.PasswordReset{Reset: reset, URL: j.URL, Portal: j.Portal, Own: messages.ForLink(ctx, pool, j.TenantID, messages.Reset, reset.Locale)})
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
	own := func(template string) messages.Text {
		return messages.ForLink(ctx, pool, j.TenantID, template, issued.Locale)
	}
	var letter mail.Mailable
	if issued.Portal {
		// The server may have closed the portal since.
		if !services.From(ctx).Portal.Lets(issued.Email) {
			return nil
		}
		letter = mails.PortalInvitation{Invitation: issued, URL: j.URL, Own: own(messages.PortalInvitation)}
	} else {
		letter = mails.Invitation{Invitation: issued, URL: j.URL, Own: own(messages.Invitation)}
	}
	if err := send(ctx, issued.Email, letter); err != nil {
		return err
	}

	return store.MarkInvitationSent(ctx, j.TenantID, issued.Token)
}

// SendApprovalCode e-mails the code of the link of a contact. It is made here, so the queue never stores one.
type SendApprovalCode struct {
	TenantID string `json:"tenant_id"`
	LinkID   string `json:"link_id"`
}

func (SendApprovalCode) JobName() string           { return "core.guest.send_approval_code" }
func (SendApprovalCode) JobOptions() queue.Options { return linkOptions }

func (j SendApprovalCode) Handle(ctx context.Context) error {
	pool := db.From(ctx).Pool()
	code, err := guest.NewService(pool).NewCode(ctx, j.TenantID, j.LinkID)
	if errors.Is(err, guest.ErrGuestLinkNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !services.From(ctx).Portal.Lets(code.Email) {
		return nil
	}

	return send(ctx, code.Email, mails.ApprovalCode{Code: code, Own: messages.ForLink(ctx, pool, j.TenantID, messages.ApprovalCode, code.Locale)})
}

// SendSignCode e-mails the code of who opens or signs a document by a link. It is made here, as that of [SendApprovalCode].
type SendSignCode struct {
	TenantID  string `json:"tenant_id"`
	Recipient string `json:"recipient"`
}

func (SendSignCode) JobName() string           { return "core.sign.send_code" }
func (SendSignCode) JobOptions() queue.Options { return linkOptions }

func (j SendSignCode) Handle(ctx context.Context) error {
	pool := db.From(ctx).Pool()
	code, err := signingsOf(ctx, services.From(ctx).Modules).NewCode(ctx, j.TenantID, j.Recipient)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	return send(ctx, code.Email, mails.ApprovalCode{Code: code, Own: messages.ForLink(ctx, pool, j.TenantID, messages.ApprovalCode, code.Locale)})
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
