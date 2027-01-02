package finance

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The invoices (EM-127): what each client owes to the agency. An invoice is no entry, but it owns some, which are what the rest
// of the module adds up: one that waits for each part that is still to come, and one for each part of a payment. Only [invoice.post]
// and [receipt.post] write them. A part is of the agency, or money of the client that the agency only passes on.

const (
	invoiceKind = "invoice"

	tabLate = "late"

	maxInstallments = 12
	maxFiscal       = 60
	maxReason       = 300
)

// The parts of an invoice, or of one of its payments, that have entries.
const (
	pieceWork   = "work"
	pieceTheirs = "theirs"
	pieceLate   = "late" // Fine and interest, which nobody knew before the payment.
	pieceTax    = "tax"  // Withheld by the client. It waits as an entry too, because that money will never come.
	pieceFee    = "fee"  // Kept by a bank or by a payment service.

	pieceOff        = "off"      // What the agency gave up after it closed the month of the work: less revenue, in an open one.
	pieceTaxMore    = "tax_more" // Withheld besides what a closed month expected.
	pieceTaxLess    = "tax_less" // Expected by a closed month, and not withheld.
	pieceBack       = "back"     // Given back to the client.
	pieceBackTheirs = "back_theirs"
)

// What a new invoice charges. One of client money alone has no work, so Amount is zero and it never counts for the profit.
const (
	chargesWork   = "work"
	chargesTheirs = "client"
)

// The categories that only the module chooses. Those that an agency took away are still there, out of use: see [categoriesOf].
const (
	lateCategory = "late-fees"
	taxCategory  = "withheld-taxes"
	feeCategory  = "bank-fees"
	adsCategory  = "client-ads"
)

type invoice struct {
	ID                                    string
	Number                                int
	ClientID, Title, Note                 string
	AccountID, Currency                   string
	Amount, Credit                        int64 // Of the work.
	CategoryID                            string
	Theirs                                int64 // Money of the client.
	TheirsCategoryID                      string
	Belongs, Due                          string
	Fine, Interest, Withheld              int64 // Hundredths of a percent.
	Fiscal, Void                          string
	paidWork, paidTheirs, paidTax, gotten int64 // What the payments had together. What the agency forgave counts as paid.
	paidFee, backWork, backTheirs         int64
	payments, refunds                     int
	last                                  string      // The day of the last payment, or empty.
	Discount                              int64       // For who pays until the due date, in hundredths of a percent of the work.
	Source, SourceID                      string      // The charge of a contract that it came from, and the contract, or empty.
	Alone                                 bool        // The system created it, and nobody checked it before.
	Coming                                string      // When the money of a card should arrive, or empty. The client already paid.
	Disputed                              bool        // The client contested the payment with their bank.
	Series                                string      // Its repetition, or empty: see [invoice.repeats].
	Ways                                  sdk.PayWays // How the client may pay it by a service.
	Quiet                                 bool        // Nobody reminds the client of it: see [reminding].
	reminded                              int         // The last reminder that had its turn, when the invoice was due on remindedDue.
	remindedDue                           string
}

const selectInvoices = `
	SELECT i.id::text, i.number, i.client_id::text, i.title, i.note, i.account_id::text, i.currency, i.amount, i.credit, i.category_id, i.theirs,
		COALESCE(i.theirs_category_id, ''), i.belongs_on::text, i.due_on::text, i.fine, i.interest, i.withheld, i.fiscal, COALESCE(i.void_reason, ''),
		p.work, p.theirs, p.tax, p.fee, p.arrived, p.times, p.last, b.work, b.theirs, b.times,
		i.discount, COALESCE(i.source, ''), COALESCE(i.source_id::text, ''), i.alone, COALESCE(i.coming_on::text, ''), i.disputed, COALESCE(i.series_id::text, ''), i.pay_ways, i.quiet, COALESCE(i.reminded_step, 0), COALESCE(i.reminded_due::text, '')` + fromInvoices

// A subquery and not a sum in each row of the list, so that the conditions of a list may use it.
const fromInvoices = `
	FROM mod_finance.invoices i CROSS JOIN LATERAL (
		SELECT COALESCE(SUM(r.work + r.forgiven), 0)::bigint AS work, COALESCE(SUM(r.theirs), 0)::bigint AS theirs, COALESCE(SUM(r.tax), 0)::bigint AS tax, COALESCE(SUM(r.fee), 0)::bigint AS fee,
			COALESCE(SUM(r.arrived), 0)::bigint AS arrived, COUNT(*)::int AS times, COALESCE(MAX(r.day)::text, '') AS last
		FROM mod_finance.receipts r WHERE r.tenant_id = i.tenant_id AND r.invoice_id = i.id) p
	CROSS JOIN LATERAL (
		SELECT COALESCE(SUM(g.amount) FILTER (WHERE NOT g.theirs), 0)::bigint AS work, COALESCE(SUM(g.amount) FILTER (WHERE g.theirs), 0)::bigint AS theirs, COUNT(*)::int AS times
		FROM mod_finance.refunds g WHERE g.tenant_id = i.tenant_id AND g.invoice_id = i.id) b
	WHERE i.tenant_id = core.rls_tenant_id()`

// isOwed is the condition of an invoice that waits for money.
const isOwed = `(i.void_reason IS NULL AND i.amount - i.credit + i.theirs > p.work + p.theirs)`

// isDebt is that of an invoice whose client still has to pay: see [invoice.owes].
const isDebt = `(` + isOwed + ` AND i.coming_on IS NULL AND NOT i.disputed)`

func scanInvoice(row sdk.Scanner, i *invoice) error {
	return row.Scan(&i.ID, &i.Number, &i.ClientID, &i.Title, &i.Note, &i.AccountID, &i.Currency, &i.Amount, &i.Credit, &i.CategoryID, &i.Theirs,
		&i.TheirsCategoryID, &i.Belongs, &i.Due, &i.Fine, &i.Interest, &i.Withheld, &i.Fiscal, &i.Void,
		&i.paidWork, &i.paidTheirs, &i.paidTax, &i.paidFee, &i.gotten, &i.payments, &i.last, &i.backWork, &i.backTheirs, &i.refunds,
		&i.Discount, &i.Source, &i.SourceID, &i.Alone, &i.Coming, &i.Disputed, &i.Series, &i.Ways, &i.Quiet, &i.reminded, &i.remindedDue)
}

func findInvoice(ctx context.Context, tx sdk.Tx, id string) (i invoice, err error) {
	return i, scanInvoice(tx.QueryRow(ctx, selectInvoices+` AND i.id = $1::uuid`, id), &i)
}

// lockInvoice is findInvoice for a change. It reads after the lock what somebody else may have changed before it.
func lockInvoice(ctx context.Context, tx sdk.Tx, id string) (invoice, error) {
	if err := tx.QueryRow(ctx, `SELECT id::text FROM mod_finance.invoices WHERE id = $1::uuid FOR UPDATE`, id).Scan(&id); err != nil {
		return invoice{}, err
	}

	return findInvoice(ctx, tx, id)
}

// total is what the client has to pay, without fine and interest.
func (i invoice) total() int64 { return i.Amount - i.Credit + i.Theirs }

func (i invoice) leftWork() int64 {
	if i.Void != "" {
		return 0
	}

	return i.Amount - i.Credit - i.paidWork
}

func (i invoice) leftTheirs() int64 {
	if i.Void != "" {
		return 0
	}

	return i.Theirs - i.paidTheirs
}

// onlyTheirs reports an invoice without any work of the agency.
func (i invoice) onlyTheirs() bool { return i.Amount == 0 && i.Theirs > 0 }

func (i invoice) left() int64 { return i.leftWork() + i.leftTheirs() }

// held is what the client will still withhold for the taxes of the agency.
func (i invoice) held() int64 {
	return max(0, min(i.leftWork(), share(i.Amount-i.Credit, i.Withheld, 100_00)-i.paidTax))
}

