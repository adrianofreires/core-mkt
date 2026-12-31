package feature_test

import (
	"archive/zip"
	"cmp"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/catalog"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	contractsPath = "/app/contracts"
	servicesPath  = settingsPath + "/services"
)

func monthlyLine(name string, price int64) sdk.DealLine {
	return sdk.DealLine{Name: name, Money: sdk.MoneyAgency, Bill: sdk.BillMonthly, Quantity: 1, Price: price}
}

func onceLine(name string, price int64) sdk.DealLine {
	line := monthlyLine(name, price)
	line.Bill = sdk.BillOnce

	return line
}

func dealOf(change func(*sdk.Deal), lines ...sdk.DealLine) string {
	deal := sdk.NewDeal()
	deal.Lines = lines
	if change != nil {
		change(&deal)
	}

	return deal.Value()
}

// contractOf fills in the form of a contract. It has 12 months, or those of lasts, unless more says the last day.
func contractOf(client, title string, more url.Values) url.Values {
	fields := url.Values{
		"title": {title}, "client": {idIn(client)}, "start": {"2027-01-15"}, "at_end": {"warn"}, "currency": {"BRL"},
		"deal": {dealOf(nil, monthlyLine("Social media", 5000_00), onceLine("Setup", 2500_00))},
	}
	for name, value := range more {
		fields[name] = value
	}
	if !fields.Has("end") {
		months, err := strconv.Atoi(cmp.Or(fields.Get("lasts"), "12"))
		if err != nil {
			panic(err)
		}
		fields.Set("end", sdk.DealEnd(fields.Get("start"), months))
	}
	delete(fields, "lasts")

	return fields
}

func (a *agencyTeam) sendContract(browser *laraveltest.Client, method, path string, fields url.Values) *webtest.Response {
	a.t.Helper()
	if fields.Get("owner") == "" {
		fields.Set("owner", a.member("owner"))
	}

	return a.form(browser, method, path, fields)
}

// newContract creates one and returns the path of its page.
func (a *agencyTeam) newContract(client, title string, more url.Values) string {
	a.t.Helper()

	return contractsPath + "/" + a.sendContract(a.owner, http.MethodPost, contractsPath, contractOf(client, title, more)).
		AssertInertia("Record").AssertProp("record.title", title).AssertProp("status", "The contract was created as a draft.").Prop[string]("id")
}

// grid has the text of each cell of the first table of a page.
func grid(page *webtest.Response) (rows []string, foot []string) {
	table := page.Prop[sdk.Grid]("record.panels.0.table")
	say := func(cell sdk.Cell) string {
		if cell.Kind == "money" || cell.Kind == "number" {
			return fmt.Sprint(cell.Number)
		}

		return cell.Text + strings.TrimPrefix(cell.Label, "contracts.")
	}
	for _, row := range table.Rows {
		cells := []string{}
		for _, cell := range row.Cells {
			cells = append(cells, say(cell))
		}
		rows = append(rows, strings.Join(cells, " "))
	}
	for _, one := range table.Foot {
		foot = append(foot, strings.TrimPrefix(one.Label, "contracts.")+" "+say(one.Cell))
	}

	return rows, foot
}

func (a *agencyTeam) contracts(browser *laraveltest.Client, query string) (titles []string) {
	a.t.Helper()
	for _, row := range a.open(browser, contractsPath+query).AssertInertia("RecordList").Prop[[]sdk.Row]("list.rows") {
		titles = append(titles, row.Title)
	}

	return titles
}

func (a *agencyTeam) catalog(browser *laraveltest.Client) (names []string) {
	a.t.Helper()
	for _, one := range a.open(browser, servicesPath).AssertInertia("SettingsServices").Prop[[]catalog.Item]("services") {
		name := one.Name
		if one.Removed {
			name += " (removed)"
		}
		names = append(names, name)
	}

	return names
}

