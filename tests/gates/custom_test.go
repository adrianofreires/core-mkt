package gates_test

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// customValue is what a custom field of every record of the lab says. With the marker, whoever must not find the
// record must not find it here either.
const customValue = marker + " extra"

// withoutFields are the lists of the Core that are not registers, and why. Whatever someone registers has custom
// fields (EM-81), so a new line here needs a reason.
var withoutFields = map[string]string{
	"core.hours":           "a report of what the timer and the tasks already have",
	"finance.client_money": "what the entries of each client add up to",
	"contracts.addendum":   "a change to a contract, which has the fields",
}

func TestEveryRegisterHasCustomFields(t *testing.T) {
	registry, err := modules.New(bootstrap.Modules())
	if err != nil {
		t.Fatal(err)
	}
	for _, res := range registry.Resources() {
		if _, known := withoutFields[res.ListKey()]; res.Customs() == known {
			t.Errorf("%s: has custom fields: %v, and is in withoutFields: %v", res.ListKey(), res.Customs(), known)
		}
	}
}

// customize gives a record a custom field, as the settings and its form do, and looks for it everywhere that the
// module takes part in: the filters and the files. The Core does the rest on its own.
func (l *lab) customize(t *testing.T, found problems, owner modules.Who, one *record) {
	t.Helper()
	res := one.res
	var field custom.Field
	change := func(fn func(context.Context, sdk.Tx) (string, error)) error {
		return l.registry.Change(t.Context(), l.app, owner, res, "", "certify", &modules.Outcome{}, fn)
	}
	if err := change(func(ctx context.Context, tx sdk.Tx) (_ string, err error) {
		field, err = modules.SaveField(ctx, tx, res, custom.Field{Name: "Certified " + res.Kind, Kind: custom.Text, Width: 12, InList: true}, "")

		return "", err
	}); err != nil {
		found.add(contract, "%s: it cannot have custom fields: %v", res.Kind, err)

		return
	}
	values := maps.Clone(one.values)
	values[field.Input()] = []string{customValue}
	if err := change(func(ctx context.Context, tx sdk.Tx) (string, error) {
		return res.Save(ctx, tx, sdk.Target{Operation: sdk.Edit, ID: one.id}, values)
	}); err != nil {
		found.add(contract, "%s: a custom field cannot be saved: %v", res.Kind, err)

		return
	}
	one.values = values

	for _, try := range l.filtered(*one) {
		passes, err := l.answer(t, owner, res, try(map[string][]string{"status": {}, field.Input(): {custom.Contains + "extra"}}))
		if err != nil {
			found.add(contract, "%s: %s fails with a custom field: %v", res.Kind, try(nil).name, err)

			continue
		}
		everything, _ := l.answer(t, owner, res, try(map[string][]string{"status": {}}))
		if strings.Contains(everything, one.id) && !strings.Contains(passes, one.id) {
			found.add(contract, "%s: %s loses a record that passes the filter of a custom field", res.Kind, try(nil).name)
		}
		for _, other := range []string{custom.Contains + "something else", custom.None} {
			if left, _ := l.answer(t, owner, res, try(map[string][]string{"status": {}, field.Input(): {other}})); strings.Contains(left, one.id) {
				found.add(contract, "%s: %s ignores the filter of a custom field: it has to call sdk.Where.Narrow", res.Kind, try(nil).name)
			}
		}
	}
	for _, try := range l.files(*one) {
		if text, err := l.answer(t, owner, res, try); err != nil {
			found.add(contract, "%s: %s fails with a custom field: %v", res.Kind, try.name, err)
		} else if !strings.Contains(text, customValue) {
			found.add(contract, "%s: %s leaves out the custom fields: its table needs sdk.Table.IDs, and its document sdk.DocumentPart.ID", res.Kind, try.name)
		}
	}
}

// filtered are the ways to choose records with filters.
func (l *lab) filtered(one record) (all []func(map[string][]string) attempt) {
	res := one.res
	add := func(name string, run func(context.Context, sdk.Tx, map[string][]string) (any, error)) {
		all = append(all, func(filters map[string][]string) attempt {
			return attempt{name, func(ctx context.Context, tx sdk.Tx) (any, error) { return run(ctx, tx, filters) }}
		})
	}
	add("List", func(ctx context.Context, tx sdk.Tx, filters map[string][]string) (any, error) {
		return res.List(ctx, tx, sdk.ListQuery{Filters: filters})
	})
	if res.Matching != nil {
		add("Matching", func(ctx context.Context, tx sdk.Tx, filters map[string][]string) (any, error) {
			return res.Matching(ctx, tx, sdk.ListQuery{Filters: filters}, 100)
		})
	}
	if res.Board != nil {
		for _, view := range sdk.Views {
			add("Board as "+string(view), func(ctx context.Context, tx sdk.Tx, filters map[string][]string) (any, error) {
				return res.Board(ctx, tx, sdk.ListQuery{View: view, From: "2000-01-01", To: "2100-01-01", Filters: filters})
			})
		}
	}

	return all
}

// files are the exports of a record, with the custom fields.
func (l *lab) files(one record) (all []attempt) {
	res := one.res
	if res.ExportMany != nil {
		for name, paper := range map[string]bool{"ExportMany as a file": false, "ExportMany on paper": true} {
			all = append(all, attempt{name, func(ctx context.Context, tx sdk.Tx) (any, error) {
				out, err := res.ExportMany(ctx, tx, []string{one.id}, paper)
				if err != nil {
					return nil, err
				}

				return out, modules.ExportCustom(ctx, tx, res, out)
			}})
		}
	}
	if res.Export != nil {
		all = append(all, attempt{"Export", func(ctx context.Context, tx sdk.Tx) (any, error) {
			out := &sdk.Exported{}
			var err error
			if _, out.Tables, err = res.Export(ctx, tx, one.id, partsOf(res)); err != nil {
				return nil, err
			}

			return out, modules.ExportCustomOf(ctx, tx, res, one.id, out)
		}})
	}

	return all
}
