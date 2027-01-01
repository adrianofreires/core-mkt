package finance

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Where the difference between an account and its bank comes from (EM-141): what is only here, what is only in the bank, and
// what somebody changed after the account was checked. It names every payment, so it is for who may bring a statement.

const (
	markSeen  = "seen"  // The bank shows it.
	markLater = "later" // The bank will show it after the day of the check.
	markNone  = "none"

	fixUndone = "undone" // It did not happen.
	fixMoved  = "moved"  // It was in another account.

	maxOnlyHere = 50 // That the page lists, such as the one below.
	maxInBank   = 30
)

// movesIn is how an entry e changes an account, which is a piece of SQL.
func movesIn(account string) string {
	return `(CASE WHEN e.to_account_id = ` + account + ` THEN e.to_amount WHEN e.kind = 'in' THEN e.amount ELSE -e.amount END)`
}

// waitingIn is what moved here until the day of the check c, and the bank shows only later.
var waitingIn = `COALESCE((SELECT SUM(m.amount) FROM mod_finance.marks m JOIN mod_finance.entries e ON e.tenant_id = m.tenant_id AND e.id = m.entry_id
	WHERE m.tenant_id = c.tenant_id AND m.check_id = c.id AND c.account_id IN (e.account_id, e.to_account_id) AND e.paid_on BETWEEN a.opened_on AND c.day AND m.amount = ` + movesIn("c.account_id") + `), 0)::bigint`

func explains(tx sdk.Tx) bool { return sees(tx) && tx.Can(salaries) && tx.Can(write) }

// money is what the bank shows as one movement: an entry, or all those of one payment of an invoice.
type money struct {
	entry
	Moves  int64
	Marked string
}

// lastEqual is the day until which the account was the same as the bank before a check, and that check.
func (c check) lastEqual(ctx context.Context, tx sdk.Tx, a account) (day, id string, err error) {
	rows, err := tx.Query(ctx, selectChecks+` WHERE c.tenant_id = core.rls_tenant_id() AND c.account_id = $1 AND c.day < $2 ORDER BY c.day DESC, c.created_at DESC, c.id DESC LIMIT $3`, a.ID, c.Day, maxChecks)
	all, err := sdk.Collect(rows, err, scanCheck)
	for _, one := range all {
		if one.situation() == checksSame {
			if day = one.Day; one.Eve != nil { // More may have moved on that day.
				day = sdk.AddDays(day, -1)
			}

			return day, one.ID, err
		}
	}

	return sdk.AddDays(a.OpenedOn, -1), "", err
}

