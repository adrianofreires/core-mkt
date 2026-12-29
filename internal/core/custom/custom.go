// Package custom keeps the fields that each agency adds to its records, their values, and the history of the values
// (EM-81). A record is of the Core or of any module, by its key, such as projects.task, and its ID.
//
// The policies show these tables to nobody. Every function here reads and writes as the system, so the caller first
// makes sure that the person sees the record, or may change the fields, and leaves out the restricted ones for whoever
// may not see them: see [Seen].
package custom

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// SecretKey is the kind of record whose fields may be secret.
const SecretKey = "core.access"

// Restricted is the permission to see, fill in, filter, and export the restricted fields.
const Restricted = "core.fields.restricted"

// Kind says what a field keeps.
type Kind string

// The kinds of fields. Each value is a text: money in minor units, a duration in minutes, a number with a point, a
// person by the membership, a choice by its ID, and a period as its two dates, of which one may be empty.
const (
	Text     Kind = "text"
	Long     Kind = "long"
	Rich     Kind = "rich"
	Email    Kind = "email"
	Phone    Kind = "phone"
	Link     Kind = "link"
	Number   Kind = "number"
	Money    Kind = "money"
	Percent  Kind = "percent"
	Duration Kind = "duration"
	Rating   Kind = "rating"
	Date     Kind = "date"
	Time     Kind = "time"
	Moment   Kind = "moment"
	Period   Kind = "period"
	Check    Kind = "check"
	Choice   Kind = "choice"
	Choices  Kind = "choices"
	Color    Kind = "color"
	Country  Kind = "country"
	Person   Kind = "person"
	People   Kind = "people"
	Record   Kind = "record"
)

// Kinds has all of them, in the order of the settings.
var Kinds = []Kind{Text, Long, Rich, Email, Phone, Link, Number, Money, Percent, Duration, Rating, Date, Time, Moment, Period,
	Check, Choice, Choices, Color, Country, Person, People, Record}

// localRe is the name of a format of a Country Pack, such as brazil.cnpj (EM-84).
var localRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}\.[a-z][a-z0-9_]{1,47}$`)

// Local reports whether the kind is a number of some country, which its module checks. Its value has its marks. While the
// module is off, it is a text like any other.
func (k Kind) Local() bool { return localRe.MatchString(string(k)) }

// Listed reports whether the kind fits in a column of a list.
func (k Kind) Listed() bool { return k != Long && k != Rich }

// Chosen reports whether the kind has options that the agency writes.
func (k Kind) Chosen() bool { return k == Choice || k == Choices }

// Option is a choice of a field. One that some record has never goes away: it goes off, and nobody else chooses it.
type Option struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Off  bool   `json:"off,omitzero"`
}

// Field is a custom field of a kind of record.
type Field struct {
	ID string `json:"id"`
	// Key is the kind of record that has it, such as projects.task.
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Kind    Kind     `json:"kind"`
	Options []Option `json:"options"`
	// Target is the kind of the other record, for Record. Currency is that of the agency when it made the field, for
	// Money: another one later must not change what the values are worth.
	Target   string `json:"target"`
	Currency string `json:"currency"`
	Help     string `json:"help"`
	// Default is the value of a new record.
	Default []string `json:"default"`
	// Width is how many of the 12 columns of the form it takes.
	Width      int  `json:"width"`
	Required   bool `json:"required"`
	Restricted bool `json:"restricted"`
	InList     bool `json:"inList"`
	// Secret says that the values are encrypted. Only an access has such a field, and only the package accesses reads and
	// writes its values: core.custom_values never has them (EM-85).
	Secret bool `json:"secret,omitzero"`
	// InPortal shows the field to the clients, in the records that the agency shows them. A restricted one never is, and a
	// secret one they only write.
	InPortal bool `json:"inPortal"`
	// Off hides the field everywhere, and keeps its values.
	Off bool `json:"off"`
}

// Input is the name of the field in a form and in the address of a list.
func (f Field) Input() string { return prefix + f.ID }

const prefix = "c_"

// IsInput reports whether a name in a form is that of a custom field.
func IsInput(name string) bool { return strings.HasPrefix(name, prefix) }

// Find returns the field with an ID, or nil.
func Find(fields []Field, id string) *Field {
	at := slices.IndexFunc(fields, func(f Field) bool { return f.ID == id })
	if at < 0 {
		return nil
	}

	return &fields[at]
}

// Seen returns the fields in use that a person sees.
func Seen(fields []Field, restricted bool) []Field {
	return slices.DeleteFunc(slices.Clone(fields), func(f Field) bool { return f.Off || f.Restricted && !restricted })
}

// Out returns the fields in use that the clients see.
func Out(fields []Field) []Field {
	return slices.DeleteFunc(Seen(fields, false), func(f Field) bool { return !f.InPortal || f.Secret || !f.Kind.Outward() })
}

// SecretOut returns the secret fields in use that the clients fill in, and never read back (EM-94).
func SecretOut(fields []Field) []Field {
	return slices.DeleteFunc(Seen(fields, false), func(f Field) bool { return !f.InPortal || !f.Secret })
}

// Outward reports whether the clients may see such a field. Not one that names the team, or another record.
func (k Kind) Outward() bool { return k != Person && k != People && k != Record }

// Fields returns every field of a kind of record, also those that are off, in the order of the form.
func Fields(ctx context.Context, tx *sql.Tx, tenant, key string) (fields []Field, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, record_key, name, kind, options::text, COALESCE(target, ''), COALESCE(currency, ''), help, to_json(default_value)::text, width,
				required, restricted, in_list, secret, in_portal, disabled_at IS NOT NULL
			FROM core.custom_fields WHERE tenant_id = $1 AND record_key = $2 ORDER BY position, id`, tenant, key)
		fields, err = sdk.Collect(rows, err, func(row sdk.Scanner, f *Field) error {
			var options, usual string
			if err := row.Scan(&f.ID, &f.Key, &f.Name, &f.Kind, &options, &f.Target, &f.Currency, &f.Help, &usual, &f.Width,
				&f.Required, &f.Restricted, &f.InList, &f.Secret, &f.InPortal, &f.Off); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(options), &f.Options); err != nil {
				return err
			}

			return json.Unmarshal([]byte(usual), &f.Default)
		})

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("custom: read the fields: %w", err)
	}

	return fields, nil
}

