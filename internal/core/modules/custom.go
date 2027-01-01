package modules

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"

	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file gives every kind of record the custom fields of the agency (EM-81). It wraps the functions of a resource
// when the registry receives it, so that no module, and no handler, has to remember them.

const (
	// historyShown is how many changes to custom fields a history has.
	historyShown = 100
	// recordsShown is how many records the field of another record offers at once, and maxLinked how many values the
	// filter of one reads.
	recordsShown = 20
	maxLinked    = 5000
	// maxNumber is the longest number of a country.
	maxNumber = 40
)

// base has the functions of a resource as its module wrote them.
type base struct {
	form func(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error)
	show func(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error)
	take func(ctx context.Context, tx sdk.Tx) ([]sdk.ImportField, error)
}

// Customs reports whether these records have custom fields. Every register has them, and only a report of the Core,
// such as that of the hours, does not. What is Inside another record is a part of it.
func (r *Resource) Customs() bool {
	return r.Inside == "" && r.Gathers == nil && r.Module != CoreID || r.Import != nil || r.Registers
}

// customize wraps the functions of a resource.
func (r *Resource) customize() {
	if !r.Customs() {
		return
	}
	r.base = base{form: r.Form, show: r.Show}
	if list := r.List; list != nil {
		r.List = func(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
			c, err := tx.(*request).customs(ctx, r)
			if err != nil {
				return nil, err
			}
			if err := c.narrow(ctx, &q); err != nil {
				return nil, err
			}
			page, err := list(ctx, tx, q)
			if err != nil {
				return nil, err
			}

			return page, c.inList(ctx, q, page)
		}
	}
	if board := r.Board; board != nil {
		r.Board = func(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.Board, error) {
			if err := r.narrow(ctx, tx, &q); err != nil {
				return nil, err
			}

			return board(ctx, tx, q)
		}
	}
	if matching := r.Matching; matching != nil {
		r.Matching = func(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
			if err := r.narrow(ctx, tx, &q); err != nil {
				return nil, err
			}

			return matching(ctx, tx, q, limit)
		}
	}
	if show := r.Show; show != nil {
		r.Show = func(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
			record, err := show(ctx, tx, id, tab)
			if err != nil {
				return nil, err
			}

			return record, r.inRecord(ctx, tx.(*request), id, record)
		}
	}
	if form := r.Form; form != nil {
		r.Form = func(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
			fields, err := form(ctx, tx, target)
			if err != nil {
				return nil, err
			}

			return r.inForm(ctx, tx.(*request), target, fields)
		}
	}
	if save := r.Save; save != nil {
		r.Save = func(ctx context.Context, tx sdk.Tx, target sdk.Target, values sdk.Values) (string, error) {
			own, others := split(values)
			// The module locks the record and checks that the person may change it.
			id, err := save(ctx, tx, target, others)
			if err != nil {
				return "", err
			}

			return id, SaveCustom(ctx, tx, r, target, id, own)
		}
	}
	if r.Library != nil {
		r.customizeLibrary()
	}
	if r.Import != nil {
		r.customizeImport()
	}
	if r.Export != nil {
		r.Exports = append(slices.Clone(r.Exports), sdk.Option{Value: sdk.CustomFieldsName, Label: "core.fields.title"})
	}
}

// split takes the custom fields out of what a form sent.
func split(values sdk.Values) (own, others sdk.Values) {
	own, others = sdk.Values{}, sdk.Values{}
	for name, value := range values {
		if custom.IsInput(name) {
			own[name] = value
		} else {
			others[name] = value
		}
	}

	return own, others
}

func (r *Resource) narrow(ctx context.Context, tx sdk.Tx, q *sdk.ListQuery) error {
	c, err := tx.(*request).customs(ctx, r)
	if err != nil {
		return err
	}

	return c.narrow(ctx, q)
}

// customs are the custom fields of a kind of record in a request.
type customs struct {
	*request
	res *Resource
	// all has every field, and seen those in use that the person sees.
	all, seen []custom.Field
	// people and records name whom the values mention. A record that the person does not see has no name.
	people  map[string]sdk.Person
	records map[string]map[string]sdk.Brief
	// currencies are those of charges, once somebody asks.
	currencies []string
}

func (r *request) customs(ctx context.Context, res *Resource) (*customs, error) {
	key := res.ListKey()
	all, known := r.custom[key]
	if !known {
		var err error
		if all, err = custom.Fields(ctx, r.tx, r.tenant(), key); err != nil {
			return nil, err
		}
		// Nothing here may read or write a secret: see SecretFields.
		all = slices.DeleteFunc(all, func(field custom.Field) bool { return field.Secret })
		if r.custom == nil {
			r.custom = map[string][]custom.Field{}
		}
		r.custom[key] = all
	}

	return &customs{
		request: r, res: res, all: all, seen: custom.Seen(all, r.Can(custom.Restricted)),
		people: map[string]sdk.Person{}, records: map[string]map[string]sdk.Brief{},
	}, nil
}

// SecretFields returns those of the custom fields that are encrypted, and that the person sees.
func SecretFields(ctx context.Context, tx sdk.Tx, res *Resource) ([]custom.Field, error) {
	r := tx.(*request)
	all, err := custom.Fields(ctx, r.tx, r.tenant(), res.ListKey())

	return slices.DeleteFunc(custom.Seen(all, r.Can(custom.Restricted)), func(field custom.Field) bool { return !field.Secret }), err
}

// lookUp finds the names that these values need.
func (c *customs) lookUp(ctx context.Context, values ...map[string][]string) error {
	people, records := []string{}, map[string][]string{}
	for _, field := range c.seen {
		for _, one := range values {
			switch field.Kind {
			case custom.Person, custom.People:
				people = append(people, one[field.ID]...)
			case custom.Record:
				records[field.Target] = append(records[field.Target], one[field.ID]...)
			}
		}
	}
	if len(people) > 0 {
		found, err := c.People(ctx, people...)
		if err != nil {
			return err
		}
		c.people = found
	}
	for target, ids := range records {
		briefs, err := c.reg.Briefs(ctx, c.tx, c.who, target, ids)
		if err != nil {
			return err
		}
		c.records[target] = briefs
	}

	return nil
}

func (c *customs) optionNames(field custom.Field, value []string) []string {
	names := []string{}
	for _, option := range field.Options { // In the order of the field.
		if slices.Contains(value, option.ID) {
			names = append(names, option.Name)
		}
	}

	return names
}

func (c *customs) names(value []string) []string {
	names := []string{}
	for _, id := range value {
		if person, ok := c.people[id]; ok {
			names = append(names, person.Name)
		}
	}

	return names
}