// onlyHere are the entries that no file of the bank has and nobody saw there, and those that somebody is waiting for.
func (c check) onlyHere(ctx context.Context, tx sdk.Tx, a account) (here, waits []money, err error) {
	from, before, err := c.lastEqual(ctx, tx, a)
	if err != nil {
		return nil, nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT * FROM (
			SELECT `+entryColumns+`, `+movesIn("$1::uuid")+` AS moves,
				COALESCE((SELECT CASE WHEN m.check_id IS NULL THEN 'seen' ELSE 'later' END FROM mod_finance.marks m
					WHERE m.tenant_id = e.tenant_id AND m.entry_id = e.id AND m.account_id = $1 AND (m.check_id IS NULL OR m.check_id = $2) AND m.amount = `+movesIn("$1::uuid")+` ORDER BY m.check_id NULLS FIRST LIMIT 1), '') AS marked
			FROM mod_finance.entries e
			WHERE e.tenant_id = core.rls_tenant_id() AND $1 IN (e.account_id, e.to_account_id) AND e.swap_id IS NULL AND e.paid_on BETWEEN $3::date AND $4::date
				AND (e.paid_on > $5::date OR EXISTS (SELECT 1 FROM mod_finance.marks m WHERE m.tenant_id = e.tenant_id AND m.entry_id = e.id AND m.check_id = NULLIF($6, '')::uuid))
				AND NOT EXISTS (SELECT 1 FROM mod_finance.statement_lines l WHERE l.tenant_id = e.tenant_id AND l.account_id = $1 AND (l.entry_id = e.id OR l.receipt_id = e.receipt_id))
			ORDER BY e.paid_on DESC, e.id DESC LIMIT 5000
		) found WHERE marked <> 'seen'`, a.ID, c.ID, a.OpenedOn, c.Day, from, before)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, m *money) error { return row.Scan(append(m.places(), &m.Moves, &m.Marked)...) })
	if err != nil {
		return nil, nil, err
	}
	at := map[string]int{}
	whole := []money{}
	for _, one := range all {
		key := cmp.Or(one.ReceiptID, one.RefundID, one.ID)
		if i, known := at[key]; known {
			whole[i].Moves += one.Moves
			if one.Amount > whole[i].Amount { // The work gives its name to the payment, and not a fee.
				one.Moves = whole[i].Moves
				whole[i] = one
			}

			continue
		}
		at[key] = len(whole)
		whole = append(whole, one)
	}
	for _, one := range whole {
		if one.Moves == 0 { // Such as what a client paid and the tax that they kept.
			continue
		}
		if one.Marked == markLater {
			waits = append(waits, one)
		} else {
			here = append(here, one)
		}
	}

	return here, waits, nil
}

// left is a line of the bank that somebody left out.
type left struct {
	ID, Statement string
	sdk.StatementLine
}

func (c check) onlyInBank(ctx context.Context, tx sdk.Tx, a account) ([]left, error) {
	from, _, err := c.lastEqual(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, statement_id::text, day::text, amount, text, bank_id FROM mod_finance.statement_lines
		WHERE tenant_id = core.rls_tenant_id() AND account_id = $1 AND how = 'left' AND day BETWEEN $2::date AND $3::date AND day > $4::date ORDER BY day DESC, id LIMIT $5`, a.ID, a.OpenedOn, c.Day, from, maxInBank)

	return sdk.Collect(rows, err, func(row sdk.Scanner, l *left) error {
		return row.Scan(&l.ID, &l.Statement, &l.Day, &l.Amount, &l.Text, &l.StatementLine.ID)
	})
}

// moved is an entry that changes the balance of a day that was already checked, with what it moved then and now.
type moved struct {
	entry
	Then, Now int64
	By, At    string // A membership, and the day.
	Amounts   int64  // The amount that it had, when that is all that changed, or 0.
}