// Values has the values of some records, by the ID of the record and of the field.
type Values map[string]map[string][]string

// Read returns the values that these records have, of any field.
func Read(ctx context.Context, tx *sql.Tx, tenant, key string, ids ...string) (Values, error) {
	found := Values{}
	if len(ids) == 0 {
		return found, nil
	}
	type line struct{ record, field, value string }
	err := rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT record_id::text, field_id::text, to_json(value)::text FROM core.custom_values
			WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[])`, tenant, key, ids)
		lines, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *line) error { return row.Scan(&l.record, &l.field, &l.value) })
		if err != nil {
			return err
		}
		for _, l := range lines {
			var value []string
			if err := json.Unmarshal([]byte(l.value), &value); err != nil {
				return err
			}
			if found[l.record] == nil {
				found[l.record] = map[string][]string{}
			}
			found[l.record][l.field] = value
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("custom: read the values: %w", err)
	}

	return found, nil
}

// Change is a new value of a field of a record, which is empty to take the value away.
type Change struct {
	Record string   `json:"record"`
	Field  string   `json:"field"`
	From   []string `json:"from"`
	To     []string `json:"to"`
}

// Write saves values. With a member, it also goes to the history of the records: leave it empty for what a record
// starts with.
func Write(ctx context.Context, tx *sql.Tx, tenant, key, member string, changes []Change) error {
	if len(changes) == 0 {
		return nil
	}
	for i := range changes {
		// An empty list, and never null.
		changes[i].From, changes[i].To = append([]string{}, changes[i].From...), append([]string{}, changes[i].To...)
	}
	all, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	steps := []string{`
		DELETE FROM core.custom_values v USING sent s
		WHERE v.tenant_id = $1 AND v.record_key = $2 AND v.record_id = s.record AND v.field_id = s.field AND CARDINALITY(s.value_to) = 0`, `
		INSERT INTO core.custom_values (tenant_id, record_key, record_id, field_id, value)
		SELECT $1, $2, s.record, s.field, s.value_to FROM sent s WHERE CARDINALITY(s.value_to) > 0
		ON CONFLICT (tenant_id, record_id, field_id) DO UPDATE SET value = EXCLUDED.value`}
	const sent = `
		WITH sent AS MATERIALIZED (
			SELECT x.record::uuid, x.field::uuid, ARRAY(SELECT jsonb_array_elements_text(x."from")) AS value_from, ARRAY(SELECT jsonb_array_elements_text(x."to")) AS value_to
			FROM jsonb_to_recordset($3::jsonb) x (record text, field text, "from" jsonb, "to" jsonb))`
	err = rls.AsSystem(ctx, tx, func() error {
		for _, step := range steps {
			if _, err := tx.ExecContext(ctx, sent+step, tenant, key, string(all)); err != nil {
				return err
			}
		}
		if member == "" {
			return nil
		}
		ids := make([]string, len(changes))
		for i := range ids {
			ids[i] = sdk.NewID()
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.custom_changes (id, tenant_id, record_key, record_id, field_id, membership_id, value_from, value_to)
			SELECT i.id, $1, $2, x.record::uuid, x.field::uuid, $5, ARRAY(SELECT jsonb_array_elements_text(x."from")), ARRAY(SELECT jsonb_array_elements_text(x."to"))
			FROM ROWS FROM (jsonb_to_recordset($3::jsonb) AS (record text, field text, "from" jsonb, "to" jsonb)) WITH ORDINALITY x (record, field, "from", "to", n)
			JOIN UNNEST($4::uuid[]) WITH ORDINALITY i (id, n) ON i.n = x.n`, tenant, key, string(all), ids, member)

		return err
	})
	if err != nil {
		return fmt.Errorf("custom: save the values: %w", err)
	}

	return nil
}

