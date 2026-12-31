package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const areasPath = accountsPath + "/areas"

// setAreas saves the list that change returns, and gives what the page has then.
func (a *agencyTeam) setAreas(change func([]sdk.ListItem) []sdk.ListItem) []sdk.ListItem {
	a.t.Helper()
	read := func() []sdk.ListItem {
		return a.open(a.owner, areasPath).AssertInertia("RecordNames").AssertProp("optional", true).Prop[[]sdk.ListItem]("list")
	}
	seen := read()
	a.sendFrom(a.owner, areasPath, http.MethodPut, areasPath, map[string]any{"seen": seen, "items": change(slices.Clone(seen))}).AssertPropCount("errors", 0)

	return read()
}

func (a *agencyTeam) offers(browser *laraveltest.Client, form, field string) (options []string) {
	a.t.Helper()
	for _, one := range a.open(browser, form).AssertInertia("RecordForm").Prop[[]sdk.Field]("fields") {
		if one.Name == field {
			for _, option := range one.Options {
				options = append(options, option.Text)
			}
		}
	}

	return options
}

func TestTheAreasOfTheAgency(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "10000 BRL")
	card := a.newCard("Cartão", itau)
	month := monthBack(1, 1)[:7]
	on := func(title, amount, category, area string) url.Values {
		fields := spent(itau, title, amount, category, url.Values{"paid_on": {monthBack(1, 5)}})
		if area != "" {
			fields.Set("area", area)
		}

		return fields
	}
	shares := func(browser *laraveltest.Client, by string) string {
		all := []string{}
		for _, one := range a.finances(browser, url.Values{"month": {month}, "by": {by}}).Shares {
			for _, part := range one.Parts {
				all = append(all, fmt.Sprintf("%s%s %d", part.Text, strings.TrimPrefix(part.Label, "finance.entry."), part.Amount))
			}
		}

		return strings.Join(all, ", ")
	}

	// While there is none, nobody hears of them.
	rent := a.newEntry(a.owner, on("Aluguel", "300", "rent", ""))
	if got := a.offers(a.owner, financePath+"/new", "area"); got != nil {
		t.Errorf("the form asks for %v", got)
	}
	if got := shares(a.owner, ""); got != "" {
		t.Errorf("the summary has %q", got)
	}
	if body := a.open(a.owner, financePath).Body; strings.Contains(body, "finance.entry.area") || strings.Contains(body, `"state":"spent"`) {
		t.Error("the list has areas")
	}

	list := a.setAreas(func([]sdk.ListItem) []sdk.ListItem {
		return []sdk.ListItem{{Value: "new-1", Name: "Social"}, {Value: "new-2", Name: "Criação"}, {Value: "new-3", Name: "Mídia"}}
	})
	social, design, media := list[0].Value, list[1].Value, list[2].Value
	if got := a.offers(a.owner, financePath+"/new", "area"); !slices.Equal(got, []string{"", "Social", "Criação", "Mídia"}) {
		t.Errorf("the form offers %v", got)
	}

	photos := a.newEntry(a.owner, on("Fotos", "80", "production", social))
	a.newEntry(a.owner, on("Pagamento da Bia", "1000", "salaries", social))
	a.newEntry(a.owner, on("Anúncios da Padaria", "700", "client-ads", social)) // Outside of the profit.
	fonts := bought(card, "Fontes", "100", "2", monthBack(1, 5), "software")
	fonts.Set("area", design)
	a.newEntry(a.owner, fonts)
	a.refuses(a.form(a.owner, http.MethodPost, financePath, on("x", "1", "rent", sdk.NewID())), "area", "")
	if cell := a.fact(a.owner, photos, "finance.entry.area"); cell.Text != "Social" {
		t.Errorf("the photos are of %+v", cell)
	}
	assertText(t, "by the month of the work", shares(a.owner, ""), "Social 108000, no_area 30000, Criação 10000")
	assertText(t, "by the day of the money", shares(a.owner, "money"), "Social 108000, no_area 30000")
	if got := a.entries(a.owner, financePath+"?area="+design); got != "Fontes -10000 BRL" {
		t.Errorf("the design spent %q", got)
	}
	if got := a.entries(a.owner, financePath+"?area=none"); got != "Aluguel -30000 BRL" {
		t.Errorf("without an area there is %q", got)
	}

	// Without the salaries, nobody learns that an area has one.
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.write", "finance.results")
	assertText(t, "for who does not see the salaries", shares(bia, ""), "no_area 30000, Criação 10000, Social 8000")
	assertText(t, "for them, by the money", shares(bia, "money"), "no_area 30000, Social 8000")
	a.open(bia, areasPath).AssertNotFound()

	// Many at once, and only expenses.
	fee := a.newEntry(a.owner, url.Values{"kind": {"in"}, "title": {"Mensalidade"}, "account": {idIn(itau)}, "amount": {"50"}, "category_in": {"retainers"}, "paid": {"yes"}, "paid_on": {monthBack(1, 5)}})
	a.bulk(a.owner, financePath, "area", []string{rent, photos, fee}, url.Values{"area": {media}}, nil).AssertOK()
	if got := a.entries(a.owner, financePath+"?area="+media); !strings.Contains(got, "Aluguel") || !strings.Contains(got, "Fotos") || strings.Contains(got, "Mensalidade") {
		t.Errorf("the media has %q", got)
	}
	if body := a.open(a.owner, photos+"?tab=activity").Body; !strings.Contains(body, "Mídia") || !strings.Contains(body, "finance.activity.area") {
		t.Error("the history does not say the change")
	}

	// One in use stays, also after nobody can choose it, and the next month of an expense keeps it.
	list = a.setAreas(func(all []sdk.ListItem) []sdk.ListItem {
		all[2].Off, all[0].Name = true, "Redes sociais"

		return all
	})
	if list[2].Used != 2 || !list[2].Off {
		t.Errorf("the media is %+v", list[2])
	}
	if got := a.offers(a.owner, financePath+"/new", "area"); !slices.Equal(got, []string{"", "Redes sociais", "Criação"}) {
		t.Errorf("the form still offers %v", got)
	}
	if got := a.offers(a.owner, rent+"/edit", "area"); !slices.Contains(got, "Mídia") {
		t.Errorf("the rent lost its area: %v", got)
	}
	refused := func(what string, seen, items []sdk.ListItem) {
		t.Helper()
		if errors := a.sendFrom(a.owner, areasPath, http.MethodPut, areasPath, map[string]any{"seen": seen, "items": items}).Prop[map[string]string]("errors"); len(errors) == 0 {
			t.Errorf("%s: it was saved", what)
		}
	}
	refused("one in use goes away", list, list[:2])
	refused("an old page", list[:1], list)
	refused("the same name twice", list, append(slices.Clone(list), sdk.ListItem{Value: "new-1", Name: "criação"}))
	refused("no name", list, append(slices.Clone(list), sdk.ListItem{Value: "new-1"}))
}

func TestARepeatedExpenseKeepsItsArea(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	social := a.setAreas(func([]sdk.ListItem) []sdk.ListItem { return []sdk.ListItem{{Value: "new-1", Name: "Social"}} })[0].Value
	a.newEntry(a.owner, waits(itau, "Agendador", "100", "software", "2090-01-31", url.Values{"area": {social}}))
	a.agenda(moment("2090-01-31", "12:00"))
	if got := a.entries(a.owner, financePath+"?area="+social); strings.Count(got, "Agendador") != 2 {
		t.Errorf("the area has %q", got)
	}
}
