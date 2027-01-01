package feature_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

const statementPath = financePath + "/statement"

// moved is a file with lines such as "2026-03-10 -5000 Tarifa 123", all in reais.
func moved(account string, lines ...string) sdk.StatementFile {
	file := sdk.StatementFile{Account: idIn(account), Name: "extrato.ofx", Currency: "BRL"}
	for _, line := range lines {
		var amount int64
		parts := strings.SplitN(line, " ", 3)
		if _, err := fmt.Sscan(parts[1], &amount); err != nil {
			panic(err)
		}
		file.Lines = append(file.Lines, sdk.StatementLine{Day: parts[0], Amount: amount, Text: parts[2]})
	}

	return file
}

type statementAnswer struct {
	Reading *sdk.StatementReading `json:"reading"`
	Pool    *sdk.StatementPool    `json:"pool"`
	ID      string                `json:"id"`
	Said    []sdk.Notice          `json:"said"`
	Refused struct {
		Row     int    `json:"row"`
		Message string `json:"message"`
	} `json:"refused"`
	Left []struct {
		Why   string   `json:"why"`
		Names []string `json:"names"`
	} `json:"left"`
}

func (a *agencyTeam) statement(browser *laraveltest.Client, path string, body map[string]any) (answer statementAnswer) {
	a.t.Helper()
	var sent any = body
	if path != "/undo" {
		text, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		sent = map[string]string{"statement": string(text)}
	}
	if err := json.Unmarshal([]byte(a.json(browser, statementPath+path, sent).AssertOK().Body), &answer); err != nil {
		a.t.Fatal(err)
	}

	return answer
}

// compared says what each line is, as "new category:rent why_before".
func (a *agencyTeam) compared(browser *laraveltest.Client, file sdk.StatementFile) (*sdk.StatementReading, string) {
	a.t.Helper()
	answer := a.statement(browser, "/read", map[string]any{"file": file})
	if answer.Reading == nil {
		a.t.Fatalf("the file was refused: %+v", answer.Refused)
	}
	all := []string{}
	for _, line := range answer.Reading.Lines {
		says := string(line.State)
		if line.Answer != "" {
			says += " " + line.Answer
		}
		if line.Why != nil {
			says += " " + strings.TrimPrefix(line.Why.Key, "finance.statement.")
		}
		all = append(all, says)
	}

	return answer.Reading, strings.Join(all, ", ")
}

// brought confirms answers, and says what they did, as "made 2, left 1".
func (a *agencyTeam) brought(browser *laraveltest.Client, file sdk.StatementFile, answers map[int]string) (id, said string) {
	a.t.Helper()
	id = sdk.NewID()
	answer := a.statement(browser, "", map[string]any{"id": id, "file": file, "answers": answers})
	if answer.ID != id {
		a.t.Fatalf("the statement was refused: %+v", answer.Refused)
	}

	return id, saidIn(answer.Said)
}

func saidIn(notices []sdk.Notice) string {
	all := []string{}
	for _, one := range notices {
		all = append(all, fmt.Sprintf("%s %v", strings.TrimPrefix(one.Key, "finance.statement.said_"), one.Values["count"]))
	}

	return strings.Join(all, ", ")
}

