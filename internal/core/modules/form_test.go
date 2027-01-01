package modules

import (
	"reflect"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

func TestAModuleReceivesOnlyWhatItsFieldsAllow(t *testing.T) {
	fields := []sdk.Field{
		{Name: "name", Kind: sdk.FieldText, Required: true, Max: 5},
		{Name: "client", Kind: sdk.FieldSelect, Options: []sdk.Option{{Value: ""}, {Value: "a"}}},
		{Name: "lead", Kind: sdk.FieldSelect, Options: []sdk.Option{{Value: "ana"}, {Value: "bia"}}},
		{Name: "day", Kind: sdk.FieldDate},
		{Name: "hours", Kind: sdk.FieldHours},
		{Name: "tags", Kind: sdk.FieldTags},
		{Name: "sum", Kind: sdk.FieldShown},
		{Name: "team", Kind: sdk.FieldPeople, Leader: "lead", Options: []sdk.Option{{Value: "ana"}, {Value: "bia"}, {Value: "caio"}}},
	}

	values, invalid := CheckForm(fields, map[string][]string{
		"name": {" Site "}, "client": {""}, "lead": {"bia"}, "day": {"2026-02-28"}, "hours": {"0.1"},
		"tags": {"Web", " ", "WEB", "Blog"}, "team": {"caio", "caio", "stranger"}, "tenant_id": {"other"}, "sum": {"9"},
	})
	want := sdk.Values{
		"name": {"Site"}, "client": nil, "lead": {"bia"}, "day": {"2026-02-28"}, "hours": {"6"},
		"tags": {"Web", "Blog"}, "team": {"bia", "caio"},
	}
	if len(invalid) != 0 || !reflect.DeepEqual(values, want) {
		t.Errorf("got %v, %v, want %v", values, invalid, want)
	}

	for field, test := range map[string]struct{ value, problem string }{
		"name":   {"longer", "core.form.too_long"},
		"client": {"b", "core.form.choose"},
		"lead":   {"", "core.form.choose"},
		"day":    {"2026-02-29", "core.form.date"},
		"hours":  {"Inf", "core.form.hours"},
		"tags":   {strings.Repeat("é", 31), "core.form.tag_too_long"},
	} {
		sent := map[string][]string{"name": {"Site"}, "lead": {"ana"}}
		sent[field] = []string{test.value}
		values, invalid := CheckForm(fields, sent)
		if len(invalid) != 1 || invalid[0].Field != field || invalid[0].Key != test.problem || values[field] != nil {
			t.Errorf("%s = %q: got %v, %v, want %s", field, test.value, values[field], invalid, test.problem)
		}
	}
}

func TestAFieldAboutADifferenceExistsOnlyOnItsSide(t *testing.T) {
	fields := []sdk.Field{
		{Name: "amount", Kind: sdk.FieldDecimal, Decimals: 2},
		{Name: "more", Kind: sdk.FieldText, When: "amount", Over: "100"},
		{Name: "less", Kind: sdk.FieldText, When: "amount", Under: "100"},
		{Name: "due", Kind: sdk.FieldText, When: "less", Is: []string{"part"}},
	}
	for amount, want := range map[string]string{"100.00": "amount", "100.5": "amount more", "9": "amount less due", "x": "", "": "amount"} {
		values, _ := CheckForm(fields, map[string][]string{"amount": {amount}, "more": {"a"}, "less": {"part"}, "due": {"b"}})
		got := []string{}
		for _, field := range fields {
			if values.Get(field.Name) != "" || field.Name == "amount" && amount == "" {
				got = append(got, field.Name)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q gives %v, want %s", amount, got, want)
		}
	}
}
