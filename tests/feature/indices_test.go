package feature_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com"
	"go.laravel.com/config"

	"github.com/adrianofreires/core-mkt/bootstrap"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
	"github.com/adrianofreires/core-mkt/tests"
)

// centralBank plays the service of the indices: each month changes by the hundredths of rates, until the month out.
type centralBank struct {
	mu    sync.Mutex
	rates map[string]string // By the number of the series.
	out   string
	down  bool
	asked []string
}

func (b *centralBank) RoundTrip(r *http.Request) (*http.Response, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.asked = append(b.asked, r.URL.String())
	if b.down {
		return nil, errors.New("no route to host")
	}
	month := func(name string) string {
		day := r.URL.Query().Get(name)

		return day[6:] + "-" + day[3:5]
	}
	series := strings.Split(strings.TrimPrefix(r.URL.Path, "/dados/serie/bcdata.sgs."), "/")[0]
	all := []map[string]string{}
	for at := month("dataInicial"); at <= min(month("dataFinal"), b.out); at = sdk.AddToMonth(at, 1) {
		all = append(all, map[string]string{"data": "01/" + sdk.MonthText(at), "valor": b.rates[series]})
	}
	status := http.StatusOK
	body, _ := json.Marshal(all)
	if len(all) == 0 {
		status, body = http.StatusNotFound, []byte(`{"error":"Value(s) not found"}`)
	}

	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(body))), Request: r}, nil
}

func newIndexTeam(t *testing.T) (*agencyTeam, *centralBank) {
	t.Helper()
	bank := &centralBank{rates: map[string]string{"433": "1.00", "189": "-1.00", "188": "0.50"}, out: "2999-12"}
	options := bootstrap.Options()
	build := options.Services
	options.Services = func(env *config.Env, app *laravel.App) any {
		all := build(env, app).(*services.Services)
		all.Lookups.Transport = bank

		return all
	}
	a := newTeamOn(t, tests.NewFrom(t, options, tests.Shared(t)))
	a.charges("USD", "BRL", "EUR")
	activation(a.owner, a.domain, "brazil", true)

	return a, bank
}

type searched struct {
	Name, Result, Last string
	Run, Back          *struct {
		sdk.IndexRun
		Value string
	}
}

func (a *agencyTeam) search(path string, body any) (found []searched) {
	a.t.Helper()
	var answer struct{ Indices []searched }
	if err := json.Unmarshal([]byte(a.json(a.owner, path, body).AssertOK().Body), &answer); err != nil {
		a.t.Fatal(err)
	}

	return answer.Indices
}

// spanIn is what a question searches, or an empty one.
func spanIn(form sdk.AskForm) (span sdk.IndexSpan) {
	for _, field := range form.Fields {
		if field.Kind == sdk.FieldIndex {
			span = field.Spans[0]
		}
	}

	return span
}

// monthsOfTerm are those that the page keeps for the last change.
func (a *agencyTeam) monthsOfTerm(contract string) (source string, months []string) {
	a.t.Helper()
	for _, panel := range a.open(a.owner, contract+"?tab=term").Prop[[]sdk.Panel]("record.panels") {
		if panel.Label != "contracts.term.title" {
			continue
		}
		for _, fact := range panel.Table.Rows[0].Details {
			switch fact.Label {
			case "contracts.adjust.source":
				source = fact.Cell.Text
			case "contracts.adjust.months":
				months = strings.Split(fact.Cell.Text, "\n")
			}
		}
	}

	return source, months
}

const (
	twelveOfOne = 12_68 // 1.01^12 - 1
	aYearOfIt   = "12.68"
)

