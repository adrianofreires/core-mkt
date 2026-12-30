package feature_test

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What this delivery promises: many contracts rise at once only by what each one says, and whatever needs a decision stays.
func TestAdjustingManyContracts(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	long := func(title string, more url.Values) string {
		fields := url.Values{"lasts": {"24"}}
		for name, value := range more {
			fields[name] = value
		}
		contract, _, _ := a.signedContract(client, title, fields)

		return contract
	}
	index := long("Index", nil)
	spaced := long("Spaced", url.Values{"adjust_name": {"ipca "}})
	other := long("Other", url.Values{"adjust_name": {"IGP-M"}})
	fixed := long("Fixed", url.Values{"adjust": {"fixed"}, "adjust_rate": {"3"}})
	none := long("None", url.Values{"adjust": {""}})
	share := long("Share", url.Values{"deal": {dealOf(nil, sdk.DealLine{Name: "Sales", Money: sdk.MoneyAgency, Bill: sdk.BillShare, Quantity: 1, Percent: 5_00, Base: "Net sales"})}})
	short, first, today := a.signedContract(client, "Short", nil)
	draft := a.newContract(client, "Draft", nil)
	over := a.lasting(client, "Over", sdk.AddDays(today, -400), sdk.AddDays(today, -3), url.Values{"adjust": {"index"}, "adjust_name": {"IPCA"}, "adjust_months": {"12"}})
	far := a.lasting(client, "Far", sdk.AddDays(today, -10), sdk.AddDays(today, 1000), url.Values{"adjust": {"index"}, "adjust_name": {"IPCA"}, "adjust_months": {"12"}})
	all := []string{index, spaced, other, fixed, none, share, short, draft, over, far}

	asked := answerOf(t, a.bulk(a.owner, contractsPath, "adjust", all, nil, map[string]any{"check": true, "values": nil}))
	names := map[string]string{}
	texts := []string{}
	for _, field := range asked.Fields {
		names[field.Text], texts = field.Name, append(texts, field.Text+field.Label)
	}
	if want := []string{"IGP-M, in % (1 of those chosen)", "IPCA, in % (2 of those chosen)", "contracts.adjust.source"}; len(texts) != 3 || !strings.EqualFold(strings.Join(texts, "|"), strings.Join(want, "|")) {
		t.Fatalf("it asks %q", texts)
	}
	percents := func(igpm, ipca string) url.Values {
		values := url.Values{"source": {"Bank, 12 months"}}
		for text, name := range names {
			switch {
			case strings.HasPrefix(text, "IGP-M"):
				values.Set(name, igpm)
			case text != "":
				values.Set(name, ipca)
			}
		}

		return values
	}
	day := sdk.AddMonths(first, 12, 0)
	stay := []string{
		"It has only a commission, which has no adjustment: Share", "It is not signed yet: Draft", "Its last day has passed. Renew or close it first: Over",
		"The contract has no adjustment. Use an addendum: None", "There is no new period before its last day: Short",
	}
	check := func(got changed, count int, more ...string) {
		t.Helper()
		reasons := []string{}
		for _, left := range got.Left {
			if !strings.HasPrefix(left.Why, "The next one is only on ") {
				reasons = append(reasons, left.Why+": "+strings.Join(left.Names, ", "))
			}
		}
		slices.Sort(reasons)
		want := append(slices.Clone(stay), more...)
		slices.Sort(want)
		if got.Count != count || !slices.Equal(reasons, want) || len(got.Left) != len(want)+1 {
			t.Errorf("%d rise, and these stay: %q. Want %d and %q", got.Count, reasons, count, want)
		}
	}
	preview := func(values url.Values) (changed, []string) {
		t.Helper()
		got := answerOf(t, a.bulk(a.owner, contractsPath, "adjust", all, values, map[string]any{"check": true}))
		shifts := []string{}
		for _, shift := range got.Seen.Shifts {
			shifts = append(shifts, fmt.Sprint(shift.Text, " ", shift.From.Number, " ", shift.To.Number))
		}
		slices.Sort(shifts)

		return got, shifts
	}

	// One index has no number yet, and the other goes down.
	got, shifts := preview(percents("-1", ""))
	check(got, 1, "The percentage is missing: Index, Spaced", "A negative number lowers the amount, and that is done one contract at a time, on its page: Other")
	if !slices.Equal(shifts, []string{"Fixed 500000 515000"}) {
		t.Errorf("it would do %q", shifts)
	}
	got, shifts = preview(percents("10", "4.55"))
	check(got, 4)
	if want := []string{"Fixed 500000 515000", "Index 500000 522750", "Other 500000 550000", "Spaced 500000 522750"}; !slices.Equal(shifts, want) || len(got.Seen.Notes) > 0 {
		t.Errorf("it would do %q, with %v", shifts, got.Seen.Notes)
	}
	a.assertWorth(index, day, 5000_00) // The check changes nothing.

	got = a.change(a.owner, contractsPath, "adjust", all, percents("10", "4.55"))
	check(got, 4)
	if !strings.HasPrefix(got.Notice, "4 contracts adjusted.") {
		t.Errorf("it says %q", got.Notice)
	}
	a.assertWorth(index, sdk.AddDays(day, -1), 5000_00)
	a.assertWorth(index, day, 5227_50)
	a.assertWorth(other, day, 5500_00)
	a.assertWorth(fixed, day, 5150_00)
	a.assertWorth(none, day, 5000_00)
	a.open(a.owner, index+"?tab=activity").AssertProp("record.panels.0.entries.0.label", "contracts.activity.adjusted")

	// Again, there is nothing to do: the next one is a year later. And each one can be undone.
	if got := a.change(a.owner, contractsPath, "adjust", []string{index, fixed}, nil); got.Count != 0 {
		t.Errorf("%d rose twice", got.Count)
	}
	a.resolve(a.owner, index, "undo", nil).AssertProp("status", "Undone. The history keeps both steps.")
	a.assertWorth(index, day, 5000_00)
}

