package feature_test

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/sdk"
)

func (a *agencyTeam) sums(browser *laraveltest.Client, query string) sdk.Sums {
	a.t.Helper()

	return a.open(browser, contractsPath+"/overview"+query).AssertInertia("RecordOverview").Prop[sdk.Sums]("sums")
}

// What this delivery promises: the summary adds up what was agreed today, and what changed explains the whole difference.
func TestTheSummaryOfTheContracts(t *testing.T) {
	a := newContractTeam(t)
	empty := a.sums(a.owner, "")
	if empty.Currency == "" || len(empty.Currencies) != 1 || len(empty.Waiting) != 0 || empty.Totals[0].Amount != 0 {
		t.Errorf("without contracts it says %+v", empty)
	}

	aurora, brisa := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Brisa")
	only := func(price int64) []string { return []string{dealOf(nil, monthlyLine("Social media", price))} }
	// Aurora began 11 months ago, and rose this month.
	rising, first, today := a.signedContract(aurora, "Rising", url.Values{"lasts": {"24"}, "deal": only(5000_00)})
	month := today[:8] + "01"
	a.resolve(a.owner, rising, "adjust", url.Values{"percent": {"10"}, "start": {month}, "lines": {"0"}, "source": {"IPCA"}})
	// Brisa was there before, and ends in 30 days.
	a.lasting(brisa, "Ending", sdk.AddMonths(first, -6, 0), sdk.AddDays(today, 30), url.Values{"deal": only(3000_00)})
	// One ended without a decision, and one was closed.
	a.lasting(brisa, "Over", sdk.AddMonths(first, -6, 0), sdk.AddDays(today, -3), url.Values{"deal": only(700_00)})
	a.lasting(brisa, "Euro", sdk.AddMonths(first, -1, 0), sdk.AddMonths(today, 20, 0), url.Values{"currency": {"EUR"}, "deal": only(900_00)})
	// A commission and the money of others are in no sum, and neither is a draft.
	others := monthlyLine("Ads", 8888_00)
	others.Money = sdk.MoneyOthers
	share := sdk.DealLine{Name: "Sales", Money: sdk.MoneyAgency, Bill: sdk.BillShare, Quantity: 1, Percent: 5_00, Base: "Net sales", Least: 7777_00}
	a.lasting(aurora, "Others", first, sdk.AddMonths(today, 20, 0), url.Values{"deal": {dealOf(nil, others, share)}})
	a.newContract(aurora, "Draft", url.Values{"deal": only(6666_00)})

	got := a.sums(a.owner, "?currency=BRL")
	if !slices.Equal(got.Currencies, []string{"BRL", "EUR"}) || got.Currency != "BRL" {
		t.Errorf("the currencies are %q, and it shows %s", got.Currencies, got.Currency)
	}
	if got.Totals[0].Amount != 8500_00 || got.Totals[2].Amount != 3000_00 {
		t.Errorf("now %d, and %d end soon", got.Totals[0].Amount, got.Totals[2].Amount)
	}
	points, steps := got.Trend.Points, got.Trend.Steps
	if len(points) != 12 || points[0].Day != sdk.AddDays(sdk.AddMonths(month, -10, 0), -1) || points[11].Day != today || points[11].Amount != 8500_00 {
		t.Errorf("the months are %v", points)
	}
	sum := points[0].Amount
	for _, step := range steps {
		sum += step.Amount
	}
	if sum != points[11].Amount || steps[2].Amount != 500_00 || steps[3].Amount != -700_00 {
		t.Errorf("from %d, %v do not explain %d", points[0].Amount, steps, points[11].Amount)
	}
	if from := got.Shares[0]; len(from.Parts) != 2 || from.Parts[0].Text != "Aurora" || from.Parts[0].Percent != 65 || from.Note == nil {
		t.Errorf("it comes from %+v", from)
	}
	waits := []string{}
	for _, one := range got.Waiting {
		waits = append(waits, one.Title+" "+strings.TrimPrefix(one.Why.Key, "contracts.overview.wait_"))
		if !strings.HasPrefix(one.Href, contractsPath+"/") {
			t.Errorf("%s leads to %q", one.Title, one.Href)
		}
	}
	if waits[0] != "Over over" || !slices.Contains(waits, "Ending ending") || !slices.Contains(waits, "Euro no_pdf") || !slices.Contains(waits, "Rising project") ||
		slices.Contains(waits, "Over project") || slices.ContainsFunc(waits, func(one string) bool { return strings.HasPrefix(one, "Draft") }) {
		t.Errorf("these wait: %q", waits)
	}

	if euro := a.sums(a.owner, "?currency=EUR"); euro.Totals[0].Amount != 900_00 || euro.Totals[1].Amount == 0 || euro.Shares[0].Note != nil {
		t.Errorf("in euros it says %+v", euro)
	}
	if other := a.sums(a.owner, "?currency=XXX"); other.Currency != "BRL" {
		t.Errorf("a currency that nobody uses shows %s", other.Currency)
	}

	// Who does not see the values finds no page, and no way to it.
	a.allow("Team member", "core.parties.read", "contracts.read")
	bia := a.limited("bia", "all")
	a.open(bia, contractsPath+"/overview").AssertNotFound()
	a.open(bia, contractsPath).AssertPropMissing("overview")
	a.open(a.owner, contractsPath).AssertProp("overview", contractsPath+"/overview")

	// And who sees only some clients adds up only theirs.
	a.allow("Team member", "core.parties.read", "contracts.read", "contracts.values")
	caio := a.limited("caio", "assigned_accounts")
	if sums := a.sums(caio, ""); sums.Totals[0].Amount != 0 || len(sums.Waiting) != 0 || len(sums.Shares[0].Parts) != 0 {
		t.Errorf("Caio reads %+v", sums)
	}
}
