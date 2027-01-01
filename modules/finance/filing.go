package finance

import (
	"context"
	"slices"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What the agency brings to its accountant (EM-146): the same numbers as the pages, with the entries behind them. A file has nothing
// that the person does not see on a page, and it says which months are still open, because their numbers may change.

const (
	fileFull  = "full"
	fileShort = "short"
	fileRows  = "rows"
	fileCash  = "cash"
	fileABC   = "abc"
	fileRisks = "risks"
)

func filing() *sdk.ReportFile {
	items := []sdk.FileItem{}
	for _, name := range []string{fileFull, fileShort, fileRows, fileCash, fileABC, fileRisks} {
		items = append(items, sdk.FileItem{Name: name, Label: "finance.file.item_" + name, About: "finance.file.item_" + name + "_about", Usual: name == fileFull || name == fileRows})
	}

	return &sdk.ReportFile{Items: items, Look: lookFile, Read: readFile}
}

func lookFile(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.FileLook, error) {
	l, report, company, err := openLedger(ctx, tx, q, true)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, sdk.ErrNotFound
	}
	choice, year := l.oneYear(q)
	look := &sdk.FileLook{Currency: report.Currency, Currencies: report.Currencies, Choices: []sdk.SumsChoice{choice}}
	if company != nil {
		look.Choices = append(look.Choices, *company)
	}
	look.Choices = append(look.Choices, l.ways("finance.result.regime", "finance.result.accrual", "finance.result.cash"))
	if open := l.stillOpen(year); open != nil {
		look.Says = []sdk.Say{{Tone: sdk.ToneWarning, Text: *open}}
	}

	return look, nil
}

func (l *ledger) regime() string {
	if l.cash {
		return "cash"
	}

	return "accrual"
}

// stillOpen says which months of a year may still change, or nil.
func (l *ledger) stillOpen(year string) *sdk.Notice {
	open := slices.DeleteFunc(l.of(year), func(month string) bool { return l.shut[month] })
	if len(open) == 0 {
		return nil
	}

	return &sdk.Notice{Key: "finance.file.open", Values: map[string]any{"count": len(open), "month": monthName(l.tx, open[0]), "year": year}}
}

func readFile(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery, items []string) (name string, sheets []sdk.FileSheet, err error) {
	l, report, company, err := openLedger(ctx, tx, q, true)
	if err != nil {
		return "", nil, err
	}
	if l == nil {
		return "", nil, sdk.ErrNotFound
	}
	_, year := l.oneYear(q)
	if name, err = tx.Text("finance.file.name", map[string]any{"year": year}); err != nil {
		return "", nil, err
	}
	if err := l.read(ctx, l.of(year)); err != nil {
		return "", nil, err
	}
	scope := map[string]any{"regime": l.regime(), "currency": report.Currency, "scoped": "false", "company": ""}
	if company != nil && company.Value != "" {
		at := slices.IndexFunc(company.Options, func(one sdk.Option) bool { return one.Value == company.Value })
		scope["scoped"], scope["company"] = "true", company.Options[at].Text
	}
	notes := []sdk.Notice{}
	if open := l.stillOpen(year); open != nil {
		notes = append(notes, *open)
	}
	// The pages of the clients and of the cash read every company, by the month of the work and by the day of the money.
	whole := sdk.SumsQuery{Currency: report.Currency, Values: map[string]string{"year": year}}
	for _, item := range filing().Items {
		if !slices.Contains(items, item.Name) {
			continue
		}
		var page *sdk.Report
		switch item.Name {
		case fileFull, fileShort:
			page, err = l.resultFile(year, item.Name == fileFull)
		case fileRows:
			page, err = l.entriesFile(ctx, year)
		case fileCash:
			page, err = cashFile(ctx, tx, whole, year)
		case fileABC:
			page, err = abcClients(ctx, tx, whole)
		case fileRisks:
			page, err = riskyClients(ctx, tx, whole)
		}
		if err != nil {
			return "", nil, err
		}
		page.Currency = report.Currency
		switch item.Name {
		case fileFull, fileShort, fileRows:
			page.About = &sdk.Notice{Key: "finance.file.scope", Values: scope}
		default:
			page.About = &sdk.Notice{Key: "finance.file.scope_all", Values: map[string]any{"currency": report.Currency, "regime": map[bool]string{true: "cash", false: "accrual"}[item.Name == fileCash]}}
		}
		page.Blocks = append([]sdk.ReportBlock{{Lines: notes}}, page.Blocks...)
		sheets = append(sheets, sdk.FileSheet{Name: sdk.Notice{Key: item.Label}, Report: page})
	}

	return name, sheets, nil
}

