package finance

import (
	"context"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Until which day each account is checked (EM-140): somebody compared its balance here with that of the bank, by the file of a
// statement or by typing it. What was here on that day is calculated again every time, so an account says by itself that
// something changed after the check, or that what was missing came in.

const (
	tabChecks = "checks"

	checksSame    = "same"    // Here there is what the bank showed.
	checksApart   = "apart"   // There never was.
	checksChanged = "changed" // There was, and somebody changed something of until that day.

	maxChecks = 50 // That the page of an account lists.
)

// until is what the account a had at the start, with what moved until a day, which is a piece of SQL.
func until(day string) string {
	return strings.ReplaceAll(`
	(a.opening + COALESCE((SELECT SUM(CASE WHEN e.kind = 'in' THEN e.amount ELSE -e.amount END) FROM mod_finance.entries e
			WHERE e.tenant_id = a.tenant_id AND e.account_id = a.id AND e.paid_on >= a.opened_on AND e.paid_on <= %), 0)
		+ COALESCE((SELECT SUM(e.to_amount) FROM mod_finance.entries e
			WHERE e.tenant_id = a.tenant_id AND e.to_account_id = a.id AND e.paid_on >= a.opened_on AND e.paid_on <= %), 0))::bigint`, "%", day)
}

type check struct {
	ID, Account, Day string
	Bank, Here       int64
	Eve              *int64 // As in the table.
	Now, EveNow      int64  // What there is now on the day, and on the day before.
	Waits            int64  // What moved here and the bank shows only after the day: see explain.go.
	ByStatement      bool
}

// selectChecks goes before the condition of the checks c of the accounts a.
var selectChecks = `
	SELECT c.id::text, c.account_id::text, c.day::text, c.bank, c.here, c.eve, ` + until(`c.day`) + `, ` + until(`c.day - 1`) + `, ` + waitingIn + `
	FROM mod_finance.checks c JOIN mod_finance.accounts a ON a.tenant_id = c.tenant_id AND a.id = c.account_id`

func scanCheck(row sdk.Scanner, c *check) error {
	return row.Scan(&c.ID, &c.Account, &c.Day, &c.Bank, &c.Here, &c.Eve, &c.Now, &c.EveNow, &c.Waits)
}

// balanceOn is what an account has at the end of a day.
func balanceOn(ctx context.Context, tx sdk.Tx, account, day string) (amount int64, err error) {
	return amount, tx.QueryRow(ctx, `SELECT `+until(`$2::date`)+` FROM mod_finance.accounts a WHERE a.id = $1`, account, day).Scan(&amount)
}

// lastChecks are those of the latest day of each account.
func lastChecks(ctx context.Context, tx sdk.Tx, ids ...string) (map[string]check, error) {
	rows, err := tx.Query(ctx, selectChecks+` WHERE c.tenant_id = core.rls_tenant_id() AND c.id IN (SELECT DISTINCT ON (account_id) id FROM mod_finance.checks
		WHERE tenant_id = core.rls_tenant_id() AND account_id = ANY($1::uuid[]) ORDER BY account_id, day DESC, created_at DESC, id DESC)`, ids)
	found, err := sdk.Collect(rows, err, scanCheck)
	all := map[string]check{}
	for _, one := range found {
		all[one.Account] = one
	}

	return all, err
}

// apart is how much more there is here than in the bank. What moved later on a day that was not over when somebody checked it is
// no difference, and neither is what the bank shows only later.
func (c check) apart() int64 {
	if c.Eve != nil && c.Now-c.Waits != c.Bank {
		return c.Here + c.EveNow - *c.Eve - c.Waits - c.Bank
	}

	return c.Now - c.Waits - c.Bank
}

func (c check) situation() string {
	switch {
	case c.apart() == 0:
		return checksSame
	case c.Here == c.Bank:
		return checksChanged
	}

	return checksApart
}

// cell says until which day an account is checked, or why it is not.
func (c check) cell(tx sdk.Tx, currency string) (sdk.Cell, error) {
	if c.Day == "" {
		return sdk.LabelCell("finance.account.check_never"), nil
	}
	values, err := c.values(tx, currency)
	cell := sdk.LabelCell("finance.account.check_" + c.situation())
	cell.Values = values

	return cell, err
}

func (c check) values(tx sdk.Tx, currency string) (map[string]any, error) {
	day, err := tx.Date(c.Day)
	apart := c.apart()

	return map[string]any{"day": day, "amount": tx.Amount(max(apart, -apart), currency)}, err
}

// showChecks adds to the page of an account until when it is checked. Only who sees its balance may know.
func (a account) showChecks(ctx context.Context, tx sdk.Tx, record *sdk.Record) error {
	if a.isCard() || !sees(tx) {
		return nil
	}
	record.Tabs = append(record.Tabs[:1:1], append([]sdk.Tab{{Name: tabChecks, Label: "finance.account.checks"}}, record.Tabs[1:]...)...)
	all, err := lastChecks(ctx, tx, a.ID)
	if err != nil {
		return err
	}
	last := all[a.ID]
	cell, err := last.cell(tx, a.Currency)
	if err != nil {
		return err
	}
	record.Facts = append(record.Facts, sdk.Fact{Label: "finance.account.check", Cell: cell})
	turn := sdk.Turn{Ask: "check", Label: "finance.account.check_ask", About: "finance.account.check_ask_about"}
	if a.Kind == "cash" {
		turn.Label, turn.About = "finance.account.count_ask", "finance.account.count_ask_about"
	}
	if a.State == stateActive && tx.Can(write) {
		record.Turns = append(record.Turns, turn)
	}
	if last.Day != "" && last.situation() != checksSame {
		values, err := last.values(tx, a.Currency)
		if err != nil {
			return err
		}
		record.Banners = append(record.Banners, sdk.Banner{Note: sdk.Note{Notice: sdk.Notice{Key: "finance.account.check_" + last.situation() + "_about", Values: values}, Tone: sdk.ToneWarning}})
	}
	if record.Tab != tabChecks {
		return nil
	}
	record.Children = nil
	panel, err := a.checksPanel(ctx, tx)
	if err != nil {
		return err
	}
	record.Panels = []sdk.Panel{panel}

	return a.explain(ctx, tx, record, last)
}

func (a account) checksPanel(ctx context.Context, tx sdk.Tx) (panel sdk.Panel, err error) {
	rows, err := tx.Query(ctx, `
		SELECT day::text, bank, here, statement_id IS NOT NULL FROM mod_finance.checks
		WHERE tenant_id = core.rls_tenant_id() AND account_id = $1 ORDER BY day DESC, created_at DESC, id DESC LIMIT $2`, a.ID, maxChecks)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *check) error {
		return row.Scan(&c.Day, &c.Bank, &c.Here, &c.ByStatement)
	})
	grid := &sdk.Grid{Columns: []sdk.Column{{Label: "finance.account.check_day"}, {Label: "finance.account.check_how", Wide: true}, {Label: "finance.account.check_bank"}, {Label: "finance.account.check_here"}}}
	for _, one := range all {
		how := "finance.account.check_by_hand"
		if one.ByStatement {
			how = "finance.account.check_by_statement"
		} else if a.Kind == "cash" {
			how = "finance.account.check_by_count"
		}
		grid.Rows = append(grid.Rows, sdk.GridLine{Cells: []sdk.Cell{sdk.DateCell(one.Day), sdk.LabelCell(how), sdk.MoneyCell(one.Bank, a.Currency), sdk.MoneyCell(one.Here, a.Currency)}})
	}

	return sdk.Panel{Kind: sdk.PanelTable, Label: "finance.account.checks", Hint: "finance.account.checks_help", Empty: "finance.account.checks_none", Table: grid}, err
}

