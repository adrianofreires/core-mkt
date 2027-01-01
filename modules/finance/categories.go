package finance

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxCategories   = 100
	maxCategoryName = 40
)

// The parts of the result. A category is always in one of them, which says what its entries mean for the profit.
const (
	partRevenue = "revenue"
	partTax     = "tax"  // What the government takes from each sale.
	partJob     = "job"  // What exists only because of a client or a job.
	partTeam    = "team" // Salaries and what the partners take, which not everybody sees.
	partFixed   = "fixed"
	partBank    = "bank"
	partGain    = "gain"    // Taxes on the profit, which not every agency pays.
	partOutside = "outside" // Money that passes by, and is no revenue and no expense.
)

var parts = []string{partRevenue, partTax, partJob, partTeam, partFixed, partBank, partGain, partOutside}

// category groups entries. Without a name, it has the one of the module.
type category struct {
	id, name, part string
	off            bool
}

// usual are those of an agency that never changed them. They are what most marketing agencies pay and receive, and the taxes
// have a single one, because their names are of each country.
var usual = categorySet{
	{id: "retainers", part: partRevenue}, {id: "projects", part: partRevenue}, {id: "other-revenue", part: partRevenue}, {id: lateCategory, part: partRevenue},
	{id: "sales-taxes", part: partTax}, {id: taxCategory, part: partTax},
	{id: "freelancers", part: partJob}, {id: "production", part: partJob}, {id: "client-tools", part: partJob},
	{id: "salaries", part: partTeam}, {id: "partners-pay", part: partTeam},
	{id: "rent", part: partFixed}, {id: "utilities", part: partFixed}, {id: "software", part: partFixed}, {id: "equipment", part: partFixed}, {id: "accountant", part: partFixed}, {id: "other-fixed", part: partFixed},
	{id: feeCategory, part: partBank}, {id: "interest", part: partBank},
	{id: adsCategory, part: partOutside}, {id: "client-costs", part: partOutside}, {id: "partners-money", part: partOutside}, {id: "loans", part: partOutside},
}

func (c category) label() string {
	if c.name != "" {
		return ""
	}

	return "finance.category." + c.id
}

func (c category) called(tx sdk.Tx) (string, error) {
	if c.name != "" {
		return c.name, nil
	}

	return tx.Text(c.label(), nil)
}

func (c category) cell() sdk.Cell { return sdk.Cell{Kind: "text", Text: c.name, Label: c.label()} }

type categorySet []category

// categoriesOf are those of the agency, with the ones that the invoices need. An agency that took one of these away has it out of
// use, and nobody else chooses it.
func categoriesOf(ctx context.Context, tx sdk.Tx) (categorySet, error) {
	rows, err := tx.Query(ctx, `SELECT id, COALESCE(name, ''), part, off FROM mod_finance.categories WHERE tenant_id = core.rls_tenant_id() ORDER BY position, id`)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *category) error { return row.Scan(&c.id, &c.name, &c.part, &c.off) })
	set := categorySet(found)
	if len(set) == 0 {
		return usual, err
	}
	for _, c := range usual {
		if _, known := set.find(c.id); !known && slices.Contains([]string{lateCategory, taxCategory, feeCategory, adsCategory}, c.id) {
			c.off = true
			set = append(set, c)
		}
	}

	return set, err
}

func (s categorySet) find(id string) (category, bool) {
	at := slices.IndexFunc(s, func(c category) bool { return c.id == id })
	if at < 0 {
		return category{}, false
	}

	return s[at], true
}

// hidden are the IDs of those whose entries the person may not know about.
func (s categorySet) hidden(tx sdk.Tx) []string {
	ids := []string{}
	if !tx.Can(salaries) {
		for _, c := range s {
			if c.part == partTeam {
				ids = append(ids, c.id)
			}
		}
	}

	return ids
}

// fits reports whether an entry of a kind may be in a part. What is outside of the result goes both ways, such as a loan.
func fits(part, kind string) bool {
	return part == partOutside || (part == partRevenue) == (kind == kindIn)
}

// options are those that a form offers for a kind of entry, with the one that it has now.
func (s categorySet) options(tx sdk.Tx, kind, now string) []sdk.Option {
	all, hidden := []sdk.Option{}, s.hidden(tx)
	for _, part := range parts {
		for _, c := range s {
			if c.part == part && fits(part, kind) && !slices.Contains(hidden, c.id) && (!c.off || c.id == now) {
				all = append(all, sdk.Option{Value: c.id, Text: c.name, Label: c.label(), Group: "finance.part." + part})
			}
		}
	}

	return all
}