// toCome is what should arrive in the account.
func (i invoice) toCome() int64 { return i.left() - i.held() }

// share is a part of an amount. The amounts of the module never reach what makes it fail.
func share(amount, of, all int64) int64 {
	part, err := sdk.Prorate(amount, of, all)
	if err != nil {
		return 0
	}

	return part
}

// early is what the client does not have to pay when they pay all of it until the due date.
func (i invoice) early(today string) int64 {
	if i.payments > 0 || i.left() == 0 || i.Due < today {
		return 0
	}

	return share(i.Amount-i.Credit, i.Discount, 100_00)
}

// owes reports whether the client still has to pay. One who paid by card does not, although the money is not here yet.
func (i invoice) owes() bool { return i.left() > 0 && i.Coming == "" && !i.Disputed }

func (i invoice) isLate(today string) bool { return i.owes() && i.Due < today }

// situation is the end of the key of a text, such as finance.invoice.is_open.
func (i invoice) situation(today string) string {
	switch {
	case i.Void != "":
		return "void"
	case i.Disputed:
		return "disputed"
	case i.left() == 0 && i.refunds > 0 && !i.givesBack():
		return "returned"
	case i.left() == 0 && i.refunds > 0:
		return "returned_partly"
	case i.left() == 0:
		return "paid"
	case i.Coming != "":
		return "coming"
	case i.isLate(today):
		return "late"
	case i.payments > 0:
		return "partly"
	}

	return "open"
}

// numbered is how people call an invoice, such as "Invoice 12".
func (i invoice) numbered(tx sdk.Tx) (string, error) {
	return tx.Text("finance.invoice.number", map[string]any{"number": strconv.Itoa(i.Number)})
}

func invoiceResource() sdk.Resource {
	return sdk.Resource{
		Kind: invoiceKind, Path: "finance-invoices", Icon: sdk.IconMoney, Read: read, Write: write, Under: entryKind, OfClient: true,
		Refills: []string{"account", "client", "charges"},
		List:    listInvoices, Matching: matchInvoices, Search: searchInvoices, Show: showInvoice, Form: invoiceForm, Save: saveInvoice,
		Asks: append(invoiceAsks(), quietAsk()), ExportMany: exportInvoices, ForClient: forClient, Ready: ready(),
		Paying: &sdk.Paying{Page: payPage, Places: payPlaces, Paid: paidBy, Awaits: awaitsBy, Returned: returnedBy, Auto: mailsNow, Turn: turnMails, Reminds: remindersNow, Remind: setReminders, Next: nextInvoices, Told: toldAuto}, Briefs: invoiceBriefs, Notices: []sdk.NoticeKind{sdk.NoticeStatus}, Bulk: []sdk.Bulk{sendInvoices()},
	}
}

// The list.

func invoicesAround(q sdk.ListQuery) *sdk.Where {
	where := sdk.NewWhere()
	if client := q.With["client"]; client != "" {
		where.And(`i.client_id = ?::uuid`, client)
	}

	return where
}

// invoiceTab starts with what waits, which is why somebody opens the list.
func invoiceTab(q sdk.ListQuery) string {
	if q.Tab == tabLate || q.Tab == tabPaid || q.Tab == tabAll {
		return q.Tab
	}

	return tabOpen
}

// byText finds an invoice by its number, its title, or its client.
func byText(ctx context.Context, tx sdk.Tx, where *sdk.Where, text string) error {
	clients, err := tx.FindClients(ctx, text)
	if err != nil {
		return err
	}
	where.And(`i.number::text = ? OR i.client_id = ANY(?::uuid[]) OR `+sdk.InName("i.title"), strings.TrimSpace(text), clients, sdk.Words(text))

	return nil
}

func whichInvoices(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.Where, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	where := invoicesAround(q)
	switch invoiceTab(q) {
	case tabOpen:
		where.And(isOwed)
	case tabLate:
		where.And(isDebt+` AND i.due_on < ?::date`, today)
	case tabPaid:
		where.And(`i.void_reason IS NULL AND NOT ` + isOwed)
	}
	for name, column := range map[string]string{"client": "i.client_id::text", "account": "i.account_id::text", "currency": "i.currency::text"} {
		if chosen := q.Chosen(name); len(chosen) > 0 {
			where.And(column+` = ANY(?::text[])`, chosen)
		}
	}
	if slices.Contains(q.Chosen("repeat"), "yes") { // Each one once, and not each of its months.
		where.And(`i.id IN (SELECT r.invoice_id FROM mod_finance.invoice_repeats r WHERE r.tenant_id = core.rls_tenant_id() AND r.born_on IS NOT NULL)`)
	}
	where.Day("i.due_on", sdk.DayChoice(q.Filters["due"]), today, isDebt)
	where.Day("i.belongs_on", sdk.DayChoice(q.Filters["belongs"]), today, "FALSE")
	where.Narrow(q, "i.id", "")
	if strings.TrimSpace(q.Search) != "" {
		if err := byText(ctx, tx, where, q.Search); err != nil {
			return nil, err
		}
	}

	return where, nil
}