// changedSince are the entries that somebody created or changed after a check. One that somebody deleted left nothing behind.
func (c check) changedSince(ctx context.Context, tx sdk.Tx, a account) ([]moved, error) {
	until := c.Day
	if c.Eve != nil {
		until = sdk.AddDays(c.Day, -1)
	}
	type step struct {
		entry
		action, from, by, at string
		born                 bool
	}
	rows, err := tx.Query(ctx, `
		SELECT `+entryColumns+`, COALESCE(x.action, ''), COALESCE(x.before, ''), COALESCE(x.actor_id::text, ''), (COALESCE(x.created_at, e.created_at))::date::text, e.created_at > c.created_at
		FROM mod_finance.checks c JOIN mod_finance.entries e ON e.tenant_id = c.tenant_id AND e.swap_id IS NULL
		LEFT JOIN mod_finance.activity x ON x.tenant_id = e.tenant_id AND x.entry_id = e.id AND x.created_at > c.created_at AND x.action IN ('created', 'amount', 'arrived', 'account', 'to', 'paid')
		WHERE c.tenant_id = core.rls_tenant_id() AND c.id = $1 AND (e.created_at > c.created_at AND $2 IN (e.account_id, e.to_account_id) AND e.paid_on <= $3::date
			OR x.id IS NOT NULL AND ($2 IN (e.account_id, e.to_account_id) OR x.action IN ('account', 'to') AND x.before = $2::text))
		ORDER BY e.id, x.id LIMIT 5000`, c.ID, a.ID, until)
	steps, err := sdk.Collect(rows, err, func(row sdk.Scanner, s *step) error {
		return row.Scan(append(s.places(), &s.action, &s.from, &s.by, &s.at, &s.born)...)
	})
	if err != nil {
		return nil, err
	}
	effect := func(e entry) int64 {
		switch {
		case e.Paid == "" || e.Paid < a.OpenedOn || e.Paid > until:
			return 0
		case e.ToAccountID == a.ID:
			return e.ToAmount
		case e.AccountID != a.ID:
			return 0
		case e.Kind == kindIn:
			return e.Amount
		}

		return -e.Amount
	}
	all := []moved{}
	for len(steps) > 0 {
		now := steps[0].entry
		end := slices.IndexFunc(steps, func(s step) bool { return s.ID != now.ID })
		if end < 0 {
			end = len(steps)
		}
		then, seen := now, map[string]bool{}
		one := moved{entry: now, Now: effect(now)}
		for _, s := range steps[:end] {
			one.By, one.At = cmp.Or(s.by, one.By), s.at
			if seen[s.action] { // The first change says what there was.
				continue
			}
			seen[s.action] = true
			number, _, _ := strings.Cut(s.from, " ")
			amount, _ := strconv.ParseInt(number, 10, 64) // amountText wrote it.
			switch s.action {
			case "amount":
				if then.Amount = amount; then.Kind == kindMove && then.ToCurrency == then.Currency {
					then.ToAmount = amount
				}
			case "arrived":
				then.ToAmount = amount
			case "account":
				then.AccountID = s.from
			case "to":
				then.ToAccountID = s.from
			case "paid":
				then.Paid = s.from
			}
		}
		if one.Then = effect(then); steps[0].born {
			one.Then = 0
		} else if len(seen) == 1 && seen["amount"] && now.Kind != kindMove {
			one.Amounts = then.Amount
		}
		if one.Then != one.Now {
			all = append(all, one)
		}
		steps = steps[end:]
	}
	slices.SortStableFunc(all, func(a, b moved) int { return cmp.Compare(b.Paid, a.Paid) })

	return all, nil
}

// explain adds to the page of an account why it is not the same as its bank, and what it still waits for.
func (a account) explain(ctx context.Context, tx sdk.Tx, record *sdk.Record, c check) error {
	if c.Day == "" || !explains(tx) || a.State != stateActive {
		return nil
	}
	here, waits, err := c.onlyHere(ctx, tx, a)
	if err != nil {
		return err
	}
	outlook, err := c.outlook(tx, a)
	if err != nil {
		return err
	}
	panels := []sdk.Panel{}
	switch c.situation() {
	case checksChanged:
		panels = append(panels, sdk.Panel{Kind: sdk.PanelOutlook, Label: "finance.account.explain", Outlook: outlook})
		panel, err := c.changedPanel(ctx, tx, a)
		if err != nil {
			return err
		}
		panels = append(panels, panel)
	case checksApart:
		lines, err := c.onlyInBank(ctx, tx, a)
		if err != nil {
			return err
		}
		look := sdk.Panel{Kind: sdk.PanelOutlook, Label: "finance.account.explain", Outlook: outlook}
		outlook.Notes = []sdk.Note{c.hint(tx, a, here, lines)}
		panels = append(panels, look)
		if len(lines) > 0 {
			panels = append(panels, inBankPanel(a, lines))
		}
		if len(here) > 0 {
			panels = append(panels, c.herePanel(tx, a, here))
		}
		if len(here) == 0 && len(lines) == 0 {
			panels = append(panels, sdk.Panel{Kind: sdk.PanelTable, Label: "finance.account.missing", Empty: "finance.account.missing_about", Table: &sdk.Grid{},
				Turns: []sdk.Turn{{Kind: entryKind, Label: "finance.account.missing_add", With: map[string]string{"account": a.ID}}}})
		}
	}
	if len(waits) > 0 {
		panels = append(panels, c.waitsPanel(a, waits))
	}
	record.Panels = append(panels, record.Panels...)

	return nil
}

