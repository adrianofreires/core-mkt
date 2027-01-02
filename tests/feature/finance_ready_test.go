package feature_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	readyPath = invoicesPath + "/ready"
	// choicesPath has what the system does on its own with the invoices.
	choicesPath = "/app/settings/invoices"
)

// prepared is what the contracts ask for in a month.
func (a *agencyTeam) prepared(month string) sdk.ReadyPage {
	a.t.Helper()

	return a.open(a.owner, readyPath+"?month="+month).AssertOK().AssertInertia("RecordReady").Prop[sdk.ReadyPage]("ready")
}

func (a *agencyTeam) confirm(browser *laraveltest.Client, month, does string, items []sdk.ReadyItem, more url.Values) *webtest.Response {
	a.t.Helper()
	answers := []sdk.ReadyAnswer{}
	for _, item := range items {
		values := sdk.Values{}
		for _, field := range item.Fields {
			if values[field.Name] = field.Value; len(more[field.Name]) > 0 {
				values[field.Name] = more[field.Name]
			}
			if strings.HasPrefix(field.Name, "share_") && len(more["share"]) > 0 {
				values[field.Name] = more["share"]
			}
		}
		answers = append(answers, sdk.ReadyAnswer{ID: item.ID, Seen: item.Seen, Does: does, Values: values})
	}
	raw, err := json.Marshal(answers)
	if err != nil {
		a.t.Fatal(err)
	}

	return a.sendJSON(browser, http.MethodPost, readyPath, map[string]any{"month": month, "answers": string(raw)})
}

func readyLines(item sdk.ReadyItem) (keys string) {
	for _, one := range item.Lines {
		keys += " " + strings.TrimPrefix(one.Key, "finance.invoice.ready_")
	}

	return strings.TrimSpace(keys)
}

func TestTheInvoicesOfTheContracts(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	client := a.newClient(a.owner, "Padaria Sol")
	ads := monthlyLine("Ads budget", 1000_00)
	ads.Money = sdk.MoneyOthers
	share := sdk.DealLine{Name: "Commission", Money: sdk.MoneyAgency, Bill: sdk.BillShare, Quantity: 1, Percent: 1000, Base: "the ads"}
	contract, first, today := a.signedContract(client, "Social media", url.Values{
		"deal": {dealOf(nil, monthlyLine("Posts", 5000_00), onceLine("Setup", 2500_00), ads, share)}, "fine": {"2"}, "interest": {"1"}, "discount": {"5"},
	})
	a.newContract(client, "A draft", url.Values{"start": {first}})
	month := today[:8] + "01"

	page := a.prepared(month)
	if len(page.Items) != 1 || page.Month != month {
		t.Fatalf("got %+v", page)
	}
	item := page.Items[0]
	assertText(t, "the lines", readyLines(item), "from theirs discount")
	if item.Amount.Number != 6000_00 || item.For != "Padaria Sol" || item.Blocked != nil {
		t.Errorf("got %+v", item)
	}
	if props := a.open(a.owner, invoicesPath).Prop[map[string]any]("ready"); props["count"] != float64(1) || props["month"] != month {
		t.Errorf("the list says %+v", props)
	}
	assertText(t, "before anybody confirms", a.invoices(a.owner, "?tab=all"), "")

	// A commission needs an answer, and one that is wrong makes nothing.
	a.confirm(a.owner, month, sdk.ReadyMake, page.Items, nil).AssertOK().AssertSee(`"refused"`)
	changed := page.Items[0]
	changed.Seen = "other"
	a.confirm(a.owner, month, sdk.ReadyMake, []sdk.ReadyItem{changed}, url.Values{"share": {"100"}}).AssertOK().AssertSee("Something changed")
	assertText(t, "after what was refused", a.invoices(a.owner, "?tab=all"), "")

	// Left out, and back.
	a.confirm(a.owner, month, sdk.ReadyLeave, page.Items, nil).AssertOK().AssertDontSee("refused")
	if now := a.prepared(month); len(now.Items) != 0 || len(now.Out) != 1 {
		t.Errorf("left out, got %+v", now)
	}
	a.confirm(a.owner, month, sdk.ReadyBring, page.Items, nil).AssertOK().AssertDontSee("refused")

	a.confirm(a.owner, month, sdk.ReadyMake, a.prepared(month).Items, url.Values{"share": {"100"}, "due_on": {today}}).AssertOK().AssertDontSee("refused").AssertSee(`"made":1`)
	assertText(t, "the amounts", a.ask(`SELECT concat_ws(' ', amount, theirs, fine, interest, discount, belongs_on, account_id, source_id) FROM mod_finance.invoices WHERE tenant_id = '`+a.tenant()+`'`),
		strings.Join([]string{"510000 100000 200 100 500", month, idIn(itau), idIn(contract)}, " "))
	id := a.ask(`SELECT id::text FROM mod_finance.invoices WHERE tenant_id = '` + a.tenant() + `'`)
	a.open(a.owner, invoicesPath+"/"+id).AssertOK().AssertSee("finance.invoice.contract").AssertSee("finance.invoice.if_early")

	// Never twice, not even with the page that was open before, until somebody cancels it.
	if now := a.prepared(month); len(now.Items)+len(now.Out) != 0 {
		t.Errorf("it is offered again: %+v", now)
	}
	a.confirm(a.owner, month, sdk.ReadyMake, page.Items, url.Values{"share": {"100"}}).AssertOK().AssertSee("Something changed")
	a.resolve(a.owner, invoicesPath+"/"+id, "void", url.Values{"reason": {"Wrong"}}).AssertPropCount("errors", 0)
	if now := a.prepared(month); len(now.Items) != 1 {
		t.Errorf("after it was cancelled, got %+v", now)
	}

	// What is charged once comes in the month of each part.
	start := a.prepared(sdk.AddMonths(month, 1, 0))
	if len(start.Items) != 1 && len(start.Items) != 0 {
		t.Errorf("next month has %+v", start.Items)
	}
}