func matchInvoices(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, limit int) ([]string, error) {
	where, err := whichInvoices(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT i.id::text`+fromInvoices+where.String()+` ORDER BY i.due_on DESC, i.id DESC LIMIT `+where.Arg(limit), where.Args...)

	return sdk.Collect(rows, err, scanID)
}

func listInvoices(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{
		Tab: invoiceTab(q), Rows: []sdk.Row{}, Empty: "finance.invoice.none", Hint: "finance.invoice.none_help",
		Columns: []sdk.Column{{Label: "finance.invoice.to_come"}, {Label: "finance.entry.due_on"}, {Label: "finance.entry.situation"}, {Label: "finance.entry.account_in", Wide: true}},
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	some := invoicesAround(q)
	day := some.Arg(today)
	var all, open, late, paid int
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE `+isOwed+`), count(*) FILTER (WHERE `+isDebt+` AND i.due_on < `+day+`::date), count(*) FILTER (WHERE i.void_reason IS NULL AND NOT `+isOwed+`)`+
		fromInvoices+some.String(), some.Args...).Scan(&all, &open, &late, &paid); err != nil {
		return nil, err
	}
	page.Tabs = []sdk.Tab{{Name: tabOpen, Label: "finance.invoice.tab_open", Count: &open}, {Name: tabLate, Label: "finance.invoice.tab_late", Count: &late}, {Name: tabPaid, Label: "finance.invoice.tab_paid", Count: &paid}, {Name: tabAll, Label: "finance.invoice.tab_all", Count: &all}}
	if all > 0 {
		page.Empty, page.Hint = "finance.invoice.no_match", ""
	} else if len(accounts.banks()) == 0 {
		page.Hint = "finance.entry.no_accounts"
	}

	where, err := whichInvoices(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*)`+fromInvoices+where.String(), where.Args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	order, after := ` ORDER BY i.due_on DESC, i.id DESC LIMIT `, "<"
	if page.Tab == tabOpen || page.Tab == tabLate { // Who should have paid first.
		order, after = ` ORDER BY i.due_on, i.id LIMIT `, ">"
	}
	if q.After != "" {
		where.And(`(i.due_on, i.id) `+after+` (SELECT b.due_on, b.id FROM mod_finance.invoices b WHERE b.id = ?::uuid)`, q.After)
	}
	rows, err := tx.Query(ctx, selectInvoices+where.String()+order+where.Arg(sdk.PageSize+1), where.Args...)
	found, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}
	if page.Filters, err = invoiceFilters(ctx, tx, q, accounts); err != nil {
		return nil, err
	}
	clients, err := tx.ClientsByID(ctx, clientsOwing(found)...)
	if err != nil {
		return nil, err
	}
	for _, i := range found {
		row, err := i.row(tx, today, accounts)
		if err != nil {
			return nil, err
		}
		if q.With["client"] == "" {
			client := sdk.ClientCell(clients[i.ClientID])
			row.For = &client
		}
		page.Rows = append(page.Rows, row)
	}

	return page, nil
}

func clientsOwing(all []invoice) []string {
	ids := []string{}
	for _, i := range all {
		ids = append(ids, i.ClientID)
	}

	return ids
}

func (i invoice) row(tx sdk.Tx, today string, accounts accountSet) (row sdk.Row, err error) {
	amount := i.toCome()
	if i.left() == 0 {
		amount = i.total()
	}
	situation := sdk.LabelCell("finance.invoice.is_" + i.situation(today))
	if held := i.held(); held > 0 {
		situation.Mark = &sdk.Mark{Label: "finance.invoice.withholds"}
	} else if i.refunds > 0 {
		situation.Mark = &sdk.Mark{Label: "finance.invoice.gave_back"}
	}
	row = sdk.Row{
		ID: i.ID, Title: i.Title, Muted: i.Void != "",
		Cells: []sdk.Cell{sdk.MoneyCell(amount, i.Currency), i.dueCell(today), situation, sdk.TextCell(accounts.find(i.AccountID).Name)},
	}
	row.Within, err = i.numbered(tx)

	return row, err
}

func (i invoice) dueCell(today string) sdk.Cell {
	if !i.owes() {
		return sdk.DateCell(i.Due)
	}

	return dueCell(entry{Due: i.Due}, today)
}

func invoiceFilters(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, accounts accountSet) ([]sdk.Filter, error) {
	some := invoicesAround(q)
	var ofClients, ofAccounts, currencies []string
	for column, into := range map[string]*[]string{"i.client_id::text": &ofClients, "i.account_id::text": &ofAccounts, "i.currency::text": &currencies} {
		rows, err := tx.Query(ctx, `SELECT DISTINCT `+column+` FROM mod_finance.invoices i WHERE i.tenant_id = core.rls_tenant_id()`+some.String()+` ORDER BY 1`, some.Args...)
		if *into, err = sdk.Collect(rows, err, scanID); err != nil {
			return nil, err
		}
	}
	all := []sdk.Filter{}
	if q.With["client"] == "" {
		one, err := clientFilter(ctx, tx, q, ofClients)
		if err != nil {
			return nil, err
		}
		all = append(all, one)
	}
	options := []sdk.Option{}
	for _, a := range accounts {
		if slices.Contains(ofAccounts, a.ID) {
			options = append(options, sdk.Option{Value: a.ID, Text: a.Name})
		}
	}
	all = append(all, sdk.Filter{Name: "account", Label: "finance.entry.account_in", Options: options, Value: q.Chosen("account")})
	if len(currencies) > 1 || len(q.Chosen("currency")) > 0 {
		all = append(all, currencyFilter(q, currencies))
	}
	all = append(all, sdk.Filter{Name: "repeat", Label: "finance.entry.repeat_filter", Options: []sdk.Option{{Value: "yes", Label: "finance.invoice.repeat_only"}}, Value: q.Chosen("repeat")})
	for _, one := range []sdk.Filter{
		{Name: "due", Label: "finance.entry.due_on", Dates: true, Late: true, Options: []sdk.Option{}},
		{Name: "belongs", Label: "finance.entry.belongs", Dates: true, Options: []sdk.Option{}},
	} {
		if choice := sdk.DayChoice(q.Filters[one.Name]); choice != "" {
			one.Value = []string{choice}
		}
		all = append(all, one)
	}

	return all, nil
}

func searchInvoices(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (*sdk.SearchResult, error) {
	where := sdk.NewWhere()
	if err := byText(ctx, tx, where, q.Text); err != nil {
		return nil, err
	}
	result := &sdk.SearchResult{Hits: []sdk.Hit{}, Tab: tabAll}
	if err := tx.QueryRow(ctx, `SELECT count(*)`+fromInvoices+where.String(), where.Args...).Scan(&result.Total); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectInvoices+where.String()+` ORDER BY i.due_on DESC, i.id DESC LIMIT `+where.Arg(q.Limit), where.Args...)
	found, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil {
		return nil, err
	}
	if result.Total <= q.Limit {
		result.Total = 0 // The page already has them all.
	}
	known, err := tx.ClientsByID(ctx, clientsOwing(found)...)
	if err != nil {
		return nil, err
	}
	for _, i := range found {
		number, err := i.numbered(tx)
		if err != nil {
			return nil, err
		}
		result.Hits = append(result.Hits, sdk.Hit{ID: i.ID, Title: i.Title, About: []string{number, tx.Amount(i.total(), i.Currency), known[i.ClientID].Name}})
	}

	return result, nil
}

// The page.

func showInvoice(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
	i, err := findInvoice(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	all, err := receiptsOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	gone, err := refundsOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if tab != tabActivity {
		tab = tabOverview
	}
	number, err := i.numbered(tx)
	if err != nil {
		return nil, err
	}
	account := accounts.find(i.AccountID)
	record := &sdk.Record{
		Title: i.Title, Code: number, Tab: tab, Locked: i.Void != "",
		Tabs: []sdk.Tab{{Name: tabOverview, Label: "finance.entry.overview"}, {Name: tabActivity, Label: "finance.activity.title"}},
	}
	fact := func(label string, cell sdk.Cell) {
		record.Facts = append(record.Facts, sdk.Fact{Label: "finance." + label, Cell: cell})
	}
	clients, err := tx.ClientsByID(ctx, i.ClientID)
	if err != nil {
		return nil, err
	}
	fact("entry.client", sdk.ClientCell(clients[i.ClientID]))
	fact("entry.situation", sdk.LabelCell("finance.invoice.is_"+i.situation(today)))
	fact("entry.due_on", i.dueCell(today))
	if !i.onlyTheirs() {
		fact("entry.belongs", sdk.TextCell(monthName(tx, i.Belongs)))
	}
	fact("entry.account_in", sdk.TextCell(account.Name))
	companies, err := tx.Companies(ctx)
	if err != nil {
		return nil, err
	}
	if len(companies) > 1 {
		fact("account.company", sdk.TextCell(companyName(companies, account.CompanyID)))
	}
	if i.Ways != "" && i.Void == "" {
		cell, err := i.waysCell(ctx, tx)
		if err != nil {
			return nil, err
		}
		fact("invoice.ways", cell)
	}
	if i.Fine > 0 {
		fact("invoice.fine", sdk.TextCell(tx.Percent(i.Fine)))
	}
	if i.Interest > 0 {
		fact("invoice.interest", sdk.TextCell(tx.Percent(i.Interest)))
	}
	if i.Withheld > 0 {
		fact("invoice.withheld", sdk.TextCell(tx.Percent(i.Withheld)))
	}
	if i.Discount > 0 {
		fact("invoice.discount", sdk.TextCell(tx.Percent(i.Discount)))
	}
	if i.SourceID != "" { // Only for who sees the contract.
		contracts, err := tx.Others(ctx, contractKey, i.SourceID)
		if err != nil {
			return nil, err
		}
		if one, seen := contracts[i.SourceID]; seen {
			fact("invoice.contract", sdk.RecordCell(one.Title, one.Href))
		}
	}
	if i.Alone && i.Source != "" {
		fact("invoice.made", sdk.LabelCell("finance.invoice.made_alone"))
	}
	again, err := i.repeatFacts(ctx, tx)
	if err != nil {
		return nil, err
	}
	record.Facts = append(record.Facts, again...)
	reminding, err := remindingOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	hears, err := i.remindFacts(ctx, tx, reminding, today)
	if err != nil {
		return nil, err
	}
	record.Facts = append(record.Facts, hears...)
	if i.Fiscal != "" {
		fact("invoice.fiscal", sdk.TextCell(i.Fiscal))
	} else {
		fact("invoice.fiscal", sdk.NoValue("finance.invoice.no_fiscal"))
	}
	if tab == tabActivity {
		panel, err := history(ctx, tx, "invoice_id", id)
		record.Panels = []sdk.Panel{panel}

		return record, err
	}

	if record.Banners, err = i.banners(tx, today, all); err != nil {
		return nil, err
	}
	if tx.Can(write) {
		record.Turns = i.turns(tx, all)
		if reminding != nil && i.owes() {
			record.Turns = slices.Insert(record.Turns, len(record.Turns)-1, i.quietTurn())
		}
	}
	if i.Void == "" {
		record.ForClient = "finance.invoice.for_client"
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	record.Panels = []sdk.Panel{i.charged(tx, today, set, all)}
	message, err := i.reminder(ctx, tx, today, accounts)
	if err != nil {
		return nil, err
	}
	if message != nil {
		record.Panels = append(record.Panels, *message)
	}
	if len(all) > 0 {
		record.Panels = append(record.Panels, received(accounts, all))
	}
	if len(gone) > 0 {
		record.Panels = append(record.Panels, returned(accounts, gone))
	}
	if i.Note != "" {
		record.Panels = append(record.Panels, sdk.Panel{Kind: sdk.PanelText, Label: "finance.entry.note", Text: i.Note})
	}

	return record, nil
}

// waysCell says how the client may pay an invoice for which somebody chose it, with the service only when it is not the usual one.
func (i invoice) waysCell(ctx context.Context, tx sdk.Tx) (sdk.Cell, error) {
	offers, err := tx.PayOffers(ctx, invoiceKind, i.AccountID)
	if err != nil {
		return sdk.Cell{}, err
	}
	names, write := []string{}, &writer{tx: tx}
	for _, offer := range offers {
		by, ok := i.Ways.For(offer.Way)
		if !ok {
			continue
		}
		at := slices.IndexFunc(offer.Options, func(one sdk.PayTaker) bool { return one.ID == by })
		switch {
		case at >= 0:
			names = append(names, write.text("invoice.way_by", map[string]any{"way": offer.Name, "service": offer.Options[at].Name}))
		case offer.Default != "":
			names = append(names, offer.Name)
		}
	}
	if len(names) == 0 {
		return sdk.LabelCell("finance.invoice.ways_none"), write.err
	}

	return sdk.TextCell(strings.Join(names, ", ")), write.err
}

// banners say what waits, and how much the client owes today when it is late.
func (i invoice) banners(tx sdk.Tx, today string, all []receipt) ([]sdk.Banner, error) {
	if i.Void != "" {
		return []sdk.Banner{{Note: sdk.Note{Notice: sdk.Notice{Key: "finance.invoice.voided", Values: map[string]any{"reason": i.Void}}}}}, nil
	}
	if i.Disputed {
		return []sdk.Banner{{Note: sdk.Note{Notice: sdk.Notice{Key: "finance.invoice.disputed_about"}, Tone: sdk.ToneWarning}}}, nil
	}
	if i.left() == 0 {
		return nil, nil
	}
	if i.Coming != "" {
		day, err := tx.Date(i.Coming)

		return []sdk.Banner{{Note: sdk.Note{Notice: sdk.Notice{Key: "finance.invoice.coming_about", Values: map[string]any{"date": day}}}}}, err
	}
	day, err := tx.Date(i.Due)
	if err != nil {
		return nil, err
	}
	values := map[string]any{"date": day, "amount": tx.Amount(i.toCome(), i.Currency)}
	note := sdk.Note{Notice: sdk.Notice{Key: "finance.invoice.waits", Values: values}}
	if i.isLate(today) {
		note.Key, note.Tone = "finance.invoice.late", sdk.ToneWarning
		values["days"] = daysBetween(i.Due, today)
		if extra := i.lateOn(today, all); extra.total() > 0 {
			note.Key = "finance.invoice.late_more"
			values["amount"], values["extra"] = tx.Amount(i.left()+extra.total(), i.Currency), tx.Amount(extra.total(), i.Currency)
		}
	}
	banner := sdk.Banner{Note: note}
	if tx.Can(write) {
		banner.Turns = []sdk.Turn{{Ask: "receive", Label: "finance.invoice.receive"}}
	}

	return []sdk.Banner{banner}, nil
}

// charged is the account of the invoice, from what was charged to what is still to arrive.
func (i invoice) charged(tx sdk.Tx, today string, set categorySet, all []receipt) sdk.Panel {
	money := func(amount int64) sdk.Cell { return sdk.MoneyCell(amount, i.Currency) }
	grid := &sdk.Grid{Columns: []sdk.Column{{Label: "finance.invoice.what"}, {Label: "finance.entry.amount"}}}
	line := func(cell, about, amount sdk.Cell) {
		one := sdk.GridLine{Cells: []sdk.Cell{cell, amount}}
		one.Cells[0].Mark = &sdk.Mark{Label: about.Label, Text: about.Text}
		grid.Rows = append(grid.Rows, one)
	}
	work, _ := set.find(i.CategoryID)
	if i.onlyTheirs() {
		line(sdk.TextCell(i.Title), sdk.LabelCell("finance.invoice.theirs_about"), money(i.Theirs))
	} else {
		line(sdk.TextCell(i.Title), work.cell(), money(i.Amount))
	}
	if i.Theirs > 0 && i.Amount > 0 {
		theirs, _ := set.find(i.TheirsCategoryID)
		line(theirs.cell(), sdk.LabelCell("finance.invoice.theirs_about"), money(i.Theirs))
	}
	if i.Credit > 0 {
		line(sdk.LabelCell("finance.invoice.credited"), sdk.LabelCell("finance.invoice.credited_about"), money(-i.Credit))
	}
	foot := func(label string, amount int64) {
		grid.Foot = append(grid.Foot, sdk.Fact{Label: "finance.invoice." + label, Cell: money(amount)})
	}
	foot("total", i.total())
	var late, tax, fee, forgiven, onTime int64
	for _, r := range all {
		late, tax, fee, forgiven = late+r.Late, tax+r.Tax, fee+r.Fee, forgiven+r.Forgiven
		if r.OnTime {
			onTime, forgiven = onTime+r.Forgiven, forgiven-r.Forgiven
		}
	}
	for _, one := range []struct {
		label  string
		amount int64
	}{{"received", i.gotten}, {"received_late", -late}, {"tax_held", tax}, {"fee_kept", fee}, {"discounted", onTime}, {"forgiven", forgiven}, {"given_back", -i.backWork - i.backTheirs}} {
		if one.amount != 0 {
			foot(one.label, one.amount)
		}
	}
	if i.left() > 0 {
		foot(i.leftLabel(), i.left())
		if off := i.early(today); off > 0 && i.owes() {
			foot("if_early", i.left()-off)
		}
		if held := i.held(); held > 0 {
			foot("will_hold", -held)
			foot("to_come", i.toCome())
		}
	}

	return sdk.Panel{Kind: sdk.PanelTable, Label: "finance.invoice.charged", Table: grid}
}

// leftLabel says what the rest of an invoice is, because the client owes nothing of what they paid by card.
func (i invoice) leftLabel() string {
	switch {
	case i.Disputed:
		return "left_disputed"
	case !i.owes():
		return "left_coming"
	}

	return "left"
}

func received(accounts accountSet, all []receipt) sdk.Panel {
	grid := &sdk.Grid{Columns: []sdk.Column{{Label: "finance.entry.day"}, {Label: "finance.entry.account_in"}, {Label: "finance.invoice.arrived"}}}
	for _, r := range all {
		forgiven := "forgiven"
		if r.OnTime {
			forgiven = "discounted"
		}
		line := sdk.GridLine{Cells: []sdk.Cell{sdk.DateCell(r.Day), sdk.TextCell(accounts.find(r.AccountID).Name), sdk.MoneyCell(r.Arrived, r.Currency)}}
		for _, one := range []struct {
			label  string
			amount int64
		}{{"late_part", r.Late}, {"tax_held", r.Tax}, {"fee_kept", r.Fee}, {forgiven, r.Forgiven}} {
			if one.amount > 0 {
				line.Details = append(line.Details, sdk.Fact{Label: "finance.invoice." + one.label, Cell: sdk.MoneyCell(one.amount, r.Currency)})
			}
		}
		grid.Rows = append(grid.Rows, line)
	}

	return sdk.Panel{Kind: sdk.PanelTable, Label: "finance.invoice.receipts", Table: grid}
}

// The form.

// ofClients are the categories for the money that the agency receives to pay something in the name of a client.
func (s categorySet) ofClients(now string) []sdk.Option {
	all := []sdk.Option{}
	for _, c := range s {
		if c.part != partOutside || c.id == "partners-money" || c.id == "loans" || c.off && c.id != now {
			continue
		}
		all = append(all, sdk.Option{Value: c.id, Text: c.name, Label: c.label()})
	}

	return all
}

func invoiceForm(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	edits := target.Operation == sdk.Edit
	i := invoice{AccountID: target.With["account"], ClientID: target.With["client"], Belongs: monthOf(today), TheirsCategoryID: adsCategory}
	banks := slices.DeleteFunc(accounts.banks(), func(a account) bool { return a.State != stateActive })
	if i.AccountID == "" && len(banks) == 1 {
		i.AccountID = banks[0].ID
	}
	if target.Operation != sdk.Create {
		if i, err = findInvoice(ctx, tx, target.ID); err != nil {
			return nil, err
		}
		if edits && i.Void != "" {
			return nil, sdk.ErrNotFound
		}
		i.TheirsCategoryID = cmp.Or(i.TheirsCategoryID, adsCategory)
		if !edits {
			i.Belongs, i.Due, i.Coming, i.Disputed = monthOf(today), "", "", false
		}
	} else if i.ClientID, err = seenClient(ctx, tx, i.ClientID); err != nil {
		return nil, err
	} else if i.ClientID != "" { // What this client withheld from the last one, it withholds from the next.
		if i.Withheld, err = usuallyWithheld(ctx, tx, i.ClientID); err != nil {
			return nil, err
		}
	}
	only := i.onlyTheirs() || target.With["charges"] == chargesTheirs
	if only && target.Operation == sdk.Create {
		if err := i.chargeBack(ctx, tx, set, banks); err != nil {
			return nil, err
		}
	}
	now := accounts.find(i.AccountID)
	places, hint := 2, "finance.invoice.account_help"
	if now.ID != "" {
		places = sdk.CurrencyPlaces(now.Currency)
	}
	if len(banks) == 0 {
		hint = "finance.entry.no_accounts"
	} else if edits {
		hint = "finance.entry.account_stays"
	}
	options := []sdk.Option{{Label: "finance.entry.choose"}}
	for _, a := range accounts.banks() {
		if a.ID == now.ID || a.State == stateActive && (!edits || a.Currency == now.Currency) {
			options = append(options, sdk.Option{Value: a.ID, Text: a.Name})
		}
	}
	number := func(minor int64, write func(int64) string) []string {
		if minor == 0 {
			return []string{""}
		}

		return []string{write(minor)}
	}
	amount := func(minor int64) []string {
		return number(minor, func(minor int64) string { return sdk.AmountText(minor, now.Currency) })
	}
	percent := func(name string, value int64) sdk.Field {
		return sdk.Field{Name: name, Kind: sdk.FieldDecimal, Label: "finance.invoice." + name, Hint: "finance.invoice." + name + "_help", Unit: "%", Decimals: 2, Value: number(value, sdk.PercentText), Half: true}
	}

	fields := []sdk.Field{}
	untouched := !edits || i.payments == 0 && i.Credit == 0 && (i.owes() || i.Void != "") // Then nothing yet counts on what it charges.
	if untouched {
		clients, err := clientOptions(ctx, tx, i.ClientID)
		if err != nil {
			return nil, err
		}
		clients[0] = sdk.Option{Label: "finance.entry.choose"}
		fields = append(fields, sdk.Field{Name: "client", Kind: sdk.FieldSelect, Label: "finance.entry.client", Required: true, Options: clients, Value: []string{i.ClientID}})
	}
	charges := chargesWork
	if only {
		charges = chargesTheirs
	}
	if !edits { // What an invoice charges stays as it is.
		fields = append(fields, sdk.Field{Name: "charges", Kind: sdk.FieldSelect, Label: "finance.invoice.charges", Hint: "finance.invoice.charges_help", Required: true, Value: []string{charges}, Options: []sdk.Option{
			{Value: chargesWork, Label: "finance.invoice.charges_work"}, {Value: chargesTheirs, Label: "finance.invoice.charges_client"},
		}})
	}
	// when adds a field that only one of the two has.
	when := func(which string, field sdk.Field) {
		if edits && which != charges {
			return
		}
		if !edits && field.When == "" {
			field.When, field.Is = "charges", []string{which}
		}
		fields = append(fields, field)
	}
	fields = append(fields,
		sdk.Field{Name: "title", Kind: sdk.FieldText, Label: "finance.invoice.what", Hint: "finance.invoice.what_help", Required: true, Max: maxTitle, Value: []string{i.Title}},
		sdk.Field{Name: "account", Kind: sdk.FieldSelect, Label: "finance.entry.account_in", Hint: hint, Required: true, Options: options, Value: []string{i.AccountID}, Half: true},
	)
	if untouched {
		when(chargesWork, sdk.Field{Name: "amount", Kind: sdk.FieldDecimal, Label: "finance.invoice.amount", Required: true, Unit: now.Currency, Decimals: places, Value: amount(i.Amount), Half: true})
		lent := sdk.Field{Name: "only", Kind: sdk.FieldDecimal, Label: "finance.invoice.only", Required: true, Unit: now.Currency, Decimals: places, Value: []string{""}, Half: true}
		if only {
			lent.Value = amount(i.Theirs)
		}
		when(chargesTheirs, lent)
		if some := set.ofClients(i.TheirsCategoryID); len(some) > 1 {
			when(chargesTheirs, sdk.Field{Name: "only_category", Kind: sdk.FieldSelect, Label: "finance.invoice.theirs_category", Required: true, Options: some, Value: []string{i.TheirsCategoryID}, Half: true})
		}
	}
	if only {
		i.CategoryID = ""
	}
	when(chargesWork,
		sdk.Field{Name: "category", Kind: sdk.FieldSelect, Label: "finance.entry.category", Required: true, Options: append([]sdk.Option{{Label: "finance.entry.choose"}}, ungrouped(set.options(tx, kindIn, i.CategoryID), set, partRevenue)...), Value: []string{i.CategoryID}, Half: true})
	when(chargesWork,
		sdk.Field{Name: "belongs", Kind: sdk.FieldSelect, Label: "finance.entry.belongs", Hint: "finance.invoice.belongs_help", Required: true, Options: shut.leaves(months(tx, entry{Belongs: i.Belongs}, today), i.Belongs)[1:], Value: []string{i.Belongs}, Half: true})
	if !edits {
		times := []sdk.Option{}
		for n := 1; n <= maxInstallments; n++ {
			label, err := tx.Text("finance.entry.times", map[string]any{"count": n})
			if err != nil {
				return nil, err
			}
			times = append(times, sdk.Option{Value: strconv.Itoa(n), Text: label})
		}
		again := repeatInvoiceFields(nil)
		again[0].Value = []string{repeatNo}
		fields = append(fields,
			sdk.Field{Name: "due_on", Kind: sdk.FieldDate, Label: "finance.entry.due_on", Required: true, Value: []string{i.Due}, Half: true},
			sdk.Field{Name: "parts", Kind: sdk.FieldSelect, Label: "finance.entry.parts", Hint: "finance.invoice.parts_help", Required: true, Options: times, Value: []string{"1"}, Half: true},
		)
		fields = append(fields, again...)
	}
	if !edits || i.owes() {
		offers, err := tx.PayOffers(ctx, invoiceKind, i.AccountID)
		if err != nil {
			return nil, err
		}
		if len(offers) > 0 {
			ways := sdk.Field{Name: "ways", Kind: sdk.FieldPayWays, Label: "finance.invoice.ways", Hint: "finance.invoice.ways_help", Pays: offers, Value: []string{string(i.Ways)}, Within: "account"}
			if edits && (i.Series != "" || i.Source != "") {
				ways.Hint = "finance.invoice.ways_again"
			}
			fields = append(fields, ways)
		}
	}
	optional := len(fields)
	if untouched {
		theirs := sdk.Field{Name: "theirs", Kind: sdk.FieldDecimal, Label: "finance.invoice.theirs", Hint: "finance.invoice.theirs_help", Unit: now.Currency, Decimals: places, Value: amount(i.Theirs), Half: true}
		if only {
			theirs.Value = []string{""}
		}
		when(chargesWork, theirs)
		if some := set.ofClients(i.TheirsCategoryID); len(some) > 1 {
			when(chargesWork, sdk.Field{Name: "theirs_category", Kind: sdk.FieldSelect, Label: "finance.invoice.theirs_category", Required: true, Options: some, Value: []string{i.TheirsCategoryID}, Half: true, When: "theirs"})
		}
	}
	for _, one := range []struct {
		name  string
		value int64
	}{{"withheld", i.Withheld}, {"fine", i.Fine}, {"interest", i.Interest}, {"discount", i.Discount}} {
		if one.name == "withheld" || one.name == "discount" { // Both are a part of the work.
			when(chargesWork, percent(one.name, one.value))
		} else {
			fields = append(fields, percent(one.name, one.value))
		}
	}

	fields = append(fields, sdk.Field{Name: "note", Kind: sdk.FieldRich, Label: "finance.entry.note", Hint: "finance.invoice.note_help", Value: []string{i.Note}})
	for n := range fields[optional:] {
		fields[optional+n].Group = "finance.invoice.group_extra"
	}

	return fields, nil
}

// chargeBack fills in a new invoice with what the agency spent for its client and that nothing to come brings back.
func (i *invoice) chargeBack(ctx context.Context, tx sdk.Tx, set categorySet, banks accountSet) error {
	if i.ClientID == "" || !sees(tx) {
		return nil
	}
	all, err := entrustedTo(ctx, tx, set, i.ClientID)
	if err != nil {
		return err
	}
	for _, one := range all {
		in := slices.DeleteFunc(slices.Clone(banks), func(a account) bool { return a.Currency != one.currency })
		if one.missing() <= 0 || len(in) == 0 || i.AccountID != "" && banks.find(i.AccountID).Currency != one.currency {
			continue
		}
		if i.AccountID == "" && len(in) > 1 {
			last, err := latestOf(ctx, tx, set, one)
			if err != nil {
				return err
			}
			i.AccountID = in[max(0, slices.IndexFunc(in, func(a account) bool { return a.ID == last.AccountID }))].ID
		}
		i.AccountID, i.Theirs = cmp.Or(i.AccountID, in[0].ID), one.missing()
		i.Title, err = tx.Text("finance.invoice.charge_back", nil)

		return err
	}

	return nil
}

// ungrouped keeps the choices of one part, which then needs no title.
func ungrouped(options []sdk.Option, set categorySet, part string) []sdk.Option {
	kept := []sdk.Option{}
	for _, option := range options {
		if c, _ := set.find(option.Value); c.part == part {
			option.Group = ""
			kept = append(kept, option)
		}
	}

	return kept
}

func usuallyWithheld(ctx context.Context, tx sdk.Tx, client string) (rate int64, err error) {
	err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT withheld FROM mod_finance.invoices WHERE tenant_id = core.rls_tenant_id() AND client_id = $1::uuid AND amount > 0 AND void_reason IS NULL ORDER BY number DESC LIMIT 1), 0)`, client).Scan(&rate)

	return rate, err
}

