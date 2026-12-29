package approvals

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxReasons    = 30
	maxReasonName = 40
	ownWorkSwitch = "own_work"
)

// reason is why somebody asks for a change. Without a name, it has the one of the module.
type reason struct {
	id, name string
	off      bool
}

// agencyReasons are those of an agency that never changed them.
var agencyReasons = []reason{{id: "text"}, {id: "color"}, {id: "image"}, {id: "wrong"}, {id: "brand"}, {id: "format"}, {id: "mind"}}

func (r reason) label() string {
	if r.name != "" {
		return ""
	}

	return "approvals.reason." + r.id
}

func (r reason) called(tx sdk.Tx) (string, error) {
	if r.name != "" {
		return r.name, nil
	}

	return tx.Text(r.label(), nil)
}

func reasonsOf(ctx context.Context, tx sdk.Tx) ([]reason, error) {
	rows, err := tx.Query(ctx, `SELECT id, COALESCE(name, ''), off FROM mod_approvals.reasons WHERE tenant_id = core.rls_tenant_id() ORDER BY position, id`)
	set, err := sdk.Collect(rows, err, func(row sdk.Scanner, r *reason) error { return row.Scan(&r.id, &r.name, &r.off) })
	if len(set) == 0 {
		return agencyReasons, err
	}

	return set, err
}

func reasonsOffered(ctx context.Context, tx sdk.Tx) ([]sdk.Option, error) {
	set, err := reasonsOf(ctx, tx)
	options := []sdk.Option{}
	for _, one := range set {
		if !one.off {
			options = append(options, sdk.Option{Value: one.id, Label: one.label(), Text: one.name})
		}
	}

	return options, err
}

// ownWork reports whether who sends a version may approve it. Small agencies have nobody else, so it starts on.
func ownWork(ctx context.Context, tx sdk.Tx) (on bool, err error) {
	err = tx.QueryRow(ctx, `SELECT own_work FROM mod_approvals.settings WHERE tenant_id = core.rls_tenant_id()`).Scan(&on)
	if errors.Is(err, sdk.ErrNotFound) {
		return true, nil
	}

	return on, err
}

func reasonEditor() *sdk.ListEditor {
	return &sdk.ListEditor{
		Name: "reasons", Icon: sdk.IconImage, Permission: configure, Max: maxReasons, Items: listReasons, Save: saveReasons,
		Switches: func(ctx context.Context, tx sdk.Tx) ([]sdk.Switch, error) {
			on, err := ownWork(ctx, tx)

			return []sdk.Switch{{Name: ownWorkSwitch, On: on}}, err
		},
	}
}

func listReasons(ctx context.Context, tx sdk.Tx) ([]sdk.ListItem, error) {
	set, err := reasonsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	items := []sdk.ListItem{}
	for _, one := range set {
		name, err := one.called(tx)
		if err != nil {
			return nil, err
		}
		items = append(items, sdk.ListItem{Value: one.id, Name: name, Off: one.off}) // A decision keeps the name, so none is in use.
	}

	return items, nil
}

func saveReasons(ctx context.Context, tx sdk.Tx, change sdk.ListChange) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mod_approvals.reasons:' || core.rls_tenant_id()::text, 0))`); err != nil {
		return err
	}
	now, err := listReasons(ctx, tx)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(now, change.Seen, sdk.ListItem.Same) {
		return &sdk.FieldError{Field: "items", Key: "approvals.errors.reasons_changed"}
	}
	set, err := reasonsOf(ctx, tx)
	if err != nil {
		return err
	}
	next, err := checkReasons(set, now, change.Items)
	if err != nil {
		return err
	}
	who, kept := tx.Person(), []string{}
	for at, one := range next {
		kept = append(kept, one.id)
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_approvals.reasons (tenant_id, id, name, position, off, updated_by) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6)
			ON CONFLICT (tenant_id, id) DO UPDATE SET name = EXCLUDED.name, position = EXCLUDED.position, off = EXCLUDED.off,
				updated_at = NOW(), updated_by = EXCLUDED.updated_by`, who.TenantID, one.id, one.name, at, one.off, who.UserID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_approvals.reasons WHERE tenant_id = core.rls_tenant_id() AND NOT id = ANY($1::text[])`, kept); err != nil {
		return err
	}
	for _, one := range change.Switches {
		if one.Name != ownWorkSwitch {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_approvals.settings (tenant_id, own_work, updated_by) VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id) DO UPDATE SET own_work = EXCLUDED.own_work, updated_at = NOW(), updated_by = EXCLUDED.updated_by`, who.TenantID, one.On, who.UserID); err != nil {
			return err
		}
	}

	return nil
}

// checkReasons returns the reasons to save. Each new one gets its ID.
func checkReasons(set []reason, now, sent []sdk.ListItem) (next []reason, err error) {
	refuse := func(key string) ([]reason, error) {
		return nil, &sdk.FieldError{Field: "items", Key: "approvals.errors." + key}
	}
	if len(sent) > maxReasons {
		return refuse("too_many_reasons")
	}
	names, taken, inUse := map[string]bool{}, map[string]bool{}, false
	for _, one := range sent {
		name := strings.Join(strings.Fields(one.Name), " ")
		if name == "" || utf8.RuneCountInString(name) > maxReasonName {
			return refuse("reason_name")
		}
		lower := strings.ToLower(name)
		if names[lower] || one.Value != "" && taken[one.Value] {
			return refuse("reason_taken")
		}
		names[lower], taken[one.Value] = true, true
		inUse = inUse || !one.Off
		at := slices.IndexFunc(set, func(r reason) bool { return r.id == one.Value })
		if at < 0 {
			next = append(next, reason{id: sdk.NewID(), name: name, off: one.Off})

			continue
		}
		r := set[at]
		if name != now[at].Name { // While nobody renames it, each person reads it in their own language.
			r.name = name
		}
		r.off = one.Off
		next = append(next, r)
	}
	if !inUse {
		return refuse("no_reasons")
	}

	return next, nil
}
