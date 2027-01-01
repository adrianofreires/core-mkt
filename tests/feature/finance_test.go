package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	financePath    = "/app/finance"
	accountsPath   = "/app/finance-accounts"
	categoriesPath = financePath + "/categories"
)

func newFinanceTeam(t *testing.T, with ...laraveltest.Option) *agencyTeam {
	t.Helper()
	a := newContractTeam(t, with...)
	activation(a.owner, a.domain, "finance", true)

	return a
}

// newAccount starts to count on the first day of 2020 with an amount such as "1000 BRL".
func (a *agencyTeam) newAccount(name, opening string) string {
	a.t.Helper()
	a.form(a.owner, http.MethodPost, accountsPath, url.Values{"name": {name}, "kind": {"checking"}, "opened_on": {"2020-01-01"}, "opening": {opening}}).AssertPropMissing("errors.form").AssertPropCount("errors", 0)
	for _, row := range a.open(a.owner, accountsPath).AssertInertia("RecordList").Prop[[]sdk.Row]("list.rows") {
		if row.Title == name {
			return accountsPath + "/" + row.ID
		}
	}
	a.t.Fatalf("there is no account %q", name)

	return ""
}

// spent is an entry of 2026-03-10 that went out of an account, unless more says something else.
func spent(account, title, amount, category string, more url.Values) url.Values {
	fields := url.Values{"kind": {"out"}, "title": {title}, "account": {idIn(account)}, "amount": {amount}, "category_out": {category}, "paid": {"yes"}, "paid_on": {"2026-03-10"}}
	for name, value := range more {
		fields[name] = value
	}

	return fields
}

func (a *agencyTeam) newEntry(browser *laraveltest.Client, fields url.Values) string {
	a.t.Helper()
	id := a.form(browser, http.MethodPost, financePath, fields).AssertPropCount("errors", 0).AssertInertia("Record").Prop[string]("id")

	return financePath + "/" + id
}

// entries are the titles of a list, each one with its amount.
func (a *agencyTeam) entries(browser *laraveltest.Client, path string) string {
	a.t.Helper()
	all := []string{}
	for _, row := range a.open(browser, path).AssertOK().Prop[[]sdk.Row]("list.rows") {
		all = append(all, fmt.Sprintf("%s %d %s", row.Title, row.Cells[0].Number, row.Cells[0].Text))
	}

	return strings.Join(all, ", ")
}

func (a *agencyTeam) assertBalances(want string) {
	a.t.Helper()
	if got := a.entries(a.owner, accountsPath); got != want {
		a.t.Errorf("the accounts have %q, want %q", got, want)
	}
}

func (a *agencyTeam) refuses(res *webtest.Response, field, says string) {
	a.t.Helper()
	if got := res.Prop[map[string]string]("errors")["values."+field] + res.Prop[map[string]string]("errors")[field]; !strings.Contains(got, says) {
		a.t.Errorf("the errors are %v, want %q in %s", res.Prop[map[string]string]("errors"), says, field)
	}
}

func TestTheBalanceOfAnAccount(t *testing.T) {
	a := newFinanceTeam(t)
	itau, nubank := a.newAccount("Itaú", "1000 BRL"), a.newAccount("Nubank", "-50.5 BRL")
	wise := a.newAccount("Wise", "10 USD")
	client := a.newClient(a.owner, "Padaria Sol")

	a.newEntry(a.owner, spent(itau, "Aluguel", "300.10", "rent", nil))
	a.newEntry(a.owner, url.Values{"kind": {"in"}, "title": {"Mensalidade"}, "account": {idIn(itau)}, "amount": {"2500"}, "category_in": {"retainers"}, "client": {idIn(client)}, "paid": {"yes"}, "paid_on": {"2026-03-05"}})
	a.newEntry(a.owner, spent(itau, "Antes de tudo", "99", "rent", url.Values{"paid_on": {"2019-12-31"}}))
	open := a.newEntry(a.owner, spent(nubank, "Contador", "400", "accountant", url.Values{"paid": {"no"}, "due_on": {"2026-02-20"}}))
	a.newEntry(a.owner, url.Values{"kind": {"move"}, "title": {"Reserva"}, "account": {idIn(itau)}, "to": {idIn(nubank)}, "amount": {"200"}, "paid": {"yes"}, "paid_on": {"2026-03-11"}})
	a.newEntry(a.owner, url.Values{"kind": {"move"}, "title": {"Câmbio"}, "account": {idIn(wise)}, "to": {idIn(itau)}, "amount": {"5"}, "to_amount": {"27.30"}, "paid": {"yes"}, "paid_on": {"2026-03-12"}})
	a.assertBalances("Itaú 302720 BRL, Nubank 14950 BRL, Wise 500 USD")

	// From the side of each account, a transfer comes in or goes out.
	children := func(account string) string {
		all := []string{}
		for _, row := range a.open(a.owner, account).Prop[[]sdk.Row]("children.list.rows") {
			all = append(all, fmt.Sprintf("%s %d", row.Title, row.Cells[0].Number))
		}

		return strings.Join(all, ", ")
	}
	if got := children(nubank); got != "Reserva 20000, Contador -40000" {
		t.Errorf("Nubank has %q", got)
	}

	// Paying late keeps the month of the work.
	a.pays(a.owner, open, url.Values{"paid_on": {"2026-03-02"}, "account": {idIn(nubank)}, "amount": {"400"}})
	a.assertBalances("Itaú 302720 BRL, Nubank -25050 BRL, Wise 500 USD")
	if cell := a.fact(a.owner, open, "finance.entry.belongs"); cell.Text != "February 2026" {
		t.Errorf("the work was in %q", cell.Text)
	}
	a.open(a.owner, open+"/asks/settle").AssertNotFound()

	// What was paid before the account began does not count, and its page says it.
	a.remove(a.owner, open)
	a.assertBalances("Itaú 302720 BRL, Nubank 14950 BRL, Wise 500 USD")
}

