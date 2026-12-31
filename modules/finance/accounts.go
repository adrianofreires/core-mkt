package finance

import (
	"context"
	"slices"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	stateActive = "active"
	stateClosed = "closed"

	tabEntries  = "entries"
	tabOverview = "overview"
	tabActivity = "activity"

	maxAccountName = 80
)

// kindsOfAccount are where an agency keeps money. A credit card is none of them: it is a debt, with a day to pay it.
var kindsOfAccount = []string{"checking", "digital", "savings", "abroad", "cash"}

var accountStates = []sdk.Status{
	{Value: stateActive, Label: "finance.account.active", Icon: sdk.IconActive},
	{Value: stateClosed, Label: "finance.account.closed", Icon: sdk.IconArchive},
}

type account struct {
	ID, Name, Kind, CompanyID, Currency string
	Opening                             int64
	OpenedOn, State                     string
}

const selectAccounts = `
	SELECT a.id::text, a.name, a.kind, COALESCE(a.company_id::text, ''), a.currency, a.opening, a.opened_on::text, a.state
	FROM mod_finance.accounts a WHERE a.tenant_id = core.rls_tenant_id()`

func scanAccount(row sdk.Scanner, a *account) error {
	return row.Scan(&a.ID, &a.Name, &a.Kind, &a.CompanyID, &a.Currency, &a.Opening, &a.OpenedOn, &a.State)
}

func (a account) opening() string { return amountText(a.Opening, a.Currency) }

func findAccount(ctx context.Context, tx sdk.Tx, id string) (a account, err error) {
	return a, scanAccount(tx.QueryRow(ctx, selectAccounts+` AND a.id = $1`, id), &a)
}

func lockAccount(ctx context.Context, tx sdk.Tx, id string) (a account, err error) {
	return a, scanAccount(tx.QueryRow(ctx, selectAccounts+` AND a.id = $1 FOR UPDATE`, id), &a)
}

// accountSet are the accounts of the whole agency, for whoever writes or reads an entry in one of them. Only their names,
// currencies, and situations go to a screen: a balance needs [sees].
type accountSet []account

func accountsOf(ctx context.Context, tx sdk.Tx) (all accountSet, err error) {
	err = tx.WholeAgency(ctx, func() error {
		rows, err := tx.Query(ctx, selectAccounts+` ORDER BY a.state, LOWER(a.name), a.id`)
		all, err = sdk.Collect(rows, err, scanAccount)

		return err
	})

	return all, err
}

func (s accountSet) find(id string) account {
	if at := slices.IndexFunc(s, func(a account) bool { return a.ID == id }); at >= 0 {
		return s[at]
	}

	return account{}
}

// balances are what each account has, by ID: what it had when it began, with everything that entered and left from that day
// on. What nobody paid yet is not there.
func balances(ctx context.Context, tx sdk.Tx, ids ...string) (map[string]int64, error) {
	type balance struct {
		id     string
		amount int64
	}
	rows, err := tx.Query(ctx, `
		SELECT a.id::text, (a.opening + COALESCE(SUM(m.amount), 0))::bigint FROM mod_finance.accounts a
		LEFT JOIN LATERAL (
			SELECT CASE WHEN e.kind = 'in' THEN e.amount ELSE -e.amount END AS amount FROM mod_finance.entries e
			WHERE e.tenant_id = a.tenant_id AND e.account_id = a.id AND e.paid_on >= a.opened_on
			UNION ALL
			SELECT e.to_amount FROM mod_finance.entries e
			WHERE e.tenant_id = a.tenant_id AND e.to_account_id = a.id AND e.paid_on >= a.opened_on
		) m ON TRUE
		WHERE a.tenant_id = core.rls_tenant_id() AND a.id = ANY($1::uuid[]) GROUP BY a.id, a.opening`, ids)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, b *balance) error { return row.Scan(&b.id, &b.amount) })
	all := map[string]int64{}
	for _, one := range found {
		all[one.id] = one.amount
	}

	return all, err
}

