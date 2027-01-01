package gates_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// marker is in the name of every record that the lab creates, so that it shows wherever it leaks.
const marker = "Zq7 certified"

// searchName is the attempt that looks for a record from any page.
const searchName = "the search of every page"

// textsName is the one that looks inside it.
const textsName = "the search inside texts"

// record is one that the owner created through the form of the module.
type record struct {
	res    *modules.Resource
	id     string
	values sdk.Values // Those that its own form accepts.
	// answers are those that the form of each question accepts, for the questions that the record allows now.
	answers map[string]sdk.Values
}

// try creates one record of each kind, as a person would, and lets everyone else look for it.
func (l *lab) try(t *testing.T, found problems) {
	t.Helper()
	owner := l.who(l.mine, l.owner, sdk.DataScopeAll, nil)
	var records []record
	kinds := slices.DeleteFunc(slices.Clone(l.registry.Resources()), func(res *modules.Resource) bool { return res.Module != l.manifest.ID })
	gathered := []record{} // Nobody creates one of these, and the client of the lab is theirs.
	kinds = slices.DeleteFunc(kinds, func(res *modules.Resource) bool {
		if res.Gathers != nil {
			gathered = append(gathered, record{res: res, id: l.client})
		}

		return res.Gathers != nil
	})
	first := len(kinds)
	for i := 0; i < len(kinds); i++ {
		res, target := kinds[i], sdk.Target{Operation: sdk.Create}
		if res.Inside != "" {
			around, with, err := l.around(t, owner, res)
			if err != nil {
				found.add(contract, "%s: nothing on the page of a %s leads to a new one: %v", res.Kind, res.Inside, err)

				continue
			}
			records, target.With = append(records, around), with
		}
		one, err := l.create(t, owner, res, target, records)
		if err != nil && i < first && res.Inside == "" { // It may need a record of a kind that comes after it.
			kinds = append(kinds, res)

			continue
		}
		if err != nil {
			found.add(contract, "%s: the form of a new record does not work with its own values: %v", res.Kind, err)

			continue
		}
		if res.Inside == "" {
			l.customize(t, found, owner, &one)
		}
		records = append(records, one)
	}
	for i := range records {
		l.ask(t, found, owner, &records[i])
	}
	for _, one := range gathered {
		l.strangersDoNot(t, found, one)
	}

	for _, one := range records {
		l.ownerFinds(t, found, owner, one)
		l.strangersDoNot(t, found, one)
		l.previewChangesNothing(t, found, one)
		if one.res.Files != nil && l.keepsFiles(t, l.who(l.mine, l.colleague, sdk.DataScopeAll, func(p *auth.Principal) {
			p.Permissions = map[string]struct{}{one.res.Read: {}}
		}), one) {
			found.add(isolation, "%s: who only reads a record of someone else changes its files", one.res.Kind)
		}
		if one.res.Own {
			reader := l.who(l.mine, l.colleague, sdk.DataScopeAll, func(p *auth.Principal) { p.Permissions = map[string]struct{}{one.res.Read: {}} })
			l.changesNothing(t, found, isolation, "who only reads the "+one.res.Kind+" of someone else", reader, one, l.changes(one, one.id))
		}
	}
}

// around creates the record on whose page the ones of a kind are, and does what its page asks for until it leads to a new one.
func (l *lab) around(t *testing.T, who modules.Who, res *modules.Resource) (one record, with map[string]string, err error) {
	t.Helper()
	parent := l.registry.Sibling(res, res.Inside)
	if one, err = l.create(t, who, parent, sdk.Target{Operation: sdk.Create}, nil); err != nil {
		return one, nil, err
	}
	for range 5 {
		var page *sdk.Record
		if err := l.registry.Read(t.Context(), l.app, who, parent, func(ctx context.Context, tx sdk.Tx) (err error) {
			page, err = parent.Show(ctx, tx, one.id, "")

			return err
		}); err != nil {
			return one, nil, err
		}
		for _, turn := range page.Turns {
			if turn.Kind == res.Kind && turn.ID == "" {
				one.values, err = l.current(t, who, one)

				return one, turn.With, err
			}
		}
		first := slices.IndexFunc(page.Turns, func(turn sdk.Turn) bool { return turn.Ask != "" })
		if first < 0 {
			break
		}
		at := slices.IndexFunc(parent.Asks, func(ask sdk.Ask) bool { return ask.Name == page.Turns[first].Ask })
		if err := l.registry.Change(t.Context(), l.app, who, parent, "", "certify", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
			answers, err := l.answers(ctx, tx, parent.Asks[at], one.id)
			if err != nil {
				return "", err
			}
			_, err = parent.Asks[at].Run(ctx, tx, one.id, answers)

			return one.id, err
		}); err != nil {
			return one, nil, err
		}
	}

	return one, nil, errors.New("it has no turn for that")
}