func TestTheInvoicesOfTheContractsAreForWhoSeesTheValues(t *testing.T) {
	a := newFinanceTeam(t)
	a.newAccount("Itaú", "0 BRL")
	_, _, today := a.signedContract(a.newClient(a.owner, "Padaria Sol"), "Social media", nil)
	month := today[:8] + "01"
	items := a.prepared(month).Items
	bia := a.limited("bia", "all")
	a.allow("Team member", "core.parties.read", "finance.read", "finance.write", "contracts.read")
	a.open(bia, readyPath).AssertNotFound()
	a.confirm(bia, month, sdk.ReadyMake, items, nil).AssertNotFound()
	a.open(bia, invoicesPath).AssertOK().AssertPropMissing("ready")
	a.allow("Team member", "core.parties.read", "finance.read", "contracts.read", "contracts.values")
	a.open(bia, readyPath).AssertNotFound()
	a.allow("Team member", "core.parties.read", "finance.read", "finance.write", "contracts.read", "contracts.values")
	a.open(bia, readyPath).AssertOK()
	a.confirm(bia, month, sdk.ReadyMake, items, nil).AssertOK().AssertSee(`"made":1`)
}

func TestAnInvoiceNeedsAnAccountInTheCurrencyOfTheContract(t *testing.T) {
	a := newFinanceTeam(t)
	a.newAccount("Chase", "0 USD")
	_, _, today := a.signedContract(a.newClient(a.owner, "Padaria Sol"), "Social media", nil)
	month := today[:8] + "01"
	page := a.prepared(month)
	if len(page.Items) != 1 || page.Items[0].Blocked == nil || page.Items[0].Blocked.Key != "finance.invoice.ready_no_account" {
		t.Fatalf("got %+v", page.Items)
	}
	a.confirm(a.owner, month, sdk.ReadyMake, page.Items, nil).AssertOK().AssertSee(`"refused"`)
}

