package feature_test

import (
	"encoding/json"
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

const addendaPath = "/app/contracts-addenda"

// resolve sends the answers to a question about a record, with the hidden fields of its form.
func (a *agencyTeam) resolve(browser *laraveltest.Client, record, name string, answers url.Values) *webtest.Response {
	a.t.Helper()
	sent := url.Values{}
	for _, field := range a.asked(browser, record, name).Fields {
		sent[field.Name] = field.Value
	}
	for name, values := range answers {
		sent[name] = values
	}

	return a.form(browser, http.MethodPost, record+"/asks/"+name, sent)
}

func (a *agencyTeam) asked(browser *laraveltest.Client, record, name string) (form sdk.AskForm) {
	a.t.Helper()
	if err := json.Unmarshal([]byte(a.open(browser, record+"/asks/"+name).AssertOK().Body), &form); err != nil {
		a.t.Fatal(err)
	}

	return form
}

// looks is what the answers would do. A money cell shows as its amount.
func (a *agencyTeam) looks(browser *laraveltest.Client, path string, values url.Values) (seen sdk.Outlook, shifts []string) {
	a.t.Helper()
	if err := json.Unmarshal([]byte(a.json(browser, path, map[string]any{"values": values}).AssertOK().Body), &seen); err != nil {
		a.t.Fatal(err)
	}
	say := func(cell *sdk.Cell) string {
		switch {
		case cell == nil:
			return "-"
		case cell.Kind == "worth":
			return fmt.Sprint(cell.Worth[0].Amount)
		case cell.Kind == "money", cell.Kind == "number":
			return fmt.Sprint(cell.Number)
		}

		return cell.Text + strings.TrimPrefix(cell.Label, "contracts.")
	}
	for _, one := range seen.Shifts {
		shifts = append(shifts, one.Text+strings.TrimPrefix(one.Label, "contracts.")+" "+say(one.From)+" "+say(one.To))
	}

	return seen, shifts
}

func (a *agencyTeam) assertWorth(contract, day string, want int64) {
	a.t.Helper()
	seen, _ := a.looks(a.owner, contract+"/asks/worth/look", url.Values{"on": {day}})
	if len(seen.Shifts) == 0 || seen.Shifts[0].To.Number != want {
		a.t.Errorf("on %s it is worth %+v, and not %d", day, seen, want)
	}
}

func (a *agencyTeam) termsOf(browser *laraveltest.Client, contract string) (rows []string) {
	a.t.Helper()
	page := a.open(browser, contract+"?tab=term").AssertInertia("Record").AssertProp("record.tab", "term")
	for _, panel := range page.Prop[[]sdk.Panel]("record.panels") {
		if panel.Label != "contracts.term.title" {
			continue
		}
		for _, row := range panel.Table.Rows {
			said := strings.TrimPrefix(row.Cells[0].Label, "contracts.") + " " + row.Cells[1].Text
			if len(row.Cells) > 2 && row.Cells[2].Kind == "money" {
				said += fmt.Sprint(" ", row.Cells[2].Number)
			}
			rows = append(rows, said)
		}
	}

	return rows
}

func (a *agencyTeam) assertTerms(contract string, want ...string) {
	a.t.Helper()
	if got := a.termsOf(a.owner, contract); !slices.Equal(got, want) {
		a.t.Errorf("it said %q, and not %q", got, want)
	}
}

// signedContract is one of a year that began 11 months ago, so its last period begins this month.
func (a *agencyTeam) signedContract(client, title string, more url.Values) (contract, first, today string) {
	a.t.Helper()
	today = time.Now().UTC().Format(time.DateOnly)
	first = sdk.AddMonths(today[:8]+"01", -11, 0)
	fields := url.Values{"start": {first}, "at_end": {"renew"}, "adjust": {"index"}, "adjust_name": {"IPCA"}, "adjust_months": {"12"}, "notice_days": {"30"}}
	for name, value := range more {
		fields[name] = value
	}
	contract = a.newContract(client, title, fields)
	a.resolve(a.owner, contract, "sign", url.Values{"signed_on": {first}, "place": {"paper"}, "names": {"Ana Lima\nRui Costa"}}).AssertProp("status", "Signature registered.")

	return contract, first, today
}

func TestAContractThatWasSignedOutside(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	contract := a.newContract(client, "Social media", nil)
	for _, name := range []string{"adjust", "renew", "stop", "resume", "close", "reopen", "undo", "void", "worth"} {
		a.open(a.owner, contract+"/asks/"+name).AssertNotFound()
		if name != "worth" { // It changes nothing, so there is nothing to send.
			a.form(a.owner, http.MethodPost, contract+"/asks/"+name, url.Values{"revision": {"1"}}).AssertNotFound()
		}
	}
	a.open(a.owner, addendaPath+"/new?contract="+idIn(contract)).AssertNotFound()
	tomorrow := time.Now().UTC().AddDate(0, 0, 2).Format(time.DateOnly)
	a.resolve(a.owner, contract, "sign", url.Values{"signed_on": {tomorrow}, "names": {"Ana"}}).AssertProp("errors.signed_on", "That date has not come yet.")
	a.resolve(a.owner, contract, "sign", url.Values{"names": {"Ana"}, "revision": {"7"}}).AssertProp("errors.revision", "Someone else changed this contract meanwhile. Reload the page and do it again.")
	a.resolve(a.owner, contract, "sign", url.Values{"names": {"Ana Lima"}, "signed_on": {"2026-12-01"}}).AssertProp("status", "Signature registered.")
	a.open(a.owner, contract).AssertProp("record.facts.1.cell.label", "contracts.state.outside").AssertProp("record.stays", true).
		AssertProp("record.banners.0.key", "contracts.sign.no_pdf")
	a.open(a.owner, contract+"/asks/sign").AssertNotFound()

	// What both sides signed stays as it is.
	code := a.open(a.owner, contract).Prop[string]("record.code")
	a.form(a.owner, http.MethodDelete, contract, url.Values{"code": {code}})
	a.open(a.owner, contract).AssertOK()
	a.writePaper(a.owner, contract, "<p>Another</p>", 0)
	if page := a.paper(a.owner, contract); page.Edits || page.Body != "" || page.Locked == "" {
		t.Errorf("the text is %+v", page)
	}
	a.sendContract(a.owner, http.MethodPut, contract, contractOf(client, "Renamed", url.Values{"revision": {"2"}, "deal": {dealOf(nil, monthlyLine("Other", 1_00))}}))
	page := a.open(a.owner, contract).AssertProp("record.title", "Renamed")
	if rows, _ := grid(page); len(rows) != 2 {
		t.Errorf("the services are %q", rows)
	}
	a.form(a.owner, http.MethodDelete, contract, url.Values{"code": {code}})
	a.open(a.owner, contract).AssertOK()

	// A mistake keeps its two rows, and what was signed once is never deleted.
	a.resolve(a.owner, contract, "void", url.Values{"why": {""}}).AssertProp("errors.why", "Fill in this field.")
	a.resolve(a.owner, contract, "void", url.Values{"why": {"Wrong contract"}}).AssertProp("status", "Signature voided. The contract is a draft again.")
	a.open(a.owner, contract).AssertProp("record.facts.0.cell.label", "contracts.situation.draft").AssertProp("record.stays", true)
	a.form(a.owner, http.MethodDelete, contract, url.Values{"code": {code}})
	a.open(a.owner, contract).AssertOK()
	a.resolve(a.owner, contract, "sign", url.Values{"names": {"Ana Lima"}})
	if n := countSeen(t, a.domain, `SELECT count(*) FROM mod_contracts.signatures`); n != 3 {
		t.Errorf("there are %d signatures", n)
	}
	if n := countSeen(t, a.domain, `WITH gone AS (DELETE FROM mod_contracts.contracts RETURNING 1) SELECT count(*) FROM gone`); n != 0 {
		t.Errorf("the database deleted %d contracts", n)
	}
	if n := countSeen(t, a.domain, `WITH gone AS (DELETE FROM mod_contracts.signatures RETURNING 1) SELECT count(*) FROM gone`); n != 0 {
		t.Errorf("the database deleted %d signatures", n)
	}
}

func TestSigningMakesAClientOfALead(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	fields := contractOf(client, "Website", url.Values{"client": {"new"}, "lead_name": {"Boreal"}, "lead_email": {"oi@boreal.example.com"}})
	contract := contractsPath + "/" + a.sendContract(a.owner, http.MethodPost, contractsPath, fields).AssertInertia("Record").Prop[string]("id")
	a.open(a.owner, clientsPath).AssertDontSee("Boreal")
	a.resolve(a.owner, contract, "sign", url.Values{"names": {"Boreal"}}).AssertProp("status", "Signature registered.")
	a.open(a.owner, clientsPath).AssertSee("Boreal")
}

func TestAnAdjustmentAndARenewal(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	contract, first, today := a.signedContract(client, "Social media", nil)
	month, end := today[:8]+"01", sdk.DealEnd(first, "12", "")
	yesterday := sdk.AddDays(month, -1)

	seen, shifts := a.looks(a.owner, contract+"/asks/adjust/look", url.Values{"percent": {"4.55"}, "start": {month}, "lines": {"0"}})
	if want := []string{"Social media 500000 522750", "sum.month 500000 522750"}; !slices.Equal(shifts, want) || seen.Blocked || seen.Confirm != "" {
		t.Errorf("it would do %q: %+v", shifts, seen)
	}
	if seen, _ := a.looks(a.owner, contract+"/asks/adjust/look", url.Values{"percent": {"-1"}, "start": {month}, "lines": {"0"}}); seen.Confirm == "" {
		t.Errorf("a lower value asks nothing: %+v", seen)
	}
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"-1"}, "start": {month}}).AssertProp("errors.percent", "The value goes down. Confirm that this is right.")
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"0"}, "start": {month}})
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"5"}, "start": {sdk.AddDays(month, 3)}})
	a.assertTerms(contract, "term.start "+first+".."+end+" 500000")

	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"4.55"}, "start": {month}, "source": {"IPCA"}}).AssertProp("record.tab", "term")
	a.assertTerms(contract, "term.adjust_by "+month+".."+end+" 522750", "term.start "+first+".."+yesterday+" 500000")
	a.assertWorth(contract, first, 5000_00)
	a.assertWorth(contract, yesterday, 5000_00)
	a.assertWorth(contract, month, 5227_50)
	a.assertWorth(contract, end, 5227_50)
	// 11 months of 5,000.00, one of 5,227.50, and the 2,500.00 of the start.
	total := int64(62727_50)
	if _, foot := grid(a.open(a.owner, contract+"?tab=charges")); !slices.Equal(foot, []string{fmt.Sprint("contract.total ", total)}) {
		t.Errorf("the total is %q", foot)
	}
	a.resolve(a.owner, contract, "undo", nil).AssertProp("status", "Undone. The history keeps both steps.")
	a.assertWorth(contract, month, 5000_00)
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"4.55"}, "start": {month}, "source": {"IPCA"}})

	// The text allows a renewal, so it is there at once. It can be undone too.
	next := sdk.AddDays(end, 1)
	if _, shifts := a.looks(a.owner, contract+"/asks/renew/look", url.Values{"lasts": {"6"}, "percent": {"10"}}); !slices.Equal(shifts, []string{"renew.period - " + next + ".." + sdk.DealEnd(next, "6", ""), "sum.month 522750 575025"}) {
		t.Errorf("it would do %q", shifts)
	}
	a.resolve(a.owner, contract, "renew", url.Values{"lasts": {"6"}, "percent": {"10"}})
	a.assertTerms(contract, "term.renew "+next+".."+sdk.DealEnd(next, "6", "")+" 575025", "term.adjust_by "+month+".."+end+" 522750", "term.start "+first+".."+yesterday+" 500000")
	a.resolve(a.owner, contract, "undo", nil)

	// Somebody may stop it, and let it go on again. Nothing renews a contract that stops.
	a.resolve(a.owner, contract, "stop", url.Values{"who": {"client"}, "note": {"Too expensive"}}).AssertProp("status", "The contract does not go on after its last day.")
	after, _ := time.Parse(time.DateOnly, sdk.AddDays(end, 2))
	a.agenda(after)
	a.open(a.owner, contract+"/asks/renew").AssertNotFound()
	a.resolve(a.owner, contract, "resume", nil).AssertProp("status", "The contract goes on after its last day again.")

	// The day after the last one, it renews on its own, for the same time, once.
	a.agenda(after)
	a.agenda(after)
	until := sdk.DealEnd(next, "12", "")
	a.assertTerms(contract, "term.renew "+next+".."+until+" 522750", "term.adjust_by "+month+".."+end+" 522750", "term.start "+first+".."+yesterday+" 500000")
	entry := a.open(a.owner, contract+"?tab=activity").AssertProp("record.panels.0.entries.0.label", "contracts.activity.renewed").Prop[sdk.Entry]("record.panels.0.entries.0")
	if entry.Person != "" || entry.Mine {
		t.Errorf("the system is %q", entry.Person)
	}
	a.open(a.owner, contract+"/asks/undo").AssertNotFound()
	a.assertWorth(contract, until, 5227_50)

	for query, want := range map[string]int{"?situation=running": 1, "?situation=draft": 0, "?adjust=due": 0} {
		if got := a.contracts(a.owner, query); len(got) != want {
			t.Errorf("%s finds %q", query, got)
		}
	}
}

