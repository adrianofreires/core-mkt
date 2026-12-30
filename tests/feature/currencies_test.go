package feature_test

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/internal/core/catalog"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/sdk"
)

func money(amount int64, currency string) sdk.Money {
	return sdk.Money{AmountMinor: amount, Currency: currency}
}

func (a *agencyTeam) usesOf(currency string) map[string]int64 {
	a.t.Helper()
	found := map[string]int64{}
	for _, use := range a.open(a.owner, agencyPath).Prop[[]currencies.Use]("uses") {
		if count := use.Counts[currency]; count > 0 {
			found[use.Text] = count
		}
	}

	return found
}

func TestTheCurrenciesOfTheAgency(t *testing.T) {
	a := newProjectTeam(t)
	a.charges("USD")
	save := func(main string, others ...string) map[string]string {
		details := a.open(a.owner, agencyPath).Prop[map[string]any]("details")
		details["currency"], details["currencies"] = main, others
		answer := a.sendFrom(a.owner, agencyPath, http.MethodPut, agencyPath, details)

		return answer.Prop[map[string]string]("errors")
	}
	if errors := save("USD", "EUR", "???"); errors["currencies"] == "" {
		t.Errorf("another one that does not exist gives %v", errors)
	}
	// The main one is never among the others, and none is there twice.
	if errors := save("BRL", "EUR", "BRL", "USD", "EUR"); len(errors) > 0 {
		t.Errorf("got %v", errors)
	}
	a.open(a.owner, "/app").AssertProp("agency.currency", "BRL").AssertProp("agency.currencies", []any{"BRL", "EUR", "USD"})

	// What uses each one is there before somebody takes it away, and stays after it.
	client := a.clientWith(a.owner, "Lisboa", url.Values{"currency": {"EUR"}})
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, map[string]any{"prices": []sdk.Money{money(900_00, "EUR"), money(5000_00, "BRL")}})
	a.newContract(client, "Social media", url.Values{"currency": {"EUR"}})
	if uses := a.usesOf("EUR"); len(uses) != 3 {
		t.Errorf("euros are in %v", uses)
	}
	a.charges("BRL")
	a.open(a.owner, client).AssertProp("client.currency", "EUR")
	if uses := a.usesOf("EUR"); len(uses) != 3 {
		t.Errorf("without euros in the agency, they are in %v", uses)
	}
	// The client keeps theirs in the form, and nobody else may choose it.
	a.put(a.owner, client, url.Values{"kind": {"organization"}, "name": {"Lisboa"}, "currency": {"EUR"}}).AssertProp("client.currency", "EUR")
	if a.post(a.owner, clientsPath, url.Values{"kind": {"organization"}, "name": {"Porto"}, "currency": {"EUR"}}).Prop[string]("errors.currency") == "" {
		t.Error("a new client takes a currency that the agency does not have")
	}
}

func TestAServiceHasAPriceInEachCurrency(t *testing.T) {
	a := newProjectTeam(t)
	a.charges("BRL", "EUR", "JPY")
	prices := func() []sdk.Money {
		return a.open(a.owner, servicesPath).Prop[[]catalog.Item]("services")[0].Prices
	}
	for name, wrong := range map[string][]sdk.Money{
		"one that the agency does not have": {money(1, "USD")}, "two in one currency": {money(1, "BRL"), money(2, "BRL")}, "a negative one": {money(-1, "EUR")},
	} {
		if a.saveServiceTo(a.owner, http.MethodPost, servicesPath, map[string]any{"prices": wrong}).Prop[string]("errors.prices") == "" {
			t.Errorf("the catalog takes %s", name)
		}
	}
	// The main one comes first, and a price of 0 is none.
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, map[string]any{"prices": []sdk.Money{money(900_00, "EUR"), money(0, "JPY"), money(5000_00, "BRL")}})
	if got := prices(); !slices.Equal(got, []sdk.Money{money(5000_00, "BRL"), money(900_00, "EUR")}) {
		t.Errorf("the prices are %v", got)
	}
	// One whose currency left stays when somebody changes something else.
	a.charges("BRL")
	id := a.open(a.owner, servicesPath).Prop[[]catalog.Item]("services")[0].ID
	a.saveServiceTo(a.owner, http.MethodPut, servicesPath+"/"+id, map[string]any{"includes": "Reports", "prices": []sdk.Money{money(5000_00, "BRL"), money(950_00, "EUR")}})
	if got := prices(); !slices.Equal(got, []sdk.Money{money(5000_00, "BRL"), money(950_00, "EUR")}) {
		t.Errorf("the prices are %v", got)
	}
}