func (a *agencyTeam) saveServiceTo(browser *laraveltest.Client, method, path string, more map[string]any) *webtest.Response {
	a.t.Helper()
	body := map[string]any{"name": "SEO", "includes": "", "excludes": "", "term": "", "needs": "", "bill": "month", "money": "agency", "prices": []sdk.Money{{AmountMinor: 2100_00, Currency: "USD"}}, "percent": 0, "base": ""}
	for name, value := range more {
		body[name] = value
	}

	return a.sendFrom(browser, servicesPath, method, path, body)
}

func TestAContractFromStartToEnd(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	contract := a.newContract(client, "Social media 2027", nil)

	page := a.open(a.owner, contract).AssertProp("record.code", fmt.Sprintf("CTR-%d-0001", time.Now().UTC().Year())).
		AssertProp("record.facts.0.cell.label", "contracts.situation.draft").AssertProp("record.facts.1.cell.worth.0.amount", 5000_00).
		AssertProp("record.facts.2.label", "contracts.contract.total").AssertProp("record.facts.2.cell.number", 62500_00)
	rows, foot := grid(page)
	if want := []string{"Social media bill.month 1 500000", "Setup bill.once 1 250000"}; !slices.Equal(rows, want) {
		t.Errorf("the services are %q", rows)
	}
	if want := []string{"sum.month 500000", "sum.once 250000"}; !slices.Equal(foot, want) {
		t.Errorf("the sums are %q", foot)
	}
	// The charges add up to the total, with whole months from the 15th.
	rows, foot = grid(a.open(a.owner, contract+"?tab=charges"))
	if len(rows) != 13 || rows[0] != "2027-01-15 charge.once 250000" || rows[1] != "2027-02-10 2027-01-15..2027-02-14 500000" || !slices.Equal(foot, []string{"contract.total 6250000"}) {
		t.Errorf("the charges are %q, with %q", rows, foot)
	}

	// A change goes to the history with the values before and after, and the revision keeps two people from undoing each other.
	fields := contractOf(client, "Social media 2027", url.Values{"revision": {"1"}, "deal": {dealOf(nil, monthlyLine("Social media", 5500_00), onceLine("Setup", 2500_00))}})
	a.sendContract(a.owner, http.MethodPut, contract, fields).AssertProp("status", "The contract was saved.")
	a.open(a.owner, contract+"?tab=activity").AssertProp("record.panels.0.entries.0.label", "contracts.activity.monthly").
		AssertProp("record.panels.0.entries.0.from.number", 5000_00).AssertProp("record.panels.0.entries.0.to.number", 5500_00).
		AssertProp("record.panels.0.entries.1.label", "contracts.activity.created")
	a.sendContract(a.owner, http.MethodPut, contract, fields).AssertProp("errors.title", "Someone else changed this contract meanwhile. Reload the page and do it again.")
	fields.Set("revision", "2")
	a.sendContract(a.owner, http.MethodPut, contract, fields)
	if n := countSeen(t, a.domain, `SELECT count(*) FROM mod_contracts.activity`); n != 2 {
		t.Errorf("saving the same again made %d entries", n)
	}

	// A copy is another draft, and only the code of the contract deletes it.
	copied := contractsPath + "/" + a.sendContract(a.owner, http.MethodPost, contract+"/copy", contractOf(client, "Copy", nil)).AssertProp("record.title", "Copy").Prop[string]("id")
	if got := a.contracts(a.owner, ""); !slices.Equal(got, []string{"Copy", "Social media 2027"}) {
		t.Errorf("the list has %q", got)
	}
	code := a.open(a.owner, copied).Prop[string]("record.code")
	a.form(a.owner, http.MethodDelete, copied, url.Values{"code": {"CTR-0"}})
	a.open(a.owner, copied).AssertOK()
	a.form(a.owner, http.MethodDelete, copied, url.Values{"code": {code}})
	a.open(a.owner, copied).AssertNotFound()
}