// outlook is the sum that somebody checks, line by line.
func (c check) outlook(tx sdk.Tx, a account) (*sdk.Outlook, error) {
	cell := func(amount int64) *sdk.Cell {
		one := sdk.MoneyCell(amount, a.Currency)

		return &one
	}
	day, err := tx.Date(c.Day)
	if err != nil {
		return nil, err
	}
	bank, now := "finance.account.check_bank", c.apart()+c.Waits+c.Bank
	if a.Kind == "cash" {
		bank = "finance.account.count_bank"
	}
	look := &sdk.Outlook{Shifts: []sdk.Shift{{Label: "finance.account.check_here", About: day, To: cell(now)}, {Label: bank, About: day, To: cell(c.Bank)}}}
	if c.Waits != 0 {
		look.Shifts = append(look.Shifts, sdk.Shift{Label: "finance.account.waits_sum", To: cell(c.Waits)})
	}
	look.Shifts = append(look.Shifts, sdk.Shift{Label: "finance.account.check_gap", To: cell(max(c.apart(), -c.apart())), Strong: true})

	return look, nil
}

// hint says where to look first, by the amount alone.
func (c check) hint(tx sdk.Tx, a account, here []money, lines []left) sdk.Note {
	gap := c.apart()
	say := func(key string, values map[string]any) sdk.Note {
		return sdk.Note{Notice: sdk.Notice{Key: "finance.account.hint_" + key, Values: values}}
	}
	for _, line := range lines {
		if line.Amount == -gap {
			return say("bank", map[string]any{"name": line.Text, "amount": tx.Amount(max(gap, -gap), a.Currency)})
		}
	}
	for _, one := range here {
		if one.Moves == gap {
			return say("here", map[string]any{"name": one.Title, "amount": tx.Amount(max(gap, -gap), a.Currency)})
		}
	}
	for _, one := range here {
		if one.Moves*2 == gap {
			return say("sign", map[string]any{"name": one.Title, "amount": tx.Amount(max(gap, -gap), a.Currency)})
		}
	}
	for _, one := range here {
		if one.Moves == -gap {
			return say("twin", map[string]any{"name": one.Title, "amount": tx.Amount(max(gap, -gap), a.Currency)})
		}
	}
	if gap > 0 {
		return say("more", nil)
	}

	return say("less", nil)
}

func (c check) markTurn(entry, as, label string) sdk.Turn {
	return sdk.Turn{Ask: "mark", Kind: entryKind, ID: entry, With: map[string]string{"check": c.ID, "as": as}, Label: label, Now: true}
}

func (c check) herePanel(tx sdk.Tx, a account, here []money) sdk.Panel {
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "finance.account.only_here", Hint: "finance.account.only_here_help", Table: moneyGrid()}
	if len(here) > maxOnlyHere {
		here, panel.Hint = here[:maxOnlyHere], "finance.account.only_here_more"
	}
	for _, one := range here {
		line := one.line(a)
		line.Turns = []sdk.Turn{c.markTurn(one.ID, markSeen, "finance.account.mark_seen"), c.markTurn(one.ID, markLater, "finance.account.mark_later")}
		if a.Kind == "cash" { // Nobody waits for money that is in a drawer.
			line.Turns[0].Label, line.Turns = "finance.account.mark_counted", line.Turns[:1]
		}
		if one.fixable() {
			line.Turns = append(line.Turns, sdk.Turn{Ask: "fix", Kind: entryKind, ID: one.ID, With: map[string]string{"check": c.ID}, Label: "finance.account.fix"})
		} else {
			line.Turns = append(line.Turns, one.opens())
		}
		panel.Table.Rows = append(panel.Table.Rows, line)
	}

	return panel
}

