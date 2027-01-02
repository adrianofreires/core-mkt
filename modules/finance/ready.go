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

// The invoices that the contracts ask for in a month (EM-131). The contracts say what is due, and a person checks each one before
// it exists. source names the charge, so none becomes two invoices: the database refuses it too.

const (
	contractKey = "contracts.contract"
	sharePrefix = "share_"
	aheadDays   = 10 // How long before a month its invoices show on the list.
)

func ready() *sdk.Ready {
	return &sdk.Ready{
		Sees:    func(tx sdk.Tx) bool { return tx.Bills(contractKey) != nil },
		Waiting: waitingBills, Look: lookReady, Save: saveReady, Turn: turnAlone,
	}
}

func lastOf(month string) string { return sdk.AddDays(sdk.AddMonths(month, 1, 1), -1) }

// billsOf are the charges of a month that are no invoice yet, without those that somebody left out, and then those.
func billsOf(ctx context.Context, tx sdk.Tx, month string) (waiting, out []sdk.Bill, err error) {
	all, err := tx.Bills(contractKey).Due(ctx, tx, month, lastOf(month))
	if err != nil {
		return nil, nil, err
	}

	return unbilled(ctx, tx, all)
}

func unbilled(ctx context.Context, tx sdk.Tx, all []sdk.Bill) (waiting, out []sdk.Bill, err error) {
	if len(all) == 0 {
		return nil, nil, nil
	}
	keys := []string{}
	for _, one := range all {
		keys = append(keys, one.Key)
	}
	var made, passed []string
	if err := tx.WholeAgency(ctx, func() error { // An invoice may be of a client that the person does not see.
		rows, err := tx.Query(ctx, `SELECT source FROM mod_finance.invoices WHERE tenant_id = core.rls_tenant_id() AND void_reason IS NULL AND source = ANY($1::text[])`, keys)
		if made, err = sdk.Collect(rows, err, scanID); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT source FROM mod_finance.passed WHERE tenant_id = core.rls_tenant_id() AND source = ANY($1::text[])`, keys)
		passed, err = sdk.Collect(rows, err, scanID)

		return err
	}); err != nil {
		return nil, nil, err
	}
	for _, one := range all {
		switch {
		case slices.Contains(made, one.Key):
		case slices.Contains(passed, one.Key):
			out = append(out, one)
		default:
			waiting = append(waiting, one)
		}
	}

	return waiting, out, nil
}

// monthsToBill are this month and, when it is almost over, the next one.
func monthsToBill(today string) []string {
	months := []string{monthOf(today)}
	if next := monthOf(sdk.AddDays(today, aheadDays)); next != months[0] {
		months = append(months, next)
	}

	return months
}

// waitingBills counts those of the first month that has any.
func waitingBills(ctx context.Context, tx sdk.Tx) (int, string, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return 0, "", err
	}
	for _, month := range monthsToBill(today) {
		if some, _, err := billsOf(ctx, tx, month); err != nil || len(some) > 0 {
			return len(some), month, err
		}
	}

	return 0, "", nil
}

// before is the last invoice of a contract, of what repeats or of what it charges once.
type before struct {
	source, account, category string
	withheld                  int64
	once                      bool
	client, currency          string
	amount, theirs            int64
	fine, interest, discount  int64
	ways                      sdk.PayWays
	quiet                     bool
}

func lastKey(contract string, once bool) string { return contract + strconv.FormatBool(once) }

// preparer has what each invoice of a month needs.
type preparer struct {
	accounts accountSet
	set      categorySet
	clients  map[string]sdk.Client
	last     map[string]before
	shut     shutMonths
}

func prepare(ctx context.Context, tx sdk.Tx, bills []sdk.Bill) (p preparer, err error) {
	if p.accounts, err = accountsOf(ctx, tx); err != nil {
		return p, err
	}
	p.accounts = slices.DeleteFunc(p.accounts.banks(), func(a account) bool { return a.State != stateActive })
	if p.set, err = categoriesOf(ctx, tx); err != nil {
		return p, err
	}
	if p.shut, err = closedOf(ctx, tx); err != nil {
		return p, err
	}
	clients, contracts := []string{}, []string{}
	for _, one := range bills {
		clients, contracts = append(clients, one.ClientID), append(contracts, one.Record)
	}
	if p.clients, err = tx.ClientsByID(ctx, clients...); err != nil {
		return p, err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (source_id, once) source_id::text, account_id::text, category_id, withheld, source LIKE '%:once:%' AS once, client_id::text, currency, amount, theirs, fine, interest, discount, pay_ways, quiet
		FROM mod_finance.invoices WHERE tenant_id = core.rls_tenant_id() AND source_id = ANY($1::uuid[]) AND void_reason IS NULL ORDER BY source_id, once, number DESC`, contracts)
	last, err := sdk.Collect(rows, err, func(row sdk.Scanner, b *before) error {
		return row.Scan(&b.source, &b.account, &b.category, &b.withheld, &b.once, &b.client, &b.currency, &b.amount, &b.theirs, &b.fine, &b.interest, &b.discount, &b.ways, &b.quiet)
	})
	p.last = map[string]before{}
	for _, one := range last {
		p.last[lastKey(one.source, one.once)] = one
	}

	return p, err
}

// belongs is the month of the work: that in which the service begins, or the one in which a part is due.
func belongs(b sdk.Bill) string { return monthOf(cmp.Or(b.From, b.Due)) }

func stampOf(b sdk.Bill) string {
	shares := []string{}
	for _, one := range b.Shares {
		shares = append(shares, one.ID, strconv.FormatInt(one.Percent, 10))
	}

	return fmt.Sprint(b.Amount, b.Theirs, b.Currency, b.Due, b.From, b.To, b.ClientID, b.Fine, b.Interest, b.Discount, strings.Join(shares, " "))
}

func (p preparer) item(ctx context.Context, tx sdk.Tx, b sdk.Bill) (item sdk.ReadyItem, err error) {
	last, known := p.last[lastKey(b.Record, b.Once())]
	if !known {
		if last.withheld, err = usuallyWithheld(ctx, tx, b.ClientID); err != nil {
			return item, err
		}
		last.category = "retainers"
		if b.Once() {
			last.category = "projects"
		}
	}
	title := b.Title
	if !b.Once() {
		title, err = tx.Text("finance.invoice.of_month", map[string]any{"title": b.Title, "month": monthName(tx, belongs(b))})
	} else if b.Charge.Of > 1 {
		title, err = tx.Text("finance.invoice.installment", map[string]any{"title": b.Title, "part": b.Number, "count": b.Charge.Of})
	}
	if err != nil {
		return item, err
	}
	item = sdk.ReadyItem{ID: b.Key, Seen: stampOf(b), For: p.clients[b.ClientID].Name, Title: short(title), Amount: sdk.MoneyCell(b.Amount+b.Theirs, b.Currency), Lines: []sdk.Notice{}, Fields: []sdk.Field{}}
	say := func(key string, values map[string]any) {
		item.Lines = append(item.Lines, sdk.Notice{Key: "finance.invoice." + key, Values: values})
	}
	day := func(date string) (text string) {
		if err == nil {
			text, err = tx.Date(date)
		}

		return text
	}
	say("ready_from", map[string]any{"code": b.Code, "date": day(b.Due)})
	if b.Mixed {
		say("ready_mixed", nil)
	}
	if b.Partial {
		say("ready_partial", map[string]any{"from": day(b.From), "to": day(b.To)})
	}
	if month := belongs(b); p.shut[month] {
		say("ready_closed", map[string]any{"month": monthName(tx, month), "open": monthName(tx, p.shut.open(month))})
	}
	onlyTheirs := b.Amount == 0 && len(b.Shares) == 0
	if onlyTheirs {
		say("ready_only_theirs", nil)
	} else if b.Theirs > 0 {
		say("ready_theirs", map[string]any{"amount": tx.Amount(b.Theirs, b.Currency)})
	}
	if last.ways != "" {
		say("ready_ways", nil)
	}
	if b.Discount > 0 && !onlyTheirs {
		say("ready_discount", map[string]any{"percent": tx.Percent(b.Discount)})
	}
	if err != nil {
		return item, err
	}

	options, chosen := []sdk.Option{}, ""
	for _, a := range p.accounts {
		if a.Currency != b.Currency {
			continue
		}
		options = append(options, sdk.Option{Value: a.ID, Text: a.Name})
		if a.ID == last.account || chosen == "" && a.CompanyID == b.CompanyID {
			chosen = a.ID
		}
	}
	if len(options) == 1 {
		chosen = options[0].Value
	}
	switch {
	case len(options) == 0:
		item.Blocked = &sdk.Notice{Key: "finance.invoice.ready_no_account", Values: map[string]any{"currency": b.Currency}}
	case p.clients[b.ClientID].ID == "":
		item.Blocked = &sdk.Notice{Key: "finance.invoice.ready_no_client"}
	}
	if item.Blocked != nil {
		return item, nil
	}
	if chosen == "" {
		options = append([]sdk.Option{{Label: "finance.entry.choose"}}, options...)
	}
	places := sdk.CurrencyPlaces(b.Currency)
	for _, one := range b.Shares {
		about := one.Base
		if one.Percent > 0 {
			if about, err = tx.Text("finance.invoice.ready_share", map[string]any{"percent": tx.Percent(one.Percent), "base": one.Base}); err != nil {
				return item, err
			}
		}
		value := ""
		if one.Least > 0 {
			value = sdk.AmountText(one.Least, b.Currency)
		}
		item.Adds = append(item.Adds, sharePrefix+one.ID)
		item.Fields = append(item.Fields, sdk.Field{Name: sharePrefix + one.ID, Kind: sdk.FieldDecimal, Text: one.Name, About: about, Unit: b.Currency, Decimals: places, Required: true, Value: []string{value}})
	}
	category := last.category
	categories := ungrouped(p.set.options(tx, kindIn, category), p.set, partRevenue)
	if !slices.ContainsFunc(categories, func(o sdk.Option) bool { return o.Value == category }) {
		category, categories = "", append([]sdk.Option{{Label: "finance.entry.choose"}}, categories...)
	}
	withheld := ""
	if last.withheld > 0 {
		withheld = sdk.PercentText(last.withheld)
	}
	item.Fields = append(item.Fields,
		sdk.Field{Name: "title", Kind: sdk.FieldText, Label: "finance.invoice.what", Hint: "finance.invoice.ready_title_help", Required: true, Max: maxTitle, Value: []string{item.Title}},
		sdk.Field{Name: "account", Kind: sdk.FieldSelect, Label: "finance.entry.account_in", Required: true, Options: options, Value: []string{chosen}, Half: true},
		sdk.Field{Name: "due_on", Kind: sdk.FieldDate, Label: "finance.entry.due_on", Required: true, Value: []string{b.Due}, Half: true},
	)
	if onlyTheirs { // No work, so no category of it, and no tax on it.
		return item, nil
	}
	item.Fields = append(item.Fields,
		sdk.Field{Name: "category", Kind: sdk.FieldSelect, Label: "finance.entry.category", Required: true, Options: categories, Value: []string{category}, Half: true},
		sdk.Field{Name: "withheld", Kind: sdk.FieldDecimal, Label: "finance.invoice.withheld", Unit: "%", Decimals: 2, Value: []string{withheld}, Half: true},
	)

	return item, nil
}

func lookReady(ctx context.Context, tx sdk.Tx, month string) (*sdk.ReadyPage, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	page := &sdk.ReadyPage{Months: []sdk.Option{}, Items: []sdk.ReadyItem{}, Out: []sdk.ReadyItem{}}
	for n := 1; n >= -3; n-- {
		page.Months = append(page.Months, sdk.Option{Value: sdk.AddMonths(monthOf(today), n, 1)})
	}
	if page.Month = month; !slices.ContainsFunc(page.Months, func(o sdk.Option) bool { return o.Value == month }) {
		if _, page.Month, err = waitingBills(ctx, tx); err != nil {
			return nil, err
		}
		page.Month = cmp.Or(page.Month, monthOf(today))
	}
	if page.Auto, err = aloneNow(ctx, tx); err != nil {
		return nil, err
	}
	waiting, out, err := billsOf(ctx, tx, page.Month)
	if err != nil {
		return nil, err
	}
	p, err := prepare(ctx, tx, slices.Concat(waiting, out))
	if err != nil {
		return nil, err
	}
	for n := range page.Months {
		page.Months[n].Text = monthName(tx, page.Months[n].Value)
	}
	for _, list := range []struct {
		of   []sdk.Bill
		into *[]sdk.ReadyItem
	}{{waiting, &page.Items}, {out, &page.Out}} {
		for _, one := range list.of {
			item, err := p.item(ctx, tx, one)
			if err != nil {
				return nil, err
			}
			*list.into = append(*list.into, item)
		}
	}

	return page, nil
}

// saveReady makes the invoices. The Core compared each answer with the page, and the charges are read again after the lock, in
// case somebody else has just confirmed the same ones.
func saveReady(ctx context.Context, tx sdk.Tx, month string, answers []sdk.ReadyAnswer) error {
	return makeBills(ctx, tx, month, answers, false)
}

func makeBills(ctx context.Context, tx sdk.Tx, month string, answers []sdk.ReadyAnswer, alone bool) error {
	if err := lockCategories(ctx, tx, false); err != nil {
		return err
	}
	number, err := nextNumber(ctx, tx)
	if err != nil {
		return err
	}
	waiting, out, err := billsOf(ctx, tx, month)
	if err != nil {
		return err
	}
	p, err := prepare(ctx, tx, slices.Concat(waiting, out))
	if err != nil {
		return err
	}
	for n, answer := range answers {
		refuse := func(field, key string) error {
			return &sdk.RowError{Row: n, FieldError: sdk.FieldError{Field: field, Key: key}}
		}
		list := waiting
		if answer.Does == sdk.ReadyBring {
			list = out
		}
		at := slices.IndexFunc(list, func(b sdk.Bill) bool { return b.Key == answer.ID && stampOf(b) == answer.Seen })
		if at < 0 {
			return refuse("form", "core.ready.changed")
		}
		switch b := list[at]; answer.Does {
		case sdk.ReadyLeave:
			_, err = tx.Exec(ctx, `INSERT INTO mod_finance.passed (tenant_id, source, created_by) VALUES ($1, $2, $3)`, tx.Person().TenantID, b.Key, tx.Person().UserID)
		case sdk.ReadyBring:
			_, err = tx.Exec(ctx, `DELETE FROM mod_finance.passed WHERE tenant_id = $1 AND source = $2`, tx.Person().TenantID, b.Key)
		default:
			values := answer.Values
			i := invoice{
				ID: sdk.NewID(), Number: number, ClientID: b.ClientID, Title: values.Get("title"), AccountID: values.Get("account"), Currency: p.accounts.find(values.Get("account")).Currency,
				Amount: b.Amount, CategoryID: values.Get("category"), Theirs: b.Theirs, Belongs: p.shut.open(belongs(b)), Due: values.Get("due_on"),
				Fine: b.Fine, Interest: b.Interest, Discount: b.Discount, Source: b.Key, SourceID: b.Record, Alone: alone, Ways: p.last[lastKey(b.Record, b.Once())].ways, Quiet: p.last[lastKey(b.Record, b.Once())].quiet,
			}
			if i.Currency != b.Currency {
				return refuse("account", "finance.errors.other_currency")
			}
			if i.Withheld, err = percentIn(values, "withheld", 99_99); err != nil {
				return refuse("withheld", "finance.errors.percent")
			}
			for _, one := range b.Shares {
				amount, ok := sdk.ReadMoney(values.Get(sharePrefix+one.ID) + " " + b.Currency)
				if !ok || amount.AmountMinor < 0 || i.Amount+amount.AmountMinor > sdk.MaxDealAmount {
					return refuse(sharePrefix+one.ID, "finance.errors.amount")
				}
				i.Amount += amount.AmountMinor
			}
			if i.Amount+i.Theirs == 0 {
				return refuse(sharePrefix+b.Shares[0].ID, "finance.errors.nothing_to_charge")
			}
			if i.Theirs > 0 {
				i.TheirsCategoryID = adsCategory
			}
			if i.onlyTheirs() {
				i.CategoryID, i.Withheld, i.Discount = i.TheirsCategoryID, 0, 0
			}
			err = i.insert(ctx, tx)
			number++
		}
		if err != nil {
			return err
		}
	}

	return nil
}