// cell shows a value, whose names lookUp has found.
func (c *customs) cell(field custom.Field, value []string) sdk.Cell {
	if len(value) == 0 {
		return sdk.NoValue("core.fields.no_value")
	}
	first := value[0]
	switch field.Kind {
	case custom.Rich:
		return sdk.Cell{Kind: "rich", Text: sdk.Rich(first)}
	case custom.Email:
		return sdk.Cell{Kind: "link", Text: first, Href: "mailto:" + first}
	case custom.Phone:
		return sdk.Cell{Kind: "link", Text: first, Href: "tel:" + dialled(first)}
	case custom.Link:
		address, ok := sdk.WebAddress(first)
		if !ok {
			return sdk.TextCell(first)
		}

		return sdk.Cell{Kind: "link", Text: strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(address, "https://"), "http://"), "/"), Href: address}
	case custom.Number:
		return sdk.Cell{Kind: "decimal", Text: first}
	case custom.Percent:
		return sdk.Cell{Kind: "decimal", Text: first, Label: "core.fields.percent"}
	case custom.Money:
		return sdk.MoneyCell(whole(first), field.Of(value).Currency)
	case custom.Duration:
		return sdk.ClockCell(whole(first))
	case custom.Rating:
		return sdk.Cell{Kind: "text", Label: "core.fields.rating_of", Values: map[string]any{"rating": first}}
	case custom.Date:
		return sdk.DateCell(first)
	case custom.Moment:
		return sdk.MomentCell(first)
	case custom.Period:
		return sdk.Cell{Kind: "period", Text: strings.Join(value, "..")}
	case custom.Check:
		return sdk.LabelCell(yesOrNo(first))
	case custom.Choice, custom.Choices:
		return sdk.TextCell(strings.Join(c.optionNames(field, value), ", "))
	case custom.Color:
		return sdk.Cell{Kind: "color", Text: first}
	case custom.Country:
		return sdk.Cell{Kind: "country", Text: first}
	case custom.Person:
		return sdk.PersonCell(sdk.Person{Name: strings.Join(c.names(value), "")})
	case custom.People:
		return sdk.PeopleCell(c.names(value))
	case custom.Record:
		brief, seen := c.records[field.Target][first]
		if !seen {
			return sdk.NoValue("core.fields.hidden_record")
		}

		return sdk.Cell{Kind: "link", Text: brief.Title, Href: c.reg.pageOf(field.Target, first)}
	}

	return sdk.TextCell(first)
}

func dialled(phone string) string {
	return strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' || c == '+' {
			return c
		}

		return -1
	}, phone)
}

func yesOrNo(value string) string {
	if value == "1" {
		return "core.fields.yes"
	}

	return "core.fields.no"
}

func whole(text string) (n int64) {
	_, _ = fmt.Sscan(text, &n) // Only custom.Keep writes it.

	return n
}

// pageOf is where a record opens.
func (r *Registry) pageOf(key, id string) string {
	res := r.byKey(key)
	if res == nil || res.Module == CoreID && !slices.Contains([]string{"client", "member"}, res.Kind) { // A contact opens on the page of its client.
		return ""
	}

	return "/app/" + res.Path + "/" + id
}

// text is a value for a file. On paper a person reads it, and in a table a program does too: there, a date is as
// 2026-03-01 and a number has a point.
func (c *customs) text(field custom.Field, value []string, paper bool) (string, error) {
	if len(value) == 0 {
		return "", nil
	}
	first := value[0]
	switch field.Kind {
	case custom.Rich:
		return sdk.PlainText(first), nil
	case custom.Number, custom.Percent, custom.Money, custom.Duration:
		field = field.Of(value)
		plain := field.Show(first)
		if !paper {
			return plain, nil
		}

		return c.numberOnPaper(field, plain), nil
	case custom.Rating:
		if paper {
			return c.Text("core.fields.rating_of", map[string]any{"rating": first})
		}
	case custom.Date:
		if paper {
			return c.Date(first)
		}
	case custom.Moment:
		if paper {
			return c.momentOnPaper(first)
		}
	case custom.Period:
		if !paper {
			return strings.Join(value, "/"), nil // As in ISO 8601.
		}
		days := map[string]any{"from": "", "to": ""}
		for i, name := range []string{"from", "to"} {
			if i < len(value) && value[i] != "" {
				day, err := c.Date(value[i])
				if err != nil {
					return "", err
				}
				days[name] = day
			}
		}
		key := "core.fields.period"
		switch {
		case days["from"] == "":
			key = "core.fields.period_until"
		case days["to"] == "":
			key = "core.fields.period_from"
		}

		return c.Text(key, days)
	case custom.Check:
		return c.Text(yesOrNo(first), nil)
	case custom.Choice, custom.Choices:
		return strings.Join(c.optionNames(field, value), ", "), nil
	case custom.Person, custom.People:
		return strings.Join(c.names(value), ", "), nil
	case custom.Record:
		if brief, seen := c.records[field.Target][first]; seen {
			return brief.Title, nil
		}

		return c.Text("core.fields.hidden_record", nil)
	}

	return first, nil
}

// Number writes one such as -1500.5, with so many decimals, as people of a language read it.
func Number(locale, plain string, places int) string { return onPaper(locale, plain, places) }

// onPaper writes a number such as 1500.5 as people of a language read it.
func onPaper(locale, plain string, places int) string {
	tag, err := language.Parse(strings.ReplaceAll(locale, "_", "-"))
	if err != nil {
		tag = language.English
	}
	var value float64
	_, _ = fmt.Sscan(plain, &value) // At most 15 digits before the point, and only to read.

	return message.NewPrinter(tag).Sprint(number.Decimal(value, number.Scale(places)))
}

func (c *customs) numberOnPaper(field custom.Field, plain string) string {
	_, part, _ := strings.Cut(plain, ".")
	places := len(part)
	if field.Kind == custom.Money {
		places = field.Decimals()
	}
	text := onPaper(c.who.Locale, plain, places)
	switch field.Kind {
	case custom.Money:
		return field.Currency + " " + text
	case custom.Percent:
		return text + "%"
	case custom.Duration:
		return text + " h"
	}

	return text
}

func (c *customs) momentOnPaper(at string) (string, error) {
	day, clock, _ := strings.Cut(at, "T")
	date, err := c.Date(day)
	if err != nil {
		return "", err
	}

	return c.Text("core.format.moment", map[string]any{"date": date, "time": clock})
}

// kept is what a form sent, as the database has it.
func kept(field custom.Field, sent []string) []string {
	if len(sent) == 0 {
		return []string{}
	}
	switch field.Kind {
	case custom.Money:
		if value, ok := field.KeepMoney(sent[0]); ok {
			return value
		}

		return []string{}
	case custom.Duration, custom.Number, custom.Percent:
		if value, ok := field.Keep(sent[0]); ok {
			return []string{value}
		}

		return []string{}
	case custom.Period:
		from, to, _ := sdk.Period(sent[0])

		return []string{from, to}
	}

	return sent
}

// shown is the opposite of kept.
func shown(field custom.Field, value []string) []string {
	if len(value) == 0 {
		return []string{}
	}
	switch field.Kind {
	case custom.Money:
		return []string{field.ShowMoney(value)}
	case custom.Duration, custom.Number, custom.Percent:
		return []string{field.Show(value[0])}
	case custom.Period:
		return []string{strings.Join(value, "..")}
	}

	return value
}