func TestTheStatementOfABank(t *testing.T) {
	a := newFinanceTeam(t)
	itau, inter := a.newAccount("Itaú", "1000 BRL"), a.newAccount("Inter", "0 BRL")
	a.newAccount("Wise", "0 EUR")
	card := a.newCard("Cartão", itau)
	rent := a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", nil))
	near := a.newEntry(a.owner, spent(itau, "Internet", "50", "rent", url.Values{"paid_on": {"2026-03-12"}}))
	open := a.newEntry(a.owner, waits(inter, "Contador", "300", "rent", "2026-03-20", url.Values{"repeat": {""}}))
	a.newEntry(a.owner, bought(card, "Tela", "80", "1", "2026-02-10", "rent"))
	bill, _ := a.bills(a.owner, card)

	a.open(a.owner, financePath).AssertProp("statement", statementPath)
	page := a.open(a.owner, statementPath+"?account="+idIn(itau)).AssertInertia("RecordStatement").AssertProp("account", idIn(itau))
	if accounts := page.Prop[[]sdk.Option]("accounts"); len(accounts) != 3 {
		t.Errorf("the accounts are %+v, without the card", accounts)
	}

	file := moved(itau, "2026-03-10 -10000 PIX ALUGUEL 1", "2026-03-10 -5000 INTERNET", "2026-03-19 -30000 CONTADOR", "2026-03-06 -8000 FATURA",
		"2026-03-11 200000 CLIENTE 991", "2026-03-12 -700 TARIFA 12", "2026-03-13 -20000 PIX PARA MIM", "2019-12-31 5000 ANTIGO", "2099-01-01 5000 FUTURO")
	file.Balance, file.BalanceOn, file.Source = 226300, "2026-03-31", "1234"
	reading, says := a.compared(a.owner, file)
	assertText(t, "the lines", says, fmt.Sprintf("there paid:%s, new paid:%s why_near, new open:%s why_open, new open:%s why_open, new, new, new, out before_opening, out in_future",
		idIn(rent), idIn(near), idIn(open), idIn(bill[0])))
	if reading.Balance != 85000 || reading.Until != "2026-03-31" || len(reading.Notes) != 0 {
		t.Errorf("the reading is %+v", reading)
	}
	if counted := reading.Lines[1].Counted; !slices.Equal(counted, []string{"paid:" + idIn(near)}) {
		t.Errorf("already in the balance: %v", counted)
	}
	answers := map[int]string{}
	for at, line := range reading.Lines {
		if line.Answer != "" {
			answers[at] = line.Answer
		}
	}
	maps.Copy(answers, map[int]string{4: "category:projects", 5: "category:bank-fees", 6: "account:" + idIn(inter)})
	first := sdk.NewID()
	sent := map[string]any{"id": first, "file": file, "answers": answers}
	assertText(t, "the first time", saidIn(a.statement(a.owner, "", sent).Said), "made 3, paid 2, linked 2, same <nil>")
	assertText(t, "the same request again", saidIn(a.statement(a.owner, "", sent).Said), "made 3, paid 2, linked 2, same <nil>")

	// The balance is that of the bank, and the card owes nothing.
	a.assertBalances("Cartão 0 BRL, Inter 20000 BRL, Itaú 226300 BRL, Wise 0 EUR")
	a.finances(a.owner, url.Values{"month": {"2026-03"}})
	if body := a.open(a.owner, open).AssertOK().Body; !strings.Contains(body, "CONTADOR") {
		t.Error("the page of the entry does not have the words of the bank")
	}

	// The same file has nothing new, also from a bank that changes the texts, and a longer one has only what came after.
	_, says = a.compared(a.owner, file)
	assertText(t, "the same file", says, "known, known, known, known, known, known, known, out before_opening, out in_future")
	longer := moved(itau, "2026-03-12 -700 TAR 88", "2026-03-12 -700 TARIFA 13", "2026-04-01 200000 CLIENTE 995", "2026-04-02 -200000 CLIENTE 996", "2026-04-02 -500 TARIFA 14")
	_, says = a.compared(a.owner, longer)
	assertText(t, "a longer file", says, "new, known, new category:projects why_before, new, new category:bank-fees why_before")

	// The transfer is a line of the other account too, once.
	_, says = a.compared(a.owner, moved(inter, "2026-03-13 20000 PIX RECEBIDO", "2026-03-13 20000 PIX RECEBIDO"))
	if !strings.HasPrefix(says, "there paid:") || !strings.HasSuffix(says, ", new") {
		t.Errorf("the other account says %q", says)
	}

	// What somebody corrects teaches too. What was left out stays so, until somebody changes their mind.
	assertText(t, "left out", second(a.brought(a.owner, longer, map[int]string{3: "skip", 4: "skip"})), "left 2")
	_, says = a.compared(a.owner, longer)
	assertText(t, "after some were left out", says, "new, known, new category:projects why_before, left skip, left skip")
	id, said := a.brought(a.owner, longer, map[int]string{2: "category:projects", 3: "skip", 4: "category:bank-fees"})
	assertText(t, "another answer", said, "made 2")
	a.assertBalances("Cartão 0 BRL, Inter 20000 BRL, Itaú 425800 BRL, Wise 0 EUR")

	// Undoing keeps what somebody changed.
	var changed string
	for _, row := range a.open(a.owner, financePath+"?month=2026-04").Prop[[]sdk.Row]("list.rows") {
		if row.Title == "TARIFA 14" {
			changed = financePath + "/" + row.ID
		}
	}
	a.form(a.owner, http.MethodPut, changed, spent(itau, "Tarifa do pacote", "5", "bank-fees", url.Values{"paid_on": {"2026-04-02"}})).AssertPropCount("errors", 0)
	left := a.statement(a.owner, "/undo", map[string]any{"id": id}).Left
	if len(left) != 1 || !slices.Equal(left[0].Names, []string{"Tarifa do pacote"}) {
		t.Errorf("undoing left %+v", left)
	}
	a.assertBalances("Cartão 0 BRL, Inter 20000 BRL, Itaú 225800 BRL, Wise 0 EUR")
	_, says = a.compared(a.owner, longer)
	assertText(t, "after undoing", says, "new, known, new category:projects why_before, left skip, known")
	a.json(a.owner, statementPath+"/undo", map[string]string{"id": id}).AssertNotFound()

	if left := a.statement(a.owner, "/undo", map[string]any{"id": first}).Left; len(left) != 0 {
		t.Errorf("undoing the first one left %+v", left)
	}
	a.assertBalances("Cartão -8000 BRL, Inter 0 BRL, Itaú 84500 BRL, Wise 0 EUR")
	a.open(a.owner, open).AssertOK()
	if _, says := a.bills(a.owner, card); !strings.HasSuffix(says, "open_bill") {
		t.Errorf("the bill is %q", says)
	}
	a.open(a.owner, statementPath).AssertPropCount("past", 3)
}