func TestAnAddendum(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	contract, first, today := a.signedContract(client, "Social media", nil)
	month, end := today[:8]+"01", sdk.DealEnd(first, "12", "")
	// In the middle of the period of last month, whose charge has both values.
	last := sdk.AddMonths(month, -1, 0)
	middle := last[:8] + "11"
	fields := func(price int64, more url.Values) url.Values {
		sent := url.Values{"contract": {idIn(contract)}, "revision": {"0"}, "currency": {"BRL"}, "start": {middle}, "reason": {"More posts"}, "lasts": {"date"}, "end": {end},
			"deal": {dealOf(nil, monthlyLine("Social media", price), monthlyLine("Ads", 1000_00), onceLine("Shooting", 900_00))}}
		for name, value := range more {
			sent[name] = value
		}

		return sent
	}
	a.open(a.owner, addendaPath+"/new?contract="+idIn(contract)).AssertInertia("RecordForm").AssertProp("back.href", contract)
	seen, shifts := a.looks(a.owner, addendaPath+"/look", fields(6000_00, nil))
	if want := []string{"Social media 500000 600000", "Ads addendum.enters 100000", "Shooting - 90000", "sum.month 500000 700000"}; len(shifts) != 5 || !slices.Equal(shifts[:4], want) || len(seen.Notes) != 2 {
		t.Errorf("it changes %q, with %+v", shifts, seen.Notes)
	}
	a.form(a.owner, http.MethodPost, addendaPath, fields(6000_00, url.Values{"start": {first}})).AssertProp("errors.start", "Choose a date after the contract began and after its last change.")
	addendum := addendaPath + "/" + a.form(a.owner, http.MethodPost, addendaPath, fields(6000_00, nil)).AssertInertia("Record").AssertProp("record.title", "Addendum 1").Prop[string]("id")
	a.form(a.owner, http.MethodPost, addendaPath, fields(6000_00, nil)).AssertNotFound() // One draft at a time.
	a.assertWorth(contract, today, 5000_00)

	a.writePaper(a.owner, addendum, `<p>From <span data-field="addendum.start"></span></p>`, 0).AssertProp("status", "The text was saved.")
	if page := a.paper(a.owner, addendum); valueOf(page, "addendum.after") == valueOf(page, "addendum.before") || !strings.Contains(valueOf(page, "values.monthly"), "7,000.00") || valueOf(page, "contract.code") == "" {
		t.Errorf("the fields are %+v", page.Fields)
	}

	// Another change came first, so somebody checks the draft before it counts.
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"10"}, "start": {last}})
	a.resolve(a.owner, addendum, "sign", url.Values{"names": {"Ana"}}).AssertSee("The contract changed after this addendum was written")
	a.form(a.owner, http.MethodPut, addendum, fields(6000_00, url.Values{"revision": {"1"}})).AssertProp("status", "The addendum was saved. The contract has not changed yet.")
	a.resolve(a.owner, addendum, "sign", url.Values{"names": {"Ana"}}).AssertProp("id", idIn(contract)).AssertProp("record.tab", "term")
	a.assertTerms(contract, "addendum.name "+middle+".."+end+" 700000", "term.adjust_by "+last+".."+sdk.AddDays(middle, -1)+" 550000", "term.start "+first+".."+sdk.AddDays(last, -1)+" 500000")
	a.assertWorth(contract, sdk.AddDays(middle, -1), 5500_00)
	a.assertWorth(contract, middle, 7000_00)

	// By hand: the month has n days, 10 of them with 5,500.00 and the others with 7,000.00.
	from, _ := time.Parse(time.DateOnly, last)
	days := int64(from.AddDate(0, 1, -1).Day())
	mixed := (10*5500_00 + (days-10)*7000_00) / days
	found := false
	for _, row := range a.open(a.owner, contract+"?tab=charges").Prop[sdk.Grid]("record.panels.0.table").Rows {
		if strings.HasPrefix(row.Cells[1].Text, last) {
			found = row.Cells[1].Mark != nil && row.Cells[1].Mark.Label == "contracts.charge.mixed"
			if got := row.Cells[2].Number; got < mixed-1 || got > mixed+1 {
				t.Errorf("the mixed month is %d, and not %d", got, mixed)
			}
		}
	}
	if !found {
		t.Error("no charge adds up two values")
	}

	// A signed one only goes away when the signature was a mistake, and nothing deletes it.
	a.open(a.owner, addendum).AssertProp("record.locked", true)
	a.open(a.owner, addendum+"/edit").AssertNotFound()
	a.form(a.owner, http.MethodPut, addendum, fields(1_00, url.Values{"revision": {"3"}})).AssertNotFound()
	a.open(a.owner, contract+"/asks/undo").AssertNotFound()
	a.resolve(a.owner, addendum, "void", url.Values{"why": {"Wrong file"}}).AssertProp("status", "Signature voided. The addendum is a draft again.")
	a.assertWorth(contract, middle, 5500_00)
	a.form(a.owner, http.MethodDelete, addendum, nil)
	a.open(a.owner, addendum).AssertOK()

	// The text of the contract says what was signed, and nothing of what came later.
	if value := valueOf(a.paper(a.owner, contract), "values.monthly"); !strings.Contains(value, "5,000.00") {
		t.Errorf("the contract says %q", value)
	}
}