// input is a field in a form, with a value as the database has it. The name of the field is data.
func (c *customs) input(ctx context.Context, field custom.Field, value []string) (sdk.Field, error) {
	in := sdk.Field{
		Name: field.Input(), Text: field.Name, About: field.Help, Width: field.Width, Group: "core.fields.title", Required: field.Required, Value: shown(field, value),
	}
	empty := sdk.Option{Label: "core.fields.no_value"}
	switch field.Kind {
	case custom.Text:
		in.Kind, in.Max = sdk.FieldText, 200
	case custom.Long:
		in.Kind, in.Max = sdk.FieldTextArea, 5000
	case custom.Rich:
		in.Kind = sdk.FieldRich
	case custom.Email:
		in.Kind, in.Max = sdk.FieldEmail, 254
	case custom.Phone:
		in.Kind, in.Max = sdk.FieldPhone, 40
	case custom.Link:
		in.Kind, in.Max = sdk.FieldLink, 2000
	case custom.Number:
		in.Kind, in.Decimals = sdk.FieldDecimal, field.Decimals()
	case custom.Percent:
		in.Kind, in.Decimals, in.Unit = sdk.FieldDecimal, field.Decimals(), "%"
	case custom.Money:
		agency, err := c.charges(ctx)
		if err != nil {
			return in, err
		}
		in.Kind, in.Currencies = sdk.FieldMoney, agency
		if len(value) > 0 {
			in.Currencies = currencies.With(agency, field.Of(value).Currency)
		}
	case custom.Duration:
		in.Kind, in.Decimals, in.Unit = sdk.FieldDecimal, field.Decimals(), "h"
	case custom.Date:
		in.Kind = sdk.FieldDate
	case custom.Time:
		in.Kind = sdk.FieldTime
	case custom.Moment:
		in.Kind = sdk.FieldMoment
	case custom.Period:
		in.Kind = sdk.FieldPeriod
	case custom.Color:
		in.Kind = sdk.FieldColor
	default:
		// A number of a country, or a text while its module is off.
		in.Kind, in.Max = sdk.FieldText, maxNumber
		if format := c.reg.formatOf(c.who.Principal, field.Kind); format != nil {
			in.Kind, in.Format = sdk.FieldFormat, format
		}
	case custom.Rating, custom.Check, custom.Country, custom.Choice, custom.Choices, custom.Person, custom.People:
		in.Kind = sdk.FieldSelect
		if field.Kind == custom.Choices || field.Kind == custom.People {
			in.Kind = sdk.FieldChoices
		}
		options, err := c.options(ctx, field, value)
		if err != nil {
			return in, err
		}
		if in.Kind == sdk.FieldSelect {
			options = append([]sdk.Option{empty}, options...)
		}
		in.Options = options
	case custom.Record:
		in.Kind, in.Source = sdk.FieldRecord, "/app/fields/"+field.ID+"/records"
		if len(value) > 0 {
			option := sdk.Option{Value: value[0], Label: "core.fields.hidden_record"}
			if brief, seen := c.records[field.Target][value[0]]; seen {
				option = sdk.Option{Value: value[0], Text: brief.Title, Detail: brief.Place}
			}
			in.Options = []sdk.Option{option}
		}
	}

	return in, nil
}

// charges are the currencies of the agency, with the main one first.
func (c *customs) charges(ctx context.Context) ([]string, error) {
	if c.currencies == nil {
		// A client fills in some fields too.
		if err := rls.AsSystem(ctx, c.tx, func() (err error) {
			c.currencies, err = currencies.Of(ctx, c.tx, c.tenant())

			return err
		}); err != nil {
			return nil, err
		}
	}

	return c.currencies, nil
}

// options are the choices of a field: those in use, and the ones that the record already has.
func (c *customs) options(ctx context.Context, field custom.Field, value []string) ([]sdk.Option, error) {
	options := []sdk.Option{}
	switch field.Kind {
	case custom.Rating:
		for _, rating := range []string{"1", "2", "3", "4", "5"} {
			text, err := c.Text("core.fields.rating_of", map[string]any{"rating": rating})
			if err != nil {
				return nil, err
			}
			options = append(options, sdk.Option{Value: rating, Text: text})
		}
	case custom.Check:
		options = append(options, sdk.Option{Value: "1", Label: yesOrNo("1")}, sdk.Option{Value: "0", Label: yesOrNo("0")})
	case custom.Country:
		for _, code := range clients.Countries { // The browser names them.
			options = append(options, sdk.Option{Value: code, Text: code, As: "country"})
		}
	case custom.Choice, custom.Choices:
		for _, option := range field.Options {
			if !option.Off || slices.Contains(value, option.ID) {
				options = append(options, sdk.Option{Value: option.ID, Text: option.Name})
			}
		}
	case custom.Person, custom.People:
		if c.team == nil {
			team, err := c.Team(ctx)
			if err != nil {
				return nil, err
			}
			c.team = team
		}
		for _, person := range c.team {
			options = append(options, sdk.PersonOption(person))
		}
		for _, id := range value { // Someone who left stays where they are.
			person, known := c.people[id]
			if known && !slices.ContainsFunc(c.team, func(one sdk.Person) bool { return one.ID == id }) {
				options = append(options, sdk.PersonOption(person))
			}
		}
	}

	return options, nil
}

// inForm puts the custom fields in a form: where the module says, or at the end of its first part.
func (r *Resource) inForm(ctx context.Context, run *request, target sdk.Target, fields []sdk.Field) ([]sdk.Field, error) {
	at := slices.IndexFunc(fields, func(field sdk.Field) bool { return field.Kind == sdk.FieldCustom })
	template, section := "", ""
	if at >= 0 {
		template, section = (sdk.Values{"": fields[at].Value}).Get(""), fields[at].Section
		fields = slices.Delete(slices.Clone(fields), at, at+1)
	} else if at = len(fields); at > 0 {
		section = fields[0].Section
		for i, field := range fields {
			if field.Section == section {
				at = i + 1
			}
		}
	}
	inputs, err := run.customForm(ctx, r, target, template)
	for i := range inputs {
		inputs[i].Section = section
	}

	return slices.Insert(slices.Clip(fields), at, inputs...), err
}

// CustomForm returns the custom fields for a form of a record that the person sees, for a kind whose pages are of the
// Core.
func CustomForm(ctx context.Context, tx sdk.Tx, res *Resource, target sdk.Target) ([]sdk.Field, error) {
	return tx.(*request).customForm(ctx, res, target, "")
}

func (r *request) customForm(ctx context.Context, res *Resource, target sdk.Target, template string) ([]sdk.Field, error) {
	c, err := r.customs(ctx, res)
	if err != nil || len(c.seen) == 0 {
		return []sdk.Field{}, err
	}
	now := map[string][]string{}
	if target.ID != "" {
		values, err := custom.Read(ctx, r.tx, r.tenant(), res.ListKey(), target.ID)
		if err != nil {
			return nil, err
		}
		now = values[target.ID]
	} else {
		for _, field := range c.seen {
			now[field.ID] = c.usable(field, field.Default)
		}
		for id, value := range decode(template) {
			if field := custom.Find(c.seen, id); field != nil {
				now[id] = c.usable(*field, value)
			}
		}
	}
	if err := c.lookUp(ctx, now); err != nil {
		return nil, err
	}
	required := true
	if target.Operation == sdk.Edit {
		if required, err = c.requires(ctx, target.ID, now); err != nil {
			return nil, err
		}
	}
	inputs := []sdk.Field{}
	for _, field := range c.seen {
		input, err := c.input(ctx, field, now[field.ID])
		if err != nil {
			return nil, err
		}
		if target.Operation == sdk.Edit && field.Required && required && len(now[field.ID]) == 0 {
			// Whoever fixes a phone number does not have to know everything else.
			input.Hint = "core.fields.required_new"
		}
		input.Required = field.Required && required && (target.Operation != sdk.Edit || len(now[field.ID]) > 0)
		inputs = append(inputs, input)
	}

	return inputs, nil
}

