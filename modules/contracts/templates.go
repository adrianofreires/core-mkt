package contracts

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	shelf           = "contracts"
	maxTemplates    = 100
	maxTemplateName = 80
	maxServices     = 50
)

// template is what a contract may start with. Its services are of the catalog, so a new contract has the prices of its day.
type template struct {
	ID, Name, TypeID string
	Services         []string
	Body             string
	Used             int
}

type library []template

func libraryOf(ctx context.Context, tx sdk.Tx) (library, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, name, type_id, ARRAY_TO_STRING(services, ','), body FROM mod_contracts.templates
		WHERE tenant_id = core.rls_tenant_id() ORDER BY LOWER(name), id`)

	return sdk.Collect(rows, err, func(row sdk.Scanner, t *template) error {
		var services string
		err := row.Scan(&t.ID, &t.Name, &t.TypeID, &services, &t.Body)
		t.Services = strings.FieldsFunc(services, func(c rune) bool { return c == ',' })

		return err
	})
}

// lockLibrary makes the changes to the templates of an agency wait for each other.
func lockLibrary(ctx context.Context, tx sdk.Tx) (library, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mod_contracts.templates:' || core.rls_tenant_id()::text, 0))`); err != nil {
		return nil, err
	}

	return libraryOf(ctx, tx)
}

func (l library) find(id string) *template {
	if at := slices.IndexFunc(l, func(t template) bool { return t.ID == id }); at >= 0 {
		return &l[at]
	}

	return nil
}

func templates() *sdk.Library {
	return &sdk.Library{
		Icon: sdk.IconTemplate, Permission: configure, Shelves: []sdk.Shelf{{Name: shelf, Icon: sdk.IconContract, Kind: kind}},
		List: listTemplates, Form: templateForm, Save: saveTemplate, Copy: copyTemplate, Delete: deleteTemplate,
	}
}

func counted(key string, count int) sdk.Notice {
	return sdk.Notice{Key: "contracts.template." + key, Values: map[string]any{"count": count}}
}

func listTemplates(ctx context.Context, tx sdk.Tx, _ string) ([]sdk.Template, error) {
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	types, err := typesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	used := map[string]int{}
	if err := tx.WholeAgency(ctx, func() error { // Only how many, also of those that the person does not see.
		type count struct {
			id    string
			times int
		}
		rows, err := tx.Query(ctx, `SELECT template_id::text, count(*) FROM mod_contracts.contracts WHERE tenant_id = core.rls_tenant_id() AND template_id IS NOT NULL GROUP BY 1`)
		counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.times) })
		for _, one := range counts {
			used[one.id] = one.times
		}

		return err
	}); err != nil {
		return nil, err
	}
	list := []sdk.Template{}
	for _, t := range all {
		one := sdk.Template{ID: t.ID, Name: t.Name}
		if of := types.find(t.TypeID); of != nil {
			name, err := of.called(tx)
			if err != nil {
				return nil, err
			}
			one.Details = append(one.Details, sdk.Notice{Key: "contracts.template.of_type", Values: map[string]any{"name": name}})
		}
		if len(t.Services) > 0 {
			one.Details = append(one.Details, counted("services", len(t.Services)))
		}
		if t.Body == "" {
			one.Details = append(one.Details, sdk.Notice{Key: "contracts.template.no_text"})
		}
		one.Details = append(one.Details, counted("used", used[t.ID]))
		list = append(list, one)
	}

	return list, nil
}

func templateForm(ctx context.Context, tx sdk.Tx, _, id string) (string, []sdk.Field, error) {
	t := template{}
	if id != "" {
		all, err := libraryOf(ctx, tx)
		if err != nil {
			return "", nil, err
		}
		known := all.find(id)
		if known == nil {
			return "", nil, sdk.ErrNotFound
		}
		t = *known
	}
	types, err := typesOf(ctx, tx)
	if err != nil {
		return "", nil, err
	}
	if types.find(t.TypeID) == nil {
		t.TypeID = ""
	}
	services, err := tx.Services(ctx)
	if err != nil {
		return "", nil, err
	}
	options := []sdk.Option{}
	for _, one := range services {
		options = append(options, sdk.Option{Value: one.ID, Text: one.Name})
	}

	return t.Name, []sdk.Field{
		{Name: "name", Kind: sdk.FieldText, Label: "contracts.template.name", Hint: "contracts.template.name_help", Required: true, Max: maxTemplateName, Value: []string{t.Name}, Section: "contracts.template.about"},
		{Name: "type", Kind: sdk.FieldSelect, Label: "contracts.contract.type", Options: types.options(t.TypeID), Value: []string{t.TypeID}, Section: "contracts.template.about"},
		{Name: "services", Kind: sdk.FieldChoices, Label: "contracts.contract.services", Hint: "contracts.template.services_help", Options: options, Value: t.Services, Section: "contracts.template.about"},
		{Name: "text", Kind: sdk.FieldPaper, Label: "contracts.tabs.text", Value: []string{t.Body}, Section: "contracts.tabs.text"},
	}, nil
}