// What this delivery promises: the percentage is what the published months make, and nothing leaves before somebody asks.
func TestSearchingTheIndexOfAContract(t *testing.T) {
	a, bank := newIndexTeam(t)
	contract, first, _ := a.signedContract(a.newClient(a.owner, "Aurora"), "Social media", url.Values{"lasts": {"36"}, "adjust_name": {"ipca/IBGE"}})
	from := sdk.AddToMonth(first[:7], -1)
	to := sdk.AddToMonth(from, 11)
	form := a.asked(a.owner, contract, "adjust")
	want := sdk.IndexSpan{Name: "IPCA", Publisher: "IBGE", Texts: "brazil.index.", From: from, To: to}
	if got := spanIn(form); got != want {
		t.Fatalf("it searches %+v", got)
	}
	if len(bank.asked) > 0 {
		t.Fatalf("it asked before somebody pressed the button: %q", bank.asked)
	}

	found := a.search(contract+"/asks/adjust/find", nil)
	if len(found) != 1 || found[0].Result != "found" || found[0].Run.Percent != twelveOfOne || found[0].Run.Value != aYearOfIt || len(found[0].Run.Months) != 12 {
		t.Fatalf("it found %+v", found)
	}
	// Only the index and the months leave.
	if want := fmt.Sprintf("https://api.bcb.gov.br/dados/serie/bcdata.sgs.433/dados?formato=json&dataInicial=01/%s&dataFinal=01/%s",
		sdk.MonthText(sdk.AddToMonth(from, -sdk.IndexBack)), sdk.MonthText(to)); !slices.Equal(bank.asked, []string{want}) {
		t.Errorf("it asked %q, want %s", bank.asked, want)
	}
	source := found[0].Run.Source
	if !strings.HasPrefix(source, "IPCA from "+sdk.MonthText(from)+" to "+sdk.MonthText(to)+", Banco Central, looked up on ") {
		t.Errorf("the source is %q", source)
	}

	start := sdk.AddMonths(first, 12, 0)
	a.resolve(a.owner, contract, "adjust", url.Values{"found": {to}, "percent": {aYearOfIt}, "source": {source}, "start": {start}, "lines": {"0"}}).AssertPropMissing("errors.percent")
	a.assertWorth(contract, start, 5634_00)
	kept, months := a.monthsOfTerm(contract)
	if kept != source || len(months) != 12 || months[0] != sdk.MonthText(from)+": 1%" {
		t.Errorf("the page keeps %q and %q", kept, months)
	}

	// The next one goes on from the last month, so none counts twice.
	form = a.asked(a.owner, contract, "adjust")
	if span := spanIn(form); span.From != sdk.AddToMonth(to, 1) || !span.Fixed {
		t.Errorf("the next one uses %+v", span)
	}
}

func TestAMonthThatIsNotOut(t *testing.T) {
	a, bank := newIndexTeam(t)
	contract, first, _ := a.signedContract(a.newClient(a.owner, "Aurora"), "Social media", url.Values{"lasts": {"36"}})
	from := sdk.AddToMonth(first[:7], -1)
	to := sdk.AddToMonth(from, 11)
	bank.out = sdk.AddToMonth(to, -1)

	one := a.search(contract+"/asks/adjust/find", nil)[0]
	if one.Result != "late" || one.Run.Missing != to || one.Run.Percent != 0 || one.Run.Source != "" {
		t.Errorf("without the last month: %+v", one.Run)
	}
	if one.Back == nil || one.Back.From != sdk.AddToMonth(from, -1) || one.Back.To != bank.out || one.Back.Percent != twelveOfOne || len(one.Back.Months) != 12 {
		t.Fatalf("until the month before: %+v", one.Back)
	}
	send := func(found, percent, source string) url.Values {
		return url.Values{"found": {found}, "percent": {percent}, "source": {source}, "start": {sdk.AddMonths(first, 12, 0)}, "lines": {"0"}}
	}
	// A month that nobody may use, and one that is not out.
	a.resolve(a.owner, contract, "adjust", send(sdk.AddToMonth(to, 1), aYearOfIt, "")).AssertProp("errors.percent", "Someone else changed this contract meanwhile. Reload the page and do it again.")
	a.resolve(a.owner, contract, "adjust", send(to, aYearOfIt, "Mine"))
	if source, months := a.monthsOfTerm(contract); source != "Mine" || months != nil {
		t.Errorf("months that are not out came from %q: %q", source, months)
	}
	a.resolve(a.owner, contract, "undo", nil)
	// A number that somebody wrote after the search is theirs.
	a.resolve(a.owner, contract, "adjust", send(bank.out, "5", one.Back.Source))
	if source, months := a.monthsOfTerm(contract); source != "IPCA" || months != nil {
		t.Errorf("another number says that it came from %q: %q", source, months)
	}
	a.resolve(a.owner, contract, "undo", nil)
	a.resolve(a.owner, contract, "adjust", send(bank.out, aYearOfIt, one.Back.Source))
	if source, months := a.monthsOfTerm(contract); source != one.Back.Source || len(months) != 12 {
		t.Errorf("until the month before, it keeps %q: %q", source, months)
	}
}