// requires reports whether a record that exists has to keep its required fields. A part of another one never has to.
func (c *customs) requires(ctx context.Context, id string, now map[string][]string) (bool, error) {
	if c.res.Wholes == nil || !slices.ContainsFunc(c.seen, func(field custom.Field) bool { return field.Required }) {
		return true, nil
	}
	part, known := c.parts[id]
	if !known {
		record, err := c.res.base.show(ctx, c.request, id, "")
		if err != nil {
			return false, err
		}
		part = record.PartOf != nil
	}

	return !part, nil
}

// usable is a value that a new record may still start with: some of its options may be off, or gone.
func (c *customs) usable(field custom.Field, value []string) []string {
	if !field.Kind.Chosen() {
		return value
	}

	return slices.DeleteFunc(slices.Clone(value), func(id string) bool {
		return !slices.ContainsFunc(field.Options, func(option custom.Option) bool { return option.ID == id && !option.Off })
	})
}

// SaveCustom saves the custom fields of a record that the person has just saved, with the values that CheckForm
// checked against those of CustomForm.
func SaveCustom(ctx context.Context, tx sdk.Tx, res *Resource, target sdk.Target, id string, values sdk.Values) error {
	r := tx.(*request)
	c, err := r.customs(ctx, res)
	if err != nil || len(c.all) == 0 {
		return err
	}
	key := res.ListKey()
	found, err := custom.Read(ctx, r.tx, r.tenant(), key, id, cmp.Or(target.ID, id))
	if err != nil {
		return err
	}
	now, changes := found[id], []custom.Change{}
	if target.Operation == sdk.Copy {
		// The copy also has what this person may not see.
		for _, field := range c.all {
			if had := found[target.ID][field.ID]; len(had) > 0 && custom.Find(c.seen, field.ID) == nil {
				changes = append(changes, custom.Change{Record: id, Field: field.ID, To: had})
			}
		}
	}
	for _, field := range c.seen {
		if !values.Has(field.Input()) {
			continue
		}
		had, next := now[field.ID], kept(field, values[field.Input()])
		if slices.Equal(had, next) {
			continue
		}
		if target.Seen.Has(field.Input()) && !slices.Equal(kept(field, target.Seen[field.Input()]), had) {
			return c.conflict(ctx, id, field, had)
		}
		original := found[target.ID][field.ID]
		if field.Kind == custom.Record && len(next) > 0 && !slices.Equal(next, original) {
			briefs, err := c.reg.Briefs(ctx, r.tx, r.who, field.Target, next)
			if err != nil {
				return err
			}
			if _, seen := briefs[next[0]]; !seen {
				return &sdk.FieldError{Field: field.Input(), Key: "core.form.choose"}
			}
		}
		changes = append(changes, custom.Change{Record: id, Field: field.ID, From: had, To: next})
	}
	member := ""
	if target.Operation == sdk.Edit {
		member = r.actor()
	}
	if err := custom.Write(ctx, r.tx, r.tenant(), key, member, changes); err != nil || member == "" || len(changes) == 0 {
		return err
	}

	return r.publishCustom(ctx, res, id, changes)
}

// publishCustom tells the automations which fields changed, and never what they have.
func (r *request) publishCustom(ctx context.Context, res *Resource, id string, changes []custom.Change) error {
	topic, tells := res.topic(sdk.TopicChanged)
	if !tells || !slices.Contains(topic.Details, "fields") {
		return nil
	}
	names := []string{}
	for _, change := range changes {
		names = append(names, custom.Field{ID: change.Field}.Input())
	}

	return r.as(res).Publish(ctx, sdk.Happening{Kind: res.Kind, ID: id, Topic: sdk.TopicChanged, Details: map[string]any{"fields": names}})
}

func (c *customs) conflict(ctx context.Context, id string, field custom.Field, now []string) error {
	if err := c.lookUp(ctx, map[string][]string{field.ID: now}); err != nil {
		return err
	}
	text, err := c.text(field, now, true)
	if err != nil {
		return err
	}
	past, err := custom.History(ctx, c.tx, c.tenant(), c.res.ListKey(), historyShown, id)
	if err != nil {
		return err
	}
	who := ""
	if at := slices.IndexFunc(past, func(one custom.Past) bool { return one.Field == field.ID }); at >= 0 {
		people, err := c.People(ctx, past[at].Member)
		if err != nil {
			return err
		}
		who = people[past[at].Member].Name
	}
	values := map[string]any{"person": who, "field": field.Name, "value": text}
	if text == "" {
		return &sdk.Changed{Key: "core.fields.changed_empty", Values: values}
	}

	return &sdk.Changed{Key: "core.fields.changed_meanwhile", Values: values}
}

// inRecord adds the custom fields to the page of a record.
func (r *Resource) inRecord(ctx context.Context, run *request, id string, record *sdk.Record) error {
	if run.parts == nil {
		run.parts = map[string]bool{}
	}
	run.parts[id] = record.PartOf != nil
	c, err := run.customs(ctx, r)
	if err != nil {
		return err
	}
	if len(c.seen) == 0 {
		record.Withheld = append(record.Withheld, sdk.CustomFieldsName)

		return nil
	}
	first := len(record.Tabs) == 0 || record.Tab == record.Tabs[0].Name
	custom, missing, err := run.customValues(ctx, r, id)
	if err != nil {
		return err
	}
	// Whoever changes one field at a time has them in the form.
	if first && !(r.Inline && (record.Own || run.Can(r.Write))) {
		record.Custom = custom
	}
	if record.PartOf == nil {
		record.Missing = missing
	}
	for i := range record.Panels {
		if panel := &record.Panels[i]; panel.Kind == sdk.PanelEvents {
			if panel.Entries, err = c.inHistory(ctx, id, panel.Entries, panel.Hint != ""); err != nil {
				return err
			}
		}
	}

	return nil
}

// CustomValues returns the custom fields of a record that the person sees, and the names of the required ones that it
// lacks.
func CustomValues(ctx context.Context, tx sdk.Tx, res *Resource, id string) ([]sdk.CustomValue, []string, error) {
	return tx.(*request).customValues(ctx, res, id)
}