// answers fills in the form of a question.
func (l *lab) answers(ctx context.Context, tx sdk.Tx, ask sdk.Ask, id string) (sdk.Values, error) {
	form, err := ask.Form(ctx, tx, id)
	if err != nil {
		return nil, err
	}

	return l.fill(form.Fields, nil)
}

// ask looks at every question that a record allows now, and keeps what somebody would answer.
func (l *lab) ask(t *testing.T, found problems, who modules.Who, one *record) {
	t.Helper()
	one.answers = map[string]sdk.Values{}
	for _, ask := range one.res.Asks {
		where := one.res.Kind + ": the question " + ask.Name
		page, err := l.answer(t, who, one.res, attempt{where, func(ctx context.Context, tx sdk.Tx) (any, error) { return ask.Form(ctx, tx, one.id) }})
		if hidden(err) {
			continue // Not now.
		}
		if err == nil {
			l.checkScreen(found, where, page, "key")
			_, err = l.answer(t, who, one.res, attempt{where, func(ctx context.Context, tx sdk.Tx) (any, error) {
				one.answers[ask.Name], err = l.answers(ctx, tx, ask, one.id)

				return nil, err
			}})
		}
		if err == nil && ask.Look != nil {
			page, err = l.answer(t, who, one.res, attempt{where, func(ctx context.Context, tx sdk.Tx) (any, error) {
				return ask.Look(ctx, tx, one.id, maps.Clone(one.answers[ask.Name]))
			}})
			l.checkScreen(found, where, page, "key", "confirm")
		}
		if err != nil {
			found.add(contract, "%s fails: %v", where, err)
		}
	}
}

func (l *lab) create(t *testing.T, who modules.Who, res *modules.Resource, target sdk.Target, before []record) (record, error) {
	t.Helper()
	one := record{res: res}
	err := l.registry.Change(t.Context(), l.app, who, res, res.Write, "create", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
		fields, err := res.Form(ctx, tx, target)
		if err != nil {
			return "", err
		}
		values, err := l.fill(fields, before)
		if err != nil {
			return "", err
		}
		one.id, err = res.Save(ctx, tx, target, values)

		return one.id, err
	})
	if err != nil {
		return one, err
	}

	one.values, err = l.current(t, who, one)

	return one, err
}

// current are the values that the form to change a record accepts now.
func (l *lab) current(t *testing.T, who modules.Who, one record) (values sdk.Values, err error) {
	t.Helper()
	err = l.registry.Read(t.Context(), l.app, who, one.res, func(ctx context.Context, tx sdk.Tx) error {
		fields, err := one.res.Form(ctx, tx, sdk.Target{Operation: sdk.Edit, ID: one.id})
		if err != nil {
			return err
		}
		values, err = l.fill(fields, nil)

		return err
	})

	return values, err
}

// fill answers a form with the values that it starts with, and with something in each one that is required. A
// record goes to the client, and inside the records that came before, when the form lets it.
func (l *lab) fill(fields []sdk.Field, before []record) (sdk.Values, error) {
	sent := map[string][]string{}
	named := false
	for _, field := range fields {
		value := slices.Clone(field.Value)
		empty := strings.Join(value, "") == ""
		switch field.Kind {
		case sdk.FieldText:
			if !named || empty && field.Required {
				value, named = []string{marker}, true
			}
		case sdk.FieldTextArea, sdk.FieldRich:
			if empty { // Also an optional one, for the search inside it.
				value = []string{marker}
			}
		case sdk.FieldSelect, sdk.FieldPeople, sdk.FieldChoices:
			if empty && field.Required {
				at := slices.IndexFunc(field.Options, func(option sdk.Option) bool { return option.Value != "" })
				if at >= 0 {
					value = []string{field.Options[at].Value}
				}
			}
			if field.Kind != sdk.FieldSelect || !empty {
				break
			}
			for _, option := range field.Options {
				if option.Value == l.client || slices.ContainsFunc(before, func(one record) bool { return one.id == option.Value }) {
					value = []string{option.Value}
				}
			}
		case sdk.FieldDate:
			if empty && field.Required {
				value = []string{"2030-01-15"}
			}
		case sdk.FieldMoment:
			if empty && field.Required {
				value = []string{"2030-01-15T09:00"}
			}
		case sdk.FieldTime:
			if empty && field.Required {
				value = []string{"09:00"}
			}
		case sdk.FieldDeal:
			deal := sdk.NewDeal()
			deal.Lines = []sdk.DealLine{{Name: marker, Scope: sdk.Scope{Includes: marker}, Money: sdk.MoneyAgency, Bill: sdk.BillMonthly, Quantity: 1, Price: 100_00}}
			value = []string{deal.Value()}
		case sdk.FieldMoney:
			if empty && field.Required && len(field.Currencies) > 0 {
				value = []string{sdk.MoneyText(sdk.Money{AmountMinor: 100_00, Currency: field.Currencies[0]})}
			}
		case sdk.FieldNumber, sdk.FieldHours, sdk.FieldDecimal:
			if empty && field.Required {
				value = []string{fmt.Sprint(max(field.Min, 1))}
			}
		}
		sent[field.Name] = value
	}
	values, invalid := modules.CheckForm(fields, sent)
	if len(invalid) > 0 {
		return nil, fmt.Errorf("the field %q refuses %q: %s", invalid[0].Field, sent[invalid[0].Field], invalid[0].Key)
	}

	return values, nil
}