// checking compares an account with a balance that a person reads in the application of the bank, or counts.
func checking() sdk.Ask {
	open := func(ctx context.Context, tx sdk.Tx, id string) (account, error) {
		if !sees(tx) {
			return account{}, sdk.ErrNotFound
		}
		a, err := findAccount(ctx, tx, id)
		if err == nil && !a.takesStatements() {
			err = sdk.ErrNotFound
		}

		return a, err
	}

	return sdk.Ask{
		Name: "check", Permission: write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			a, err := open(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			today, err := tx.Today(ctx)
			if err != nil {
				return nil, err
			}
			about, label := "finance.account.check_what", "finance.account.check_bank"
			if a.Kind == "cash" {
				about, label = "finance.account.count_what", "finance.account.count_bank"
			}

			return &sdk.AskForm{About: []sdk.Notice{{Key: about}}, Fields: []sdk.Field{
				{Name: "day", Kind: sdk.FieldDate, Label: "finance.account.check_day", Required: true, Value: []string{today}, Half: true},
				{Name: "bank", Kind: sdk.FieldMoney, Label: label, Hint: "finance.account.check_minus", Required: true, Currencies: []string{a.Currency}, Half: true},
			}}, nil
		},
		Look: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Outlook, error) {
			a, err := open(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			c, wrong, err := a.compares(ctx, tx, values)
			if err != nil || wrong != nil {
				return &sdk.Outlook{Blocked: true, Empty: "finance.account.check_waits"}, err
			}
			here, bank := sdk.MoneyCell(c.Here, a.Currency), sdk.MoneyCell(c.Bank, a.Currency)
			label, note := "finance.account.check_bank", sdk.Note{Tone: sdk.ToneWarning}
			if a.Kind == "cash" {
				label = "finance.account.count_bank"
			}
			look := &sdk.Outlook{Shifts: []sdk.Shift{{Label: "finance.account.check_here", To: &here}, {Label: label, To: &bank}}}
			if c.Now = c.Here; c.apart() == 0 {
				note.Tone = sdk.TonePositive
			} else {
				apart := sdk.MoneyCell(max(c.apart(), -c.apart()), a.Currency)
				look.Shifts = append(look.Shifts, sdk.Shift{Label: "finance.account.check_gap", To: &apart, Strong: true})
			}
			note.Key = "finance.account.check_look_" + c.situation()
			if note.Values, err = c.values(tx, a.Currency); err != nil {
				return nil, err
			}
			look.Notes = []sdk.Note{note}

			return look, nil
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
			a, err := open(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			c, wrong, err := a.compares(ctx, tx, values)
			if err != nil {
				return nil, err
			}
			if wrong != nil {
				return nil, wrong
			}

			return &sdk.Goes{ID: id, Tab: tabChecks}, c.keep(ctx, tx, "")
		},
	}
}

// compares reads what somebody typed, beside what there is here on that day.
func (a account) compares(ctx context.Context, tx sdk.Tx, values sdk.Values) (c check, wrong *sdk.FieldError, err error) {
	bank, ok := sdk.ReadMoney(values.Get("bank"))
	if !ok || bank.Currency != a.Currency || bank.AmountMinor > maxAmount || bank.AmountMinor < -maxAmount {
		return c, &sdk.FieldError{Field: "bank", Key: "finance.errors.amount"}, nil
	}
	day := values.Get("day")
	today, err := tx.Today(ctx)
	if err != nil {
		return c, nil, err
	}
	switch {
	case day == "":
		return c, &sdk.FieldError{Field: "day", Key: "core.form.required"}, nil
	case day > today:
		return c, &sdk.FieldError{Field: "day", Key: "finance.errors.paid_later"}, nil
	case day < a.OpenedOn:
		return c, &sdk.FieldError{Field: "day", Key: "finance.errors.check_early"}, nil
	}
	c, err = a.beside(ctx, tx, day, bank.AmountMinor, today)

	return c, nil, err
}

// beside is a check of a day that the account already has.
func (a account) beside(ctx context.Context, tx sdk.Tx, day string, bank int64, today string) (c check, err error) {
	c = check{Account: a.ID, Day: day, Bank: bank}
	if c.Here, err = balanceOn(ctx, tx, a.ID, day); err != nil || day < today {
		return c, err
	}
	eve, err := balanceOn(ctx, tx, a.ID, sdk.AddDays(day, -1))
	c.Eve, c.EveNow = &eve, eve

	return c, err
}

func (c check) keep(ctx context.Context, tx sdk.Tx, statement string) error {
	who := tx.Person()
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_finance.checks (id, tenant_id, account_id, day, bank, here, eve, statement_id, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')::uuid, $9)`,
		sdk.NewID(), who.TenantID, c.Account, c.Day, c.Bank, c.Here, c.Eve, statement, who.UserID)

	return err
}

// checkStatement keeps the balance that a file says, beside the one that there is now.
func (c *comparison) checkStatement(ctx context.Context, statement string) error {
	if c.file.BalanceOn == "" || c.file.BalanceOn < c.account.OpenedOn || c.file.BalanceOn > c.today {
		return nil
	}
	one, err := c.account.beside(ctx, c.tx, c.file.BalanceOn, c.file.Balance, c.today)
	if err != nil {
		return err
	}

	return one.keep(ctx, c.tx, statement)
}

// saidOfCheck is how the balance was after a statement, or nothing when the file did not say it.
func saidOfCheck(ctx context.Context, tx sdk.Tx, statement string) ([]sdk.Notice, error) {
	rows, err := tx.Query(ctx, `SELECT c.day::text, c.bank, c.here, a.currency FROM mod_finance.checks c JOIN mod_finance.accounts a ON a.tenant_id = c.tenant_id AND a.id = c.account_id WHERE c.statement_id = $1`, statement)
	type said struct {
		check
		currency string
	}
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, s *said) error { return row.Scan(&s.Day, &s.Bank, &s.Here, &s.currency) })
	if err != nil || len(all) == 0 {
		return nil, err
	}
	one := all[0]
	one.Now = one.Here
	values, err := one.values(tx, one.currency)

	return []sdk.Notice{{Key: "finance.statement.said_" + one.situation(), Values: values}}, err
}