func (r *request) customValues(ctx context.Context, res *Resource, id string) (values []sdk.CustomValue, missing []string, err error) {
	c, err := r.customs(ctx, res)
	if err != nil {
		return nil, nil, err
	}
	lacks, err := c.lacks(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if missing, err = c.namesOf(lacks[id]); err != nil || len(c.seen) == 0 {
		return nil, missing, err
	}
	found, err := custom.Read(ctx, r.tx, r.tenant(), res.ListKey(), id)
	if err != nil {
		return nil, nil, err
	}
	if err := c.lookUp(ctx, found[id]); err != nil {
		return nil, nil, err
	}
	for _, field := range c.seen {
		value := found[id][field.ID]
		if field.Required && len(value) == 0 {
			missing = append(missing, field.Name)
		}
		values = append(values, sdk.CustomValue{Name: field.Name, Cell: c.cell(field, value), Wide: !field.Kind.Listed()})
	}

	return values, missing, nil
}

// lacks is what records should have besides the custom fields, or nil when the agency asks for nothing.
func (c *customs) lacks(ctx context.Context, ids ...string) (map[string][]string, error) {
	if c.res.Lacks == nil {
		return nil, nil
	}

	return c.res.Lacks(ctx, c.request, ids...)
}

func (c *customs) namesOf(keys []string) (names []string, err error) {
	for _, key := range keys {
		name, err := c.Text(key, nil)
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}

	return names, nil
}

// inHistory puts the changes to custom fields among the others, the newest first. cut reports that older ones are not
// there.
func (c *customs) inHistory(ctx context.Context, id string, entries []sdk.Entry, cut bool) ([]sdk.Entry, error) {
	past, err := c.past(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, one := range past {
		if cut && len(entries) > 0 && one.At < entries[len(entries)-1].At {
			continue
		}
		entries = append(entries, one.Entry)
	}
	slices.SortStableFunc(entries, func(a, b sdk.Entry) int { return strings.Compare(b.At, a.At) })

	return entries, nil
}

// PastCustom is a change to a custom field, with the record that has it.
type PastCustom struct {
	Record string
	Name   string
	sdk.Entry
}

// CustomHistory returns the changes to the custom fields of records that the person sees, the newest first.
func CustomHistory(ctx context.Context, tx sdk.Tx, res *Resource, ids ...string) ([]PastCustom, error) {
	c, err := tx.(*request).customs(ctx, res)
	if err != nil {
		return nil, err
	}

	return c.past(ctx, ids...)
}

func (c *customs) past(ctx context.Context, ids ...string) ([]PastCustom, error) {
	if len(c.seen) == 0 {
		return nil, nil
	}
	past, err := custom.History(ctx, c.tx, c.tenant(), c.res.ListKey(), historyShown, ids...)
	if err != nil {
		return nil, err
	}
	past = slices.DeleteFunc(past, func(one custom.Past) bool { return custom.Find(c.seen, one.Field) == nil })
	values, members := []map[string][]string{}, []string{}
	for _, one := range past {
		values, members = append(values, map[string][]string{one.Field: one.From}, map[string][]string{one.Field: one.To}), append(members, one.Member)
	}
	if err := c.lookUp(ctx, values...); err != nil {
		return nil, err
	}
	people, err := c.People(ctx, slices.DeleteFunc(members, func(id string) bool { return id == "" })...)
	if err != nil {
		return nil, err
	}
	entries := []PastCustom{}
	for _, one := range past {
		field := custom.Find(c.seen, one.Field)
		entry := sdk.Entry{
			ID: one.ID, Person: people[one.Member].Name, Mine: one.Member != "" && one.Member == c.who.Principal.MembershipID,
			Label: "core.fields.changed", Values: map[string]any{"field": field.Name}, At: one.At.UTC().Format(time.RFC3339),
		}
		if field.Kind.Listed() { // The others are too long for a line.
			from, to := c.cell(*field, one.From), c.cell(*field, one.To)
			from.Href, to.Href = "", ""
			entry.From, entry.To = &from, &to
		}
		entries = append(entries, PastCustom{one.Record, field.Name, entry})
	}

	return entries, nil
}

// narrow reads the filters of the custom fields, for the query of the module.
func (c *customs) narrow(ctx context.Context, q *sdk.ListQuery) error {
	asked, required := []*custom.Asked{}, []custom.Field{}
	for _, field := range c.seen {
		if one := field.Ask(q.Filters[field.Input()]); one != nil {
			asked = append(asked, one)
		}
		if field.Required {
			required = append(required, field)
		}
	}
	var lacks map[string][]string
	if slices.Contains(q.Filters[custom.Incomplete], custom.Lacking) {
		var err error
		if lacks, err = c.lacks(ctx); err != nil {
			return err
		}
	} else {
		required = nil
	}
	if len(asked)+len(required) == 0 && lacks == nil {
		return nil
	}
	today, err := c.Today(ctx)
	if err != nil {
		return err
	}
	q.Narrow, err = custom.Narrowed(ctx, c.tx, c.tenant(), c.res.ListKey(), today, asked, required, lacks)

	return err
}

// inList adds the filters, the columns, and what is missing.
func (c *customs) inList(ctx context.Context, q sdk.ListQuery, page *sdk.List) error {
	ids, rows := []string{}, []*sdk.Row{}
	for i := range page.Rows {
		row := &page.Rows[i]
		ids, rows = append(ids, row.ID), append(rows, row)
		for j := range row.Parts {
			if part := &row.Parts[j].Row; page.Nested && len(part.Cells) > 0 {
				ids, rows = append(ids, part.ID), append(rows, part)
			}
		}
	}
	lacks, err := c.lacks(ctx, ids...)
	if err != nil || len(c.seen) == 0 && lacks == nil {
		return err
	}
	columns, required := []custom.Field{}, []custom.Field{}
	for _, field := range c.seen {
		filter, err := c.filter(ctx, field, q)
		if err != nil {
			return err
		}
		page.Filters = append(page.Filters, filter)
		if field.InList && len(columns) < custom.MaxColumns {
			columns = append(columns, field)
		}
		if field.Required {
			required = append(required, field)
		}
	}
	if len(required) > 0 || lacks != nil {
		page.Filters = append(page.Filters, sdk.Filter{
			Name: custom.Incomplete, Label: "core.fields.register", Value: q.Chosen(custom.Incomplete),
			Options: []sdk.Option{{Value: custom.Lacking, Label: "core.fields.incomplete"}},
		})
	}
	for i, field := range columns {
		page.Columns = append(page.Columns, sdk.Column{Text: field.Name, Wide: true, Extra: i > 0})
	}
	if len(columns)+len(required)+len(lacks) == 0 {
		return nil
	}
	values, err := custom.Read(ctx, c.tx, c.tenant(), c.res.ListKey(), ids...)
	if err != nil {
		return err
	}
	all := []map[string][]string{}
	for _, one := range values {
		all = append(all, one)
	}
	if err := c.lookUp(ctx, all...); err != nil {
		return err
	}
	inside := map[*sdk.Row]bool{}
	for i := range page.Rows {
		for j := range page.Rows[i].Parts {
			inside[&page.Rows[i].Parts[j].Row] = true
		}
	}
	for _, row := range rows {
		for _, field := range columns {
			row.Cells = append(row.Cells, c.cell(field, values[row.ID][field.ID]))
		}
		missing, err := c.namesOf(lacks[row.ID])
		if err != nil {
			return err
		}
		for _, field := range required {
			if len(values[row.ID][field.ID]) == 0 {
				missing = append(missing, field.Name)
			}
		}
		if len(missing) == 0 || row.PartOf != nil || inside[row] {
			continue
		}
		text, err := c.Text("core.fields.lacks", map[string]any{"fields": strings.Join(missing, ", ")})
		if err != nil {
			return err
		}
		row.Marks = append(row.Marks, sdk.Mark{Text: text, Label: "core.fields.incomplete", Tone: sdk.ToneWarning})
	}

	return nil
}

func (c *customs) filter(ctx context.Context, field custom.Field, q sdk.ListQuery) (filter sdk.Filter, err error) {
	filter = sdk.Filter{Name: field.Input(), Text: field.Name, Options: []sdk.Option{}, None: "core.fields.no_value", Value: q.Chosen(field.Input())}
	if field.Ask(filter.Value) == nil {
		filter.Value = nil
	}
	switch field.Kind {
	case custom.Date, custom.Moment, custom.Period:
		filter.Dates = true
	case custom.Money:
		filter.Kind = "number"
		if filter.Currencies, err = c.charges(ctx); err != nil {
			return filter, err
		}
		used, err := custom.CurrenciesOf(ctx, c.tx, c.tenant(), field)
		if err != nil {
			return filter, err
		}
		filter.Currencies = currencies.With(filter.Currencies, used...)
		for i, one := range filter.Value {
			if one != custom.None { // One that somebody kept before there were many has no currency.
				filter.Value = slices.Clone(filter.Value)
				filter.Value[i] = field.Ask(filter.Value).Range()

				break
			}
		}
	case custom.Number, custom.Percent, custom.Duration:
		filter.Kind = "number"
	case custom.Time:
		filter.Kind = "time"
	case custom.Rating, custom.Check, custom.Country, custom.Choice, custom.Choices, custom.Person, custom.People:
		if field.Kind.Chosen() { // Some records may still have those that are off.
			for i := range field.Options {
				field.Options[i].Off = false
			}
		}
		filter.Options, err = c.options(ctx, field, nil)
	case custom.Record:
		filter.Options, err = c.linked(ctx, field)
	default:
		filter.Kind = "text"
	}
	if filter.Kind == "" && !filter.Dates {
		filter.Options = append(filter.Options, sdk.Option{Value: custom.None, Label: filter.None})
		filter.None = ""
	}

	return filter, err
}

// linked are the records that others point to, as far as the person sees both.
func (c *customs) linked(ctx context.Context, field custom.Field) ([]sdk.Option, error) {
	pairs, err := custom.Linked(ctx, c.tx, c.tenant(), field, maxLinked)
	if err != nil {
		return nil, err
	}
	from, to := []string{}, []string{}
	for record := range pairs {
		from = append(from, record)
	}
	seen, err := c.reg.Briefs(ctx, c.tx, c.who, field.Key, from)
	if err != nil {
		return nil, err
	}
	for record, value := range pairs {
		if _, ok := seen[record]; ok {
			to = append(to, value)
		}
	}
	names, err := c.reg.Briefs(ctx, c.tx, c.who, field.Target, to)
	options := []sdk.Option{}
	for id, brief := range names {
		options = append(options, sdk.Option{Value: id, Text: brief.Title})
	}
	slices.SortFunc(options, func(a, b sdk.Option) int {
		return cmp.Or(strings.Compare(custom.Fold(a.Text), custom.Fold(b.Text)), strings.Compare(a.Value, b.Value))
	})

	return options, err
}

// ExportCustom adds the custom fields to what leaves: a column for each one in the tables, and a line in a document.
func ExportCustom(ctx context.Context, tx sdk.Tx, res *Resource, out *sdk.Exported) error {
	r := tx.(*request)
	for i := range out.Tables {
		table := &out.Tables[i]
		of := res
		if table.Kind != "" {
			of = r.reg.Sibling(res, table.Kind)
		}
		if len(table.IDs) == 0 || of == nil {
			continue
		}
		if len(table.IDs) != len(table.Rows) {
			return fmt.Errorf("modules: the table %s of %s has %d IDs for %d rows", table.Name, res.ListKey(), len(table.IDs), len(table.Rows))
		}
		names, rows, err := r.customTexts(ctx, of, table.IDs, false)
		if err != nil {
			return err
		}
		for _, name := range names {
			// Two columns with the same name would lose one of them in a file of JSON.
			for slices.Contains(table.Columns, name) {
				name += " *"
			}
			table.Columns = append(table.Columns, name)
		}
		for j := range table.Rows {
			table.Rows[j] = append(table.Rows[j], rows[j]...)
		}
	}
	if out.Document == nil {
		return nil
	}
	if err := r.customEntries(ctx, res, out.Document); err != nil {
		return err
	}
	ids, parts := []string{}, []*sdk.DocumentPart{}
	for i := range out.Document.Parts {
		if part := &out.Document.Parts[i]; part.ID != "" {
			ids, parts = append(ids, part.ID), append(parts, part)
		}
	}
	names, rows, err := r.customTexts(ctx, res, ids, true)
	if err != nil {
		return err
	}
	for i, part := range parts {
		part.Facts = append(part.Facts, facts(names, rows[i])...)
	}

	return nil
}

// customEntries writes the custom fields of records that have only a line on paper.
func (r *request) customEntries(ctx context.Context, res *Resource, doc *sdk.Document) error {
	for i := range doc.Parts {
		byKind := map[string][]*sdk.DocumentEntry{}
		for j := range doc.Parts[i].Entries {
			if entry := &doc.Parts[i].Entries[j]; entry.ID != "" {
				byKind[entry.Kind] = append(byKind[entry.Kind], entry)
			}
		}
		for kind, entries := range byKind {
			of := res
			if kind != "" {
				of = r.reg.Sibling(res, kind)
			}
			if of == nil {
				continue
			}
			ids := []string{}
			for _, entry := range entries {
				ids = append(ids, entry.ID)
			}
			names, rows, err := r.customTexts(ctx, of, ids, true)
			if err != nil {
				return err
			}
			for j, entry := range entries {
				for _, fact := range facts(names, rows[j]) {
					if entry.Detail != "" {
						entry.Detail += " · "
					}
					entry.Detail += fact.Name + ": " + fact.Value
				}
			}
		}
	}

	return nil
}

func facts(names, values []string) (facts []sdk.DocumentFact) {
	for i, value := range values {
		if value != "" {
			facts = append(facts, sdk.DocumentFact{Name: names[i], Value: value})
		}
	}

	return facts
}

// ExportCustomOf is ExportCustom for the export of one record, whose own fields are a part of it.
func ExportCustomOf(ctx context.Context, tx sdk.Tx, res *Resource, id string, out *sdk.Exported) error {
	for i := range out.Tables {
		if table := &out.Tables[i]; table.Kind == "" { // The record itself gets a table for them.
			table.IDs = nil
		}
	}
	if err := ExportCustom(ctx, tx, res, out); err != nil {
		return err
	}
	r := tx.(*request)
	if _, err := res.base.show(ctx, r, id, ""); err != nil { // With nothing else chosen, nobody has checked it.
		return err
	}
	names, rows, err := r.customTexts(ctx, res, []string{id}, out.Document != nil)
	if err != nil || len(names) == 0 {
		return err
	}
	if out.Document != nil {
		title, err := r.Text("core.fields.title", nil)
		if lines := facts(names, rows[0]); len(lines) > 0 {
			out.Document.Parts = append(out.Document.Parts, sdk.DocumentPart{Title: title, Facts: lines})
		}

		return err
	}
	table := sdk.Table{Name: "custom_fields", Columns: []string{"name", "value"}, Rows: [][]string{}}
	for i, name := range names {
		table.Rows = append(table.Rows, []string{name, rows[0][i]})
	}
	out.Tables = append(out.Tables, table)

	return nil
}

func (r *request) customTexts(ctx context.Context, res *Resource, ids []string, paper bool) (names []string, rows [][]string, err error) {
	c, err := r.customs(ctx, res)
	rows = make([][]string, len(ids))
	if err != nil || len(c.seen) == 0 {
		return nil, rows, err
	}
	values, err := custom.Read(ctx, r.tx, r.tenant(), res.ListKey(), ids...)
	if err != nil {
		return nil, nil, err
	}
	all := []map[string][]string{}
	for _, one := range values {
		all = append(all, one)
	}
	if err := c.lookUp(ctx, all...); err != nil {
		return nil, nil, err
	}
	for _, field := range c.seen {
		names = append(names, field.Name)
		if field.Kind == custom.Money && !paper { // A program does not read a number with letters.
			name, err := r.Text("core.fields.currency_of", map[string]any{"field": field.Name})
			if err != nil {
				return nil, nil, err
			}
			names = append(names, name)
		}
		for i, id := range ids {
			text, err := c.text(field, values[id][field.ID], paper)
			if err != nil {
				return nil, nil, err
			}
			rows[i] = append(rows[i], text)
			if value := values[id][field.ID]; field.Kind == custom.Money && !paper {
				code := ""
				if len(value) > 0 {
					code = field.Of(value).Currency
				}
				rows[i] = append(rows[i], code)
			}
		}
	}

	return names, rows, nil
}

// HasCustom reports whether the person sees some custom field of these records.
func HasCustom(ctx context.Context, tx sdk.Tx, res *Resource) (bool, error) {
	if !res.Customs() {
		return false, nil
	}
	c, err := tx.(*request).customs(ctx, res)

	return err == nil && len(c.seen) > 0, err
}

func (r *request) CopyFields(ctx context.Context, kind string, copies map[string]string) error {
	return custom.Copy(ctx, r.tx, r.tenant(), r.entity(kind), copies)
}

func (r *request) FieldsOf(ctx context.Context, kind string, ids ...string) (map[string]string, error) {
	res := r.reg.byKey(r.entity(kind))
	if res == nil {
		return nil, fmt.Errorf("modules: %s has no kind of record %q", r.module, kind)
	}
	c, err := r.customs(ctx, res)
	if err != nil || len(c.all) == 0 {
		return map[string]string{}, err
	}
	values, err := custom.Read(ctx, r.tx, r.tenant(), res.ListKey(), ids...)
	if err != nil {
		return nil, err
	}
	found := map[string]string{}
	for id, all := range values {
		for _, field := range c.all {
			if field.Restricted {
				delete(all, field.ID)
			}
		}
		if len(all) > 0 {
			found[id] = encode(all)
		}
	}

	return found, nil
}

func (r *request) SetFields(ctx context.Context, kind string, values map[string]string) error {
	res := r.reg.byKey(r.entity(kind))
	if res == nil {
		return fmt.Errorf("modules: %s has no kind of record %q", r.module, kind)
	}
	c, err := r.customs(ctx, res)
	if err != nil {
		return err
	}
	changes := []custom.Change{}
	for id, text := range values {
		for fieldID, value := range decode(text) {
			field := custom.Find(c.all, fieldID)
			if field == nil || field.Off {
				continue
			}
			if value = c.usable(*field, value); len(value) > 0 {
				changes = append(changes, custom.Change{Record: id, Field: fieldID, To: value})
			}
		}
	}

	return custom.Write(ctx, r.tx, r.tenant(), res.ListKey(), "", changes)
}

func encode(values map[string][]string) string {
	if len(values) == 0 {
		return ""
	}
	text, _ := json.Marshal(values) // Texts always become JSON.

	return string(text)
}

func decode(text string) map[string][]string {
	values := map[string][]string{}
	if text != "" {
		_ = json.Unmarshal([]byte(text), &values) // Only encode writes it.
	}

	return values
}

// customizeLibrary shows the fields of a template in place of the text that has them.
func (r *Resource) customizeLibrary() {
	library := *r.Library
	bare, save := library.Form, library.Save
	form := func(ctx context.Context, tx sdk.Tx, shelf, id string) (string, []sdk.Field, error) {
		name, fields, err := bare(ctx, tx, shelf, id)
		if err == nil && r.Paper != nil {
			fields, err = tx.(*request).withPaper(ctx, r, fields)
		}

		return name, fields, err
	}
	find := func(run *request, fields []sdk.Field) (at int, res *Resource) {
		at = slices.IndexFunc(fields, func(field sdk.Field) bool { return field.Kind == sdk.FieldCustom })
		if at >= 0 {
			res = run.reg.byKey(run.entity(fields[at].Label))
		}

		return at, res
	}
	library.Form = func(ctx context.Context, tx sdk.Tx, shelf, id string) (string, []sdk.Field, error) {
		run := tx.(*request)
		name, fields, err := form(ctx, tx, shelf, id)
		if err != nil {
			return "", nil, err
		}
		at, res := find(run, fields)
		if res == nil {
			return name, fields, nil
		}
		c, err := run.customs(ctx, res)
		if err != nil {
			return "", nil, err
		}
		values, inputs := decode(fields[at].Value[0]), []sdk.Field{}
		if err := c.lookUp(ctx, values); err != nil {
			return "", nil, err
		}
		for _, field := range c.seen {
			if field.Restricted { // Whoever uses the template would learn it.
				continue
			}
			input, err := c.input(ctx, field, c.usable(field, values[field.ID]))
			if err != nil {
				return "", nil, err
			}
			input.Required, input.Section, input.Group = false, "core.fields.title", ""
			inputs = append(inputs, input)
		}

		return name, slices.Insert(slices.Delete(slices.Clone(fields), at, at+1), at, inputs...), nil
	}
	library.Save = func(ctx context.Context, tx sdk.Tx, shelf, id string, sent sdk.Values) (string, error) {
		run := tx.(*request)
		own, others := split(sent)
		_, fields, err := form(ctx, tx, shelf, id)
		if err != nil {
			return "", err
		}
		at, res := find(run, fields)
		if res == nil {
			return save(ctx, tx, shelf, id, others)
		}
		c, err := run.customs(ctx, res)
		if err != nil {
			return "", err
		}
		values := decode(fields[at].Value[0])
		for _, field := range c.seen {
			if !own.Has(field.Input()) {
				continue
			}
			if values[field.ID] = kept(field, own[field.Input()]); len(values[field.ID]) == 0 {
				delete(values, field.ID)
			}
		}
		others[sdk.CustomFieldsName] = []string{encode(values)}

		return save(ctx, tx, shelf, id, others)
	}
	r.Library = &library
}

// customizeImport lets a column of a file be a custom field.
func (r *Resource) customizeImport() {
	imports := *r.Import
	take, save, undo := imports.Fields, imports.Save, imports.Undo
	r.base.take = take
	imports.Fields = func(ctx context.Context, tx sdk.Tx) ([]sdk.ImportField, error) {
		fields, err := take(ctx, tx)
		if err != nil {
			return nil, err
		}
		c, err := tx.(*request).customs(ctx, r)
		if err != nil {
			return nil, err
		}
		fields = slices.Clone(fields)
		for _, field := range c.seen {
			input, err := c.input(ctx, field, nil)
			if err != nil {
				return nil, err
			}
			one := sdk.ImportField{Field: input, Words: []string{custom.Fold(field.Name)}}
			one.Wanted = field.Required
			one.Required = false // What another tool does not have must not keep the file out.
			if field.Kind == custom.Record {
				one.Kind, one.Source, one.Max, one.Role = sdk.FieldText, "", maxClientName, sdk.ImportRecord
			}
			fields = append(fields, one)
		}

		return fields, nil
	}
	imports.Save = func(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow) ([]string, error) {
		run := tx.(*request)
		c, err := run.customs(ctx, r)
		if err != nil {
			return nil, err
		}
		own, others := make([]sdk.Values, len(rows)), slices.Clone(rows)
		for i, row := range rows {
			own[i], others[i].Values = split(row.Values)
		}
		if err := c.findRecords(ctx, own); err != nil {
			return nil, err
		}
		ids, err := save(ctx, tx, others)
		if err != nil || len(ids) != len(rows) {
			return ids, err
		}
		changes := []custom.Change{}
		for i, id := range ids {
			for _, field := range c.seen {
				if value := kept(field, own[i][field.Input()]); len(value) > 0 {
					changes = append(changes, custom.Change{Record: id, Field: field.ID, To: value})
				}
			}
		}

		return ids, custom.Write(ctx, run.tx, run.tenant(), r.ListKey(), "", changes)
	}
	imports.Undo = func(ctx context.Context, tx sdk.Tx, ids []string) (left []sdk.Left, err error) {
		run := tx.(*request)
		changed, err := custom.Changed(ctx, run.tx, run.tenant(), r.ListKey(), ids...)
		if err != nil {
			return nil, err
		}
		if len(changed) > 0 {
			briefs, err := run.reg.Briefs(ctx, run.tx, run.who, r.ListKey(), changed)
			if err != nil {
				return nil, err
			}
			for _, id := range changed {
				left = append(left, sdk.Left{ID: id, Title: briefs[id].Title, Why: sdk.ErrChangedSince})
			}
			ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(changed, id) })
		}
		stay, err := undo(ctx, tx, ids)

		return append(left, stay...), err
	}
	r.Import = &imports
}