func (e entry) opens() sdk.Turn {
	if e.InvoiceID != "" {
		return sdk.Turn{Kind: invoiceKind, ID: e.InvoiceID, Label: "finance.entry.open_invoice"}
	}

	return sdk.Turn{Kind: entryKind, ID: e.ID, Label: "finance.account.open_entry"}
}

func moneyGrid() *sdk.Grid {
	return &sdk.Grid{Columns: []sdk.Column{{Label: "finance.account.what"}, {Label: "finance.account.check_day"}, {Label: "finance.entry.amount"}}}
}

func (m money) line(a account) sdk.GridLine {
	return sdk.GridLine{Cells: []sdk.Cell{sdk.TextCell(m.Title), sdk.DateCell(m.Paid), sdk.MoneyCell(m.Moves, a.Currency)}}
}

func (c check) waitsPanel(a account, waits []money) sdk.Panel {
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "finance.account.waits", Hint: "finance.account.waits_help", Table: moneyGrid()}
	for _, one := range waits[:min(len(waits), maxOnlyHere)] {
		line := one.line(a)
		line.Turns = []sdk.Turn{c.markTurn(one.ID, markNone, "finance.account.mark_none")}
		panel.Table.Rows = append(panel.Table.Rows, line)
	}

	return panel
}

func inBankPanel(a account, lines []left) sdk.Panel {
	panel := sdk.Panel{Kind: sdk.PanelTable, Label: "finance.account.only_bank", Hint: "finance.account.only_bank_help", Table: moneyGrid(), Turns: []sdk.Turn{{Ask: "bring", Label: "finance.account.bring"}}}
	for _, line := range lines {
		panel.Table.Rows = append(panel.Table.Rows, sdk.GridLine{Cells: []sdk.Cell{sdk.TextCell(line.Text), sdk.DateCell(line.Day), sdk.MoneyCell(line.Amount, a.Currency)}})
	}

	return panel
}

func (c check) changedPanel(ctx context.Context, tx sdk.Tx, a account) (panel sdk.Panel, err error) {
	all, err := c.changedSince(ctx, tx, a)
	if err != nil {
		return panel, err
	}
	people := []string{}
	rest := c.apart()
	for _, one := range all {
		rest -= one.Now - one.Then
		if one.By != "" {
			people = append(people, one.By)
		}
	}
	names, err := tx.People(ctx, people...)
	if err != nil {
		return panel, err
	}
	panel = sdk.Panel{Kind: sdk.PanelTable, Label: "finance.account.changed", Hint: "finance.account.changed_help", Empty: "finance.account.changed_gone",
		Table: &sdk.Grid{Columns: []sdk.Column{{Label: "finance.account.what"}, {Label: "finance.account.changed_by"}, {Label: "finance.account.changed_then", Wide: true}, {Label: "finance.account.changed_now"}}},
		Turns: []sdk.Turn{{Ask: "accept", Label: "finance.account.accept"}}}
	if rest != 0 {
		panel.Hint = "finance.account.changed_rest"
	}
	for _, one := range all[:min(len(all), maxOnlyHere)] {
		day, err := tx.Date(one.At)
		if err != nil {
			return panel, err
		}
		by := day
		if person := names[one.By].Name; person != "" {
			by = person + ", " + day
		}
		line := sdk.GridLine{Cells: []sdk.Cell{sdk.TextCell(one.Title), sdk.TextCell(by), sdk.MoneyCell(one.Then, a.Currency), sdk.MoneyCell(one.Now, a.Currency)}}
		if one.Amounts > 0 && one.fixable() {
			line.Turns = []sdk.Turn{{Ask: "revert", Kind: entryKind, ID: one.ID, With: map[string]string{"check": c.ID}, Label: "finance.account.revert"}}
		}
		line.Turns = append(line.Turns, one.opens())
		panel.Table.Rows = append(panel.Table.Rows, line)
	}

	return panel, nil
}