func TestTheInvoicesThatRepeatAlone(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	client := a.newClient(a.owner, "Padaria Sol")
	due := url.Values{"deal": {dealOf(func(d *sdk.Deal) { d.Day = 28 }, monthlyLine("Posts", 5000_00))}}
	a.signedContract(client, "Social media", due)
	_, _, today := a.signedContract(client, "Never checked", due)
	month := today[:8] + "01"
	next, later := sdk.AddMonths(month, 1, 1), sdk.AddMonths(month, 2, 1)
	turn := func(on bool) *webtest.Response {
		return a.sendFrom(a.owner, choicesPath, http.MethodPost, choicesPath+"/creating", map[string]any{"on": on})
	}
	titles := func() string {
		return a.ask(`SELECT COALESCE(string_agg(concat_ws(' ', title, belongs_on, alone), ', ' ORDER BY number), '') FROM mod_finance.invoices WHERE tenant_id = '` + a.tenant() + `' AND void_reason IS NULL`)
	}
	only := func(month, title string) []sdk.ReadyItem {
		for _, item := range a.prepared(month).Items {
			if strings.HasPrefix(item.Title, title) {
				return []sdk.ReadyItem{item}
			}
		}

		return nil
	}
	a.confirm(a.owner, month, sdk.ReadyMake, only(month, "Social media"), nil).AssertOK().AssertSee(`"made":1`)
	first := titles()
	a.run(`UPDATE mod_finance.invoices SET pay_ways = 'none' WHERE tenant_id = $1`, a.tenant())

	// It starts off, and looks only from some days before the month on.
	a.agenda(moment(sdk.AddDays(next, -5), "12:00"))
	assertText(t, "while it is off", titles(), first)
	turn(true).AssertPropCount("errors", 0)
	if auto := a.prepared(month).Auto; auto == nil || !auto.On || auto.By == "" || len(auto.Since) != len(today) {
		t.Errorf("got %+v", auto)
	}
	a.agenda(moment(sdk.AddDays(next, -15), "12:00"))
	assertText(t, "too early", titles(), first)
	a.agenda(moment(sdk.AddDays(next, -5), "12:00"))
	a.agenda(moment(sdk.AddDays(next, -5), "12:01"))
	a.agenda(moment(sdk.AddDays(next, -4), "12:00"))
	second := titles()
	if strings.Count(second, "Social media") != 2 || !strings.HasSuffix(second, next+" t") || strings.Contains(second, "Never checked") {
		t.Fatalf("got %q", second)
	}
	if got := a.ask(`SELECT COUNT(*)::text FROM mod_finance.invoices WHERE pay_ways = 'none'`); got != "2" {
		t.Errorf("the next one of the contract does not copy how to pay: %s", got)
	}
	if len(only(next, "Never checked")) != 1 || len(only(next, "Social media")) != 0 {
		t.Error("the one that nobody checked does not wait")
	}
	id := a.ask(`SELECT id::text FROM mod_finance.invoices WHERE alone AND tenant_id = '` + a.tenant() + `'`)
	a.open(a.owner, invoicesPath+"/"+id).AssertOK().AssertSee("finance.invoice.made_alone")

	// What somebody cancelled does not come back on its own, and neither does what changed.
	a.resolve(a.owner, invoicesPath+"/"+id, "void", url.Values{"reason": {"Wrong"}}).AssertPropCount("errors", 0)
	a.agenda(moment(sdk.AddDays(next, -3), "12:00"))
	assertText(t, "after it was cancelled", titles(), first)
	left := a.ask(`SELECT id::text FROM mod_finance.invoices WHERE void_reason IS NULL AND tenant_id = '` + a.tenant() + `'`)
	a.form(a.owner, http.MethodPut, invoicesPath+"/"+left, billed(client, itau, "Social media", "4000", url.Values{"belongs": {month}, "due_on": {sdk.AddDays(month, 27)}})).AssertPropCount("errors", 0)
	first = titles()
	a.agenda(moment(sdk.AddDays(later, -5), "12:00"))
	assertText(t, "another amount", titles(), first)
	turn(false).AssertPropCount("errors", 0)
	if auto := a.prepared(month).Auto; auto == nil || auto.On {
		t.Errorf("got %+v", auto)
	}
}