func TestAContractWithoutTheSearch(t *testing.T) {
	a, bank := newIndexTeam(t)
	client := a.newClient(a.owner, "Aurora")
	contract, first, _ := a.signedContract(client, "Social media", url.Values{"lasts": {"36"}})
	other, _, _ := a.signedContract(client, "Another index", url.Values{"lasts": {"36"}, "adjust_name": {"IPCA-E"}})
	about := func(contract string) (keys []string, searches bool) {
		t.Helper()
		form := a.asked(a.owner, contract, "adjust")
		for _, line := range form.About {
			keys = append(keys, line.Key)
		}

		return keys, spanIn(form) != (sdk.IndexSpan{})
	}
	typed := func(contract string) {
		t.Helper()
		a.json(a.owner, contract+"/asks/adjust/find", nil).AssertNotFound()
		a.resolve(a.owner, contract, "adjust", url.Values{"percent": {"5"}, "source": {"Typed"}, "start": {sdk.AddMonths(first, 12, 0)}, "lines": {"0"}})
		a.assertWorth(contract, sdk.AddMonths(first, 12, 0), 5250_00)
	}

	if keys, searches := about(other); searches || !slices.Contains(keys, "brazil.index.unknown") {
		t.Errorf("an index that the module does not know: %q", keys)
	}
	typed(other)

	bank.down = true
	if found := a.search(contract+"/asks/adjust/find", nil); found[0].Result != "down" || found[0].Run != nil {
		t.Errorf("without the service: %+v", found)
	}
	asked := len(bank.asked)

	a.sendFrom(a.owner, brazilPath, http.MethodPut, brazilPath, map[string]any{"on": []string{"cnpj", "cep"}})
	if keys, searches := about(contract); searches || !slices.Contains(keys, "brazil.index.off") {
		t.Errorf("with the search off: %q", keys)
	}
	a.json(a.owner, contract+"/asks/adjust/find", nil).AssertNotFound()
	activation(a.owner, a.domain, "brazil", false)
	if keys, searches := about(contract); searches || len(keys) != 1 {
		t.Errorf("without the module: %q", keys)
	}
	typed(contract)
	if len(bank.asked) != asked {
		t.Errorf("it asked %q", bank.asked[asked:])
	}
}

func TestSearchingTheIndicesOfManyContracts(t *testing.T) {
	a, bank := newIndexTeam(t)
	client := a.newClient(a.owner, "Aurora")
	sign := func(title string, more url.Values) string {
		fields := url.Values{"lasts": {"36"}}
		for name, value := range more {
			fields[name] = value
		}
		contract, _, _ := a.signedContract(client, title, fields)

		return contract
	}
	one := sign("One", nil)
	inpc := sign("Inpc", url.Values{"adjust_name": {"INPC"}})
	fell := sign("Fell", url.Values{"adjust_name": {"IGP-M"}})
	// It began a month before, so its months are out before those of the others.
	first := sdk.AddMonths(time.Now().UTC().Format(time.DateOnly)[:8]+"01", -11, 0)
	before := a.lasting(client, "Before", sdk.AddMonths(first, -1, 0), sdk.AddMonths(first, 40, 0), url.Values{"adjust": {"index"}, "adjust_name": {"IPCA"}, "adjust_months": {"12"}})
	all := []string{one, inpc, fell, before}
	bank.out = sdk.AddToMonth(first[:7], 9)

	ids := []string{}
	for _, contract := range all {
		ids = append(ids, idIn(contract))
	}
	found := a.search(contractsPath+"/bulk/find", map[string]any{"action": "adjust", "ids": ids})
	if len(found) != 3 || len(bank.asked) != 3 {
		t.Fatalf("it asked %d times: %+v", len(bank.asked), found)
	}
	asked := answerOf(t, a.bulk(a.owner, contractsPath, "adjust", all, nil, map[string]any{"check": true, "values": nil}))
	fields := map[string]string{}
	for _, field := range asked.Fields {
		fields[strings.Split(field.Text, ",")[0]] = field.Name
	}
	check := func(values url.Values) (raised []string, left []string) {
		t.Helper()
		got := answerOf(t, a.bulk(a.owner, contractsPath, "adjust", all, values, map[string]any{"check": true}))
		if got.Seen != nil {
			for _, shift := range got.Seen.Shifts {
				raised = append(raised, fmt.Sprint(shift.Text, " ", shift.To.Number))
			}
		}
		for _, reason := range got.Left {
			left = append(left, reason.Why+": "+strings.Join(reason.Names, ", "))
		}
		slices.Sort(raised)
		slices.Sort(left)

		return raised, left
	}
	late := sdk.MonthText(sdk.AddToMonth(first[:7], 10))
	raised, left := check(url.Values{"found": {bank.out}})
	if want := []string{"Before 563400"}; !slices.Equal(raised, want) {
		t.Errorf("these rise: %q, want %q", raised, want)
	}
	if want := []string{"The IGP-M of " + late + " is not out: Fell", "The INPC of " + late + " is not out: Inpc", "The IPCA of " + late + " is not out: One"}; !slices.Equal(left, want) {
		t.Errorf("these stay: %q, want %q", left, want)
	}
	if raised, _ := check(nil); len(raised) > 0 {
		t.Errorf("without the search, these rise: %q", raised)
	}

	bank.out = "2999-12"
	a.search(contractsPath+"/bulk/find", map[string]any{"action": "adjust", "ids": ids})
	raised, left = check(url.Values{"found": {"2026-01"}})
	if len(raised) != 3 || len(left) != 1 || left[0] != "The index came to -11.36%: decide it on its page: Fell" {
		t.Errorf("with every month, these rise: %q, and these stay: %q", raised, left)
	}
	// What somebody types counts for all of the index.
	raised, _ = check(url.Values{"found": {"2026-01"}, fields["IPCA"]: {"2"}})
	if !slices.Contains(raised, "Before 510000") || !slices.Contains(raised, "One 510000") {
		t.Errorf("with a number of somebody, these rise: %q", raised)
	}
	if got := a.change(a.owner, contractsPath, "adjust", all, url.Values{"found": {"2026-01"}}); got.Count != 3 {
		t.Errorf("%d rose: %+v", got.Count, got)
	}
	if source, months := a.monthsOfTerm(one); !strings.HasPrefix(source, "IPCA from ") || len(months) != 12 {
		t.Errorf("it keeps %q: %q", source, months)
	}
}