// paperName is the attempt that reads the text of a record.
const paperName = "the text"

// attempt is something that a person may ask about a record, or about all of them.
type attempt struct {
	name string
	run  func(ctx context.Context, tx sdk.Tx) (any, error)
}

// lists are the places where the records of a kind come up without anyone asking for one of them.
func (l *lab) lists(one record, id string, tabs []string) []attempt {
	res := one.res
	all := []attempt{}
	if res.List != nil {
		for _, tab := range append([]string{""}, tabs...) {
			all = append(all, attempt{"the list " + tab, func(ctx context.Context, tx sdk.Tx) (any, error) {
				return res.List(ctx, tx, sdk.ListQuery{Tab: tab, Filters: map[string][]string{"status": {}}})
			}})
		}
		all = append(all, attempt{"the search", func(ctx context.Context, tx sdk.Tx) (any, error) {
			return res.List(ctx, tx, sdk.ListQuery{Search: marker, Filters: map[string][]string{"status": {}}})
		}})
	}
	for _, side := range res.Lists {
		for _, tab := range append([]string{""}, tabs...) {
			all = append(all, attempt{"the list " + side.Name + " " + tab, func(ctx context.Context, tx sdk.Tx) (any, error) {
				return res.List(ctx, tx, sdk.ListQuery{List: side.Name, Tab: tab, Filters: map[string][]string{"status": {}}})
			}})
		}
		if res.Matching != nil {
			all = append(all, attempt{"Matching of " + side.Name, func(ctx context.Context, tx sdk.Tx) (any, error) {
				return res.Matching(ctx, tx, sdk.ListQuery{List: side.Name, Filters: map[string][]string{"status": {}}}, 100)
			}})
		}
	}
	if res.Search != nil {
		all = append(all, attempt{searchName, func(ctx context.Context, tx sdk.Tx) (any, error) {
			return res.Search(ctx, tx, sdk.SearchQuery{Text: marker, Limit: 100})
		}})
	}
	if res.SearchTexts != nil {
		all = append(all, attempt{textsName, func(ctx context.Context, tx sdk.Tx) (any, error) {
			return res.SearchTexts(ctx, tx, sdk.SearchQuery{Text: marker, Limit: 100})
		}})
	}
	if res.Board != nil {
		for _, view := range sdk.Views {
			all = append(all, attempt{"the view " + string(view), func(ctx context.Context, tx sdk.Tx) (any, error) {
				return res.Board(ctx, tx, sdk.ListQuery{View: view, From: "2000-01-01", To: "2100-01-01", Filters: map[string][]string{"status": {}}})
			}})
		}
	}
	if res.Matching != nil {
		all = append(all, attempt{"Matching", func(ctx context.Context, tx sdk.Tx) (any, error) {
			return res.Matching(ctx, tx, sdk.ListQuery{Filters: map[string][]string{"status": {}}}, 100)
		}})
	}
	if res.OfClient {
		all = append(all, within(res, "client", l.client)...)
	}
	if res.OfPerson {
		all = append(all, within(res, "person", l.owner.membership)...)
	}
	if res.Files != nil {
		all = append(all, filesOf(res, l.client)...)
	}
	if res.Briefs != nil {
		all = append(all, attempt{"Briefs", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Briefs(ctx, tx, []string{id}) }})
	}
	if res.Review != nil {
		all = append(all, attempt{"Review.Of", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Review.Of(ctx, tx, []string{id}) }},
			attempt{"Review.Waiting", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Review.Waiting(ctx, tx) }})
		if res.Review.Client != nil {
			all = append(all, attempt{"Review.Client.Read", func(ctx context.Context, tx sdk.Tx) (any, error) {
				return res.Review.Client.Read(ctx, tx, []string{id})
			}})
		}
	}
	if res.Day != nil {
		all = append(all, attempt{"Day", func(ctx context.Context, tx sdk.Tx) (any, error) {
			today, err := tx.Today(ctx)
			if err != nil {
				return nil, err
			}

			return res.Day(ctx, tx, sdk.DayQuery{Today: today, Deadlines: []string{today}})
		}})
	}
	if res.Timed != nil {
		all = append(all, attempt{"Timed.Find", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Timed.Find(ctx, tx, []string{id}) }},
			attempt{"Timed.Search", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Timed.Search(ctx, tx, "", 100) }})
	}
	for _, action := range res.Bulk {
		if action.Fields != nil {
			all = append(all, attempt{"the fields of the change to many " + action.Name, func(ctx context.Context, tx sdk.Tx) (any, error) { return action.Fields(ctx, tx, []string{id}) }})
		}
		if action.Look != nil {
			all = append(all, attempt{"what the change to many " + action.Name + " would do", func(ctx context.Context, tx sdk.Tx) (any, error) {
				return action.Look(ctx, tx, []string{id}, sdk.Values{})
			}})
		}
	}
	if res.Overview != nil {
		all = append(all, attempt{"Overview", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Overview.Read(ctx, tx, sdk.SumsQuery{}) }})
	}
	if res.Reports != nil {
		for _, mode := range res.Reports.Modes {
			for _, view := range mode.Views {
				all = append(all, attempt{"Reports " + mode.Name + " " + view.Name, func(ctx context.Context, tx sdk.Tx) (any, error) { return view.Read(ctx, tx, sdk.SumsQuery{}) }})
			}
		}
		if file := res.Reports.File; file != nil {
			all = append(all, attempt{"Reports file", func(ctx context.Context, tx sdk.Tx) (any, error) {
				if !res.Reports.Sees(tx) {
					return nil, sdk.ErrNotFound
				}
				items := []string{}
				for _, one := range file.Items {
					items = append(items, one.Name)
				}
				look, err := file.Look(ctx, tx, sdk.SumsQuery{})
				if err != nil {
					return nil, err
				}
				name, sheets, err := file.Read(ctx, tx, sdk.SumsQuery{}, items)

				return []any{look, name, sheets}, err
			}})
		}
		// The ID of these is a month. The one before this is over, whatever the day is.
		for _, ask := range res.Reports.Asks {
			all = append(all, attempt{"Reports ask " + ask.Name, func(ctx context.Context, tx sdk.Tx) (any, error) {
				today, err := tx.Today(ctx)
				if err != nil {
					return nil, err
				}

				return ask.Form(ctx, tx, sdk.AddMonths(today[:len("2006-01")]+"-01", -1, 0))
			}})
		}
	}
	if res.Statement != nil {
		all = append(all, attempt{"Statement.Past", func(ctx context.Context, tx sdk.Tx) (any, error) {
			if !res.Statement.Sees(tx) {
				return nil, sdk.ErrNotFound
			}

			return res.Statement.Past(ctx, tx)
		}})
	}
	if res.Ready != nil {
		all = append(all, attempt{"Ready.Look", func(ctx context.Context, tx sdk.Tx) (any, error) {
			if !res.Ready.Sees(tx) {
				return nil, nil
			}

			return res.Ready.Look(ctx, tx, "")
		}})
	}
	if res.Bills != nil {
		all = append(all, attempt{"Bills.Due", func(ctx context.Context, tx sdk.Tx) (any, error) {
			if !res.Bills.Sees(tx) {
				return nil, nil
			}

			return res.Bills.Due(ctx, tx, "2000-01-01", "2099-12-31")
		}})
	}
	if res.Works != nil {
		all = append(all, attempt{"Works.OfClient", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Works.OfClient(ctx, tx, l.client) }},
			attempt{"Works.States", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Works.States(ctx, tx, []string{id}) }})
	}
	if res.ExportMany != nil {
		all = append(all, attempt{"ExportMany", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.ExportMany(ctx, tx, []string{id}, false) }})
	}

	return all
}

