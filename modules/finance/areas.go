package finance

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The areas (EM-123) say which part of the agency spent the money. They start empty, and while there is none no page asks about
// them. An area never changes the profit: it only divides what the agency already spent.

const (
	maxAreas    = 30
	maxAreaName = 40
	noArea      = "none" // In the filter of the list.
	mostAreas   = 10     // That the summary names, before it adds up the others.

	stateSpent = "spent" // Of a row that may have an area: see [sdk.Bulk.Only].
)

type area struct {
	id, name string
	off      bool
}

type areaSet []area

func areasOf(ctx context.Context, tx sdk.Tx) (areaSet, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, name, off FROM mod_finance.areas WHERE tenant_id = core.rls_tenant_id() ORDER BY position, id`)

	return sdk.Collect(rows, err, func(row sdk.Scanner, a *area) error { return row.Scan(&a.id, &a.name, &a.off) })
}

func (s areaSet) find(id string) (area, bool) {
	at := slices.IndexFunc(s, func(a area) bool { return a.id == id })
	if at < 0 {
		return area{}, false
	}

	return s[at], true
}

// used reports whether the agency works with areas now.
func (s areaSet) used() bool { return slices.ContainsFunc(s, func(a area) bool { return !a.off }) }

// options are those that a form offers, with the one that the entry has now, or none.
func (s areaSet) options(now string) []sdk.Option {
	all := []sdk.Option{}
	for _, a := range s {
		if !a.off || a.id == now {
			all = append(all, sdk.Option{Value: a.id, Text: a.name})
		}
	}
	if len(all) == 0 {
		return nil
	}

	return append([]sdk.Option{{Label: "finance.entry.no_area"}}, all...)
}

func areaField(options []sdk.Option, now string) sdk.Field {
	return sdk.Field{Name: "area", Kind: sdk.FieldSelect, Label: "finance.entry.area", Hint: "finance.entry.area_help", Options: options, Value: []string{now}, Half: true}
}

func areaEditor() *sdk.ListEditor {
	return &sdk.ListEditor{Name: "areas", Icon: sdk.IconMoney, Permission: configure, Max: maxAreas, Optional: true, Items: listAreas, Save: saveAreas}
}

func listAreas(ctx context.Context, tx sdk.Tx) ([]sdk.ListItem, error) {
	items := []sdk.ListItem{}

	err := tx.WholeAgency(ctx, func() error {
		rows, err := tx.Query(ctx, `
			SELECT a.id::text, a.name, a.off, (SELECT count(*) FROM mod_finance.entries e WHERE e.tenant_id = a.tenant_id AND e.area_id = a.id)
			FROM mod_finance.areas a WHERE a.tenant_id = core.rls_tenant_id() ORDER BY a.position, a.id`)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, i *sdk.ListItem) error { return row.Scan(&i.Value, &i.Name, &i.Off, &i.Used) })
		items = append(items, found...)

		return err
	})

	return items, err
}

func saveAreas(ctx context.Context, tx sdk.Tx, change sdk.ListChange) error {
	refuse := func(key string) error { return &sdk.FieldError{Field: "items", Key: "finance.errors." + key} }
	if err := lockCategories(ctx, tx, true); err != nil { // Whoever writes an entry holds both lists.
		return err
	}
	now, err := listAreas(ctx, tx)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(now, change.Seen, sdk.ListItem.Same) {
		return refuse("areas_changed")
	}
	if len(change.Items) > maxAreas {
		return refuse("too_many_areas")
	}
	next, names, kept := areaSet{}, map[string]bool{}, []string{}
	for _, one := range change.Items {
		a := area{id: one.Value, name: strings.Join(strings.Fields(one.Name), " "), off: one.Off}
		if a.name == "" || utf8.RuneCountInString(a.name) > maxAreaName {
			return refuse("area_name")
		}
		if !slices.ContainsFunc(now, func(i sdk.ListItem) bool { return i.Value == a.id }) {
			a.id = sdk.NewID()
		}
		if lower := strings.ToLower(a.name); names[lower] || slices.Contains(kept, a.id) {
			return refuse("area_taken")
		}
		names[strings.ToLower(a.name)] = true
		next, kept = append(next, a), append(kept, a.id)
	}
	for _, one := range now {
		if one.Used > 0 && !slices.Contains(kept, one.Value) {
			return refuse("area_in_use")
		}
	}
	who := tx.Person()
	for at, a := range next {
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_finance.areas (id, tenant_id, name, position, off, updated_by) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, position = EXCLUDED.position, off = EXCLUDED.off, updated_at = NOW(), updated_by = EXCLUDED.updated_by`,
			a.id, who.TenantID, a.name, at, a.off, who.UserID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM mod_finance.areas WHERE tenant_id = core.rls_tenant_id() AND NOT id = ANY($1::uuid[])`, kept)

	return err
}

// assigning gives an area to many expenses, such as those from before the agency had areas.
func assigning() sdk.Bulk {
	return sdk.Bulk{
		Name: "area", Label: "finance.bulk.area", Title: "finance.bulk.area_title", Help: "finance.bulk.area_help", Icon: sdk.IconMoney, Permission: write, Only: stateSpent,
		Fields: func(ctx context.Context, tx sdk.Tx, _ []string) ([]sdk.Field, error) {
			areas, err := areasOf(ctx, tx)
			options := areas.options("")
			if options == nil {
				options = []sdk.Option{{Label: "finance.entry.no_area"}}
			}
			field := areaField(options, "")
			field.Hint = ""

			return []sdk.Field{field}, err
		},
		Each: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
			if err := lockCategories(ctx, tx, false); err != nil {
				return "", err
			}
			before, err := lock(ctx, tx, id)
			if err != nil {
				return "", err
			}
			if before.Kind != kindOut {
				return before.Title, &sdk.Refusal{Key: "finance.bulk.area_expenses"}
			}
			e := before
			if e.AreaID = values.Get("area"); e.AreaID == before.AreaID {
				return e.Title, sdk.ErrUnchanged
			}

			return e.Title, e.update(ctx, tx, before)
		},
		Done: func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
			return sdk.Notice{Key: "finance.bulk.area_done"}, nil
		},
	}
}

// areas says how much of the expenses of the statement each area has. Together they are all of them, except those of the team
// for who may not see them: the amount of an area with one person would be the salary of that person.
func (b *books) areas(money bool) func(context.Context, *sdk.Sums) error {
	return func(ctx context.Context, sums *sdk.Sums) error {
		areas, err := areasOf(ctx, b.tx)
		if err != nil || !areas.used() {
			return err
		}
		categories := []string{}
		for _, c := range b.set {
			if slices.Contains(costs, c.part) && (c.part != partTeam || b.shows) {
				categories = append(categories, c.id)
			}
		}
		query, args := `SELECT e.area_id, e.amount FROM mod_finance.entries e
			WHERE e.tenant_id = core.rls_tenant_id() AND e.account_id = ANY($1::uuid[]) AND `+inWork+` AND e.category_id = ANY($3::text[])`, []any{b.all, b.month, categories}
		if money {
			query, args = `SELECT m.area_id, m.amount FROM (`+movedEntries+`) m WHERE m.category_id = ANY($5::text[])`, []any{b.ids, b.month, b.end, b.cards, categories}
		}
		type spent struct {
			area   string
			amount int64
		}
		rows, err := b.tx.Query(ctx, `SELECT COALESCE(s.area_id::text, ''), SUM(s.amount)::bigint FROM (`+query+`) s GROUP BY s.area_id`, args...)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, s *spent) error { return row.Scan(&s.area, &s.amount) })
		if err != nil {
			return err
		}
		slices.SortFunc(found, func(a, b spent) int { return cmp.Or(cmp.Compare(b.amount, a.amount), strings.Compare(a.area, b.area)) })
		portions := []sdk.Portion{}
		for _, one := range found {
			portion := sdk.Portion{Label: "finance.entry.no_area", Amount: one.amount}
			if a, known := areas.find(one.area); known {
				portion.Label, portion.Text = "", a.name
			}
			portions = append(portions, portion)
		}
		note := "finance.sums.areas_about"
		if !b.shows {
			note = "finance.sums.areas_team"
		}
		sums.Shares = append(sums.Shares, sdk.Shares{Label: "finance.sums.areas", Parts: sdk.PortionsOf(portions, mostAreas), Note: &sdk.Notice{Key: note, Values: map[string]any{"month": b.name}}})

		return nil
	}
}