func percentIn(values sdk.Values, field string, most int64) (int64, error) {
	rate := sdk.ReadPercent(values.Get(field))
	if rate < 0 || rate > most {
		return 0, &sdk.FieldError{Field: field, Key: "finance.errors.percent"}
	}

	return rate, nil
}

func saveInvoice(ctx context.Context, tx sdk.Tx, target sdk.Target, values sdk.Values) (string, error) {
	if err := lockCategories(ctx, tx, false); err != nil {
		return "", err
	}
	before := invoice{}
	var err error
	switch target.Operation {
	case sdk.Edit:
		if before, err = lockInvoice(ctx, tx, target.ID); err != nil {
			return "", err
		}
		if before.Void != "" {
			return "", sdk.ErrNotFound
		}
	case sdk.Copy: // Nobody copies what they do not see.
		if _, err = findInvoice(ctx, tx, target.ID); err != nil {
			return "", err
		}
	case sdk.Create:
	}
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return "", err
	}
	i := before
	i.Title, i.Note, i.AccountID, i.CategoryID, i.Belongs = values.Get("title"), values.Get("note"), values.Get("account"), values.Get("category"), values.Get("belongs")
	if values.Has("ways") {
		i.Ways = sdk.PayWays(values.Get("ways"))
	}
	to := accounts.find(i.AccountID)
	i.Currency = to.Currency
	for _, one := range []struct {
		field string
		into  *int64
		most  int64
	}{{"fine", &i.Fine, 100_00}, {"interest", &i.Interest, 100_00}, {"withheld", &i.Withheld, 99_99}, {"discount", &i.Discount, 99_99}} {
		if *one.into, err = percentIn(values, one.field, one.most); err != nil {
			return "", err
		}
	}
	if values.Has("only") {
		i.ClientID, i.Amount = values.Get("client"), 0
		if i.Theirs, err = amountIn("only", values.Get("only"), to); err != nil {
			return "", err
		}
		i.TheirsCategoryID = cmp.Or(values.Get("only_category"), before.TheirsCategoryID, adsCategory)
	}
	if values.Has("amount") {
		i.ClientID = values.Get("client")
		if i.Amount, err = amountIn("amount", values.Get("amount"), to); err != nil {
			return "", err
		}
		i.Theirs, i.TheirsCategoryID = 0, ""
		text := values.Get("theirs")
		if none, ok := sdk.ReadMoney(cmp.Or(text, "0") + " " + to.Currency); !ok || none.AmountMinor != 0 {
			if i.Theirs, err = amountIn("theirs", text, to); err != nil {
				return "", err
			}
			i.TheirsCategoryID = cmp.Or(values.Get("theirs_category"), before.TheirsCategoryID, adsCategory)
		}
	}
	if i.onlyTheirs() { // It has no work, so neither a month nor a category of it.
		i.CategoryID, i.Belongs = i.TheirsCategoryID, before.Belongs
		if target.Operation != sdk.Edit {
			i.Belongs = monthOf(values.Get("due_on"))
		}
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return "", err
	}
	if shut[i.Belongs] && i.Belongs != before.Belongs && !i.onlyTheirs() {
		return "", &sdk.FieldError{Field: "belongs", Key: "finance.errors.belongs_closed", Values: map[string]any{"month": monthName(tx, i.Belongs)}}
	}
	if target.Operation == sdk.Edit {
		if i.Currency != before.Currency {
			return "", &sdk.FieldError{Field: "account", Key: "finance.errors.other_currency"}
		}
		if (before.payments > 0 || !before.owes()) && (i.Amount != before.Amount || i.Theirs != before.Theirs) { // Somebody registered a payment while this form was open.
			return "", &sdk.FieldError{Field: "form", Key: "finance.errors.invoice_changed"}
		}

		return i.ID, i.update(ctx, tx, before)
	}
	i.Due = values.Get("due_on")
	parts, _ := strconv.Atoi(values.Get("parts")) // The form offers only numbers.
	i.Alone, i.Series, i.Source, i.SourceID = false, "", "", ""
	if values.Get("repeat") == repeatNo {
		return createInvoices(ctx, tx, i, max(parts, 1))
	}
	if parts > 1 {
		return "", &sdk.FieldError{Field: "repeat", Key: "finance.errors.repeat_parts"}
	}
	if i.ID, err = createInvoices(ctx, tx, i, 1); err != nil {
		return "", err
	}

	return i.ID, i.repeats(ctx, tx, values.Get("repeat"), values.Get("repeat_until"))
}