// companyName is empty while the agency has a single company, because it would say nothing.
func companyName(companies []sdk.Company, id string) string {
	if at := slices.IndexFunc(companies, func(c sdk.Company) bool { return c.ID == id }); at >= 0 && len(companies) > 1 {
		return companies[at].Name
	}

	return ""
}

func listAccounts(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
	page := &sdk.List{
		Filters: []sdk.Filter{}, Columns: []sdk.Column{{Label: "finance.account.balance"}, {Label: "finance.account.kind", Wide: true}}, Rows: []sdk.Row{},
		Empty: "finance.account.none", Hint: "finance.account.none_help",
	}
	where := sdk.NewWhere()
	where.Narrow(q, "a.id", "")
	if q.Search != "" {
		where.And(sdk.InName("a.name"), sdk.Words(q.Search))
	}
	if q.Search != "" || len(q.Filters) > 0 {
		page.Empty, page.Hint = "finance.account.no_match", ""
	}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM mod_finance.accounts a WHERE a.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&page.Total); err != nil {
		return nil, err
	}
	if q.After != "" {
		where.And(`(a.state, LOWER(a.name), a.id) > (SELECT b.state, LOWER(b.name), b.id FROM mod_finance.accounts b WHERE b.id = ?::uuid)`, q.After)
	}
	rows, err := tx.Query(ctx, selectAccounts+where.String()+` ORDER BY a.state, LOWER(a.name), a.id LIMIT `+where.Arg(sdk.PageSize+1), where.Args...)
	found, err := sdk.Collect(rows, err, scanAccount)
	if err != nil {
		return nil, err
	}
	if len(found) > sdk.PageSize {
		found, page.More = found[:sdk.PageSize], true
	}
	ids := []string{}
	for _, a := range found {
		ids = append(ids, a.ID)
	}
	has, err := balances(ctx, tx, ids...)
	if err != nil {
		return nil, err
	}
	companies, err := tx.Companies(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range found {
		row := sdk.Row{
			ID: a.ID, Title: a.Name, Muted: a.State == stateClosed, Within: companyName(companies, a.CompanyID),
			Cells: []sdk.Cell{a.balanceCell(tx, has), sdk.LabelCell("finance.account.kind_" + a.Kind)},
		}
		if a.State == stateClosed {
			row.Status = a.State // One in use needs no word about it.
		}
		page.Rows = append(page.Rows, row)
	}
	if len(found) > 0 && !sees(tx) {
		page.Hint = "finance.account.no_balance_help"
	} else if len(found) > 0 {
		page.Hint = "finance.account.balance_help"
	}

	return page, nil
}

func (a account) balanceCell(tx sdk.Tx, all map[string]int64) sdk.Cell {
	if !sees(tx) {
		return sdk.NoValue("finance.account.no_balance")
	}

	return sdk.MoneyCell(all[a.ID], a.Currency)
}

func showAccount(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
	a, err := findAccount(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	has, err := balances(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	companies, err := tx.Companies(ctx)
	if err != nil {
		return nil, err
	}
	if tab != tabActivity {
		tab = tabEntries
	}
	record := &sdk.Record{
		Title: a.Name, Status: a.State, Tab: tab,
		Tabs: []sdk.Tab{{Name: tabEntries, Label: "finance.entry.title"}, {Name: tabActivity, Label: "finance.activity.title"}},
		Facts: []sdk.Fact{
			{Label: "finance.account.balance", Cell: a.balanceCell(tx, has)},
			{Label: "finance.account.kind", Cell: sdk.LabelCell("finance.account.kind_" + a.Kind)},
			{Label: "finance.account.opening", Cell: sdk.MoneyCell(a.Opening, a.Currency)},
			{Label: "finance.account.opened_on", Cell: sdk.DateCell(a.OpenedOn)},
		},
		Children: &sdk.Children{Kind: entryKind, Tab: tabEntries, With: map[string]string{"account": id}},
		Note:     "finance.account.balance_help",
	}
	if name := companyName(companies, a.CompanyID); name != "" {
		record.Facts = slices.Insert(record.Facts, 2, sdk.Fact{Label: "finance.account.company", Cell: sdk.TextCell(name)})
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	if hidden := set.hidden(tx); len(hidden) > 0 && sees(tx) {
		var some bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mod_finance.entries WHERE account_id = $1 AND category_id = ANY($2::text[]))`, id, hidden).Scan(&some); err != nil {
			return nil, err
		}
		if some { // The lines would not add up to the balance, and nobody would know why.
			record.Hint = "finance.account.team_left_out"
		}
	}
	if tab == tabActivity {
		panel, err := history(ctx, tx, "account_id", id)
		if err != nil {
			return nil, err
		}
		record.Panels = []sdk.Panel{panel}
	}

	return record, nil
}

func used(ctx context.Context, tx sdk.Tx, id string) (some bool, err error) {
	err = tx.WholeAgency(ctx, func() error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mod_finance.entries WHERE tenant_id = core.rls_tenant_id() AND (account_id = $1 OR to_account_id = $1))`, id).Scan(&some)
	})

	return some, err
}

