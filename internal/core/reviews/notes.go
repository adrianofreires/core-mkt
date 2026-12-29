package reviews

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/comments"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the conversation with the client about a version. That of the team is in core.comments, and never here.

const (
	maxText = 5000
	// hourly is how many comments a contact may write in one hour.
	hourly = 60
)

// Note is a comment of the client about a version, or an answer of the team to it.
type Note struct {
	ID      string `json:"id"`
	Number  int    `json:"number,omitzero"`
	Version int    `json:"version"`
	// Place is null for the whole version.
	Place *comments.Place `json:"place"`
	// Name is empty for the team, where the agency does not say who works on what.
	Name string `json:"name"`
	// Client says that a contact wrote it, and Mine that whoever looks did.
	Client   bool   `json:"client"`
	Mine     bool   `json:"mine"`
	Text     string `json:"text"`
	At       string `json:"at"`
	Resolved bool   `json:"resolved,omitzero"`
	Replies  []Note `json:"replies,omitempty"`

	contact, root string
}

// readNotes returns the conversations with one client about a record, the oldest first.
func readNotes(ctx context.Context, tx *sql.Tx, tenant, client, key, record string) ([]Note, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, COALESCE(root_id::text, ''), COALESCE(number, 0), version, COALESCE(place::text, ''), COALESCE(contact_id::text, ''), name, body, created_at, resolved_at IS NOT NULL
		FROM core.review_notes WHERE tenant_id = $1 AND party_id = $2 AND record_key = $3 AND record_id = $4 ORDER BY id`, tenant, client, key, record)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, n *Note) error {
		var place string
		var at time.Time
		if err := row.Scan(&n.ID, &n.root, &n.Number, &n.Version, &place, &n.contact, &n.Name, &n.Text, &at, &n.Resolved); err != nil {
			return err
		}
		n.Client, n.At = n.contact != "", at.UTC().Format(time.RFC3339)
		if place == "" {
			return nil
		}

		return json.Unmarshal([]byte(place), &n.Place)
	})
	notes := []Note{}
	for _, one := range all {
		if one.root == "" {
			one.Replies = []Note{}
			notes = append(notes, one)

			continue
		}
		if at := slices.IndexFunc(notes, func(n Note) bool { return n.ID == one.root }); at >= 0 {
			notes[at].Replies = append(notes[at].Replies, one)
		}
	}

	return notes, err
}

func worded(text string) (string, error) {
	switch text = trimmed(text); {
	case text == "":
		return "", &sdk.FieldError{Field: "text", Key: "core.showing.empty"}
	case utf8.RuneCountInString(text) > maxText:
		return "", &sdk.FieldError{Field: "text", Key: "core.form.too_long", Values: map[string]any{"max": maxText}}
	}

	return text, nil
}

// Reply answers a comment of the client, who reads it.
func Reply(ctx context.Context, tx sdk.Tx, res *modules.Resource, id, note, text string) error {
	of, _, err := speaks(ctx, tx, res, id)
	if err != nil {
		return err
	}
	if text, err = worded(text); err != nil {
		return err
	}
	_, _, who := modules.Inside(tx)

	return locked(ctx, tx, res, id, func(raw *sql.Tx, tenant string, _ *history) error {
		added, err := raw.ExecContext(ctx, `
			INSERT INTO core.review_notes (id, tenant_id, party_id, record_key, record_id, version, root_id, member_id, name, body)
			SELECT $1, tenant_id, party_id, record_key, record_id, version, id, $6, $7, $8 FROM core.review_notes
			WHERE tenant_id = $2 AND record_key = $3 AND record_id = $4 AND id = $5 AND root_id IS NULL AND party_id = $9`,
			sdk.NewID(), tenant, res.ListKey(), id, note, who.Principal.MembershipID, who.Principal.FullName, text, of.Client)
		if err := one(added, err); err != nil {
			return err
		}
		var contact string // Only who wrote the comment is told of the answer to it.
		if err := raw.QueryRowContext(ctx, `SELECT contact_id::text FROM core.review_notes WHERE tenant_id = $1 AND id = $2`, tenant, note).Scan(&contact); err != nil {
			return err
		}

		return portal.Tell(ctx, raw, tenant, portal.Heard{
			Client: of.Client, Kind: portal.Talk, Event: portal.EventReplied, Key: res.ListKey(), Record: id, To: []string{contact}, Area: res.Review.Client.Area,
		})
	})
}

// Resolve says that a comment of the client is done, or opens it again.
func Resolve(ctx context.Context, tx sdk.Tx, res *modules.Resource, id, note string, done bool) error {
	of, _, err := speaks(ctx, tx, res, id)
	if err != nil {
		return err
	}
	_, _, who := modules.Inside(tx)

	return locked(ctx, tx, res, id, func(raw *sql.Tx, tenant string, _ *history) error {
		changed, err := raw.ExecContext(ctx, `
			UPDATE core.review_notes SET resolved_at = CASE WHEN $6 THEN NOW() END, resolved_by = CASE WHEN $6 THEN $7::uuid END
			WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND id = $4 AND party_id = $5 AND root_id IS NULL`,
			tenant, res.ListKey(), id, note, of.Client, done, who.Principal.MembershipID)

		return one(changed, err)
	})
}

// one answers sdk.ErrNotFound for a change that found nothing.
func one(changed sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := changed.RowsAffected()
	if err == nil && count == 0 {
		return sdk.ErrNotFound
	}

	return err
}