func (l library) put(ctx context.Context, tx sdk.Tx, t template) error {
	t.Name = strings.Join(strings.Fields(t.Name), " ")
	switch {
	case t.Name == "" || utf8.RuneCountInString(t.Name) > maxTemplateName:
		return &sdk.FieldError{Field: "name", Key: "contracts.errors.template_name"}
	case slices.ContainsFunc(l, func(other template) bool { return other.ID != t.ID && strings.EqualFold(other.Name, t.Name) }):
		return &sdk.FieldError{Field: "name", Key: "contracts.errors.template_name_taken"}
	case len(l) >= maxTemplates && l.find(t.ID) == nil:
		return &sdk.FieldError{Field: "name", Key: "contracts.errors.too_many_templates"}
	case len(t.Services) > maxServices:
		return &sdk.FieldError{Field: "services", Key: "contracts.errors.too_many_services"}
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_contracts.templates (id, tenant_id, name, type_id, services, body, updated_by) VALUES ($1, $2, $3, $4, $5::uuid[], $6, $7)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, type_id = EXCLUDED.type_id, services = EXCLUDED.services, body = EXCLUDED.body,
			updated_at = NOW(), updated_by = EXCLUDED.updated_by`,
		t.ID, tx.Person().TenantID, t.Name, t.TypeID, append([]string{}, t.Services...), sdk.PaperText(t.Body), tx.Person().UserID)

	return err
}

// free returns a name that no other template has.
func (l library) free(name string) string {
	cut := func(text string, longest int) string {
		if runes := []rune(text); len(runes) > longest {
			return strings.TrimSpace(string(runes[:longest]))
		}

		return text
	}
	name = cut(strings.Join(strings.Fields(name), " "), maxTemplateName)
	next := name
	for n := 2; slices.ContainsFunc(l, func(t template) bool { return strings.EqualFold(t.Name, next) }); n++ {
		suffix := " (" + strconv.Itoa(n) + ")"
		next = cut(name, maxTemplateName-len(suffix)) + suffix
	}

	return next
}

func saveTemplate(ctx context.Context, tx sdk.Tx, _, id string, values sdk.Values) (string, error) {
	all, err := lockLibrary(ctx, tx)
	if err != nil {
		return "", err
	}
	if id == "" {
		id = sdk.NewID()
	} else if all.find(id) == nil {
		return "", sdk.ErrNotFound
	}
	t := template{ID: id, Name: values.Get("name"), TypeID: values.Get("type"), Services: values["services"], Body: values.Get("text")}

	return t.Name, all.put(ctx, tx, t)
}

func copyTemplate(ctx context.Context, tx sdk.Tx, _, id string) (string, error) {
	all, err := lockLibrary(ctx, tx)
	if err != nil {
		return "", err
	}
	original := all.find(id)
	if original == nil {
		return "", sdk.ErrNotFound
	}
	t := *original
	name, err := tx.Text("contracts.contract.copy_of", map[string]any{"name": t.Name})
	if err != nil {
		return "", err
	}
	t.ID, t.Name = sdk.NewID(), all.free(name)

	return t.Name, all.put(ctx, tx, t)
}

func deleteTemplate(ctx context.Context, tx sdk.Tx, _, id string) (name string, err error) {
	// Without the lock, someone who is saving it would bring it back.
	if _, err := lockLibrary(ctx, tx); err != nil {
		return "", err
	}
	// The key takes it out of the contracts that the person does not see too.
	err = tx.QueryRow(ctx, `DELETE FROM mod_contracts.templates WHERE tenant_id = core.rls_tenant_id() AND id = $1 RETURNING name`, id).Scan(&name)

	return name, err
}

// keepTemplate saves the text, the type, and the services of a contract as a template. Those that are not of the catalog
// stay out.
func keepTemplate(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	c, err := find(ctx, tx, id)
	if err != nil {
		return err
	}
	if !sees(tx) {
		return sdk.ErrNotFound
	}
	all, err := lockLibrary(ctx, tx)
	if err != nil {
		return err
	}
	t := template{ID: sdk.NewID(), Name: values.Get("name"), TypeID: c.TypeID}
	offered, err := tx.Services(ctx)
	if err != nil {
		return err
	}
	for _, line := range c.Lines {
		if slices.ContainsFunc(offered, func(one sdk.Service) bool { return one.ID == line.Service }) && !slices.Contains(t.Services, line.Service) {
			t.Services = append(t.Services, line.Service)
		}
	}
	if t.Body, err = tx.Written(ctx, kind, id); err != nil {
		return err
	}

	return all.put(ctx, tx, t)
}

// models are the texts of the templates.
func models(ctx context.Context, tx sdk.Tx) ([]sdk.PaperModel, error) {
	all, err := libraryOf(ctx, tx)
	list := []sdk.PaperModel{}
	for _, t := range all {
		if t.Body != "" {
			list = append(list, sdk.PaperModel{ID: t.ID, Name: t.Name, Text: t.Body})
		}
	}

	return list, err
}

// startWith is the field that chooses a template, or nil when the agency has none.
func (l library) startWith(chosen string) *sdk.Field {
	if len(l) == 0 {
		return nil
	}
	field := &sdk.Field{
		Name: sdk.TemplateField, Kind: sdk.FieldSelect, Label: "contracts.template.start_with", Hint: "contracts.template.start_help",
		Options: []sdk.Option{{Label: "contracts.template.blank"}}, Value: []string{""}, Group: groupAbout,
	}
	for _, t := range l {
		field.Options = append(field.Options, sdk.Option{Value: t.ID, Text: t.Name})
	}
	if l.find(chosen) != nil {
		field.Value = []string{chosen}
	}

	return field
}

// lines are the services of a template as the catalog has them now. A price in another currency stays for the person.
func (t template) lines(services []sdk.Service, currency string) []sdk.DealLine {
	lines := []sdk.DealLine{}
	for _, id := range t.Services {
		at := slices.IndexFunc(services, func(one sdk.Service) bool { return one.ID == id })
		if at < 0 {
			continue
		}
		from := services[at]
		line := sdk.DealLine{Service: from.ID, Name: from.Name, Scope: from.Scope, Money: from.Money, Bill: from.Bill, Quantity: 1, Percent: from.Percent, Base: from.Base}
		if from.Currency == currency || from.Bill == sdk.BillShare {
			line.Price = from.Price
		}
		lines = append(lines, line)
	}

	return lines
}