// within are the lists on the page of a client, or of a person of the team: owner says which, as in ListQuery.With.
func within(res *modules.Resource, owner, id string) []attempt {
	query := func() sdk.ListQuery {
		return sdk.ListQuery{With: map[string]string{owner: id}, Filters: map[string][]string{"status": {}}}
	}
	all := []attempt{{"the list of a " + owner, func(ctx context.Context, tx sdk.Tx) (any, error) { return res.List(ctx, tx, query()) }}}
	if res.Matching != nil {
		all = append(all, attempt{"Matching of a " + owner, func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Matching(ctx, tx, query(), 100) }})
	}
	if res.Board != nil {
		all = append(all, attempt{"the board of a " + owner, func(ctx context.Context, tx sdk.Tx) (any, error) {
			board := query()
			board.View = sdk.Views[0]

			return res.Board(ctx, tx, board)
		}})
	}

	return all
}

// filesOf are the records whose files the page of a client shows.
func filesOf(res *modules.Resource, client string) (all []attempt) {
	if res.Files.OfClient != nil {
		all = append(all, attempt{"Files.OfClient", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Files.OfClient(ctx, tx, client) }})
	}

	return all
}

// keepsFiles reports that a person may add files to a record.
func (l *lab) keepsFiles(t *testing.T, who modules.Who, one record) (keeps bool) {
	t.Helper()
	_, err := l.answer(t, who, one.res, attempt{"Files.Keeps", func(ctx context.Context, tx sdk.Tx) (any, error) {
		ids, err := one.res.Files.Keeps(ctx, tx, []string{one.id})
		keeps = slices.Contains(ids, one.id)

		return ids, err
	}})

	return keeps && err == nil
}