// findRecords puts the ID of each record in place of the name that a file has. One that does not exist, or whose name
// two records have, keeps the file out: nobody would notice a link that is missing.
func (c *customs) findRecords(ctx context.Context, rows []sdk.Values) error {
	for _, field := range c.seen {
		if field.Kind != custom.Record {
			continue
		}
		target, known := c.reg.byKey(field.Target), map[string]string{}
		for i, row := range rows {
			name := row.Get(field.Input())
			if name == "" {
				continue
			}
			id, asked := known[custom.Fold(name)]
			if !asked && target != nil && target.Search != nil && target.Allows(c.who.Principal) {
				found, err := target.Search(ctx, c.as(target), sdk.SearchQuery{Text: name, Limit: recordsShown})
				if err != nil {
					return err
				}
				same := slices.DeleteFunc(found.Hits, func(hit sdk.Hit) bool { return custom.Fold(hit.Title) != custom.Fold(name) })
				if len(same) == 1 {
					id = same[0].ID
				}
			}
			if known[custom.Fold(name)] = id; id == "" {
				return &sdk.RowError{Row: i, FieldError: sdk.FieldError{Field: field.Input(), Key: "core.fields.no_record"}}
			}
			row[field.Input()] = []string{id}
		}
	}

	return nil
}

// Offered returns the records that a field of another record may point to, for a text that a person writes.
func (r *Registry) Offered(ctx context.Context, tx sdk.Tx, field custom.Field, text string) ([]sdk.Option, error) {
	run := tx.(*request)
	target := r.byKey(field.Target)
	if field.Kind != custom.Record || field.Off || field.Restricted && !run.Can(custom.Restricted) || target == nil || !target.Targets() {
		return nil, sdk.ErrNotFound
	}
	if !target.Allows(run.who.Principal) {
		return []sdk.Option{}, nil
	}

	return r.offer(ctx, run, target, text)
}