// Copy gives new records the values of others. copies has the ID of the original by that of the new one.
func Copy(ctx context.Context, tx *sql.Tx, tenant, key string, copies map[string]string) error {
	to, from := []string{}, []string{}
	for next, original := range copies {
		to, from = append(to, next), append(from, original)
	}
	if len(to) == 0 {
		return nil
	}
	err := rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.custom_values (tenant_id, record_key, record_id, field_id, value)
			SELECT v.tenant_id, v.record_key, c.next, v.field_id, v.value
			FROM UNNEST($3::uuid[], $4::uuid[]) c (next, original)
			JOIN core.custom_values v ON v.tenant_id = $1 AND v.record_key = $2 AND v.record_id = c.original
			ON CONFLICT (tenant_id, record_id, field_id) DO NOTHING`, tenant, key, to, from)

		return err
	})
	if err != nil {
		return fmt.Errorf("custom: copy the values: %w", err)
	}

	return nil
}

// Past is a change that somebody made to a value.
type Past struct {
	ID     string
	Record string
	Field  string
	// Member is who did it, or empty when they are no longer there.
	Member   string
	From, To []string
	At       time.Time
}

// History returns the last changes to these records, the newest first.
func History(ctx context.Context, tx *sql.Tx, tenant, key string, limit int, ids ...string) (all []Past, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, record_id::text, field_id::text, COALESCE(membership_id::text, ''), to_json(value_from)::text, to_json(value_to)::text, created_at
			FROM core.custom_changes WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[]) ORDER BY created_at DESC, id DESC LIMIT $4`,
			tenant, key, ids, limit)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, p *Past) error {
			var from, to string
			if err := row.Scan(&p.ID, &p.Record, &p.Field, &p.Member, &from, &to, &p.At); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(from), &p.From); err != nil {
				return err
			}

			return json.Unmarshal([]byte(to), &p.To)
		})

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("custom: read the history: %w", err)
	}

	return all, nil
}

// Changed returns those of the records whose values somebody changed after they were created.
func Changed(ctx context.Context, tx *sql.Tx, tenant, key string, ids ...string) (changed []string, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT record_id::text FROM core.custom_changes WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[])`, tenant, key, ids)
		changed, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	})

	return changed, err
}

// KeyOf returns the kind of record that a field belongs to, or auth.ErrNotFound.
func KeyOf(ctx context.Context, tx *sql.Tx, tenant, id string) (key string, err error) {
	if !sdk.IsID(id) {
		return "", auth.ErrNotFound
	}
	err = rls.AsSystem(ctx, tx, func() error {
		return tx.QueryRowContext(ctx, `SELECT record_key FROM core.custom_fields WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&key)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", auth.ErrNotFound
	}

	return key, err
}