func TestWhatAnEntryRefuses(t *testing.T) {
	a := newFinanceTeam(t)
	itau, wise := a.newAccount("Itaú", "0 BRL"), a.newAccount("Wise", "0 USD")
	tomorrow := time.Now().AddDate(0, 0, 2).Format(time.DateOnly)
	for name, one := range map[string]struct {
		fields      url.Values
		field, says string
	}{
		"no amount":            {spent(itau, "x", "0", "rent", nil), "amount", "greater than zero"},
		"negative":             {spent(itau, "x", "-5", "rent", nil), "amount", "greater than zero"},
		"too many cents":       {spent(itau, "x", "1.234", "rent", nil), "amount", ""},
		"paid in the future":   {spent(itau, "x", "1", "rent", url.Values{"paid_on": {tomorrow}}), "paid_on", "not come yet"},
		"revenue as expense":   {spent(itau, "x", "1", "retainers", nil), "category_out", ""},
		"the same account":     {url.Values{"kind": {"move"}, "title": {"x"}, "account": {idIn(itau)}, "to": {idIn(itau)}, "amount": {"1"}, "paid": {"yes"}, "paid_on": {"2026-01-01"}}, "to", "another account"},
		"nothing that arrives": {url.Values{"kind": {"move"}, "title": {"x"}, "account": {idIn(itau)}, "to": {idIn(wise)}, "amount": {"1"}, "paid": {"yes"}, "paid_on": {"2026-01-01"}}, "to_amount", ""},
	} {
		res := a.form(a.owner, http.MethodPost, financePath, one.fields)
		if errors := res.Prop[map[string]string]("errors"); len(errors) == 0 {
			t.Errorf("%s: it was saved", name)
		} else if one.says != "" {
			a.refuses(res, one.field, one.says)
		}
	}
	if got := a.entries(a.owner, financePath); got != "" {
		t.Errorf("there are entries: %s", got)
	}

	// The currency of an amount never changes under it.
	entry := a.newEntry(a.owner, spent(itau, "Aluguel", "300", "rent", nil))
	moved := spent(wise, "Aluguel", "300", "rent", nil)
	if errors := a.form(a.owner, http.MethodPut, entry, moved).Prop[map[string]string]("errors"); len(errors) == 0 {
		t.Error("the entry went to an account in dollars")
	}
	if errors := a.form(a.owner, http.MethodPut, itau, url.Values{"name": {"Itaú"}, "kind": {"checking"}, "opened_on": {"2020-01-01"}, "opening": {"0 USD"}}).Prop[map[string]string]("errors"); len(errors) == 0 {
		t.Error("the account changed its currency")
	}
	a.remove(a.owner, itau)
	a.assertBalances("Itaú -30000 BRL, Wise 0 USD")
}