// copiesInForm reports that a copy starts in the form, and not at once.
func copiesInForm(res *modules.Resource) bool {
	return res.Copy == nil && !res.Inline && res.Inside == "" && res.Gathers == nil
}

// partsOf are the parts of an export that the module writes itself.
func partsOf(res *modules.Resource) (parts []string) {
	for _, part := range res.Exports {
		if part.Value != sdk.CustomFieldsName {
			parts = append(parts, part.Value)
		}
	}

	return parts
}

// reads open one record.
func (l *lab) reads(one record, id string) []attempt {
	res := one.res
	all := []attempt{
		{"Show", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Show(ctx, tx, id, "") }},
	}
	if res.Form != nil {
		all = append(all, attempt{"the form to change it", func(ctx context.Context, tx sdk.Tx) (any, error) {
			return res.Form(ctx, tx, sdk.Target{Operation: sdk.Edit, ID: id})
		}})
	}
	if copiesInForm(res) {
		all = append(all, attempt{"the form to copy it", func(ctx context.Context, tx sdk.Tx) (any, error) {
			return res.Form(ctx, tx, sdk.Target{Operation: sdk.Copy, ID: id})
		}})
	}
	parts := partsOf(res)
	if res.Export != nil {
		all = append(all, attempt{"Export", func(ctx context.Context, tx sdk.Tx) (any, error) {
			name, tables, err := res.Export(ctx, tx, id, parts)

			return []any{name, tables}, err
		}})
	}
	if res.Document != nil {
		all = append(all, attempt{"Document", func(ctx context.Context, tx sdk.Tx) (any, error) {
			name, doc, err := res.Document(ctx, tx, id, parts)

			return []any{name, doc}, err
		}})
	}
	if res.Paying != nil {
		all = append(all, attempt{"Paying", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Paying.Page(ctx, tx, id) }})
	}
	if res.ForClient != nil {
		all = append(all, attempt{"ForClient", func(ctx context.Context, tx sdk.Tx) (any, error) {
			name, doc, err := res.ForClient(ctx, tx, id)

			return []any{name, doc}, err
		}})
	}
	if res.Look != nil {
		all = append(all, attempt{"what the form would do", func(ctx context.Context, tx sdk.Tx) (any, error) {
			return res.Look(ctx, tx, sdk.Target{Operation: sdk.Edit, ID: id}, maps.Clone(one.values))
		}})
	}
	if res.Paper != nil {
		all = append(all, attempt{paperName, func(ctx context.Context, tx sdk.Tx) (any, error) { return modules.PaperOf(ctx, tx, res, id) }})
		if signing := res.Paper.Signing; signing != nil {
			all = append(all, attempt{"what people sign", func(ctx context.Context, tx sdk.Tx) (any, error) {
				_, file, err := modules.SignedPaper(ctx, tx, res, id, 0)

				return file, err
			}}, attempt{"the steps of the signature", func(ctx context.Context, tx sdk.Tx) (any, error) { return signing.Steps(ctx, tx, id) }},
				attempt{"the lock of the signature", func(ctx context.Context, tx sdk.Tx) (any, error) { return nil, signing.Lock(ctx, tx, id) }})
		}
	}

	return all
}

// changes are the ways to change one record that every module has.
func (l *lab) changes(one record, id string) []attempt {
	res := one.res
	if res.Save == nil {
		return nil
	}
	all := []attempt{{"Save", func(ctx context.Context, tx sdk.Tx) (any, error) {
		return res.Save(ctx, tx, sdk.Target{Operation: sdk.Edit, ID: id}, maps.Clone(one.values))
	}}}
	if res.SetStatus != nil {
		all = append(all, attempt{"SetStatus", func(ctx context.Context, tx sdk.Tx) (any, error) {
			statuses, err := res.StatusesIn(ctx, tx)
			if err != nil {
				return nil, err
			}

			return res.SetStatus(ctx, tx, id, statuses[len(statuses)-1].Value, "")
		}})
	}

	return all
}

// questions are what a person may ask before a change.
func questions(one record, id string) (all []attempt) {
	for _, ask := range one.res.Asks {
		all = append(all, attempt{"the question " + ask.Name, func(ctx context.Context, tx sdk.Tx) (any, error) { return ask.Form(ctx, tx, id) }})
		if ask.Look != nil {
			all = append(all, attempt{"what the answers to " + ask.Name + " would do", func(ctx context.Context, tx sdk.Tx) (any, error) {
				return ask.Look(ctx, tx, id, maps.Clone(one.answers[ask.Name]))
			}})
		}
	}

	return all
}