func TestAContractThatDoesNotRenewNeedsAnAddendum(t *testing.T) {
	a := newContractTeam(t)
	contract, _, today := a.signedContract(a.newClient(a.owner, "Aurora"), "Social media", url.Values{"at_end": {"warn"}})
	a.open(a.owner, contract).AssertProp("record.facts.0.cell.label", "contracts.situation.ending").AssertProp("record.banners.0.key", "contracts.banner.ends")
	page := a.resolve(a.owner, contract, "renew", url.Values{"lasts": {"12"}}).AssertInertia("Record").AssertProp("record.title", "Addendum 1")
	a.assertWorth(contract, today, 5000_00)
	a.open(a.owner, contract).AssertProp("record.facts.0.cell.label", "contracts.situation.ending")
	addendum := addendaPath + "/" + page.Prop[string]("id")
	a.resolve(a.owner, addendum, "sign", url.Values{"names": {"Ana"}})
	a.open(a.owner, contract).AssertProp("record.facts.0.cell.label", "contracts.situation.running")
}

func TestTheEndOfAContract(t *testing.T) {
	a := newContractTeam(t)
	contract, first, today := a.signedContract(a.newClient(a.owner, "Aurora"), "Social media", url.Values{"lasts": {"24"}})
	answers := url.Values{"asked_on": {today}, "last": {sdk.AddDays(first, -1)}, "why": {"client"}}
	a.resolve(a.owner, contract, "close", answers).AssertProp("errors.last", "The last day comes before the first one.")
	month := today[:8] + "01"
	last := sdk.AddDays(sdk.AddMonths(month, 1, 0), 9) // Ten days of the next month.
	answers.Set("last", last)
	answers.Set("penalty", "1500.50")
	seen, shifts := a.looks(a.owner, contract+"/asks/close/look", answers)
	if len(shifts) != 3 || shifts[0] != "close.gone - 11" || shifts[2] != "close.penalty - 150050" || len(seen.Notes) == 0 {
		t.Errorf("it would do %q: %+v", shifts, seen.Notes)
	}
	a.resolve(a.owner, contract, "close", answers).AssertSee("The contract closes on")
	a.open(a.owner, contract).AssertProp("record.facts.0.cell.label", "contracts.situation.ending").AssertPropMissing("record.turns")
	for _, name := range []string{"adjust", "renew", "stop", "close", "undo", "void"} {
		a.open(a.owner, contract+"/asks/"+name).AssertNotFound()
	}
	after, _ := time.Parse(time.DateOnly, sdk.AddDays(last, 2))
	a.agenda(after) // It does not renew.
	a.assertTerms(contract, "term.closed "+last, "term.start "+first+".."+last+" 500000")
	a.resolve(a.owner, contract, "reopen", nil).AssertProp("status", "The closing was undone.")
	a.assertTerms(contract, "term.start "+first+".."+sdk.DealEnd(first, "24", "")+" 500000")
}