func second(_, said string) string { return said }

func TestWhatAStatementRefuses(t *testing.T) {
	a := newFinanceTeam(t)
	itau, inter := a.newAccount("Itaú", "1000 BRL"), a.newAccount("Inter", "0 BRL")
	wise, card := a.newAccount("Wise", "0 EUR"), a.newCard("Cartão", itau)
	rent := a.newEntry(a.owner, spent(itau, "Aluguel", "100", "rent", nil))
	refused := func(file sdk.StatementFile, answers map[int]string) (int, string) {
		t.Helper()
		answer := a.statement(a.owner, "", map[string]any{"id": sdk.NewID(), "file": file, "answers": answers})

		return answer.Refused.Row, answer.Refused.Message
	}

	file := moved(itau, "2026-03-10 -10000 A", "2026-03-11 -10000 B", "2026-03-11 5000 C")
	if row, why := refused(moved(wise, "2026-03-10 -10000 A"), map[int]string{0: "skip"}); row != -1 || !strings.Contains(why, "BRL") {
		t.Errorf("the file of another currency: %d %q", row, why)
	}
	for answer, at := range map[string]int{
		"category:projects": 0, "category:rent": 2, "category:none": 1, "account:" + idIn(itau): 1, "account:" + idIn(wise): 1, "account:" + idIn(card): 1,
		"paid:" + idIn(rent): 2, "open:" + idIn(rent): 0, "paid:" + sdk.NewID(): 0, "something": 0,
	} {
		if row, why := refused(file, map[int]string{at: answer}); row != at || why == "" {
			t.Errorf("%s for line %d: row %d, %q", answer, at, row, why)
		}
	}
	if row, why := refused(file, map[int]string{0: "paid:" + idIn(rent), 1: "paid:" + idIn(rent), 2: "category:projects"}); row != 1 || why == "" {
		t.Errorf("the same entry twice: %d %q", row, why)
	}
	a.assertBalances("Cartão 0 BRL, Inter 0 BRL, Itaú 90000 BRL, Wise 0 EUR")

	for name, bad := range map[string]func(*sdk.StatementFile){
		"a card":        func(f *sdk.StatementFile) { f.Account = idIn(card) },
		"no account":    func(f *sdk.StatementFile) { f.Account = sdk.NewID() },
		"no lines":      func(f *sdk.StatementFile) { f.Lines = nil },
		"nothing moved": func(f *sdk.StatementFile) { f.Lines[0].Amount = 0 },
		"a wrong day":   func(f *sdk.StatementFile) { f.Lines[0].Day = "2026-02-30" },
		"a huge amount": func(f *sdk.StatementFile) { f.Lines[0].Amount = 1 << 62 },
	} {
		wrong := moved(itau, "2026-03-10 -10000 A")
		bad(&wrong)
		text, _ := json.Marshal(map[string]any{"file": wrong})
		if status := a.json(a.owner, statementPath+"/read", map[string]string{"statement": string(text)}).Status; status != http.StatusNotFound {
			t.Errorf("%s answers %d", name, status)
		}
	}

	// A card that the bank charged another amount, and the file of another account.
	a.newEntry(a.owner, bought(card, "Tela", "80", "1", "2026-02-10", "rent"))
	first := moved(inter, "2026-03-05 -100 X")
	first.Source = "1111"
	a.brought(a.owner, first, map[int]string{0: "skip"})
	first.Source = "2222"
	other, _ := a.compared(a.owner, first)
	charged, _ := a.compared(a.owner, moved(itau, "2026-03-05 -8500 FATURA CARTAO"))
	if len(other.Notes) != 1 || other.Notes[0].Key != "finance.statement.other_account" || len(charged.Notes) != 1 || charged.Notes[0].Key != "finance.statement.bill" {
		t.Errorf("the notes are %+v and %+v", other.Notes, charged.Notes)
	}

	// The statement shows what each person receives, so it is for who sees salaries and the whole agency.
	bia := a.limited("bia", "all")
	sent, _ := json.Marshal(map[string]any{"id": sdk.NewID(), "file": file, "answers": map[int]string{2: "category:projects"}})
	for _, permissions := range [][]string{
		{"finance.read", "finance.write", "finance.results"}, {"finance.read", "finance.write", "finance.salaries"}, {"finance.read", "finance.results", "finance.salaries"},
	} {
		a.allow("Team member", permissions...)
		a.open(bia, financePath).AssertPropMissing("statement")
		a.open(bia, statementPath).AssertNotFound()
		for _, path := range []string{"", "/read", "/pool"} {
			if status := a.json(bia, statementPath+path, map[string]string{"statement": string(sent)}).Status; status != http.StatusNotFound && status != http.StatusForbidden {
				t.Errorf("%v at %q: %d", permissions, path, status)
			}
		}
	}
	a.allow("Team member", "finance.read", "finance.write", "finance.results", "finance.salaries")
	a.open(bia, statementPath).AssertOK()
	a.giveAccess(a.owner, a.member("bia"), a.role("Team member"), "assigned_accounts")
	a.open(bia, statementPath).AssertNotFound()
}

// A year of an agency with many payments of the same amount is one request.
func TestTheLargestStatement(t *testing.T) {
	a := newFinanceTeam(t)
	itau := a.newAccount("Itaú", "0 BRL")
	lines := []string{}
	for i := range modules.MaxStatement {
		lines = append(lines, fmt.Sprintf("2026-%02d-%02d -100 TARIFA %d", i%12+1, i%25+1, i))
	}
	file, answers := moved(itau, lines...), map[int]string{}
	for i := range lines {
		answers[i] = "category:bank-fees"
	}
	start := time.Now()
	id, said := a.brought(a.owner, file, answers)
	assertText(t, "all of them", said, "made 2000")
	_, says := a.compared(a.owner, file)
	if strings.Count(says, "known") != len(lines) {
		t.Error("the same file has something new")
	}
	if left := a.statement(a.owner, "/undo", map[string]any{"id": id}).Left; len(left) != 0 {
		t.Errorf("undoing left %+v", left)
	}
	a.assertBalances("Itaú 0 BRL")
	t.Logf("it took %s", time.Since(start))
}