// others are the rest of what a person may ask for by the ID of a record.
func (l *lab) others(one record, id string) []attempt {
	res := one.res
	all := []attempt{}
	if res.Copy != nil {
		all = append(all, attempt{"Copy", func(ctx context.Context, tx sdk.Tx) (any, error) { return res.Copy(ctx, tx, id) }})
	} else if copiesInForm(res) {
		all = append(all, attempt{"saving a copy", func(ctx context.Context, tx sdk.Tx) (any, error) {
			return res.Save(ctx, tx, sdk.Target{Operation: sdk.Copy, ID: id}, maps.Clone(one.values))
		}})
	}
	if res.Review != nil {
		all = append(all, attempt{"Review.Moved", func(ctx context.Context, tx sdk.Tx) (any, error) {
			return nil, res.Review.Moved(ctx, tx, id, sdk.ReviewState{State: sdk.ReviewApproved, Version: 1, Decided: true})
		}})
	}
	for _, ask := range res.Asks {
		if ask.Run != nil {
			all = append(all, attempt{"the answers to " + ask.Name, func(ctx context.Context, tx sdk.Tx) (any, error) {
				return ask.Run(ctx, tx, id, maps.Clone(one.answers[ask.Name]))
			}})
		}
	}
	if res.Delete != nil {
		all = append(all, attempt{"Delete", func(ctx context.Context, tx sdk.Tx) (any, error) {
			title, code, err := res.Delete.Run(ctx, tx, id)

			return []string{title, code}, err
		}})
	}

	return all
}

// actions may refuse the empty values before they look for the record, so all that matters is that they answer
// the same as for a record that does not exist.
func (l *lab) actions(one record, id string) []attempt {
	all := []attempt{}
	for _, action := range one.res.Actions {
		all = append(all, attempt{"the action " + action.Name, func(ctx context.Context, tx sdk.Tx) (any, error) {
			return nil, action.Run(ctx, tx, id, sdk.Values{})
		}})
	}
	for _, action := range one.res.Bulk {
		all = append(all, attempt{"the change to many " + action.Name, func(ctx context.Context, tx sdk.Tx) (any, error) {
			return action.Each(ctx, tx, id, sdk.Values{})
		}})
	}
	if one.res.Wholes != nil {
		all = append(all, attempt{"Wholes", func(ctx context.Context, tx sdk.Tx) (any, error) { return one.res.Wholes(ctx, tx, id, "") }})
	}

	return all
}

// errKept takes back what an attempt changed, and reports that it would have changed it.
var errKept = errors.New("the change worked")

// answer runs an attempt as someone and returns what they would read. Nothing of it stays.
func (l *lab) answer(t *testing.T, who modules.Who, res *modules.Resource, one attempt) (text string, err error) {
	t.Helper()
	var result any
	err = l.registry.Change(t.Context(), l.app, who, res, "", "certify", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (id string, err error) {
		defer func() {
			if panicked := recover(); panicked != nil {
				err = fmt.Errorf("panic: %v", panicked)
			}
		}()
		if result, err = one.run(ctx, tx); err != nil {
			return "", err
		}

		return "", errKept
	})
	if errors.Is(err, errKept) {
		err = nil
	}
	raw, wrong := json.Marshal(result)
	if wrong != nil {
		t.Fatalf("%s: %v", one.name, wrong)
	}

	return string(raw), err
}

// ownerFinds proves that the records exist for who should see them, without which the other gates would prove
// nothing, and that what the screens receive is of the catalogs and of the Core.
func (l *lab) ownerFinds(t *testing.T, found problems, owner modules.Who, one record) {
	t.Helper()
	if one.res.List != nil && !l.ownerLists(t, found, owner, one) {
		return
	}
	// A client and a person without records, so whatever comes is of someone else.
	var others []attempt
	if one.res.OfClient {
		others = append(others, within(one.res, "client", sdk.NewID())...)
	}
	if one.res.OfPerson {
		others = append(others, within(one.res, "person", l.colleague.membership)...)
	}
	if one.res.Files != nil {
		others = append(others, filesOf(one.res, sdk.NewID())...)
		// The files of a record with a review enter only through its versions.
		if one.res.Review == nil && !l.keepsFiles(t, owner, one) {
			found.add(contract, "%s: Files.Keeps leaves out a record of who may change it", one.res.Kind)
		}
	}
	for _, try := range others {
		text, err := l.answer(t, owner, one.res, try)
		switch {
		case err != nil:
			found.add(contract, "%s: %s fails: %v", one.res.Kind, try.name, err)
		case strings.Contains(text, one.id):
			found.add(contract, "%s: %s shows the records of another one", one.res.Kind, try.name)
		}
	}
	for _, try := range l.lists(one, one.id, nil) {
		if try.name != searchName && try.name != textsName {
			continue
		}
		text, err := l.answer(t, owner, one.res, try)
		switch {
		case err != nil:
			found.add(contract, "%s: %s fails: %v", one.res.Kind, try.name, err)
		case !strings.Contains(text, one.id):
			found.add(contract, "%s: %s does not find a new record", one.res.Kind, try.name)
		default:
			l.checkScreen(found, one.res.Kind+": "+try.name, text)
		}
	}
	for _, try := range slices.Concat(l.reads(one, one.id), l.changes(one, one.id)) {
		text, err := l.answer(t, owner, one.res, try)
		if err != nil {
			found.add(contract, "%s: %s fails for who sees everything: %v", one.res.Kind, try.name, err)
		} else if try.name == "Show" || strings.HasPrefix(try.name, "the form") || try.name == paperName {
			l.checkScreen(found, one.res.Kind+": "+try.name, text)
		}
		if try.name == paperName && err == nil {
			l.checkPaper(found, one.res.Kind, text)
		}
	}
}