// The list and the page choose the situation in two ways, which have to agree.
func TestTheSituationsOfTheList(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	today := time.Now().UTC().Format(time.DateOnly)
	a.newContract(client, "draft", nil)
	for title, more := range map[string]url.Values{
		"coming": {"start": {sdk.AddDays(today, 10)}}, "running": {"start": {today}, "lasts": {"open"}}, "ending": {"start": {sdk.AddDays(today, -100)}, "lasts": {"date"}, "end": {sdk.AddDays(today, 60)}},
		"over": {"start": {sdk.AddDays(today, -100)}, "lasts": {"date"}, "end": {sdk.AddDays(today, -3)}}, "running later": {"start": {today}, "lasts": {"date"}, "end": {sdk.AddDays(today, 63)}},
	} {
		contract := a.newContract(client, title, more)
		a.resolve(a.owner, contract, "sign", url.Values{"names": {"Ana"}}).AssertProp("status", "Signature registered.")
	}
	for _, row := range a.open(a.owner, contractsPath).Prop[[]sdk.Row]("list.rows") {
		want, _, _ := strings.Cut(row.Title, " ")
		if got := row.Cells[0].Label; got != "contracts.situation."+want {
			t.Errorf("%s is %s", row.Title, got)
		}
		if got := a.contracts(a.owner, "?situation="+want); !slices.Contains(got, row.Title) || want != "running" && len(got) != 1 {
			t.Errorf("%s finds %q", want, got)
		}
	}
}