// createInvoices makes an invoice, or one for each installment, all of them about the same month of work. It returns the first.
func createInvoices(ctx context.Context, tx sdk.Tx, whole invoice, parts int) (first string, err error) {
	if whole.Amount+whole.Theirs < int64(parts) || whole.Amount > 0 && whole.Amount < int64(parts) || whole.Theirs > 0 && whole.Theirs < int64(parts) {
		return "", &sdk.FieldError{Field: "parts", Key: "finance.errors.too_many_parts"}
	}
	number, err := nextNumber(ctx, tx)
	if err != nil {
		return "", err
	}
	weights := slices.Repeat([]int64{1}, parts)
	amounts, theirs := make([]int64, parts), make([]int64, parts)
	if whole.Amount > 0 {
		if amounts, err = sdk.Allocate(whole.Amount, weights); err != nil {
			return "", err
		}
	}
	if whole.Theirs > 0 {
		if theirs, err = sdk.Allocate(whole.Theirs, weights); err != nil {
			return "", err
		}
	}
	for n := range parts {
		i := whole
		i.ID, i.Number, i.Amount, i.Theirs, i.Credit = sdk.NewID(), number+n, amounts[n], theirs[n], 0
		i.Fiscal, i.Void, i.paidWork, i.paidTheirs, i.paidTax, i.payments = "", "", 0, 0, 0, 0
		if parts > 1 {
			i.Due = sdk.AddMonths(whole.Due, n, 0)
			if i.Title, err = tx.Text("finance.invoice.installment", map[string]any{"title": whole.Title, "part": n + 1, "count": parts}); err != nil {
				return "", err
			}
			i.Title = short(i.Title)
		}
		if err := i.insert(ctx, tx); err != nil {
			return "", err
		}
		first = cmp.Or(first, i.ID)
	}
	if parts > 1 {
		tx.Say("finance.invoice.created_many", map[string]any{"count": parts})
	}

	return first, nil
}