func TestTheChargesOfAContractAddUp(t *testing.T) {
	a := newContractTeam(t)
	client := a.newClient(a.owner, "Aurora")
	charges := func(contract string) (rows []string, sum int64) {
		for _, row := range a.open(a.owner, contract+"?tab=charges").Prop[sdk.Grid]("record.panels.0.table").Rows {
			sum += row.Cells[2].Number
		}
		rows, _ = grid(a.open(a.owner, contract+"?tab=charges"))

		return rows, sum
	}
	// By calendar months, the first and the last ones are parts of a month.
	days := a.newContract(client, "Days", url.Values{"deal": {dealOf(func(d *sdk.Deal) { d.Part = sdk.PartDays }, monthlyLine("Social media", 5000_00), onceLine("Setup", 2500_00))}})
	if rows, sum := charges(days); len(rows) != 14 || !strings.HasSuffix(rows[1], " 274194") || sum != 62500_00 {
		t.Errorf("%d charges of %d: %q", len(rows), sum, rows)
	}
	// Three parts of 100.00 lose no cent.
	parts := a.newContract(client, "Parts", url.Values{"deal": {dealOf(func(d *sdk.Deal) { d.Split = 3 }, onceLine("Setup", 100_00))}})
	if rows, sum := charges(parts); len(rows) != 3 || sum != 100_00 || !strings.HasSuffix(rows[0], " 3334") || !strings.HasSuffix(rows[2], " 3333") {
		t.Errorf("%q add up to %d", rows, sum)
	}
	for name, wrong := range map[string]struct {
		field  string
		values url.Values
	}{
		"parts that do not add up": {"deal", url.Values{"deal": {dealOf(func(d *sdk.Deal) {
			d.Split, d.Parts = 2, []sdk.Installment{{Due: "2027-01-15", Amount: 50_00}, {Due: "2027-02-15", Amount: 49_99}}
		}, onceLine("Setup", 100_00))}}},
		"no services":        {"deal", url.Values{"deal": {dealOf(nil)}}},
		"a negative price":   {"deal", url.Values{"deal": {dealOf(nil, monthlyLine("Social media", -1))}}},
		"no name":            {"deal", url.Values{"deal": {dealOf(nil, monthlyLine(" ", 1))}}},
		"not a deal":         {"deal", url.Values{"deal": {"{"}}},
		"the end first":      {"end", url.Values{"end": {"2027-01-14"}}},
		"no real day":        {"end", url.Values{"end": {"2027-02-30"}}},
		"too many years":     {"end", url.Values{"end": {"2060-01-14"}}},
		"a fine of 200%":     {"fine", url.Values{"fine": {"200"}}},
		"another currency":   {"currency", url.Values{"currency": {"XXX"}}},
		"a client of nobody": {"client", url.Values{"client": {sdk.NewID()}}},
	} {
		if errors := a.sendContract(a.owner, http.MethodPost, contractsPath, contractOf(client, "Wrong", wrong.values)).Prop[map[string]string]("errors"); errors[wrong.field] == "" {
			t.Errorf("%s: the errors are %v", name, errors)
		}
	}
	if got := a.contracts(a.owner, ""); !slices.Equal(got, []string{"Parts", "Days"}) {
		t.Errorf("a wrong contract entered: %q", got)
	}

	// Without an end there is no total, and the page has the next 12 months. A commission has no charge.
	open := a.newContract(client, "Open", url.Values{"start": {time.Now().UTC().Format(time.DateOnly)}, "end": {""}, "deal": {dealOf(nil,
		monthlyLine("Social media", 1000_00), sdk.DealLine{Name: "Sales", Money: sdk.MoneyAgency, Bill: sdk.BillShare, Percent: 1250, Base: "sales of the shop"},
		sdk.DealLine{Name: "Ads", Money: sdk.MoneyOthers, Bill: sdk.BillMonthly, Quantity: 1, Price: 9000_00})}})
	page := a.open(a.owner, open+"?tab=charges").AssertProp("record.panels.0.hint", "contracts.charge.next")
	if rows, _ := grid(page); len(rows) < 12 || !strings.HasSuffix(rows[0], " 100000") {
		t.Errorf("the charges are %q", rows)
	}
	a.open(a.owner, open).AssertProp("record.facts.1.cell.worth.0.amount", 1000_00).AssertProp("record.facts.1.cell.worth.1.percent", 1250).
		AssertProp("record.facts.2.label", "contracts.contract.client").AssertProp("record.panels.0.table.foot.1.label", "contracts.sum.others_month")
}