// Whoever lacks the permission finds no salary, by any way.
func TestSalariesAreNowhereElse(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	salary := a.newEntry(a.owner, spent(itau, "Pagamento da Bia", "4321", "salaries", nil))
	rent := a.newEntry(a.owner, spent(itau, "Aluguel", "300", "rent", nil))
	later := a.newEntry(a.owner, spent(itau, "Pagamento do Caio", "5432", "salaries", url.Values{"paid": {"no"}, "due_on": {"2026-05-05"}}))
	bia := a.limited("bia", "all")
	a.allow("Team member", "finance.read", "finance.write", "finance.delete", "finance.results", "finance.settings")

	for _, path := range []string{financePath, financePath + "?category=salaries", financePath + "?search=Pagamento", financePath + "?tab=open", itau, itau + "?tab=activity", "/app/search?q=Pagamento", financePath + "/ids", financePath + "/new", rent + "/edit"} {
		body := a.open(bia, path).AssertOK().Body
		for _, secret := range []string{"Pagamento d", "4321", "5432", idIn(salary), idIn(later), `"value":"salaries"`} {
			if strings.Contains(body, secret) {
				t.Errorf("%s says %q", path, secret)
			}
		}
	}
	for _, path := range []string{salary, salary + "/edit", salary + "/copy", later + "/asks/settle"} {
		a.open(bia, path).AssertNotFound()
	}
	a.form(bia, http.MethodPut, salary, spent(itau, "x", "1", "rent", nil)).AssertNotFound()
	a.remove(bia, later).AssertNotFound()
	if errors := a.form(bia, http.MethodPost, financePath, spent(itau, "x", "1", "salaries", nil)).Prop[map[string]string]("errors"); len(errors) == 0 {
		t.Error("someone wrote a salary without the permission")
	}
	a.bulk(bia, financePath, "delete", []string{salary, later}, nil, map[string]any{"confirm": 2})
	if body := a.json(bia, financePath+"/bulk-export", map[string]any{"ids": []string{idIn(salary), idIn(rent)}, "format": "csv"}).Body; strings.Contains(body, "Pagamento") {
		t.Error("the export has a salary")
	}

	// The total is in the balance, and the page says why the lines do not add up to it.
	a.open(bia, itau).AssertProp("record.hint", "finance.account.team_left_out")
	if cell := a.fact(bia, itau, "finance.account.balance"); cell.Number != -462100 {
		t.Errorf("the balance is %d", cell.Number)
	}
	a.open(a.owner, itau).AssertPropMissing("record.hint")
	a.open(a.owner, salary).AssertOK()
	a.open(a.owner, later).AssertOK()
}

func TestWhoSeesTheFinances(t *testing.T) {
	a := newContractTeam(t)
	a.open(a.owner, financePath).AssertNotFound() // It comes off in each agency.
	activation(a.owner, a.domain, "finance", true)
	itau := a.newAccount("Itaú", "0 BRL")
	mine, other := a.newClient(a.owner, "Padaria Sol"), a.newClient(a.owner, "Oficina Lua")
	a.newEntry(a.owner, spent(itau, "Fotos do Sol", "80", "production", url.Values{"client": {idIn(mine)}}))
	hidden := a.newEntry(a.owner, spent(itau, "Fotos da Lua", "90", "production", url.Values{"client": {idIn(other)}}))
	a.newEntry(a.owner, spent(itau, "Aluguel", "300", "rent", nil))

	menu := func(browser *laraveltest.Client) (labels []string) {
		for _, one := range a.open(browser, "/app").Prop[[]struct {
			Path  string `json:"path"`
			Label string `json:"label"`
		}]("menu") {
			if strings.HasPrefix(one.Label, "finance.") {
				labels = append(labels, one.Path+" "+one.Label)
			}
		}

		return labels
	}
	if got := menu(a.owner); !slices.Equal(got, []string{financeSums + " finance.module.name"}) {
		t.Errorf("the menu of the owner has %v", got)
	}
	a.open(a.owner, accountsPath).AssertPropCount("pages", 6).AssertProp("pages.0.path", financeSums).AssertProp("pages.1.path", financePath).AssertProp("pages.2.path", payablesPath).AssertProp("pages.3.path", invoicesPath).AssertProp("pages.5.path", financeReports).AssertProp("heading", "finance.module.name")

	a.join("bia", "Team member")
	bia := a.client.NewBrowser()
	signIn(bia, a.domain, a.email("bia"), newPassword).AssertInertia("Home")
	a.open(bia, financePath).AssertNotFound()
	// Whoever only writes entries finds no balance, not even in the tabs.
	a.allow("Team member", "finance.read", "finance.write")
	a.open(bia, financePath).AssertOK().AssertPropCount("pages", 3).AssertProp("heading", "finance.module.name")
	for _, path := range []string{accountsPath, itau, categoriesPath} {
		a.open(bia, path).AssertNotFound()
	}

	// With a smaller scope, only the entries of the clients of the person, and no balance even with the permission.
	a.allowMembers("core.parties.read", "finance.read", "finance.write", "finance.results")
	a.put(a.owner, mine+"/team", url.Values{"team[]": {a.member("bia")}})
	a.open(bia, a.newEntry(bia, spent(itau, "Café do Sol", "12", "other-fixed", url.Values{"client": {idIn(mine)}}))).AssertOK()
	// One of the agency would disappear from them, so the form asks for the client and has no transfer.
	for _, wrong := range []url.Values{spent(itau, "Café", "12", "other-fixed", nil), spent(itau, "Café", "12", "", url.Values{"kind": {"move"}, "to": {idIn(itau)}})} {
		if errors := a.form(bia, http.MethodPost, financePath, wrong).Prop[map[string]string]("errors"); len(errors) == 0 {
			t.Error("someone wrote an entry that they would not see")
		}
	}
	if got := a.entries(bia, financePath); strings.Contains(got, "Lua") || strings.Contains(got, "Aluguel") {
		t.Errorf("a member sees %q", got)
	}
	a.open(bia, hidden).AssertNotFound()
	a.open(bia, itau).AssertNotFound()
	if got := a.entries(bia, accountsPath); got != "" {
		t.Errorf("a member sees the accounts %q", got)
	}
}