// Whoever may not change contracts finds no search either.
func TestWhoSearchesAnIndex(t *testing.T) {
	a, bank := newIndexTeam(t)
	contract, _, _ := a.signedContract(a.newClient(a.owner, "Aurora"), "Social media", url.Values{"lasts": {"36"}})
	bia := a.limited("bia", "all")
	a.allow("Team member", "core.parties.read", "contracts.read", "contracts.values")
	a.json(bia, contract+"/asks/adjust/find", nil).AssertNotFound()
	a.json(bia, contractsPath+"/bulk/find", map[string]any{"action": "adjust", "ids": []string{idIn(contract)}}).AssertNotFound()
	a.json(a.owner, contractsPath+"/bulk/find", map[string]any{"action": "owner", "ids": []string{idIn(contract)}}).AssertNotFound()
	a.json(a.owner, contractsPath+"/bulk/find", map[string]any{"action": "adjust", "ids": []string{sdk.NewID()}}).AssertNotFound()
	a.json(a.owner, lookupsPath, map[string]string{"country": "BR", "kind": "indices", "number": "1"}).AssertNotFound()
	if len(bank.asked) > 0 {
		t.Errorf("it asked %q", bank.asked)
	}
}

func TestTheSettingsOfTheLaw(t *testing.T) {
	a, _ := newIndexTeam(t)
	a.open(a.owner, brazilPath).AssertProp("on", []any{"cnpj", "cep", "indices"}).AssertProp("laws", []any{"brazil.law_early", "brazil.law_foreign", "brazil.law_signature"})
	contract := a.newContract(a.newClient(a.owner, "Aurora"), "Social media", nil)
	unsaid := func() any { return a.open(a.owner, contract+"?tab=signing").Prop[map[string]any]("signing")["unsaid"] }
	write := func(text string, seen int) {
		t.Helper()
		a.writePaper(a.owner, contract, text, seen)
	}
	if got := unsaid(); got != nil {
		t.Errorf("nobody wrote the text, and it warns %v", got)
	}
	write("<p>Both sides sign.</p>", 0)
	if got := fmt.Sprint(unsaid()); got != "[brazil.sign.unsaid]" {
		t.Errorf("without the clause, it says %s", got)
	}
	write("<p>As partes aceitam a assinatura eletrônica.</p>", 1)
	if got := unsaid(); got != nil {
		t.Errorf("with the clause, it says %v", got)
	}
}
