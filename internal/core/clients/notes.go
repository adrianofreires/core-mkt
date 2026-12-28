package clients

import (
	"context"
	"database/sql"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// LongestNote is how many characters a note may have.
const LongestNote = 5000

// Note is what a person wrote about a client for themselves. The policies show it to nobody else, not even to an owner.
type Note struct {
	ID   string
	Body string
	At   time.Time
}

// Notes returns the notes of p about a client, the newest first.
func (s *Store) Notes(ctx context.Context, p *auth.Principal, clientID string) (all []Note, err error) {
	err = s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := new(Client).find(ctx, tx, p, clientID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, body, created_at FROM core.client_notes WHERE tenant_id = $1 AND party_id = $2 AND membership_id = $3
			ORDER BY id DESC`, p.TenantID, clientID, p.MembershipID)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, n *Note) error { return row.Scan(&n.ID, &n.Body, &n.At) })

		return err
	})

	return all, err
}

// AddNote keeps a note of p about a client. The audit trail does not get it, because it is private.
func (s *Store) AddNote(ctx context.Context, p *auth.Principal, clientID, body string) error {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	switch {
	case body == "":
		return &sdk.FieldError{Field: "body", Key: "core.form.required"}
	case utf8.RuneCountInString(body) > LongestNote:
		return &sdk.FieldError{Field: "body", Key: "core.form.too_long", Values: map[string]any{"max": LongestNote}}
	}

	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := new(Client).find(ctx, tx, p, clientID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.client_notes (id, tenant_id, party_id, membership_id, body) VALUES ($1, $2, $3, $4, $5)`,
			sdk.NewID(), p.TenantID, clientID, p.MembershipID, body)

		return err
	})
}

// DeleteNote takes away a note of p. It returns auth.ErrNotFound for one of someone else.
func (s *Store) DeleteNote(ctx context.Context, p *auth.Principal, clientID, id string) error {
	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		gone, err := affected(tx.ExecContext(ctx, `
			DELETE FROM core.client_notes WHERE tenant_id = $1 AND party_id::text = $2 AND id::text = $3 AND membership_id = $4`,
			p.TenantID, clientID, id, p.MembershipID))
		if err == nil && gone == 0 {
			err = auth.ErrNotFound
		}

		return err
	})
}

// hasNotes reports whether anyone wrote about a client.
func hasNotes(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) (has bool, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		return tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.client_notes WHERE tenant_id = $1 AND party_id = $2)`, p.TenantID, id).Scan(&has)
	})

	return has, err
}