// ownerLists proves that a list has the record.
func (l *lab) ownerLists(t *testing.T, found problems, owner modules.Who, one record) bool {
	t.Helper()
	page, err := l.answer(t, owner, one.res, l.lists(one, one.id, nil)[0])
	if err != nil {
		found.add(contract, "%s: the list fails: %v", one.res.Kind, err)

		return false
	}
	l.checkScreen(found, one.res.Kind+": the list", page)
	listed := strings.Contains(page, one.id)
	for _, tab := range tabsOf(page) {
		page, err := l.answer(t, owner, one.res, attempt{"", func(ctx context.Context, tx sdk.Tx) (any, error) {
			return one.res.List(ctx, tx, sdk.ListQuery{Tab: tab, Filters: map[string][]string{"status": {}}})
		}})
		if err != nil {
			found.add(contract, "%s: the list %s fails: %v", one.res.Kind, tab, err)
		}
		listed = listed || strings.Contains(page, one.id)
	}
	if !listed {
		found.add(contract, "%s: no list shows a new record to who created it and sees everything", one.res.Kind)
	}

	return true
}

// checkPaper looks at the fields that a text may use.
func (l *lab) checkPaper(found problems, kind, page string) {
	var paper struct {
		State  string           `json:"state"`
		Fields []sdk.PaperField `json:"fields"`
	}
	_ = json.Unmarshal([]byte(page), &paper) // It has just been written.
	names := map[string]bool{}
	for _, field := range paper.Fields {
		if names[field.Name] {
			found.add(contract, "%s: the text has two fields %q", kind, field.Name)
		}
		names[field.Name] = true
		if len(sdk.PaperFields(`<span data-field="`+field.Name+`"></span>`)) == 0 {
			found.add(contract, "%s: a text cannot keep the field %q", kind, field.Name)
		}
		for _, key := range []string{field.Group, field.Of, field.Unused, paper.State} {
			if key != "" && !l.registry.Texts().Has(key) {
				found.add(texts, "%s: the text shows %q as the key of a text, and there is none", kind, key)
			}
		}
	}
}

func tabsOf(list string) (names []string) {
	var page struct{ Tabs []sdk.Tab }
	_ = json.Unmarshal([]byte(list), &page) // It has just been written.
	for _, tab := range page.Tabs {
		names = append(names, tab.Name)
	}

	return names
}

var tones = []string{string(sdk.ToneNeutral), string(sdk.TonePositive), string(sdk.ToneWarning), string(sdk.ToneDanger), string(sdk.TonePortal)}

// checkScreen looks at what a page receives: each label is a key that exists, and each icon and tone is one that
// the Core draws. keys are more names of what is the key of a text.
func (l *lab) checkScreen(found problems, where, page string, keys ...string) {
	var tree any
	_ = json.Unmarshal([]byte(page), &tree)
	var visit func(any)
	visit = func(node any) {
		switch node := node.(type) {
		case []any:
			for _, one := range node {
				visit(one)
			}
		case map[string]any:
			for name, value := range node {
				text, ok := value.(string)
				if !ok || text == "" {
					visit(value)

					continue
				}
				if slices.Contains(keys, name) && !l.registry.Texts().Has(text) {
					found.add(texts, "%s says %q as the key of a text, and there is none", where, text)
				}
				switch name {
				case "label", "hint", "empty", "section":
					if !l.registry.Texts().Has(text) {
						found.add(texts, "%s shows %q as the key of a text, and there is none", where, text)
					}
				case "icon":
					if !slices.Contains(sdk.Icons, sdk.Icon(text)) {
						found.add(design, "%s has the icon %q, which the Core does not draw", where, text)
					}
				case "tone":
					if !slices.Contains(tones, text) {
						found.add(design, "%s has the tone %q, which the Core does not have", where, text)
					}
				}
			}
		}
	}
	visit(tree)
}

