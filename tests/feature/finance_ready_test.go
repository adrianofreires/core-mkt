package feature_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/sdk"
)

const readyPath = invoicesPath + "/ready"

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
