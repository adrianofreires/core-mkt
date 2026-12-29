package custom

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// MaxName and MaxHelp are the longest texts of a field, and MaxName is also that of an option.
	MaxName = 60
	MaxHelp = 200
	// MaxColumns is how many fields a list shows. More would leave no room for the names.
	MaxColumns = 5
	// MaxFields is how many a kind of record has, also those that are off, and MaxOptions how many choices a field has.
	MaxFields  = 60
	MaxOptions = 200
)

// Widths are the ones that a form has, of 12 columns.
var Widths = []int{12, 9, 8, 6, 4, 3}

func refuse(field, key string) error { return &sdk.FieldError{Field: field, Key: key} }

// Fold is a name as two fields may not share it: without accents and capital letters.
func Fold(text string) string {
	text = strings.Map(func(c rune) rune {
		if unicode.Is(unicode.Mn, c) {
			return -1
		}

		return unicode.ToLower(c)
	}, norm.NFD.String(text))

	return tidy(text)
}

func tidy(text string) string { return strings.Join(strings.Fields(text), " ") }

// Uses counts the records that have a value in each field of a kind, and the options that they have.
type Uses struct {
	Records map[string]int
	Options map[string]int
}

// UsesOf returns the uses of the fields of a kind of record.
func UsesOf(ctx context.Context, tx *sql.Tx, tenant, key string) (Uses, error) {
	uses := Uses{map[string]int{}, map[string]int{}}
	type line struct {
		id    string
		count int
	}
	scan := func(row sdk.Scanner, l *line) error { return row.Scan(&l.id, &l.count) }
	err := rls.AsSystem(ctx, tx, func() error {
		for _, one := range []struct {
			query string
			into  map[string]int
		}{
			{`SELECT field_id::text, count(*) FROM core.custom_values WHERE tenant_id = $1 AND record_key = $2 GROUP BY field_id`, uses.Records},
			{`SELECT field_id::text, count(*) FROM core.client_access_secrets WHERE tenant_id = $1 AND record_key = $2 AND field_id IS NOT NULL GROUP BY field_id`, uses.Records},
			{`SELECT o.id, count(*) FROM core.custom_values v JOIN core.custom_fields f ON f.tenant_id = v.tenant_id AND f.id = v.field_id
				CROSS JOIN UNNEST(v.value) o (id) WHERE v.tenant_id = $1 AND v.record_key = $2 AND f.kind IN ('choice', 'choices') GROUP BY o.id`, uses.Options},
		} {
			rows, err := tx.QueryContext(ctx, one.query, tenant, key)
			lines, err := sdk.Collect(rows, err, scan)
			if err != nil {
				return err
			}
			for _, l := range lines {
				one.into[l.id] = l.count
			}
		}

		return nil
	})
	if err != nil {
		return uses, fmt.Errorf("custom: count the uses: %w", err)
	}

	return uses, nil
}