// OfferedPapers returns the records whose data the text of a template may show.
func OfferedPapers(ctx context.Context, tx sdk.Tx, res *Resource, text string) ([]sdk.Option, error) {
	run := tx.(*request)
	if res.Paper == nil || !res.Paper.Sees(run) || !res.Targets() {
		return nil, sdk.ErrNotFound
	}

	return run.reg.offer(ctx, run, res, text)
}

func (r *Registry) offer(ctx context.Context, run *request, target *Resource, text string) ([]sdk.Option, error) {
	options, as := []sdk.Option{}, run.as(target)
	if sdk.Searchable(text) {
		found, err := target.Search(ctx, as, sdk.SearchQuery{Text: text, Limit: recordsShown})
		if err != nil {
			return nil, err
		}
		for _, hit := range found.Hits {
			about := slices.DeleteFunc(append([]string{hit.Within}, hit.About...), func(part string) bool { return part == "" })
			options = append(options, sdk.Option{Value: hit.ID, Text: hit.Title, Detail: strings.Join(about, " · ")})
		}

		return options, nil
	}
	ids, err := target.Matching(ctx, as, sdk.ListQuery{}, recordsShown)
	if err != nil {
		return nil, err
	}
	briefs, err := r.Briefs(ctx, run.tx, run.who, target.ListKey(), ids)
	for _, id := range ids {
		if brief, seen := briefs[id]; seen {
			options = append(options, sdk.Option{Value: id, Text: brief.Title, Detail: brief.Place})
		}
	}

	return options, err
}

// Targets reports whether a field of other records may point to these.
func (r *Resource) Targets() bool {
	return r.Customs() && r.Search != nil && r.Briefs != nil && r.Matching != nil
}

// Within runs fn in a read-only transaction as the person, for what belongs to no kind of record.
func (r *Registry) Within(ctx context.Context, db *sql.DB, who Who, fn func(context.Context, sdk.Tx) error) error {
	return r.within(ctx, db, who, true, fn)
}

// Writing is [Registry.Within] for a change. Whatever fn changes, it checks and audits.
func (r *Registry) Writing(ctx context.Context, db *sql.DB, who Who, fn func(context.Context, sdk.Tx) error) error {
	return r.within(ctx, db, who, false, fn)
}

func (r *Registry) within(ctx context.Context, db *sql.DB, who Who, readOnly bool, fn func(context.Context, sdk.Tx) error) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, who.Principal.ToTenantContext()), db, &sql.TxOptions{ReadOnly: readOnly}, func(ctx context.Context, tx *sql.Tx) error {
		return fn(ctx, r.inside(tx, who, CoreID))
	})
}