// resultFile is the income statement, with each month, each quarter, and the year.
func (l *ledger) resultFile(year string, detailed bool) (*sdk.Report, error) {
	s := &sheet{ledger: l, share: true, columns: l.byMonths()}
	if len(l.months) > 1 {
		for n := range s.columns {
			s.columns[n].bare = true
		}
		quarters := l.byQuarters()
		if len(quarters) == 1 { // The same as the year.
			quarters = nil
		}
		quarters = append(quarters, l.withTotal(s.columns)[len(s.columns)])
		quarters[0].Apart = true
		s.columns = append(s.columns, quarters...)
	}
	table, err := s.statement(detailed)
	if err != nil {
		return nil, err
	}
	table.About, table.First = nil, &sdk.Notice{Key: "finance.file.account"}
	official := &sdk.Explain{Label: sdk.Notice{Key: "finance.result.official"}, Lines: []sdk.Notice{{Key: "finance.result.official_no"}, {Key: "finance.file.percent"}}}

	return &sdk.Report{Title: sdk.Notice{Key: "finance.result.dre_of", Values: map[string]any{"year": year}}, Blocks: []sdk.ReportBlock{{Table: table}, {Explain: official}}}, nil
}

func cashFile(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery, year string) (*sdk.Report, error) {
	l, _, _, err := openLedger(ctx, tx, q, false)
	if err != nil {
		return nil, err
	}
	l.months = l.of(year)
	l.month, l.end = l.months[0], lastDay(l.months[len(l.months)-1])
	table, err := l.realized(ctx, l.withTotal(l.byMonths()))
	if err != nil {
		return nil, err
	}

	return &sdk.Report{Title: sdk.Notice{Key: "finance.file.cash_of", Values: map[string]any{"year": year}}, Blocks: []sdk.ReportBlock{{Table: table}}}, nil
}