// Lock keeps others from changing the fields of a kind of record until the transaction ends.
func Lock(ctx context.Context, tx *sql.Tx, tenant, key string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(HASHTEXTEXTENDED($1, 0))`, "custom_fields:"+tenant+":"+key)

	return err
}

// check returns the field as it is saved. before is the one that it changes, or nil, and all has every field of the
// kind of record. native are the names of the fields that these records already have.
func check(f Field, before *Field, all []Field, uses Uses, native []string) (Field, error) {
	f.Name, f.Help = tidy(f.Name), tidy(f.Help)
	others := slices.DeleteFunc(slices.Clone(all), func(one Field) bool { return one.ID == f.ID })
	columns := 0
	for _, one := range others {
		if one.InList && !one.Off {
			columns++
		}
	}
	same := func(name string) bool { return Fold(name) == Fold(f.Name) }
	at := slices.IndexFunc(others, func(one Field) bool { return same(one.Name) })
	switch {
	case f.Name == "":
		return f, refuse("name", "core.form.required")
	case utf8.RuneCountInString(f.Name) > MaxName:
		return f, refuse("name", "core.fields.name_too_long")
	case slices.ContainsFunc(native, same):
		return f, refuse("name", "core.fields.taken")
	case at >= 0 && others[at].Off:
		return f, refuse("name", "core.fields.taken_off")
	case at >= 0:
		return f, refuse("name", "core.fields.taken")
	case !slices.Contains(Kinds, f.Kind) && !f.Kind.Local():
		return f, refuse("kind", "core.form.choose")
	case utf8.RuneCountInString(f.Help) > MaxHelp:
		return f, refuse("help", "core.fields.help_too_long")
	case !slices.Contains(Widths, f.Width):
		return f, refuse("width", "core.form.choose")
	case before == nil && len(all) >= MaxFields:
		return f, refuse("name", "core.fields.too_many")
	case (f.Target != "") != (f.Kind == Record):
		return f, refuse("target", "core.form.choose")
	case before != nil && uses.Records[f.ID] > 0 && (before.Kind != f.Kind || before.Target != f.Target):
		return f, refuse("kind", "core.fields.kind_locked")
	case f.Secret && (f.Key != SecretKey || f.Kind != Text && f.Kind != Long):
		return f, refuse("kind", "core.form.choose")
	case before != nil && uses.Records[f.ID] > 0 && before.Secret != f.Secret:
		return f, refuse("secret", "core.fields.secret_locked")
	}
	if f.Secret {
		f.InList, f.Default = false, []string{}
	}
	if f.InList = f.InList && f.Kind.Listed() && !f.Off; f.InList && columns >= MaxColumns {
		return f, refuse("inList", "core.fields.too_many_columns")
	}
	if f.Kind != Money {
		f.Currency = ""
	} else if before != nil && before.Kind == Money {
		f.Currency = before.Currency
	}
	var err error
	if f.Options, err = checkOptions(f, before, uses); err != nil {
		return f, err
	}

	return f, nil
}

func checkOptions(f Field, before *Field, uses Uses) ([]Option, error) {
	if !f.Kind.Chosen() {
		return []Option{}, nil
	}
	options, ids, names, live := []Option{}, map[string]bool{}, map[string]bool{}, 0
	for _, one := range f.Options {
		one.Name = tidy(one.Name)
		switch {
		case one.Name == "" || utf8.RuneCountInString(one.Name) > MaxName:
			return nil, refuse("options", "core.fields.option_name")
		case !sdk.IsID(one.ID) || ids[one.ID]:
			return nil, refuse("options", "core.form.choose")
		case names[Fold(one.Name)]:
			return nil, refuse("options", "core.fields.option_twice")
		}
		ids[one.ID], names[Fold(one.Name)] = true, true
		if !one.Off {
			live++
		}
		options = append(options, one)
	}
	if before != nil {
		// Someone may have chosen it since the person opened the form.
		for _, one := range before.Options {
			if !ids[one.ID] && uses.Options[one.ID] > 0 {
				one.Off = true
				options = append(options, one)
			}
		}
	}
	switch {
	case live == 0:
		return nil, refuse("options", "core.fields.options_missing")
	case len(options) > MaxOptions:
		return nil, refuse("options", "core.fields.too_many_options")
	}

	return options, nil
}

// Save creates a field, without an ID, or changes one. after is the ID of the field before it, or empty for the first
// place. The caller has locked the fields, and has checked the default value and that p may change them. It returns a
// [sdk.FieldError] for a field that it does not take, and auth.ErrNotFound.
func Save(ctx context.Context, tx *sql.Tx, p *auth.Principal, f Field, after string, native []string, ip string) (Field, error) {
	all, err := Fields(ctx, tx, p.TenantID, f.Key)
	if err != nil {
		return f, err
	}
	uses, err := UsesOf(ctx, tx, p.TenantID, f.Key)
	if err != nil {
		return f, err
	}
	before := Find(all, f.ID)
	if f.ID != "" && before == nil {
		return f, auth.ErrNotFound
	}
	if f, err = check(f, before, all, uses, native); err != nil {
		return f, err
	}
	action := "core.fields.changed"
	if before == nil {
		f.ID, action = sdk.NewID(), "core.fields.created"
	}
	options, err := json.Marshal(f.Options)
	if err != nil {
		return f, err
	}
	if err := rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.custom_fields (id, tenant_id, record_key, name, kind, options, target, currency, help, default_value, position, width,
				required, restricted, in_list, secret, disabled_at, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), NULLIF($8, ''), $9, $10::text[], 0, $11, $12, $13, $14, $17, CASE WHEN $15::boolean THEN NOW() END, $16, $16)
			ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, kind = EXCLUDED.kind, options = EXCLUDED.options, target = EXCLUDED.target,
				currency = EXCLUDED.currency, help = EXCLUDED.help, default_value = EXCLUDED.default_value, width = EXCLUDED.width, required = EXCLUDED.required,
				restricted = EXCLUDED.restricted, in_list = EXCLUDED.in_list, secret = EXCLUDED.secret,
				in_portal = custom_fields.in_portal AND NOT EXCLUDED.restricted AND EXCLUDED.secret = custom_fields.secret AND $18::boolean, updated_at = NOW(), updated_by = EXCLUDED.updated_by,
				disabled_at = CASE WHEN EXCLUDED.disabled_at IS NOT NULL THEN COALESCE(custom_fields.disabled_at, NOW()) END`,
			f.ID, p.TenantID, f.Key, f.Name, f.Kind, string(options), f.Target, f.Currency, f.Help, append([]string{}, f.Default...), f.Width,
			f.Required, f.Restricted, f.InList, f.Off, p.UserID, f.Secret, f.Kind.Outward())

		return err
	}); err != nil {
		return f, fmt.Errorf("custom: save a field: %w", err)
	}
	if err := place(ctx, tx, p, all, f, after); err != nil {
		return f, err
	}
	details := map[string]any{"record": f.Key, "name": f.Name, "kind": f.Kind, "required": f.Required, "restricted": f.Restricted, "secret": f.Secret, "off": f.Off}
	if before != nil {
		details["name"] = auth.Change{From: before.Name, To: f.Name}
		details["restricted"] = auth.Change{From: before.Restricted, To: f.Restricted}
		details["required"] = auth.Change{From: before.Required, To: f.Required}
		details["off"] = auth.Change{From: before.Off, To: f.Off}
	}

	return f, auth.AuditChange(ctx, tx, p, action, "custom_field", f.ID, ip, details)
}