// fixable is a payment that nothing else depends on. Another one changes on its own page, which says what it takes with it.
func (e entry) fixable() bool {
	return e.Kind != kindMove && e.Paid != "" && e.InvoiceID == "" && e.SwapID == "" && e.RefundID == "" && !e.isPurchase()
}

// checkOf is the last check of one of the accounts of an entry, which the page of that account shows.
func checkOf(ctx context.Context, tx sdk.Tx, e entry, id string) (a account, c check, err error) {
	for _, of := range []string{e.AccountID, e.ToAccountID} {
		if of == "" {
			continue
		}
		if a, err = findAccount(ctx, tx, of); err != nil {
			return a, c, err
		}
		all, err := lastChecks(ctx, tx, of)
		if err != nil {
			return a, c, err
		}
		if c = all[of]; c.Day != "" && (id == "" || c.ID == id) && a.takesStatements() && e.Paid <= c.Day {
			return a, c, nil
		}
	}

	return a, c, sdk.ErrNotFound
}

// explaining are the changes to an entry that start on the page of its account.
func explaining() []sdk.Ask {
	open := func(ctx context.Context, tx sdk.Tx, id, of string) (e entry, a account, c check, err error) {
		if !explains(tx) {
			return e, a, c, sdk.ErrNotFound
		}
		if e, err = find(ctx, tx, id); err != nil {
			return e, a, c, err
		}
		if e.Paid == "" || e.SwapID != "" {
			return e, a, c, sdk.ErrNotFound
		}
		a, c, err = checkOf(ctx, tx, e, of)

		return e, a, c, err
	}
	hidden := sdk.Field{Name: "check", Kind: sdk.FieldHidden}
	back := func(a account) *sdk.Goes { return &sdk.Goes{Kind: accountKind, ID: a.ID, Tab: tabChecks} }

	return []sdk.Ask{
		{
			Name: "mark", Permission: write,
			Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
				_, _, _, err := open(ctx, tx, id, "")

				return &sdk.AskForm{Fields: []sdk.Field{hidden, {Name: "as", Kind: sdk.FieldHidden, Options: []sdk.Option{{Value: markSeen}, {Value: markLater}, {Value: markNone}}, Value: []string{markSeen}}}}, err
			},
			Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
				e, a, c, err := open(ctx, tx, id, values.Get("check"))
				if err != nil {
					return nil, err
				}

				return back(a), c.mark(ctx, tx, a, e, values.Get("as"))
			},
		},
		{
			Name: "fix", Permission: write,
			Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
				e, _, _, err := open(ctx, tx, id, "")
				if err != nil {
					return nil, err
				}
				if !e.fixable() {
					return nil, sdk.ErrNotFound
				}
				day, err := tx.Date(e.Paid)
				if err != nil {
					return nil, err
				}
				others, err := accountsOf(ctx, tx)
				if err != nil {
					return nil, err
				}
				accounts := []sdk.Option{}
				for _, one := range others {
					if one.takesStatements() && one.ID != e.AccountID && one.Currency == e.Currency {
						accounts = append(accounts, sdk.Option{Value: one.ID, Text: one.Name})
					}
				}
				what := sdk.Field{Name: "what", Kind: sdk.FieldSelect, Label: "finance.account.fix_what", Required: true, Value: []string{fixUndone}, Options: []sdk.Option{{Value: fixUndone, Label: "finance.account.fix_undone"}}, Hint: "finance.account.fix_hint"}
				fields := []sdk.Field{hidden, what}
				if len(accounts) > 0 {
					fields[1].Options = append(fields[1].Options, sdk.Option{Value: fixMoved, Label: "finance.account.fix_moved"})
					fields = append(fields, sdk.Field{Name: "account", Kind: sdk.FieldSelect, Label: "finance.account.fix_account", Required: true, Options: accounts, Value: []string{accounts[0].Value}, When: "what", Is: []string{fixMoved}})
				}

				return &sdk.AskForm{About: []sdk.Notice{{Key: "finance.account.fix_about", Values: map[string]any{"name": e.Title, "amount": tx.Amount(e.Amount, e.Currency), "day": day}}}, Fields: fields}, nil
			},
			Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
				_, a, _, err := open(ctx, tx, id, values.Get("check"))
				if err != nil {
					return nil, err
				}
				before, err := lock(ctx, tx, id)
				if err != nil {
					return nil, err
				}
				if !before.fixable() {
					return nil, sdk.ErrNotFound
				}
				e := before
				if values.Get("what") == fixMoved {
					e.AccountID = values.Get("account")
				} else {
					e.Due, e.Paid = cmp.Or(e.Due, e.Paid), ""
				}

				return back(a), e.update(ctx, tx, before)
			},
		},
		{
			Name: "revert", Permission: write,
			Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
				_, a, c, err := open(ctx, tx, id, "")
				if err != nil {
					return nil, err
				}
				one, err := c.amountBefore(ctx, tx, a, id)
				if err != nil {
					return nil, err
				}

				return &sdk.AskForm{About: []sdk.Notice{{Key: "finance.account.revert_about", Values: map[string]any{"name": one.Title, "from": tx.Amount(one.Amount, one.Currency), "to": tx.Amount(one.Amounts, one.Currency)}}}, Fields: []sdk.Field{hidden}}, nil
			},
			Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
				_, a, c, err := open(ctx, tx, id, values.Get("check"))
				if err != nil {
					return nil, err
				}
				before, err := lock(ctx, tx, id)
				if err != nil {
					return nil, err
				}
				one, err := c.amountBefore(ctx, tx, a, id)
				if err != nil {
					return nil, err
				}
				e := before
				e.Amount = one.Amounts

				return back(a), e.update(ctx, tx, before)
			},
		},
	}
}