func TestChangingManyContracts(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	signed, _, today := a.signedContract(client, "Signed", nil)
	draft := a.newContract(client, "Draft", nil)
	both := []string{signed, draft}
	bia := a.limited("bia", "all")
	a.allow("Team member", "core.parties.read", "contracts.read", "contracts.values")

	assertChanged(t, a.change(a.owner, contractsPath, "owner", both, url.Values{"owner": {a.member("bia")}}), 2, "")
	assertChanged(t, a.change(a.owner, contractsPath, "owner", both, url.Values{"owner": {a.member("bia")}}), 0, "Already like that: Signed, Draft")
	if got := a.contracts(bia, "?tab=mine"); len(got) != 2 {
		t.Errorf("Bia answers for %q", got)
	}
	if got := a.change(a.owner, contractsPath, "owner", both, url.Values{"owner": {sdk.NewID()}}); len(got.Errors) != 1 {
		t.Errorf("nobody answers for them: %+v", got)
	}
	asked := answerOf(t, a.bulk(a.owner, contractsPath, "type", both, nil, map[string]any{"check": true, "values": nil}))
	kind := asked.Fields[0].Options[1].Value
	assertChanged(t, a.change(a.owner, contractsPath, "type", both, url.Values{"type": {kind}}), 2, "")
	a.assertWorth(signed, today, 5000_00) // What was agreed stays.

	// Who only reads changes nothing, and what was signed is never deleted.
	for _, action := range []string{"adjust", "owner", "type", "delete"} {
		a.bulk(bia, contractsPath, action, both, nil, nil).AssertNotFound()
	}
	gone := answerOf(t, a.bulk(a.owner, contractsPath, "delete", both, nil, map[string]any{"confirm": 1}))
	assertChanged(t, gone, 1, "Somebody signed this once, so it is never deleted. Its history has to stay here.: Signed")
	if got := a.contracts(a.owner, ""); !slices.Equal(got, []string{"Signed"}) {
		t.Errorf("these are left: %q", got)
	}
}