// SetOut shows a field to the clients, or hides it from them. The caller has locked the fields, and checked that p may.
func SetOut(ctx context.Context, tx *sql.Tx, p *auth.Principal, key, id string, on bool, ip string) (Field, error) {
	all, err := Fields(ctx, tx, p.TenantID, key)
	if err != nil {
		return Field{}, err
	}
	f := Find(all, id)
	if f == nil || f.Off || on && (f.Restricted || !f.Kind.Outward()) {
		return Field{}, auth.ErrNotFound
	}
	if f.InPortal == on {
		return *f, nil
	}
	if err := rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.custom_fields SET in_portal = $3, updated_at = NOW(), updated_by = $4 WHERE tenant_id = $1 AND id = $2`, p.TenantID, id, on, p.UserID)

		return err
	}); err != nil {
		return *f, fmt.Errorf("custom: show a field to the clients: %w", err)
	}

	return *f, auth.AuditChange(ctx, tx, p, "core.fields.portal_turned", "custom_field", id, ip, map[string]any{"record": key, "name": f.Name, "on": on})
}

// place writes the order of the fields, with f after another one. One that is gone leaves it at the end.
func place(ctx context.Context, tx *sql.Tx, p *auth.Principal, all []Field, f Field, after string) error {
	ids := []string{}
	for _, one := range all {
		if one.ID != f.ID {
			ids = append(ids, one.ID)
		}
	}
	at := 0
	if after != "" {
		if at = slices.Index(ids, after) + 1; at == 0 {
			at = len(ids)
		}
	}
	ids = slices.Insert(ids, at, f.ID)

	return rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.custom_fields f SET position = i.n FROM UNNEST($3::uuid[]) WITH ORDINALITY i (id, n)
			WHERE f.tenant_id = $1 AND f.record_key = $2 AND f.id = i.id AND f.position <> i.n`, p.TenantID, f.Key, ids)

		return err
	})
}

// Move puts a field in another place among those of the form.
func Move(ctx context.Context, tx *sql.Tx, p *auth.Principal, key, id, after string) error {
	all, err := Fields(ctx, tx, p.TenantID, key)
	if err != nil {
		return err
	}
	f := Find(all, id)
	if f == nil {
		return auth.ErrNotFound
	}

	return place(ctx, tx, p, all, *f, after)
}

// Turn takes a field out of use, or brings it back. When it comes back, a list that is full leaves it out.
func Turn(ctx context.Context, tx *sql.Tx, p *auth.Principal, key, id string, off bool, ip string) (Field, error) {
	all, err := Fields(ctx, tx, p.TenantID, key)
	if err != nil {
		return Field{}, err
	}
	f := Find(all, id)
	if f == nil {
		return Field{}, auth.ErrNotFound
	}
	if f.Off == off {
		return *f, nil
	}
	action := "core.fields.enabled"
	if off {
		action = "core.fields.disabled"
	}
	if err := rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.custom_fields SET disabled_at = CASE WHEN $3::boolean THEN NOW() END, in_list = FALSE, updated_at = NOW(), updated_by = $4
			WHERE tenant_id = $1 AND id = $2`, p.TenantID, id, off, p.UserID)

		return err
	}); err != nil {
		return *f, fmt.Errorf("custom: turn a field: %w", err)
	}

	return *f, auth.AuditChange(ctx, tx, p, action, "custom_field", id, ip, map[string]any{"record": key, "name": f.Name})
}

// Delete takes a field away for good, with its values and their history. One with values has to be off first.
func Delete(ctx context.Context, tx *sql.Tx, p *auth.Principal, key, id, ip string) (Field, error) {
	all, err := Fields(ctx, tx, p.TenantID, key)
	if err != nil {
		return Field{}, err
	}
	f := Find(all, id)
	if f == nil {
		return Field{}, auth.ErrNotFound
	}
	uses, err := UsesOf(ctx, tx, p.TenantID, key)
	if err != nil {
		return *f, err
	}
	if !f.Off && uses.Records[id] > 0 {
		return *f, refuse("form", "core.fields.disable_first")
	}
	if err := rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `DELETE FROM core.custom_fields WHERE tenant_id = $1 AND id = $2`, p.TenantID, id)

		return err
	}); err != nil {
		return *f, fmt.Errorf("custom: delete a field: %w", err)
	}

	return *f, auth.AuditChange(ctx, tx, p, "core.fields.deleted", "custom_field", id, ip, map[string]any{"record": key, "name": f.Name, "kind": f.Kind, "values": uses.Records[id]})
}

// AgencyCurrency is the one of a new field of money.
func AgencyCurrency(ctx context.Context, tx *sql.Tx, tenant string) (code string, err error) {
	err = tx.QueryRowContext(ctx, `SELECT default_currency FROM core.tenants WHERE id = $1`, tenant).Scan(&code)

	return cmp.Or(code, "USD"), err
}