// entriesFile lists what each number of the statement is made of: its lines add up to the result, and to what the partners moved. Whoever
// does not see the entries of the team reads one line for each month of it.
func (l *ledger) entriesFile(ctx context.Context, year string) (*sdk.Report, error) {
	type counted struct {
		category, title, client, supplier, receipt, account, belongs, paid string
		amount                                                             int64
	}
	accounts, err := accountsOf(ctx, l.tx)
	if err != nil {
		return nil, err
	}
	query, args := l.source()
	n := len(args)
	used, hidden := []string{}, l.set.hidden(l.tx)
	for _, c := range l.set {
		if (slices.Contains(inResult, c.part) || c.id == partnersMoney) && !slices.Contains(hidden, c.id) {
			used = append(used, c.id)
		}
	}
	// What was bought with a card is paid when its last bill is, and not on the day when somebody bought it.
	rows, err := l.tx.Query(ctx, `
		SELECT s.category_id, e.title, COALESCE(e.client_id::text, ''), e.supplier, e.supplier_receipt, e.account_id::text, LEFT(e.belongs_on::text, 7),
			COALESCE(CASE WHEN $`+strconv.Itoa(n+2)+` THEN s.day WHEN c.bought THEN c.paid_on ELSE e.paid_on END::text, ''), CASE WHEN s.kind = 'in' THEN s.amount ELSE -s.amount END
		FROM (`+query+`) s JOIN mod_finance.entries e ON e.tenant_id = core.rls_tenant_id() AND e.id = s.id
		LEFT JOIN LATERAL (
			SELECT COUNT(*) > 0 AS bought, CASE WHEN BOOL_AND(b.paid_on IS NOT NULL) THEN MAX(b.paid_on) END AS paid_on FROM mod_finance.charges c
			JOIN mod_finance.entries b ON b.tenant_id = c.tenant_id AND b.id = c.bill_id WHERE c.tenant_id = e.tenant_id AND c.entry_id = e.id) c ON TRUE
		WHERE s.category_id = ANY($`+strconv.Itoa(n+1)+`::text[]) ORDER BY s.day, e.id`, append(args, used, l.cash)...)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *counted) error {
		return row.Scan(&c.category, &c.title, &c.client, &c.supplier, &c.receipt, &c.account, &c.belongs, &c.paid, &c.amount)
	})
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, one := range found {
		if one.client != "" {
			ids = append(ids, one.client)
		}
	}
	slices.Sort(ids)
	clients, err := l.tx.ClientsByID(ctx, slices.Compact(ids)...)
	if err != nil {
		return nil, err
	}

	table := &sdk.ReportTable{Label: sdk.Notice{Key: "finance.file.item_rows"}, About: &sdk.Notice{Key: "finance.file.rows_add", Values: map[string]any{"regime": l.regime()}}, First: &sdk.Notice{Key: "finance.file.account"}, List: true}
	for _, one := range []string{"work", "money", "title", "client", "supplier", "receipt", "bank", "amount"} {
		table.Columns = append(table.Columns, sdk.ReportColumn{Label: &sdk.Notice{Key: "finance.file.col_" + one}, Words: one != "amount"})
	}
	add := func(row sdk.ReportRow, one counted) {
		words := func(text string) sdk.ReportCell { return sdk.ReportCell{Text: text, Empty: text == ""} }
		day := func(text string) sdk.ReportCell { return sdk.ReportCell{Day: text, Empty: text == ""} }
		row.Cells = []sdk.ReportCell{
			day(one.belongs), day(one.paid), words(one.title), words(clients[one.client].Name), words(one.supplier), words(one.receipt), words(accounts.find(one.account).Name), amountCell(one.amount),
		}
		table.Rows = append(table.Rows, row)
	}
	// In the order of the statement.
	for at, line := range lines {
		number := strconv.Itoa(at + 1)
		if line.part == partTeam && len(hidden) > 0 {
			for _, month := range l.months {
				if amount := l.total([]string{month}, ofParts(partTeam)); amount != 0 {
					whole := counted{belongs: month[:len("2026-03")], amount: amount}
					if l.cash {
						whole.belongs, whole.paid = "", whole.belongs
					}
					add(sdk.ReportRow{Number: number, Label: &sdk.Notice{Key: "finance.result.account_team"}, About: &sdk.Notice{Key: "finance.sums.team_total"}}, whole)
				}
			}

			continue
		}
		for _, c := range l.set {
			if c.part != line.part {
				continue
			}
			for _, one := range found {
				if one.category == c.id {
					add(sdk.ReportRow{Number: number + "." + strconv.Itoa(l.place(c)), Text: c.name, Label: named(c)}, one)
				}
			}
		}
	}
	for _, one := range found {
		if one.category == partnersMoney {
			add(sdk.ReportRow{Label: &sdk.Notice{Key: "finance.result.outside"}, About: &sdk.Notice{Key: "finance.result.outside_about"}}, one)
		}
	}

	return &sdk.Report{Title: sdk.Notice{Key: "finance.file.rows_of", Values: map[string]any{"year": year}}, Blocks: []sdk.ReportBlock{{Table: table}}}, nil
}

// named is the text of a category that comes with the system, or nil.
func named(c category) *sdk.Notice {
	if c.name != "" {
		return nil
	}

	return &sdk.Notice{Key: c.label()}
}