func TestWhoTurnsOnTheInvoicesThatRepeat(t *testing.T) {
	a := newFinanceTeam(t)
	a.newAccount("Itaú", "0 BRL")
	a.signedContract(a.newClient(a.owner, "Padaria Sol"), "Social media", nil)
	a.allow("Team member", "core.parties.read", "finance.read", "finance.write", "contracts.read", "contracts.values")
	bia := a.limited("bia", "assigned_accounts")
	if auto := a.open(bia, readyPath).AssertOK().Prop[sdk.ReadyPage]("ready").Auto; auto != nil {
		t.Errorf("whoever sees a part of the agency got %+v", auto)
	}
	a.open(bia, choicesPath).AssertNotFound()
	a.sendJSON(bia, http.MethodPost, choicesPath+"/creating", map[string]any{"on": true}).AssertNotFound()
	assertText(t, "nobody turned it on", a.ask(`SELECT count(*)::text FROM mod_finance.auto_bills WHERE tenant_id = '`+a.tenant()+`'`), "0")
}

// The page of the settings has both choices, each one only for who may make it, and a choice never changes the other one.
func TestTheChoicesAboutInvoices(t *testing.T) {
	a := newFinanceTeam(t, portalIn("on"))
	a.newAccount("Itaú", "0 BRL")
	choices := func(browser *laraveltest.Client) string {
		t.Helper()
		got := a.open(browser, choicesPath).AssertOK().AssertInertia("SettingsInvoices")
		says := func(name string) string {
			switch auto := got.Prop[*sdk.ReadyAuto](name); {
			case auto == nil:
				return "hidden"
			case auto.On && auto.By != "" && auto.Since != "":
				return "on"
			default:
				return "off"
			}
		}

		return says("creating") + " " + says("sending")
	}
	turn := func(browser *laraveltest.Client, name string, on bool) *webtest.Response {
		return a.sendFrom(browser, choicesPath, http.MethodPost, choicesPath+"/"+name, map[string]any{"on": on})
	}
	assertText(t, "both start off", choices(a.owner), "off off")
	// Both pages are in the group of the finances, which leaves with the module, and so do they.
	groups := func(path string) map[string]string {
		found := map[string]string{}
		for _, one := range a.open(a.owner, path).Prop[[]page.Section]("sections") {
			found[one.Path] = one.Group
		}

		return found
	}
	for _, path := range []string{choicesPath, paymentsPath, "/app/finance/categories"} {
		if in := groups(choicesPath)[path]; in != "finance.module.name" {
			t.Errorf("%s is in %q", path, in)
		}
	}
	a.sendFrom(a.owner, modulesPath, http.MethodDelete, modulesPath+"/finance/activation", nil)
	if left := groups(modulesPath); left[choicesPath] != "" || left[paymentsPath] != "" {
		t.Errorf("without the finances, the settings still have %v", left)
	}
	a.open(a.owner, choicesPath).AssertNotFound()
	a.open(a.owner, paymentsPath).AssertNotFound()
	a.sendFrom(a.owner, modulesPath, http.MethodPost, modulesPath+"/finance/activation", nil)
	turn(a.owner, "creating", true).AssertPropCount("errors", 0)
	assertText(t, "only the first one", choices(a.owner), "on off")
	turn(a.owner, "sending", true).AssertPropCount("errors", 0)
	turn(a.owner, "creating", false).AssertPropCount("errors", 0)
	assertText(t, "only the second one", choices(a.owner), "off on")
	if got := a.open(a.owner, readyPath).AssertOK(); got.Prop[sdk.ReadyPage]("ready").Auto == nil || got.Prop[string]("choices") != choicesPath {
		t.Error("the page of the month does not lead to the choices")
	}

	// Who creates invoices but answers for no key of the agency finds only the first one, as before.
	a.allow("Team member", "core.parties.read", "finance.read", "finance.write", "contracts.read", "contracts.values")
	ana := a.limited("ana", "all")
	assertText(t, "without the keys", choices(ana), "off hidden")
	turn(ana, "sending", false).AssertNotFound()
	assertText(t, "it stays on", choices(a.owner), "off on")
	a.allow("Team member", "core.parties.read", "finance.read", "finance.write")
	assertText(t, "without the values of the contracts", choices(ana), "hidden hidden")
	turn(ana, "creating", true).AssertNotFound()
	a.allow("Team member", "core.parties.read", "finance.read")
	a.open(ana, choicesPath).AssertNotFound()
}
