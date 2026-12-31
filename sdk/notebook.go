package sdk

import (
	"context"
	"strings"
	"unicode/utf8"
)

const maxNoteTitle = 160

// Notebook keeps the private notes of each person about the records of a module, for a [PanelNotes]. Schema has its table notes,
// as docs/modules.md describes it, and Column is the ID of the record. Only the author reads a note, which the policy of the
// table enforces, so nothing about one goes to the history. The caller checks first that the person sees the record.
type Notebook struct{ Schema, Column string }

// Of returns the notes that the person wrote about a record, the last ones first.
func (n Notebook) Of(ctx context.Context, tx Tx, id string) ([]Entry, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, title, body, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM `+n.Schema+`.notes WHERE `+n.Column+` = $1 AND author_id = $2 ORDER BY id DESC`, id, tx.Person().MembershipID)

	return Collect(rows, err, func(row Scanner, e *Entry) error { return row.Scan(&e.ID, &e.Title, &e.Text, &e.At) })
}

// Save creates the note that a [PanelNotes] sends, or changes the one of its "id".
func (n Notebook) Save(ctx context.Context, tx Tx, id string, values Values) error {
	title, text, note := strings.TrimSpace(values.Get("title")), values.Get("text"), values.Get("id")
	switch {
	case title == "":
		return &FieldError{Field: "title", Key: "core.records.note_untitled"}
	case utf8.RuneCountInString(title) > maxNoteTitle:
		return &FieldError{Field: "title", Key: "core.form.too_long", Values: map[string]any{"max": maxNoteTitle}}
	case len(text) > MaxRich:
		return &FieldError{Field: "text", Key: "core.form.too_long", Values: map[string]any{"max": MaxRich}}
	}
	text = Rich(text)
	if note == "" {
		_, err := tx.Exec(ctx, `
			INSERT INTO `+n.Schema+`.notes (id, tenant_id, `+n.Column+`, author_id, title, body) VALUES ($1, $2, $3, $4, $5, $6)`,
			NewID(), tx.Person().TenantID, id, tx.Person().MembershipID, title, text)

		return err
	}

	return n.change(ctx, tx, `UPDATE `+n.Schema+`.notes SET title = $4, body = $5, updated_at = NOW()`, id, note, title, text)
}

// Delete deletes the note of the value "id".
func (n Notebook) Delete(ctx context.Context, tx Tx, id string, values Values) error {
	return n.change(ctx, tx, `DELETE FROM `+n.Schema+`.notes`, id, values.Get("id"))
}

// change reaches only a note of the person. That of someone else does not exist for them.
func (n Notebook) change(ctx context.Context, tx Tx, query, id, note string, args ...any) error {
	if !IsID(note) {
		return ErrNotFound
	}
	changed, err := tx.Exec(ctx, query+` WHERE `+n.Column+` = $1 AND id = $2 AND author_id = $3`, append([]any{id, note, tx.Person().MembershipID}, args...)...)
	if err == nil && changed == 0 {
		return ErrNotFound
	}

	return err
}