func (c check) amountBefore(ctx context.Context, tx sdk.Tx, a account, id string) (moved, error) {
	all, err := c.changedSince(ctx, tx, a)
	if err != nil {
		return moved{}, err
	}
	at := slices.IndexFunc(all, func(one moved) bool { return one.ID == id && one.Amounts > 0 && one.fixable() })
	if at < 0 || c.situation() != checksChanged {
		return moved{}, sdk.ErrNotFound
	}

	return all[at], nil
}

// mark keeps what somebody said of an entry, with those of the same payment.
func (c check) mark(ctx context.Context, tx sdk.Tx, a account, e entry, as string) error {
	rows, err := tx.Query(ctx, `SELECT e.id::text FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND $4 IN (e.account_id, e.to_account_id) AND (e.id = $1 OR e.receipt_id = NULLIF($2, '')::uuid OR e.refund_id = NULLIF($3, '')::uuid) ORDER BY e.id FOR UPDATE`, e.ID, e.ReceiptID, e.RefundID, a.ID)
	ids, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_finance.marks WHERE tenant_id = core.rls_tenant_id() AND account_id = $1 AND entry_id = ANY($2::uuid[]) AND (check_id IS NULL OR check_id = $3)`, a.ID, ids, c.ID); err != nil || as == markNone {
		return err
	}
	of := ""
	if as == markLater {
		of = c.ID
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO mod_finance.marks (id, tenant_id, account_id, entry_id, check_id, amount, created_by)
		SELECT gen_random_uuid(), e.tenant_id, $1, e.id, NULLIF($3, '')::uuid, `+movesIn("$1::uuid")+`, $4 FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.id = ANY($2::uuid[])`,
		a.ID, ids, of, tx.Person().UserID)

	return err
}