// unzipped has the text of every spreadsheet of a file, or the file when it is a single one.
func unzipped(t *testing.T, file string) string {
	t.Helper()
	if !strings.HasPrefix(file, "PK") {
		return file
	}
	archive, err := zip.NewReader(strings.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	for _, entry := range archive.File {
		sheet, err := archive.Open(entry.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(&all, sheet); err != nil {
			t.Fatal(err)
		}
	}

	return all.String()
}

// random is what may have any digit by chance, such as an ID, a nonce, or the fraction of a second.
var random = regexp.MustCompile(`\d{4}-\d\d-\d\dT[\d:.]+|"entrance":"[0-9a-f]+"|[A-Za-z0-9+/_=-]{16,}`)

// Whoever sees a contract without its values finds no amount in any answer about it.
func TestTheValuesOfAContractAreNowhereElse(t *testing.T) {
	a := newContractTeam(t)
	a.allow("Team member", "core.parties.read", "contracts.read")
	bia := a.limited("bia", "all")
	client := a.newClient(a.owner, "Aurora")
	line := monthlyLine("Social media", 3219_87)
	line.Includes, line.Excludes = "12 posts", "Paid ads"
	deal := func(price int64) string {
		line.Price = price
		share := sdk.DealLine{Name: "Sales", Money: sdk.MoneyAgency, Bill: sdk.BillShare, Percent: 1743, Base: "sales", Least: 777_77}

		return dealOf(func(d *sdk.Deal) { d.Split = 2 }, line, onceLine("Setup", 8888_88), share)
	}
	contract := a.newContract(client, "Social media 2027", url.Values{"deal": {deal(3219_87)}, "fine": {"6.66"}, "discount": {"5.55"}})
	a.sendContract(a.owner, http.MethodPut, contract, contractOf(client, "Social media 2027", url.Values{"revision": {"1"}, "deal": {deal(3219_86)}, "fine": {"6.66"}, "discount": {"5.54"}}))
	a.owner.From(a.url(contract)).Post(a.url(filesPath+"/links"), url.Values{"key": {"contracts.contract"}, "id": {idIn(contract)}, "url": {"https://example.com/signed-321987"}, "name": {"Signed 3219"}})
	a.open(a.owner, contract+"?tab=files").AssertInertia("Record").AssertPropCount("files.files", 1)
	a.writePaper(a.owner, contract, `<p>The secret text says 3219: <span data-field="values.monthly"></span></p>`, 0).AssertProp("status", "The text was saved.")

	secrets := []string{"3219", "3.219", "3,219", "8888", "8.888", "8,888", "4444", "4.444", "4,444", "777", "1743", "17.43", "17,43", "666", "6.66", "555", "5.55", "5.54", "5,55"}
	hides := func(where, body string) {
		t.Helper()
		body = random.ReplaceAllString(body, "")
		for _, secret := range secrets {
			if at := strings.Index(body, secret); at >= 0 {
				t.Errorf("%s says %s: %s", where, secret, body[max(0, at-120):min(len(body), at+60)])
			}
		}
	}
	record := func(tab string) string {
		page := a.open(bia, contract+"?tab="+tab).AssertInertia("Record")

		return page.AssertPropMissing("files").Body
	}
	for _, tab := range []string{"overview", "projects", "tasks", "checklist", "comments", "notes", "activity"} {
		hides("the tab "+tab, record(tab))
	}
	for _, tab := range []string{"charges", "files", "text"} {
		hides("the tab "+tab, record(tab))
		a.open(bia, contract+"?tab="+tab).AssertPropMissing("text").AssertDontSee("secret text")
		a.open(bia, contract+"?tab="+tab).AssertProp("record.tab", "overview").AssertPropMissing("files")
	}
	page := a.open(bia, contract).AssertProp("record.note", "contracts.contract.hidden_values").AssertProp("record.tabs.1.name", "projects").AssertPropCount("record.tabs", 7)
	rows, foot := grid(page)
	if want := []string{"Social media bill.month 1", "Setup bill.once 1", "Sales bill.share "}; !slices.Equal(rows, want) || len(foot) > 0 {
		t.Errorf("the services are %q, with %q", rows, foot)
	}
	// What they do not see, they still know that it changed, once.
	labels := []string{}
	for _, entry := range a.open(bia, contract+"?tab=activity").Prop[[]sdk.Entry]("record.panels.0.entries") {
		labels = append(labels, entry.Label)
	}
	if want := []string{"contracts.activity.values", "contracts.activity.created"}; !slices.Equal(labels, want) {
		t.Errorf("the history is %q", labels)
	}
	for _, path := range []string{contractsPath, contractsPath + "?tab=mine", contractsPath + "?search=social", client + "/contracts"} {
		hides(path, a.open(bia, path).AssertOK().Body)
	}
	hides("the export", unzipped(t, exported(a, bia, contractsPath, idIn(contract))))
	hides("the search", a.open(bia, searchPath+"?q=social").AssertOK().Body)
	for _, search := range []string{"3219", "321986", "8888"} {
		if got := a.contracts(bia, "?search="+search); len(got) > 0 {
			t.Errorf("the search for %s finds %q", search, got)
		}
	}
	for _, format := range []string{"csv", "json"} {
		file := unzipped(t, a.open(bia, contract+"/export?format="+format+"&parts=contract&parts=services").AssertOK().Body)
		if !strings.Contains(file, "Social media") {
			t.Errorf("the file in %s is %s", format, file)
		}
		hides("the file in "+format, file)
		if answer := a.open(bia, contract+"/export?format="+format+"&parts=charges"); answer.Status == http.StatusOK && strings.Contains(answer.Body, "2027") {
			t.Errorf("the charges leave in %s: %s", format, answer.Body)
		}
	}
	if answer := a.open(a.owner, contract+"/export?format=pdf&parts=contract"); strings.HasPrefix(answer.Body, "%PDF") {
		t.Error("there is no PDF of a contract yet")
	}

	// The text is as if it did not exist, in every address that has it.
	for _, path := range []string{contract + "/paper", contract + "/paper/pdf", contract + "/paper/versions", contract + "/paper/models", contractsPath + "/paper-records"} {
		a.open(bia, path).AssertNotFound()
	}
	a.writePaper(bia, contract, "<p>Stolen</p>", nil).AssertNotFound()

	// They change nothing, and the forms of others do not open.
	for _, path := range []string{contract + "/edit", contract + "/copy", contractsPath + "/create", contractsPath + "/types", servicesPath} {
		if answer := a.open(bia, path); answer.Status != http.StatusNotFound && answer.Status != http.StatusForbidden {
			t.Errorf("%s answers %d", path, answer.Status)
		}
	}
	a.sendContract(bia, http.MethodPut, contract, contractOf(client, "Stolen", url.Values{"revision": {"2"}}))
	a.open(a.owner, contract).AssertProp("record.title", "Social media 2027")

	// Whoever may see them does.
	a.allow("Team member", "core.parties.read", "contracts.read", "contracts.values")
	a.open(bia, contract).AssertProp("record.facts.1.cell.worth.0.amount", 3219_86)
	if file := unzipped(t, exported(a, bia, contractsPath, idIn(contract))); !strings.Contains(file, "3219.86") {
		t.Errorf("the export is %s", file)
	}
	// Without the permission of the module there is nothing at all.
	a.allow("Team member", "core.parties.read")
	a.open(bia, contract).AssertNotFound()
	a.open(bia, contractsPath).AssertNotFound()
}

func TestAContractIsOnlyForWhoSeesTheClient(t *testing.T) {
	a := newContractTeam(t)
	a.allowMembers("core.parties.read", "contracts.read", "contracts.values", "contracts.write")
	mine, other := a.newClient(a.owner, "Aurora"), a.newClient(a.owner, "Boreal")
	bia := a.limited("bia", "assigned_accounts")
	a.put(a.owner, mine+"/team", url.Values{"team[]": {a.member("bia")}})
	seen, hidden := a.newContract(mine, "Aurora 2027", nil), a.newContract(other, "Boreal 2027", nil)
	if got := a.contracts(bia, ""); !slices.Equal(got, []string{"Aurora 2027"}) {
		t.Errorf("the list has %q", got)
	}
	a.open(bia, seen).AssertOK()
	a.open(bia, hidden).AssertNotFound()
	a.open(bia, searchPath+"?q=Boreal").AssertDontSee("Boreal 2027")
	if errors := a.sendContract(bia, http.MethodPost, contractsPath, contractOf(other, "Mine", nil)).Prop[map[string]string]("errors"); errors["client"] == "" {
		t.Errorf("got %v", errors)
	}
}

func TestTheCatalogOfServices(t *testing.T) {
	a := newContractTeam(t)
	a.open(a.owner, servicesPath).AssertPropCount("services", 0)
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, map[string]any{"name": " "}).AssertProp("errors.name", "Give the service a name.")
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, map[string]any{"prices": []sdk.Money{{AmountMinor: -1, Currency: "USD"}}}).AssertProp("errors.prices", "Check the amounts: one of them is not valid.")
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, map[string]any{"bill": "share"}).AssertProp("errors.percent", "Write a percentage of up to 100, with up to two decimals.")
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, map[string]any{"includes": "Site and texts", "excludes": "Ads", "term": "30 days", "needs": "Access"}).
		AssertProp("status", "The service is in the catalog.")
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, map[string]any{"name": " seo "}).AssertProp("errors.name", "There is already a service with this name in the catalog.")
	service := a.open(a.owner, servicesPath).Prop[[]catalog.Item]("services")[0]
	if !slices.Equal(service.Prices, []sdk.Money{{AmountMinor: 2100_00, Currency: "USD"}}) || service.Scope != (sdk.Scope{Includes: "Site and texts", Excludes: "Ads", Term: "30 days", Needs: "Access"}) {
		t.Errorf("the service is %+v", service)
	}

	// A contract keeps a copy, with the four texts, and the catalog counts it.
	line := monthlyLine("SEO", 1900_00)
	line.Service, line.Scope = service.ID, service.Scope
	fresh := onceLine("Logo", 800_00)
	fresh.Keep = true
	client := a.newClient(a.owner, "Aurora")
	contract := a.newContract(client, "SEO 2027", url.Values{"deal": {dealOf(nil, line, fresh)}})
	if got := a.catalog(a.owner); !slices.Equal(got, []string{"Logo", "SEO"}) {
		t.Errorf("the catalog has %q", got)
	}
	used := a.open(a.owner, servicesPath).Prop[[]modules.ServicesUse]("uses")
	if len(used) != 1 || used[0].Text != "contracts.contract.services_used" || used[0].Counts[service.ID] != 1 || len(used[0].Counts) != 2 {
		t.Errorf("the catalog counts %+v", used)
	}
	at := servicesPath + "/" + service.ID
	a.saveServiceTo(a.owner, http.MethodPut, at, map[string]any{"prices": []sdk.Money{{AmountMinor: 9999_99, Currency: "USD"}}, "includes": "Less"}).AssertProp("status", "The service was saved. Contracts that exist stay as they are.")
	a.open(a.owner, contract).AssertProp("record.panels.0.table.rows.0.details.0.cell.text", "Site and texts").AssertProp("record.panels.0.table.rows.0.cells.3.number", 1900_00)
	if got := auditDiff(t, a.domain, "core.services.changed"); got != `{"fields": ["includes", "excludes", "term", "needs", "price"]}` {
		t.Errorf("the audit trail has %s", got)
	}

	// Out of the catalog it stays in the contract, and it may come back.
	a.sendFrom(a.owner, servicesPath, http.MethodDelete, at, nil).AssertProp("status", "The service is out of the catalog. The contracts that have it stay as they are.")
	if got := a.catalog(a.owner); !slices.Equal(got, []string{"Logo", "SEO (removed)"}) {
		t.Errorf("the catalog has %q", got)
	}
	a.open(a.owner, contract).AssertProp("record.panels.0.table.rows.0.cells.0.text", "SEO")
	a.saveServiceTo(a.owner, http.MethodPost, servicesPath, nil)
	a.sendFrom(a.owner, servicesPath, http.MethodPost, at+"/restore", nil).AssertProp("errors.form", "There is already a service with this name in the catalog.")

	// A file is everything or nothing, and what the catalog has stays as it is.
	row := func(name string, price int64) map[string]any {
		return map[string]any{"name": name, "bill": "month", "money": "agency", "prices": []sdk.Money{{AmountMinor: price, Currency: "USD"}}, "id": service.ID}
	}
	bring := func(rows ...any) *webtest.Response {
		return a.sendFrom(a.owner, servicesPath, http.MethodPost, servicesPath+"/import", map[string]any{"services": rows})
	}
	if errors := bring(row("Video", 1), row("Photo", -1)).Prop[map[string]string]("errors"); errors["lines.1"] == "" {
		t.Errorf("got %v", errors)
	}
	bring(row("Video", 100), row("LOGO", 5)).AssertProp("status", "1 service entered the catalog. 1 was already there.")
	if got := a.catalog(a.owner); !slices.Equal(got, []string{"Logo", "SEO", "Video", "SEO (removed)"}) {
		t.Errorf("the catalog has %q", got)
	}

	// Another agency has another catalog, and a member without the permission has none.
	bia := a.limited("bia", "all")
	for method, path := range map[string]string{http.MethodGet: servicesPath, http.MethodPost: servicesPath, http.MethodPut: at, http.MethodDelete: at} {
		if answer := a.sendFrom(bia, "/app", method, path, map[string]any{"name": "Stolen", "bill": "month", "money": "agency"}); answer.Status != http.StatusNotFound && answer.Status != http.StatusForbidden {
			t.Errorf("%s %s answers %d", method, path, answer.Status)
		}
	}
	a.sendFrom(a.owner, servicesPath, http.MethodPut, servicesPath+"/"+sdk.NewID(), map[string]any{"name": "New", "bill": "month", "money": "agency"}).AssertNotFound()
}

// A form that brings another service, or that asks for the catalog without the permission, changes nothing there.
func TestAContractDoesNotOpenTheCatalog(t *testing.T) {
	a := newContractTeam(t)
	a.allow("Team member", "core.parties.read", "contracts.read", "contracts.write")
	bia := a.limited("bia", "all")
	client := a.newClient(a.owner, "Aurora")
	line := onceLine("Logo", 800_00)
	line.Keep, line.Service = true, sdk.NewID()
	a.sendContract(bia, http.MethodPost, contractsPath, contractOf(client, "Logo", url.Values{"deal": {dealOf(nil, line)}})).AssertInertia("Record")
	if got := a.catalog(a.owner); len(got) != 0 {
		t.Errorf("the catalog has %q", got)
	}
	if n := countSeen(t, a.domain, `SELECT count(*) FROM mod_contracts.contract_lines WHERE service_id IS NOT NULL`); n != 0 {
		t.Error("the line points to a service that nobody offered")
	}
}