// Whoever does not see the values learns what is in force and until when, and no amount, in any answer.
func TestTheValuesOfASignedContractAreNowhereElse(t *testing.T) {
	a := newContractTeam(t)
	a.allow("Team member", "core.parties.read", "contracts.read")
	bia := a.limited("bia", "all")
	contract, first, today := a.signedContract(a.newClient(a.owner, "Aurora"), "Social media", url.Values{"deal": {dealOf(nil, monthlyLine("Social media", 3219_87))}})
	month := today[:8] + "01"
	a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"17.43"}, "start": {month}, "source": {"IPCA 7777"}})
	addendum := addendaPath + "/" + a.form(a.owner, http.MethodPost, addendaPath, url.Values{"contract": {idIn(contract)}, "revision": {"0"}, "currency": {"BRL"}, "start": {sdk.AddDays(month, 1)},
		"reason": {"Pays 8888 now"}, "lasts": {"open"}, "deal": {dealOf(nil, monthlyLine("Social media", 8888_88))}}).AssertInertia("Record").Prop[string]("id")

	// 3,219.87 + 17.43% = 3,781.09
	hides := func(where, body string) {
		t.Helper()
		body = random.ReplaceAllString(body, "")
		for _, secret := range []string{"3219", "3,219", "3.219", "3781", "3,781", "3.781", "1743", "17.43", "17,43", "7777", "8888", "8,888"} {
			if at := strings.Index(body, secret); at >= 0 {
				t.Errorf("%s says %s: %s", where, secret, body[max(0, at-120):min(len(body), at+60)])
			}
		}
	}
	for _, path := range []string{contract, contract + "?tab=term", contract + "?tab=activity", contractsPath, contractsPath + "?situation=running", contractsPath + "?adjust=due", searchPath + "?q=addendum", searchPath + "?q=social"} {
		hides(path, a.open(bia, path).AssertOK().Body)
	}
	hides("the export", unzipped(t, exported(a, bia, contractsPath, idIn(contract))))
	for _, part := range []string{"contract", "changes"} {
		if answer := a.open(bia, contract+"/export?format=json&parts="+part); answer.Status == http.StatusOK && strings.HasPrefix(answer.Body, "PK") {
			hides("the part "+part, unzipped(t, answer.Body))
		} else {
			hides("the part "+part, answer.Body)
		}
	}
	a.assertHasTerm(bia, contract, first)
	for _, name := range []string{"adjust", "renew", "worth", "undo", "close", "stop", "sign", "void"} {
		if answer := a.open(bia, contract+"/asks/"+name); answer.Status == http.StatusOK {
			hides("the question "+name, answer.Body)
		}
	}
	for _, name := range []string{"adjust", "renew", "worth"} {
		a.open(bia, contract+"/asks/"+name).AssertNotFound()
		a.json(bia, contract+"/asks/"+name+"/look", map[string]any{"values": url.Values{"on": {today}, "percent": {"1"}}}).AssertNotFound()
	}
	for _, path := range []string{addendum, addendum + "/edit", addendum + "/paper", addendaPath + "/new?contract=" + idIn(contract), addendum + "/asks/sign"} {
		a.open(bia, path).AssertNotFound()
	}
	a.json(bia, addendum+"/look", map[string]any{"values": url.Values{}}).AssertNotFound()
	a.json(bia, addendaPath+"/look", map[string]any{"values": url.Values{"contract": {idIn(contract)}}}).AssertNotFound()
	a.form(bia, http.MethodDelete, addendum, nil).AssertNotFound()
	a.open(a.owner, addendum).AssertOK()

	// Who sees the values without the permission to change contracts changes nothing.
	a.allow("Team member", "core.parties.read", "contracts.read", "contracts.values")
	a.open(bia, addendum).AssertOK()
	a.assertWorth(contract, today, 3781_09)
	a.open(bia, contract+"/asks/worth").AssertOK()
	for _, name := range []string{"adjust", "renew", "undo", "close", "stop"} {
		a.open(bia, contract+"/asks/"+name).AssertNotFound()
		a.form(bia, http.MethodPost, contract+"/asks/"+name, url.Values{"revision": {"3"}}).AssertNotFound()
	}
	a.form(bia, http.MethodPost, addendum+"/asks/sign", url.Values{"names": {"Bia"}}).AssertNotFound()
	a.open(bia, addendum+"/edit").AssertNotFound()

	// Who works with other clients finds nothing.
	outside := a.limited("caio", "assigned_accounts")
	for _, path := range []string{contract, addendum, contract + "/asks/worth", addendum + "/paper"} {
		a.open(outside, path).AssertNotFound()
	}
}

func (a *agencyTeam) assertHasTerm(browser *laraveltest.Client, contract, first string) {
	a.t.Helper()
	rows := a.termsOf(browser, contract)
	if len(rows) == 0 || !strings.Contains(strings.Join(rows, " "), first) {
		a.t.Errorf("they do not learn what is in force: %q", rows)
	}
}

func TestAnEarlyAdjustmentInBrazil(t *testing.T) {
	a := newContractTeam(t)
	contract, _, today := a.signedContract(a.newClient(a.owner, "Aurora"), "Social media", nil)
	answers := url.Values{"percent": {"5"}, "start": {today[:8] + "01"}, "lines": {"0"}}
	warns := func() bool {
		seen, _ := a.looks(a.owner, contract+"/asks/adjust/look", answers)

		return slices.ContainsFunc(seen.Notes, func(note sdk.Note) bool { return note.Key == "brazil.deal.early" })
	}
	if warns() {
		t.Error("the law of Brazil is in an agency that does not use it")
	}
	activation(a.owner, a.domain, "brazil", true)
	if !warns() {
		t.Error("nothing warns that eleven months are too few")
	}
}
