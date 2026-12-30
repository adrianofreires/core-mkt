package contracts

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxTypes    = 30
	maxTypeName = 40
)

// typeOf is a kind of contract. Without a name, it has the one of the module.
type typeOf struct {
	id, name string
	off      bool
}

// agencyTypes are those of an agency that never changed them.
var agencyTypes = []typeOf{{id: "monthly"}, {id: "website"}, {id: "project"}, {id: "commission"}}

func (t typeOf) label() string {
	if t.name != "" {
		return ""
	}

	return "contracts.type." + t.id
}

func (t typeOf) called(tx sdk.Tx) (string, error) {
	if t.name != "" {
		return t.name, nil
	}

	return tx.Text(t.label(), nil)
}

type typeSet []typeOf

func typesOf(ctx context.Context, tx sdk.Tx) (typeSet, error) {
	rows, err := tx.Query(ctx, `SELECT id, COALESCE(name, ''), off FROM mod_contracts.types WHERE tenant_id = core.rls_tenant_id() ORDER BY position, id`)
	set, err := sdk.Collect(rows, err, func(row sdk.Scanner, t *typeOf) error { return row.Scan(&t.id, &t.name, &t.off) })
	if len(set) == 0 {
		return agencyTypes, err
	}

	return set, err
}

// find returns the type of a contract, or nil when it has none.
func (s typeSet) find(id string) *typeOf {
	if at := slices.IndexFunc(s, func(t typeOf) bool { return t.id == id }); at >= 0 {
		return &s[at]
	}

	return nil
}

func (s typeSet) cell(id string) sdk.Cell {
	if t := s.find(id); t != nil {
		return sdk.Cell{Kind: "text", Text: t.name, Label: t.label()}
	}

	return sdk.NoValue("contracts.contract.no_type")
}

// options are those that a form offers, with the one that the contract has.
func (s typeSet) options(now string) []sdk.Option {
	all := []sdk.Option{{Label: "contracts.contract.no_type"}}
	for _, t := range s {
		if !t.off || t.id == now {
			all = append(all, sdk.Option{Value: t.id, Text: t.name, Label: t.label()})
		}
	}

	return all
}

// lockTypes holds the types until the transaction ends. Many contracts may take one at the same time, and only one person
// changes the list.
func lockTypes(ctx context.Context, tx sdk.Tx, change bool) error {
	how := "_shared"
	if change {
		how = ""
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock`+how+`(hashtextextended('mod_contracts.types:' || core.rls_tenant_id()::text, 0))`)

	return err
}

func typeEditor() *sdk.ListEditor {
	return &sdk.ListEditor{Name: "types", Icon: sdk.IconContract, Permission: configure, Max: maxTypes, Items: listTypes, Save: saveTypes}
}

func listTypes(ctx context.Context, tx sdk.Tx) ([]sdk.ListItem, error) {
	set, err := typesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	used := map[string]int{}
	if err := tx.WholeAgency(ctx, func() error {
		type count struct {
			id    string
			times int
		}
		rows, err := tx.Query(ctx, `SELECT type_id, count(*) FROM mod_contracts.contracts WHERE tenant_id = core.rls_tenant_id() GROUP BY 1`)
		counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.times) })
		for _, one := range counts {
			used[one.id] = one.times
		}

		return err
	}); err != nil {
		return nil, err
	}
	items := []sdk.ListItem{}
	for _, t := range set {
		name, err := t.called(tx)
		if err != nil {
			return nil, err
		}
		items = append(items, sdk.ListItem{Value: t.id, Name: name, Off: t.off, Used: used[t.id]})
	}

	return items, nil
}

func saveTypes(ctx context.Context, tx sdk.Tx, change sdk.ListChange) error {
	if err := lockTypes(ctx, tx, true); err != nil {
		return err
	}
	now, err := listTypes(ctx, tx)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(now, change.Seen, sdk.ListItem.Same) {
		return &sdk.FieldError{Field: "items", Key: "contracts.errors.types_changed"}
	}
	set, err := typesOf(ctx, tx)
	if err != nil {
		return err
	}
	next, err := checkTypes(set, now, change.Items)
	if err != nil {
		return err
	}
	who, kept := tx.Person(), []string{}
	for at, t := range next {
		kept = append(kept, t.id)
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_contracts.types (tenant_id, id, name, position, off, updated_by) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6)
			ON CONFLICT (tenant_id, id) DO UPDATE SET name = EXCLUDED.name, position = EXCLUDED.position, off = EXCLUDED.off,
				updated_at = NOW(), updated_by = EXCLUDED.updated_by`, who.TenantID, t.id, t.name, at, t.off, who.UserID); err != nil {
			return err
		}
	}
	for _, one := range now {
		if one.Used > 0 && !slices.Contains(kept, one.Value) {
			return &sdk.FieldError{Field: "items", Key: "contracts.errors.type_in_use"}
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM mod_contracts.types WHERE tenant_id = core.rls_tenant_id() AND NOT id = ANY($1::text[])`, kept)

	return err
}

// checkTypes returns the types to save. Each new one gets its ID.
func checkTypes(set typeSet, now, sent []sdk.ListItem) (next typeSet, err error) {
	refuse := func(key string) (typeSet, error) {
		return nil, &sdk.FieldError{Field: "items", Key: "contracts.errors." + key}
	}
	if len(sent) > maxTypes {
		return refuse("too_many_types")
	}
	names, taken, inUse := map[string]bool{}, map[string]bool{}, false
	for _, one := range sent {
		name := strings.Join(strings.Fields(one.Name), " ")
		if name == "" || utf8.RuneCountInString(name) > maxTypeName {
			return refuse("type_name")
		}
		lower := strings.ToLower(name)
		if names[lower] || one.Value != "" && taken[one.Value] {
			return refuse("type_taken")
		}
		names[lower], taken[one.Value] = true, true
		inUse = inUse || !one.Off
		t := set.find(one.Value)
		if t == nil {
			next = append(next, typeOf{id: sdk.NewID(), name: name, off: one.Off})

			continue
		}
		changed := *t
		if at := slices.IndexFunc(now, func(i sdk.ListItem) bool { return i.Value == t.id }); name != now[at].Name {
			changed.name = name // While nobody renames it, each person reads it in their own language.
		}
		changed.off = one.Off
		next = append(next, changed)
	}
	if !inUse {
		return refuse("no_types")
	}

	return next, nil
}