// accepting says that what somebody changed is right, so that the account looks for the difference somewhere else.
func accepting() sdk.Ask {
	open := func(ctx context.Context, tx sdk.Tx, id string) (check, error) {
		if !explains(tx) {
			return check{}, sdk.ErrNotFound
		}
		a, err := findAccount(ctx, tx, id)
		if err != nil {
			return check{}, err
		}
		all, err := lastChecks(ctx, tx, id)
		if err != nil {
			return check{}, err
		}
		if all[id].Day == "" || all[id].situation() != checksChanged || !a.takesStatements() {
			return check{}, sdk.ErrNotFound
		}

		return all[id], nil
	}

	return sdk.Ask{
		Name: "accept", Permission: write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			_, err := open(ctx, tx, id)

			return &sdk.AskForm{About: []sdk.Notice{{Key: "finance.account.accept_about"}}, Fields: []sdk.Field{}}, err
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (*sdk.Goes, error) {
			c, err := open(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			here, eve := c.Now, c.Eve
			if eve != nil {
				here, eve = c.Here+c.EveNow-*c.Eve, &c.EveNow
			}
			_, err = tx.Exec(ctx, `UPDATE mod_finance.checks SET here = $2, eve = $3 WHERE id = $1`, c.ID, here, eve)

			return &sdk.Goes{ID: id, Tab: tabChecks}, err
		},
	}
}

// bringing says what a movement was that a statement brought and somebody left out.
func bringing() sdk.Ask {
	open := func(ctx context.Context, tx sdk.Tx, id string) (*comparison, []left, error) {
		if !explains(tx) {
			return nil, nil, sdk.ErrNotFound
		}
		a, err := findAccount(ctx, tx, id)
		if err != nil {
			return nil, nil, err
		}
		all, err := lastChecks(ctx, tx, id)
		if err != nil {
			return nil, nil, err
		}
		if all[id].Day == "" || !a.takesStatements() {
			return nil, nil, sdk.ErrNotFound
		}
		lines, err := all[id].onlyInBank(ctx, tx, a)
		if err != nil {
			return nil, nil, err
		}
		if len(lines) == 0 {
			return nil, nil, sdk.ErrNotFound
		}
		file, ids := sdk.StatementFile{Account: id}, []string{}
		for _, line := range lines {
			file.Lines, ids = append(file.Lines, line.StatementLine), append(ids, line.ID)
		}
		c, err := compare(ctx, tx, file, ids...)

		return c, lines, err
	}
	answer := func(at int) string { return "answer_" + strconv.Itoa(at) }

	return sdk.Ask{
		Name: "bring", Permission: write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			c, lines, err := open(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			which := sdk.Field{Name: "line", Kind: sdk.FieldSelect, Label: "finance.account.bring_line", Required: true, Value: []string{lines[0].ID}}
			fields := []sdk.Field{which}
			for i, line := range lines {
				day, err := tx.Date(line.Day)
				if err != nil {
					return nil, err
				}
				fields[0].Options = append(fields[0].Options, sdk.Option{Value: line.ID, Text: strings.TrimSpace(line.Text + ", " + day + ", " + tx.Amount(line.Amount, c.account.Currency))})
				fields = append(fields, sdk.Field{
					Name: answer(i), Kind: sdk.FieldSelect, Label: "finance.account.bring_what", Required: true, When: "line", Is: []string{line.ID},
					Options: slices.Concat(c.lines[i].Options, c.options(line.Amount)),
				})
			}

			return &sdk.AskForm{About: []sdk.Notice{{Key: "finance.account.bring_about"}}, Fields: fields}, nil
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
			if err := lockCategories(ctx, tx, false); err != nil {
				return nil, err
			}
			if err := lockStatements(ctx, tx, id); err != nil {
				return nil, err
			}
			c, lines, err := open(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			at := slices.IndexFunc(lines, func(line left) bool { return line.ID == values.Get("line") })
			if at < 0 {
				return nil, &sdk.FieldError{Field: "line", Key: "finance.errors.statement_changed"}
			}
			err = c.take(ctx, lines[at].Statement, at, values.Get(answer(at)), false)
			if errors.Is(err, sdk.ErrNotFound) || errors.Is(err, errPaidNow) {
				return nil, &sdk.FieldError{Field: answer(at), Key: "finance.errors.statement_changed"}
			}

			return &sdk.Goes{ID: id, Tab: tabChecks}, err
		},
	}
}
