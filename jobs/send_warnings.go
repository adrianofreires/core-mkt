package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/queue"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/mails"
)

// A warning is worth more while it is fresh, and a day later it still tells what happened.
var warningOptions = queue.Options{
	Queue:   mails.SecurityQueue,
	Tries:   6,
	Backoff: []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour},
}

// Warn puts a warning on the queue. What it tells has already happened, so a queue that fails goes to the log and
// does not undo it.
func Warn(ctx context.Context, job any) {
	if _, err := queue.Dispatch(ctx, job); err != nil {
		slog.ErrorContext(ctx, "A security warning did not reach the queue", "error", err)
	}
}

// SendAccountWarning tells a person that the second factor of their account changed. Whoever did it with a stolen
// password cannot stop this e-mail, and the agency cannot rewrite it or turn it off.
type SendAccountWarning struct {
	TenantID string `json:"tenant_id"`
	// Person is the ID of the account or of the membership. Email finds who the operator named.
	Person string `json:"person,omitempty"`
	Email  string `json:"email,omitempty"`
	// What is mails.SecondFactorOn or mails.SecondFactorOff.
	What string `json:"what"`
}

func (SendAccountWarning) JobName() string           { return "core.auth.send_account_warning" }
func (SendAccountWarning) JobOptions() queue.Options { return warningOptions }

func (j SendAccountWarning) Handle(ctx context.Context) error {
	if j.What != mails.SecondFactorOn && j.What != mails.SecondFactorOff {
		return nil
	}
	person, err := auth.NewSessionStore(db.From(ctx).Pool()).PersonToWarn(ctx, j.TenantID, j.Person, j.Email)
	if errors.Is(err, auth.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	return send(ctx, person.Email, mails.Warning{What: j.What, To: *person})
}

// SendAccessWarning tells a contact that their account in the portal changed or erased a password that the agency had
// (EM-94). Whoever entered with a stolen account cannot stop this e-mail.
type SendAccessWarning struct {
	TenantID string `json:"tenant_id"`
	// Person is the ID of the membership of the contact.
	Person string `json:"person"`
	// What is mails.AccessChanged or mails.AccessErased, and Access the name of what it was about.
	What   string    `json:"what"`
	Access string    `json:"access"`
	At     time.Time `json:"at"`
}

func (SendAccessWarning) JobName() string           { return "core.accesses.send_access_warning" }
func (SendAccessWarning) JobOptions() queue.Options { return warningOptions }

func (j SendAccessWarning) Handle(ctx context.Context) error {
	if j.What != mails.AccessChanged && j.What != mails.AccessErased {
		return nil
	}
	person, err := auth.NewSessionStore(db.From(ctx).Pool()).PersonToWarn(ctx, j.TenantID, j.Person, "")
	if errors.Is(err, auth.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	return send(ctx, person.Email, mails.Warning{What: j.What, To: *person, Access: j.Access, At: j.At})
}

// SendVaultWarning tells the owners of the agency that someone opened many passwords in a short time.
type SendVaultWarning struct {
	TenantID string `json:"tenant_id"`
	// Person is the ID of the membership of who opened them.
	Person string `json:"person"`
	Opened int    `json:"opened"`
}

func (SendVaultWarning) JobName() string           { return "core.accesses.send_vault_warning" }
func (SendVaultWarning) JobOptions() queue.Options { return warningOptions }

func (j SendVaultWarning) Handle(ctx context.Context) error {
	store := auth.NewSessionStore(db.From(ctx).Pool())
	person, err := store.PersonToWarn(ctx, j.TenantID, j.Person, "")
	if errors.Is(err, auth.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	owners, err := store.OwnersToWarn(ctx, j.TenantID)
	if err != nil {
		return err
	}
	var failed error
	for _, owner := range owners {
		failed = errors.Join(failed, send(ctx, owner.Email, mails.Warning{What: mails.ManyPasswords, To: owner, Person: person.Name, Opened: j.Opened}))
	}

	return failed
}