func TestAContractHasOneCurrency(t *testing.T) {
	a := newProjectTeam(t)
	a.charges("BRL")
	currency := func(path string) sdk.Field {
		t.Helper()
		fields := a.open(a.owner, path).AssertInertia("RecordForm").Prop[[]sdk.Field]("fields")

		return fields[slices.IndexFunc(fields, func(field sdk.Field) bool { return field.Name == "currency" })]
	}
	// Whoever charges in only one is never asked.
	if got := currency(contractsPath + "/new"); got.Kind != sdk.FieldHidden || got.Value[0] != "BRL" {
		t.Errorf("with one currency the form has %+v", got)
	}
	a.charges("BRL", "EUR")
	lisbon, rio := a.clientWith(a.owner, "Lisboa", url.Values{"currency": {"EUR"}}), a.newClient(a.owner, "Rio")
	for path, want := range map[string]string{
		"/new": "BRL", "/new?client=" + idIn(lisbon): "EUR", "/new?client=" + idIn(rio): "BRL", "/new?currency=EUR&client=" + idIn(rio): "EUR", "/new?currency=XXX": "BRL",
	} {
		if got := currency(contractsPath + path); got.Kind != sdk.FieldSelect || got.Value[0] != want {
			t.Errorf("%s starts with %+v, want %s", path, got, want)
		}
	}
	contract := a.newContract(lisbon, "Social media", url.Values{"currency": {"EUR"}})
	a.charges("BRL")
	if got := currency(contract + "/edit"); got.Value[0] != "EUR" {
		t.Errorf("the contract is now in %v", got.Value)
	}
	a.open(a.owner, contract).AssertProp("record.facts.1.cell.worth.0.currency", "EUR")
}

// An amount in a custom field says its currency in each record, and each currency is another filter.
func TestAFieldOfMoneyInManyCurrencies(t *testing.T) {
	a := newProjectTeam(t)
	a.charges("USD", "EUR", "JPY")
	field := a.newField("core.client", "Verba", custom.Money, func(f *custom.Field) { f.InList = true })
	id := func(name, value string) string {
		t.Helper()

		return a.customer(a.owner, name, map[string][]string{field.Input(): {value}}).AssertInertia("Client").Prop[string]("client.id")
	}
	dollar, euro, yen := id("Dólar", "1500.50 USD"), id("Euro", "1500.50 EUR"), id("Iene", "1500 JPY")
	for _, wrong := range []string{"1500.50", "1500 BRL", "1500.5 JPY", "USD", "x EUR"} {
		if a.customer(a.owner, "Errado", map[string][]string{field.Input(): {wrong}}).Prop[map[string]string]("errors")[field.Input()] == "" {
			t.Errorf("the field takes %q", wrong)
		}
	}
	for filter, want := range map[string][]string{
		"1000..2000":           {"Dólar"}, // From before there were many.
		"1000..2000 USD":       {"Dólar"},
		"1000..2000 EUR":       {"Euro"},
		"1000..2000 JPY":       {"Iene"},
		"..1000 EUR":           {},
		"1000..2000 BRL":       {},
		"1500.50..1500.50 EUR": {"Euro"},
	} {
		if got := a.list(a.owner, "?"+url.Values{field.Input(): {filter}}.Encode()); !slices.Equal(got, want) {
			t.Errorf("%s finds %q, want %q", filter, got, want)
		}
	}
	lines := strings.Split(exported(a, a.owner, clientsPath, dollar, euro, yen), "\n")
	if !strings.Contains(lines[0], "Verba (currency)") {
		t.Errorf("the export has the columns %s", lines[0])
	}
	for _, want := range []string{"1500.5,USD", "1500.5,EUR", "1500,JPY"} {
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, want) }) {
			t.Errorf("the export lacks %q:\n%s", want, strings.Join(lines, "\n"))
		}
	}
	a.bring(a.owner, clientsPath, nil, importRow{Values: sdk.Values{"name": {"Arquivo"}, field.Input(): {"70 EUR"}}})
	if got := a.list(a.owner, "?"+url.Values{field.Input(): {"70..70 EUR"}}.Encode()); !slices.Equal(got, []string{"Arquivo"}) {
		t.Errorf("the import brought %q", got)
	}

	// Another main currency gives no other meaning to what was there, and the form offers what each record has.
	a.charges("BRL")
	value := func(id string) (string, []string) {
		custom := a.open(a.owner, clientsPath+"/"+id+"/edit").AssertInertia("ClientForm").Prop[[]sdk.Field]("custom")[0]

		return custom.Value[0], custom.Currencies
	}
	for id, want := range map[string]string{dollar: "1500.5 USD", euro: "1500.5 EUR", yen: "1500 JPY"} {
		if got, offered := value(id); got != want || !slices.Equal(offered, []string{"BRL", want[len(want)-3:]}) {
			t.Errorf("the form has %q and offers %v, want %q", got, offered, want)
		}
	}
	a.put(a.owner, clientsPath+"/"+dollar, url.Values{"kind": {"organization"}, "name": {"Dólar"}, "custom[" + field.Input() + "][]": {"10 BRL"}}).AssertInertia("Client")
	if got, _ := value(dollar); got != "10 BRL" {
		t.Errorf("the form has %q", got)
	}
	// The filter still offers what some record has.
	filters := a.open(a.owner, clientsPath).Prop[[]sdk.Filter]("list.filters")
	at := slices.IndexFunc(filters, func(one sdk.Filter) bool { return one.Name == field.Input() })
	if got := filters[at].Currencies; !slices.Equal(got, []string{"BRL", "EUR", "JPY"}) {
		t.Errorf("the filter offers %v", got)
	}
}