func accountForm(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
	terms, err := tx.Terms(ctx)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	companies, err := tx.Companies(ctx)
	if err != nil {
		return nil, err
	}
	a := account{Kind: kindsOfAccount[0], Currency: terms.Currency, OpenedOn: today}
	for _, one := range companies {
		if one.Default {
			a.CompanyID = one.ID
		}
	}
	currencies, hint := terms.Currencies, "finance.account.opening_help"
	if target.Operation != sdk.Create {
		if a, err = findAccount(ctx, tx, target.ID); err != nil {
			return nil, err
		}
		if !slices.Contains(currencies, a.Currency) {
			currencies = append(slices.Clone(currencies), a.Currency)
		}
	}
	if target.Operation == sdk.Edit {
		busy, err := used(ctx, tx, a.ID)
		if err != nil {
			return nil, err
		}
		if busy && len(currencies) > 1 {
			currencies, hint = []string{a.Currency}, "finance.account.currency_stays"
		}
	}
	kinds := []sdk.Option{}
	for _, one := range kindsOfAccount {
		kinds = append(kinds, sdk.Option{Value: one, Label: "finance.account.kind_" + one})
	}
	fields := []sdk.Field{
		{Name: "name", Kind: sdk.FieldText, Label: "finance.account.name", Hint: "finance.account.name_help", Required: true, Max: maxAccountName, Value: []string{a.Name}},
		{Name: "kind", Kind: sdk.FieldSelect, Label: "finance.account.kind", Required: true, Options: kinds, Value: []string{a.Kind}, Half: true},
	}
	if len(companies) > 1 {
		options := []sdk.Option{}
		for _, one := range companies {
			if !one.Archived || one.ID == a.CompanyID {
				options = append(options, sdk.Option{Value: one.ID, Text: one.Name})
			}
		}
		fields = append(fields, sdk.Field{Name: "company", Kind: sdk.FieldSelect, Label: "finance.account.company", Required: true, Options: options, Value: []string{a.CompanyID}, Half: true})
	}

	return append(fields,
		sdk.Field{Name: "opened_on", Kind: sdk.FieldDate, Label: "finance.account.opened_on", Hint: "finance.account.opened_on_help", Required: true, Value: []string{a.OpenedOn}, Half: true},
		sdk.Field{Name: "opening", Kind: sdk.FieldMoney, Label: "finance.account.opening", Hint: hint, Required: true, Currencies: currencies, Value: []string{sdk.MoneyText(sdk.Money{AmountMinor: a.Opening, Currency: a.Currency})}, Half: true},
	), nil
}