func TestTheCategoriesOfTheFinances(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	a.newEntry(a.owner, spent(itau, "Aluguel", "300", "rent", nil))
	read := func() []sdk.ListItem {
		return a.open(a.owner, categoriesPath).AssertInertia("RecordNames").AssertPropCount("groups", 8).Prop[[]sdk.ListItem]("list")
	}
	seen := read()
	next := slices.Clone(seen)
	at := slices.IndexFunc(next, func(i sdk.ListItem) bool { return i.Value == "rent" })
	if next[at].Used != 1 || next[at].Group != "fixed" {
		t.Errorf("the rent is %+v", next[at])
	}
	// A category that exists stays in its group, whatever the browser says.
	next[at].Name, next[at].Group = "Sede", "outside"
	next = append(next, sdk.ListItem{Value: "new-1", Name: "Brindes", Group: "job"})
	a.sendFrom(a.owner, categoriesPath, http.MethodPut, categoriesPath, map[string]any{"seen": seen, "items": next}).AssertPropCount("errors", 0)
	saved := read()
	if got := saved[at]; got.Name != "Sede" || got.Group != "fixed" {
		t.Errorf("the rent is now %+v", got)
	}
	last := saved[len(saved)-1]
	if last.Name != "Brindes" || last.Group != "job" {
		t.Errorf("the new one is %+v", last)
	}
	a.newEntry(a.owner, spent(itau, "Canecas", "30", last.Value, nil))

	wrong := func(what string, seen, items []sdk.ListItem) {
		t.Helper()
		if errors := a.sendFrom(a.owner, categoriesPath, http.MethodPut, categoriesPath, map[string]any{"seen": seen, "items": items}).Prop[map[string]string]("errors"); len(errors) == 0 {
			t.Errorf("%s: it was saved", what)
		}
	}
	saved = read()
	wrong("an old page", seen, next)
	wrong("one in use goes away", saved, slices.DeleteFunc(slices.Clone(saved), func(i sdk.ListItem) bool { return i.Value == "rent" }))
	wrong("no group", saved, append(slices.Clone(saved), sdk.ListItem{Value: "new-2", Name: "Solta"}))
	wrong("no revenue", saved, slices.DeleteFunc(slices.Clone(saved), func(i sdk.ListItem) bool { return i.Group == "revenue" }))
}

func TestManyEntriesAtOnce(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	due := func(title, day string) string {
		return a.newEntry(a.owner, spent(itau, title, "10", "rent", url.Values{"paid": {"no"}, "due_on": {day}}))
	}
	first, second := due("B", "2026-02-02"), due("A", "2026-01-02")
	paid := a.newEntry(a.owner, spent(itau, "C", "10", "rent", nil))
	if got := a.entries(a.owner, financePath+"?tab=open"); got != "A -1000 BRL, B -1000 BRL" {
		t.Errorf("what waits is %q", got)
	}
	a.bulk(a.owner, financePath, "settle", []string{first, second, paid}, url.Values{"paid_on": {"2026-03-03"}}, nil).AssertOK()
	if got := a.entries(a.owner, financePath+"?tab=paid&day=2026-03-03..2026-03-03"); strings.Count(got, "-1000") != 2 {
		t.Errorf("what was paid is %q", got)
	}
	if got := a.entries(a.owner, financePath+"?belongs=2026-01-01..2026-01-31"); got != "A -1000 BRL" {
		t.Errorf("the work of January is %q", got)
	}
	// The next month of the same expense starts without a payment.
	form := a.open(a.owner, paid+"/copy").AssertInertia("RecordForm").Prop[[]sdk.Field]("fields")
	at := slices.IndexFunc(form, func(f sdk.Field) bool { return f.Name == "paid" })
	if at < 0 || form[at].Value[0] != "no" {
		t.Error("the copy is already paid")
	}
}