// strangersDoNot looks for a record as everyone who must not know that it exists.
func (l *lab) strangersDoNot(t *testing.T, found problems, one record) {
	t.Helper()
	var tabs []string
	if one.res.List != nil {
		page, _ := l.answer(t, l.who(l.mine, l.owner, sdk.DataScopeAll, nil), one.res, l.lists(one, one.id, nil)[0])
		tabs = tabsOf(page)
	}
	asClient := func(p *auth.Principal) {
		p.ActorType, p.ActorScope, p.PartyID = sdk.ActorClientUser, "portal", l.client
	}
	asGuest := func(p *auth.Principal) {
		p.ActorType, p.ActorScope, p.PartyID, p.UserID, p.MembershipID = sdk.ActorGuestToken, "portal", l.client, "", ""
	}
	for _, stranger := range []struct {
		gate gate
		name string
		who  modules.Who
	}{
		{isolation, "the owner of another agency", l.who(l.theirs, l.rival, sdk.DataScopeAll, nil)},
		{isolation, "a colleague with the scope assigned_accounts", l.who(l.mine, l.colleague, sdk.DataScopeAssignedAccounts, nil)},
		{isolation, "a colleague with the scope assigned_records", l.who(l.mine, l.colleague, sdk.DataScopeAssignedRecords, nil)},
		{isolation, "a colleague with the scope own_only", l.who(l.mine, l.colleague, sdk.DataScopeOwnOnly, nil)},
		{isolation, "a colleague without a scope", l.who(l.mine, l.colleague, "", nil)},
		{portal, "someone of the client", l.who(l.mine, l.visitor, sdk.DataScopeOwnOnly, asClient)},
		{portal, "a guest", l.who(l.mine, l.visitor, "", asGuest)},
	} {
		kind := one.res.Kind + ": " + stranger.name
		for _, relation := range l.relations(t) {
			context := stranger.who.Principal.ToTenantContext()
			if context.ActorType == sdk.ActorGuestToken {
				context.GuestModuleID, context.GuestResourceID = l.manifest.ID, sdk.NewID()
			}
			if n := l.seen(t, context, relation, one.id); n > 0 {
				found.add(stranger.gate, "%s reads %s of a record that is not theirs", kind, relation)
			}
		}
		for _, try := range l.lists(one, one.id, tabs) {
			if text, _ := l.answer(t, stranger.who, one.res, try); strings.Contains(text, one.id) || strings.Contains(text, marker) {
				found.add(stranger.gate, "%s finds the record in %s", kind, try.name)
			}
		}

		missing := sdk.NewID()
		must := slices.Concat(l.reads(one, one.id), l.changes(one, one.id), l.others(one, one.id), questions(one, one.id))
		same := slices.Concat(l.reads(one, missing), l.changes(one, missing), l.others(one, missing), questions(one, missing), l.actions(one, missing))
		for i, try := range slices.Concat(must, l.actions(one, one.id)) {
			text, err := l.answer(t, stranger.who, one.res, try)
			nothing, none := l.answer(t, stranger.who, one.res, same[i])
			switch {
			case i < len(must) && err == nil:
				found.add(stranger.gate, "%s: %s works on a record that is not theirs", kind, try.name)
			case i < len(must) && !hidden(err):
				found.add(stranger.gate, "%s: %s answers %q in place of sdk.ErrNotFound", kind, try.name, err)
			case strings.Contains(text, marker):
				found.add(stranger.gate, "%s: %s says the name of a record that is not theirs", kind, try.name)
			case plain(text, err, one.id) != plain(nothing, none, missing):
				found.add(stranger.gate, "%s: %s tells a record that is hidden (%v) from one that does not exist (%v)", kind, try.name, err, none)
			}
		}
	}
}

// hidden reports that the person gets the page of what does not exist.
func hidden(err error) bool {
	return errors.Is(err, sdk.ErrNotFound) || errors.Is(err, sdk.ErrOutOfScope)
}

// plain is an answer without the ID that was asked for.
func plain(text string, err error, id string) string {
	if hidden(err) {
		return "hidden"
	}
	if err != nil {
		text = err.Error()
	}

	return strings.ReplaceAll(text, id, "")
}

func (l *lab) changesNothing(t *testing.T, found problems, g gate, name string, who modules.Who, one record, attempts []attempt) {
	t.Helper()
	for _, try := range attempts {
		if _, err := l.answer(t, who, one.res, try); err == nil {
			found.add(g, "%s: %s works for %s", one.res.Kind, try.name, name)
		}
	}
}

// previewChangesNothing tries to change a record in a Portal Preview, through the module and in its tables.
func (l *lab) previewChangesNothing(t *testing.T, found problems, one record) {
	t.Helper()
	who := l.who(l.mine, l.owner, sdk.DataScopeAll, func(p *auth.Principal) { p.IsPreview = true })
	l.changesNothing(t, found, portal, "a Portal Preview", who, one, append(l.changes(one, one.id), l.others(one, one.id)...))

	for _, table := range l.tables(t, `n.nspname = $1`) {
		for _, statement := range []string{`UPDATE ` + table + ` SET tenant_id = tenant_id`, `DELETE FROM ` + table} {
			var changed int64
			_ = rls.WithTenantTx(sdk.WithTenantContext(t.Context(), who.Principal.ToTenantContext()), l.app, nil, func(ctx context.Context, tx *sql.Tx) error {
				result, err := tx.ExecContext(ctx, statement)
				if err != nil {
					return err // The database refused it.
				}
				changed, _ = result.RowsAffected()

				return errKept
			})
			if changed > 0 {
				found.add(portal, "a Portal Preview changes %s", table)
			}
		}
	}
}