// lockCategories holds the categories until the transaction ends. Many entries may take one at the same time, and only one
// person changes the list.
func lockCategories(ctx context.Context, tx sdk.Tx, change bool) error {
	how := "_shared"
	if change {
		how = ""
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock`+how+`(hashtextextended('mod_finance.categories:' || core.rls_tenant_id()::text, 0))`)

	return err
}

func categoryEditor() *sdk.ListEditor {
	editor := &sdk.ListEditor{Name: "categories", Icon: sdk.IconMoney, Permission: configure, Max: maxCategories, Items: listCategories, Save: saveCategories}
	for _, part := range parts {
		editor.Groups = append(editor.Groups, sdk.Option{Value: part, Label: "finance.part." + part, Hint: "finance.part." + part + "_about"})
	}

	return editor
}

func listCategories(ctx context.Context, tx sdk.Tx) ([]sdk.ListItem, error) {
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	used := map[string]int{}
	if err := tx.WholeAgency(ctx, func() error {
		type count struct {
			id    string
			times int
		}
		rows, err := tx.Query(ctx, `
			SELECT category_id, count(*) FROM (
				SELECT category_id FROM mod_finance.entries WHERE tenant_id = core.rls_tenant_id() AND category_id IS NOT NULL
				UNION ALL SELECT UNNEST(ARRAY[category_id, theirs_category_id]) FROM mod_finance.invoices WHERE tenant_id = core.rls_tenant_id() AND void_reason IS NOT NULL
			) used WHERE category_id IS NOT NULL GROUP BY 1`)
		counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.times) })
		for _, one := range counts {
			used[one.id] = one.times
		}

		return err
	}); err != nil {
		return nil, err
	}
	items := []sdk.ListItem{}
	for _, c := range set {
		name, err := c.called(tx)
		if err != nil {
			return nil, err
		}
		items = append(items, sdk.ListItem{Value: c.id, Name: name, Off: c.off, Used: used[c.id], Group: c.part})
	}

	return items, nil
}

func saveCategories(ctx context.Context, tx sdk.Tx, change sdk.ListChange) error {
	if err := lockCategories(ctx, tx, true); err != nil {
		return err
	}
	now, err := listCategories(ctx, tx)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(now, change.Seen, sdk.ListItem.Same) {
		return &sdk.FieldError{Field: "items", Key: "finance.errors.categories_changed"}
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return err
	}
	next, err := checkCategories(set, now, change.Items)
	if err != nil {
		return err
	}
	kept := []string{}
	for _, c := range next {
		kept = append(kept, c.id)
	}
	for _, one := range now {
		if one.Used > 0 && !slices.Contains(kept, one.Value) {
			return &sdk.FieldError{Field: "items", Key: "finance.errors.category_in_use"}
		}
	}
	who := tx.Person()
	for at, c := range next {
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_finance.categories (tenant_id, id, name, part, position, off, updated_by) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7)
			ON CONFLICT (tenant_id, id) DO UPDATE SET name = EXCLUDED.name, position = EXCLUDED.position, off = EXCLUDED.off,
				updated_at = NOW(), updated_by = EXCLUDED.updated_by`, who.TenantID, c.id, c.name, c.part, at, c.off, who.UserID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM mod_finance.categories WHERE tenant_id = core.rls_tenant_id() AND NOT id = ANY($1::text[])`, kept)

	return err
}

// checkCategories returns the categories to save. Each new one gets its ID, and one that exists stays in its part.
func checkCategories(set categorySet, now, sent []sdk.ListItem) (next categorySet, err error) {
	refuse := func(key string) (categorySet, error) {
		return nil, &sdk.FieldError{Field: "items", Key: "finance.errors." + key}
	}
	if len(sent) > maxCategories {
		return refuse("too_many_categories")
	}
	names, taken, comes, goes := map[string]bool{}, map[string]bool{}, false, false
	for _, one := range sent {
		name := strings.Join(strings.Fields(one.Name), " ")
		if name == "" || utf8.RuneCountInString(name) > maxCategoryName {
			return refuse("category_name")
		}
		lower := strings.ToLower(name)
		if names[lower] || one.Value != "" && taken[one.Value] {
			return refuse("category_taken")
		}
		names[lower], taken[one.Value] = true, true
		c, known := set.find(one.Value)
		if !known {
			if !slices.Contains(parts, one.Group) {
				return refuse("category_part")
			}
			c = category{id: sdk.NewID(), name: name, part: one.Group}
		} else if at := slices.IndexFunc(now, func(i sdk.ListItem) bool { return i.Value == c.id }); name != now[at].Name {
			c.name = name // While nobody renames it, each person reads it in their own language.
		}
		c.off = one.Off
		if !c.off {
			comes, goes = comes || c.part == partRevenue, goes || c.part != partRevenue && c.part != partTeam && c.part != partOutside
		}
		next = append(next, c)
	}
	if !comes || !goes { // The form of an entry would have nothing to choose.
		return refuse("no_categories")
	}

	return next, nil
}

// found is the revenue of an expense that turned out to be less after its month closed.
func (s categorySet) found() string {
	if c, known := s.find("other-revenue"); known {
		return c.id
	}

	return lateCategory
}