func saveAccount(ctx context.Context, tx sdk.Tx, target sdk.Target, values sdk.Values) (string, error) {
	who := tx.Person()
	before := account{State: stateActive}
	if target.Operation == sdk.Edit {
		var err error
		if before, err = lockAccount(ctx, tx, target.ID); err != nil {
			return "", err
		}
	} else if target.Operation == sdk.Copy { // Nobody copies what they do not see.
		if _, err := findAccount(ctx, tx, target.ID); err != nil {
			return "", err
		}
	}
	a := before
	a.Name, a.Kind, a.OpenedOn = values.Get("name"), values.Get("kind"), values.Get("opened_on")
	if values.Has("company") {
		a.CompanyID = values.Get("company")
	} else if a.CompanyID == "" { // The only company needs no question.
		companies, err := tx.Companies(ctx)
		if err != nil {
			return "", err
		}
		for _, one := range companies {
			if one.Default {
				a.CompanyID = one.ID
			}
		}
	}
	opening, ok := sdk.ReadMoney(values.Get("opening"))
	if !ok || opening.AmountMinor > maxAmount || opening.AmountMinor < -maxAmount {
		return "", &sdk.FieldError{Field: "opening", Key: "finance.errors.amount"}
	}
	a.Opening, a.Currency = opening.AmountMinor, opening.Currency
	if target.Operation == sdk.Edit {
		if a.Currency != before.Currency {
			busy, err := used(ctx, tx, a.ID)
			if err != nil {
				return "", err
			}
			if busy {
				return "", &sdk.FieldError{Field: "opening", Key: "finance.errors.currency_stays"}
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE mod_finance.accounts SET name = $2, kind = $3, company_id = NULLIF($4, '')::uuid, currency = $5, opening = $6, opened_on = $7, updated_at = NOW(), updated_by = $8
			WHERE id = $1`, a.ID, a.Name, a.Kind, a.CompanyID, a.Currency, a.Opening, a.OpenedOn, who.UserID); err != nil {
			return "", err
		}
		var all changes
		all.add("name", before.Name, a.Name)
		all.add("kind", before.Kind, a.Kind)
		all.add("company", before.CompanyID, a.CompanyID)
		all.add("opening", before.opening(), a.opening())
		all.add("opened_on", before.OpenedOn, a.OpenedOn)

		return a.ID, all.log(ctx, tx, "account_id", a.ID)
	}
	a.ID = sdk.NewID()
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_finance.accounts (id, tenant_id, name, kind, company_id, currency, opening, opened_on, created_by, updated_by)
		VALUES ($1, $2, $3, $4, NULLIF($5, '')::uuid, $6, $7, $8, $9, $9)`, a.ID, who.TenantID, a.Name, a.Kind, a.CompanyID, a.Currency, a.Opening, a.OpenedOn, who.UserID); err != nil {
		return "", err
	}

	return a.ID, changes{{action: "created"}}.log(ctx, tx, "account_id", a.ID)
}

func setState(ctx context.Context, tx sdk.Tx, id, state, _ string) (string, error) {
	a, err := lockAccount(ctx, tx, id)
	if err != nil || a.State == state {
		return a.Name, err
	}
	if _, err := tx.Exec(ctx, `UPDATE mod_finance.accounts SET state = $2, updated_at = NOW(), updated_by = $3 WHERE id = $1`, id, state, tx.Person().UserID); err != nil {
		return "", err
	}

	return a.Name, changes{{action: state}}.log(ctx, tx, "account_id", id)
}

func removeAccount(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
	a, err := lockAccount(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	busy, err := used(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	if busy {
		return "", "", &sdk.FieldError{Field: "form", Key: "finance.errors.account_in_use"}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_finance.accounts WHERE id = $1`, id); err != nil {
		return "", "", err
	}

	return a.Name, "", tx.Forget(ctx, accountKind, id)
}

func currenciesUsed(ctx context.Context, tx sdk.Tx) (map[string]int64, error) {
	all := map[string]int64{}
	err := tx.WholeAgency(ctx, func() error {
		rows, err := tx.Query(ctx, selectAccounts)
		found, err := sdk.Collect(rows, err, scanAccount)
		for _, a := range found {
			all[a.Currency]++
		}

		return err
	})

	return all, err
}

// amountText is an amount with its currency, as in "250000 BRL".
func amountText(minor int64, currency string) string {
	return strconv.FormatInt(minor, 10) + " " + currency
}