// nextNumber counts every invoice of the agency, also those that the person does not see, and makes who creates another one wait.
func nextNumber(ctx context.Context, tx sdk.Tx) (number int, err error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mod_finance.invoices:' || core.rls_tenant_id()::text, 0))`); err != nil {
		return 0, err
	}
	err = tx.WholeAgency(ctx, func() error {
		return tx.QueryRow(ctx, `SELECT COALESCE(MAX(number), 0) + 1 FROM mod_finance.invoices WHERE tenant_id = core.rls_tenant_id()`).Scan(&number)
	})

	return number, err
}

func short(title string) string {
	if runes := []rune(title); len(runes) > maxTitle {
		return strings.TrimSpace(string(runes[:maxTitle]))
	}

	return title
}

func (i invoice) insert(ctx context.Context, tx sdk.Tx) error {
	who := tx.Person()
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_finance.invoices (id, tenant_id, number, client_id, title, note, account_id, currency, amount, category_id, theirs, theirs_category_id, belongs_on, due_on, fine, interest, withheld, created_by, updated_by, discount, source, source_id, alone, series_id, pay_ways, quiet)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NULLIF($12, ''), $13, $14, $15, $16, $17, $18, $18, $19, NULLIF($20, ''), NULLIF($21, '')::uuid, $22, NULLIF($23, '')::uuid, $24, $25)`,
		i.ID, who.TenantID, i.Number, i.ClientID, i.Title, i.Note, i.AccountID, i.Currency, i.Amount, i.CategoryID, i.Theirs, i.TheirsCategoryID, i.Belongs, i.Due, i.Fine, i.Interest, i.Withheld, who.UserID, i.Discount, i.Source, i.SourceID, i.Alone, i.Series, string(i.Ways), i.Quiet); err != nil {
		return err
	}
	if err := i.post(ctx, tx); err != nil {
		return err
	}

	action := "created"
	if i.Alone && i.Series != "" {
		action = "invoice_repeated"
	}

	return changes{{action: action}}.log(ctx, tx, "invoice_id", i.ID)
}

func (i invoice) changesTo(to invoice) (all changes) {
	all.add("description", i.Title, to.Title)
	all.add("client", i.ClientID, to.ClientID)
	all.add("amount", amountText(i.Amount, i.Currency), amountText(to.Amount, to.Currency))
	all.add("theirs", amountText(i.Theirs, i.Currency), amountText(to.Theirs, to.Currency))
	all.add("credited", amountText(i.Credit, i.Currency), amountText(to.Credit, to.Currency))
	all.add("account", i.AccountID, to.AccountID)
	all.add("category", i.CategoryID, to.CategoryID)
	if i.Theirs > 0 && to.Theirs > 0 {
		all.add("theirs_category", i.TheirsCategoryID, to.TheirsCategoryID)
	}
	all.add("belongs", i.Belongs, to.Belongs)
	all.add("due", i.Due, to.Due)
	all.add("fine", percentText(i.Fine), percentText(to.Fine))
	all.add("interest", percentText(i.Interest), percentText(to.Interest))
	all.add("withheld", percentText(i.Withheld), percentText(to.Withheld))
	all.add("discount", percentText(i.Discount), percentText(to.Discount))
	all.add("fiscal", i.Fiscal, to.Fiscal)
	all.add("void", i.Void, to.Void)
	all.add("coming", i.Coming, to.Coming)
	all.add("disputed", yes(i.Disputed), yes(to.Disputed))
	if i.Ways != to.Ways { // The names of the services are of today, and the ones of before may be gone.
		all = append(all, change{action: "ways"})
	}
	if i.Quiet != to.Quiet {
		action := "reminders_on"
		if to.Quiet {
			action = "reminders_off"
		}
		all = append(all, change{action: action})
	}
	if i.Note != to.Note {
		all = append(all, change{action: "note"})
	}

	return all
}

func yes(is bool) string {
	if is {
		return "yes"
	}

	return ""
}

func percentText(rate int64) string {
	if rate == 0 {
		return ""
	}

	return strconv.FormatInt(rate, 10)
}

// update saves an invoice and writes again the entries that follow it: those that wait, and the names and the month of the others.
func (i invoice) update(ctx context.Context, tx sdk.Tx, before invoice) error {
	all := before.changesTo(i)
	if len(all) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mod_finance.invoices SET client_id = $2, title = $3, note = $4, account_id = $5, amount = $6, credit = $7, category_id = $8, theirs = $9, theirs_category_id = NULLIF($10, ''),
			belongs_on = $11, due_on = $12, fine = $13, interest = $14, withheld = $15, fiscal = $16, void_reason = NULLIF($17, ''), updated_at = NOW(), updated_by = $18, discount = $19, coming_on = NULLIF($20, '')::date, disputed = $21, pay_ways = $22, quiet = $23
		WHERE id = $1`, i.ID, i.ClientID, i.Title, i.Note, i.AccountID, i.Amount, i.Credit, i.CategoryID, i.Theirs, i.TheirsCategoryID,
		i.Belongs, i.Due, i.Fine, i.Interest, i.Withheld, i.Fiscal, i.Void, tx.Person().UserID, i.Discount, i.Coming, i.Disputed, string(i.Ways), i.Quiet); err != nil {
		return err
	}
	if err := i.post(ctx, tx); err != nil {
		return err
	}
	if i.payments > 0 && (i.Title != before.Title || i.CategoryID != before.CategoryID || i.Belongs != before.Belongs) {
		for _, piece := range []string{pieceWork, pieceTheirs, pieceLate, pieceTax, pieceFee, pieceBack, pieceBackTheirs, pieceOff, pieceTaxMore, pieceTaxLess} {
			e, err := i.piece(tx, piece, 1)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE mod_finance.entries SET title = $3, category_id = $4, belongs_on = CASE WHEN piece = 'late' OR belongs_on <> $7::date THEN belongs_on ELSE $5::date END, updated_at = NOW(), updated_by = $6
				WHERE tenant_id = core.rls_tenant_id() AND invoice_id = $1 AND paid_on IS NOT NULL AND piece = $2`, i.ID, piece, e.Title, e.CategoryID, i.Belongs, tx.Person().UserID, before.Belongs); err != nil {
				return err
			}
		}
	}

	if err := all.log(ctx, tx, "invoice_id", i.ID); err != nil || i.leaves(before) {
		return err
	}

	return tx.PayChanged(ctx, invoiceKind, i.ID)
}

// leaves reports that a service may go on with the charge that it has: what the client pays, where, and how are the same.
func (i invoice) leaves(before invoice) bool {
	return i.Ways == before.Ways && i.AccountID == before.AccountID && i.left() == before.left() && i.Due == before.Due && i.held() == before.held() &&
		i.Fine == before.Fine && i.Interest == before.Interest && i.Discount == before.Discount
}

// piece is the entry of a part of the invoice.
func (i invoice) piece(tx sdk.Tx, piece string, amount int64) (e entry, err error) {
	e = entry{
		ID: sdk.NewID(), Kind: kindIn, Title: i.Title, AccountID: i.AccountID, Currency: i.Currency, Amount: amount, CategoryID: i.CategoryID, ClientID: i.ClientID,
		Belongs: i.Belongs, Due: i.Due, InvoiceID: i.ID, Piece: piece,
	}
	switch piece {
	case pieceWork:
		return e, nil
	case pieceTheirs:
		e.CategoryID = cmp.Or(i.TheirsCategoryID, adsCategory)
	case pieceLate:
		e.CategoryID = lateCategory
	case pieceTax:
		e.Kind, e.CategoryID = kindOut, taxCategory
	case pieceFee:
		e.Kind, e.CategoryID = kindOut, feeCategory
	case pieceTaxMore:
		e.Kind, e.CategoryID = kindOut, taxCategory
	case pieceTaxLess: // The agency received it, and pays the tax by itself.
	case pieceBack, pieceOff: // Less revenue, and not an expense: see [books.result].
		e.Kind = kindOut
	case pieceBackTheirs:
		e.Kind, e.CategoryID = kindOut, cmp.Or(i.TheirsCategoryID, adsCategory)
	}
	e.Title, err = tx.Text("finance.invoice.entry_"+piece, map[string]any{"title": i.Title})
	e.Title = short(e.Title)

	return e, err
}

const insertPiece = `
	INSERT INTO mod_finance.entries (id, tenant_id, kind, title, account_id, currency, amount, category_id, client_id, belongs_on, due_on, paid_on, invoice_id, receipt_id, refund_id, piece, created_by, updated_by)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NULLIF($12, '')::date, $13, NULLIF($14, '')::uuid, NULLIF($15, '')::uuid, $16, $17, $17)`

func (e entry) postPiece(ctx context.Context, tx sdk.Tx, more string) error {
	who := tx.Person()
	_, err := tx.Exec(ctx, insertPiece+more, e.ID, who.TenantID, e.Kind, e.Title, e.AccountID, e.Currency, e.Amount, e.CategoryID, e.ClientID, e.Belongs, e.Due, e.Paid, e.InvoiceID, e.ReceiptID, e.RefundID, e.Piece, who.UserID)

	return err
}

// post writes the entries of what is still to come, and takes away those of what is not.
func (i invoice) post(ctx context.Context, tx sdk.Tx) error {
	gone := []string{}
	for _, one := range []struct {
		piece  string
		amount int64
	}{{pieceWork, i.leftWork()}, {pieceTheirs, i.leftTheirs()}, {pieceTax, i.held()}} {
		if one.amount == 0 {
			gone = append(gone, one.piece)

			continue
		}
		e, err := i.piece(tx, one.piece, one.amount)
		if err != nil {
			return err
		}
		e.Due = cmp.Or(i.Coming, e.Due) // When to expect the money.
		if err := e.postPiece(ctx, tx, ` ON CONFLICT (tenant_id, invoice_id, piece) WHERE invoice_id IS NOT NULL AND receipt_id IS NULL AND refund_id IS NULL
			DO UPDATE SET title = EXCLUDED.title, account_id = EXCLUDED.account_id, amount = EXCLUDED.amount, category_id = EXCLUDED.category_id, client_id = EXCLUDED.client_id,
				belongs_on = EXCLUDED.belongs_on, due_on = EXCLUDED.due_on, updated_at = NOW(), updated_by = EXCLUDED.updated_by`); err != nil {
			return err
		}
	}

	return dropPieces(ctx, tx, `invoice_id = $1 AND paid_on IS NULL AND piece = ANY($2::text[])`, i.ID, gone)
}

func dropPieces(ctx context.Context, tx sdk.Tx, which string, args ...any) error {
	rows, err := tx.Query(ctx, `DELETE FROM mod_finance.entries WHERE tenant_id = core.rls_tenant_id() AND `+which+` RETURNING id::text`, args...)
	ids, err := sdk.Collect(rows, err, scanID)
	if err != nil || len(ids) == 0 {
		return err
	}

	return tx.Forget(ctx, entryKind, ids...)
}

func exportInvoices(ctx context.Context, tx sdk.Tx, ids []string, paper bool) (*sdk.Exported, error) {
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectInvoices+` AND i.id = ANY($1::uuid[]) ORDER BY i.number`, ids)
	found, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil || len(found) == 0 {
		return &sdk.Exported{}, err
	}
	clients, err := tx.ClientsByID(ctx, clientsOwing(found)...)
	if err != nil {
		return nil, err
	}
	if paper {
		title, err := tx.Text("finance.invoice.title", nil)
		if err != nil {
			return nil, err
		}
		part := sdk.DocumentPart{}
		for _, i := range found {
			number, err := i.numbered(tx)
			if err != nil {
				return nil, err
			}
			situation, err := tx.Text("finance.invoice.is_"+i.situation(today), nil)
			if err != nil {
				return nil, err
			}
			day, err := tx.Date(i.Due)
			if err != nil {
				return nil, err
			}
			part.Entries = append(part.Entries, sdk.DocumentEntry{ID: i.ID, Title: i.Title, Detail: strings.Join([]string{number, clients[i.ClientID].Name, tx.Amount(i.total(), i.Currency), day, situation}, " · ")})
		}

		return &sdk.Exported{Document: &sdk.Document{Title: title, Parts: []sdk.DocumentPart{part}}}, nil
	}
	table := sdk.Table{Name: "invoices", Columns: []string{"number", "client", "description", "currency", "work", "credit", "client_money", "total", "received", "given_back", "left", "to_withhold", "work_month", "due_on", "situation", "account", "fiscal_number"}}
	for _, i := range found {
		money := func(amount int64) string { return sdk.AmountText(amount, i.Currency) }
		table.IDs = append(table.IDs, i.ID)
		table.Rows = append(table.Rows, []string{
			fmt.Sprint(i.Number), clients[i.ClientID].Name, i.Title, i.Currency, money(i.Amount), money(i.Credit), money(i.Theirs), money(i.total()), money(i.gotten), money(i.backWork + i.backTheirs), money(i.left()), money(i.held()),
			i.Belongs[:len("2027-03")], i.Due, i.situation(today), accounts.find(i.AccountID).Name, i.Fiscal,
		})
	}

	return &sdk.Exported{Tables: []sdk.Table{table}}, nil
}
