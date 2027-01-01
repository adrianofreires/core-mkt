package finance

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Closing a month (EM-145). What counts for its result never changes until somebody opens it again, with a reason. The trigger
// count_closed of the database adds up what each transaction moves in such a month, and [keeping] says it in words. What happens
// later with something of a closed month counts in the first open one, and never in silence.

const (
	closeMonths = "finance.close"

	viewClose = "close"
	// mostUsual is how many expenses that did not come the page names.
	mostUsual = 5

	countThen  = "next"
	openItAnew = "reopen"
)

// shutMonths are the closed ones, by their first day.
type shutMonths map[string]bool

func closedOf(ctx context.Context, tx sdk.Tx) (shutMonths, error) {
	rows, err := tx.Query(ctx, `SELECT month::text FROM mod_finance.closings WHERE tenant_id = core.rls_tenant_id() AND reopened_at IS NULL`)
	all, err := sdk.Collect(rows, err, scanID)
	shut := shutMonths{}
	for _, month := range all {
		shut[month] = true
	}

	return shut, err
}

// open is the first month from one on that is not closed. Nobody closes a month before it ends, so there always is one.
func (s shutMonths) open(month string) string {
	for s[month] {
		month = sdk.AddMonths(month, 1, 0)
	}

	return month
}

// leaves takes the closed months out of a choice, except for the one that a record already has.
func (s shutMonths) leaves(options []sdk.Option, now string) []sdk.Option {
	return slices.DeleteFunc(options, func(one sdk.Option) bool { return s[one.Value] && one.Value != now })
}

// elsewhere makes an entry that nobody is there to ask about count in an open month, and keeps the one of its work.
func (e *entry) elsewhere(ctx context.Context, tx sdk.Tx) error {
	shut, err := closedOf(ctx, tx)
	if err != nil || !shut[e.Belongs] || e.Kind == kindMove {
		return err
	}
	set, err := categoriesOf(ctx, tx)
	if err != nil || set.ofOthers(e.CategoryID) {
		return err
	}
	e.Meant, e.Belongs = e.Belongs, shut.open(e.Belongs)

	return nil
}

// begins fills the form of a new entry with what the page of a month knows: the month of the work, or the entry that came in the
// months before and not in this one.
func (s shutMonths) begins(ctx context.Context, tx sdk.Tx, e entry, with map[string]string, today string) (entry, error) {
	if like := with["like"]; sdk.IsID(like) {
		last, err := find(ctx, tx, like)
		if errors.Is(err, sdk.ErrNotFound) {
			return e, nil
		}
		if err != nil {
			return e, err
		}
		if last.Kind != kindMove && last.InvoiceID == "" && !last.isBill() && last.SwapID == "" {
			e.Kind, e.Title, e.Supplier, e.CategoryID, e.ClientID, e.Amount, e.AreaID = last.Kind, last.Title, last.Supplier, last.CategoryID, last.ClientID, last.Amount, last.AreaID
			e.AccountID = cmp.Or(e.AccountID, last.AccountID)
		}
	}
	if s[with["meant"]] { // The form says it again each time that the person changes the account.
		e.Meant = with["meant"]
	}
	month := with["month"]
	if !isMonth(month) {
		return e, nil
	}
	if s[month] {
		e.Meant, month = month, s.open(month)
	}
	e.Belongs = month

	return e, nil
}

func isMonth(day string) bool {
	date, err := time.Parse(time.DateOnly, day)

	return err == nil && date.Day() == 1
}

func closedError(tx sdk.Tx, month string) error {
	return &sdk.FieldError{Field: "form", Key: "finance.errors.month_closed", Values: map[string]any{"month": monthName(tx, month)}}
}

// unmoved refuses a change that moved the result of a closed month.
func unmoved(ctx context.Context, tx sdk.Tx) error {
	var month string
	err := tx.QueryRow(ctx, `
		SELECT c.month::text FROM mod_finance.closing_moves m JOIN mod_finance.closings c ON c.tenant_id = m.tenant_id AND c.id = m.closing_id
		WHERE m.tenant_id = core.rls_tenant_id() AND m.amount <> 0 ORDER BY c.month LIMIT 1`).Scan(&month)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	return closedError(tx, month)
}

// keeping makes every change of these resources say why it cannot touch a closed month, instead of failing in the database.
func keeping(all []sdk.Resource) []sdk.Resource {
	for n := range all {
		r := &all[n]
		if save := r.Save; save != nil {
			r.Save = func(ctx context.Context, tx sdk.Tx, target sdk.Target, values sdk.Values) (string, error) {
				id, err := save(ctx, tx, target, values)
				if err != nil {
					return id, err
				}

				return id, unmoved(ctx, tx)
			}
		}
		if r.Delete != nil {
			run := r.Delete.Run
			r.Delete.Run = func(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
				if title, code, err = run(ctx, tx, id); err != nil {
					return title, code, err
				}

				return title, code, unmoved(ctx, tx)
			}
		}
		for i := range r.Actions {
			run := r.Actions[i].Run
			r.Actions[i].Run = func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
				if err := run(ctx, tx, id, values); err != nil {
					return err
				}

				return unmoved(ctx, tx)
			}
		}
		for i := range r.Asks {
			if run := r.Asks[i].Run; run != nil {
				r.Asks[i].Run = func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
					goes, err := run(ctx, tx, id, values)
					if err != nil {
						return nil, err
					}

					return goes, unmoved(ctx, tx)
				}
			}
		}
		for i := range r.Bulk {
			each := r.Bulk[i].Each
			r.Bulk[i].Each = func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (string, error) {
				title, err := each(ctx, tx, id, values)
				if err != nil {
					return title, err
				}

				return title, unmoved(ctx, tx)
			}
		}
		if r.Ready != nil {
			save := r.Ready.Save
			r.Ready.Save = func(ctx context.Context, tx sdk.Tx, month string, answers []sdk.ReadyAnswer) error {
				if err := save(ctx, tx, month, answers); err != nil {
					return err
				}

				return unmoved(ctx, tx)
			}
		}
		if r.Statement != nil {
			save, undo := r.Statement.Save, r.Statement.Undo
			r.Statement.Save = func(ctx context.Context, tx sdk.Tx, id string, file sdk.StatementFile, answers map[int]string) ([]sdk.Notice, error) {
				did, err := save(ctx, tx, id, file, answers)
				if err != nil {
					return did, err
				}

				return did, unmoved(ctx, tx)
			}
			r.Statement.Undo = func(ctx context.Context, tx sdk.Tx, id string) ([]sdk.Left, error) {
				left, err := undo(ctx, tx, id)
				if err != nil {
					return left, err
				}

				return left, unmoved(ctx, tx)
			}
		}
	}

	return all
}

// closure is a time that somebody closed a month.
type closure struct {
	ID, Month, By, At string
	Pending           int
	OpenedBy          string
	OpenedAt, Reason  string
	worth             map[string]int64 // The result of each currency on that day.
}

func (c closure) isOpen() bool { return c.OpenedAt != "" }

// closingsOf reads those of a month, or of all of them, the last one first.
func closingsOf(ctx context.Context, tx sdk.Tx, month string) ([]closure, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, month::text, closed_by::text, to_char(closed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), pending, COALESCE(reopened_by::text, ''),
			COALESCE(to_char(reopened_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), ''), COALESCE(reason, '')
		FROM mod_finance.closings WHERE tenant_id = core.rls_tenant_id() AND ($1 = '' OR month = NULLIF($1, '')::date) ORDER BY month DESC, id DESC`, month)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *closure) error {
		return row.Scan(&c.ID, &c.Month, &c.By, &c.At, &c.Pending, &c.OpenedBy, &c.OpenedAt, &c.Reason)
	})
	if err != nil || len(all) == 0 {
		return all, err
	}
	type worth struct {
		of, currency string
		amount       int64
	}
	rows, err = tx.Query(ctx, `SELECT closing_id::text, currency, amount FROM mod_finance.closing_results WHERE tenant_id = core.rls_tenant_id()`)
	sums, err := sdk.Collect(rows, err, func(row sdk.Scanner, w *worth) error { return row.Scan(&w.of, &w.currency, &w.amount) })
	by := map[string]map[string]int64{}
	for _, one := range sums {
		if by[one.of] == nil {
			by[one.of] = map[string]int64{}
		}
		by[one.of][one.currency] = one.amount
	}
	for n := range all {
		all[n].worth = by[all[n].ID]
	}

	return all, err
}

// resultsIn is what a month left in each currency that has something in it.
func resultsIn(ctx context.Context, tx sdk.Tx, month string) (all []sdk.Money, err error) {
	for at, currencies := 0, []string{""}; at < len(currencies); at++ {
		l, report, _, err := openLedger(ctx, tx, sdk.SumsQuery{Currency: currencies[at]}, false)
		if err != nil || l == nil {
			return nil, err
		}
		currencies = report.Currencies
		if err := l.read(ctx, []string{month}); err != nil {
			return nil, err
		}
		if l.hasPart(inResult...) {
			all = append(all, sdk.Money{AmountMinor: l.gained(l.months), Currency: l.currency})
		}
	}

	return all, nil
}

// toCheck are the points to look at before somebody closes a month. None of them stops anybody.
func toCheck(ctx context.Context, tx sdk.Tx, month string) (steps []sdk.Check, err error) {
	set, err := categoriesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, step := range []func(context.Context, sdk.Tx, categorySet, string) ([]sdk.Check, error){accountsChecked, usualCame, receiptsCame, billsMade} {
		some, err := step(ctx, tx, set, month)
		if err != nil {
			return nil, err
		}
		steps = append(steps, some...)
	}

	return steps, nil
}

func pendingOf(steps []sdk.Check) (count int) {
	for _, one := range steps {
		if !one.Done {
			count++
		}
	}

	return count
}

func point(key string, values map[string]any, done bool) sdk.Check {
	one := sdk.Check{Text: sdk.Notice{Key: "finance.close." + key, Values: values}, Done: done}
	if !done {
		one.About = &sdk.Notice{Key: "finance.close." + key + "_about", Values: values}
	}

	return one
}

// accountsChecked says which accounts are not the same as their bank until the end of the month.
func accountsChecked(ctx context.Context, tx sdk.Tx, _ categorySet, month string) (steps []sdk.Check, err error) {
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	end := lastDay(month)
	accounts = slices.DeleteFunc(accounts, func(a account) bool { return !a.takesStatements() || a.OpenedOn > end })
	last, err := lastChecks(ctx, tx, accounts.ids()...)
	if err != nil || len(accounts) == 0 {
		return nil, err
	}
	for _, a := range accounts {
		c := last[a.ID]
		values := map[string]any{"account": a.Name, "month": monthName(tx, month)}
		switch {
		case c.Day < end:
			one := point("account", values, false)
			if tx.Can(write) {
				one.Turns = []sdk.Turn{{Kind: accountKind, ID: a.ID, Ask: "check", With: map[string]string{"day": end}, Label: "finance.close.check"}}
			}
			steps = append(steps, one)
		case c.situation() != checksSame:
			one := point("apart", values, false)
			one.Turns = []sdk.Turn{{Kind: accountKind, ID: a.ID, Tab: tabChecks, Label: "finance.close.see_apart"}}
			steps = append(steps, one)
		}
	}
	if len(steps) == 0 {
		steps = []sdk.Check{point("accounts_done", map[string]any{"count": len(accounts)}, true)}
	}

	return steps, nil
}

// usualCame looks for the expenses of the two months before that did not come in this one. Who may not see those of the team
// hears nothing of them.
func usualCame(ctx context.Context, tx sdk.Tx, set categorySet, month string) (steps []sdk.Check, err error) {
	parts := []string{partFixed, partTax}
	if tx.Can(salaries) {
		parts = append(parts, partTeam)
	}
	ids := []string{}
	for _, c := range set {
		if slices.Contains(parts, c.part) {
			ids = append(ids, c.id)
		}
	}
	one, two := sdk.AddMonths(month, -1, 0), sdk.AddMonths(month, -2, 0)
	type usual struct{ id, title string }
	rows, err := tx.Query(ctx, `
		WITH known AS (
			SELECT e.id, COALESCE(NULLIF(e.supplier, ''), e.title) AS title, LOWER(COALESCE(NULLIF(e.supplier, ''), e.title)) || ' ' || e.category_id || ' ' || e.currency AS name, COALESCE(e.meant_on, e.belongs_on) AS month, e.amount
			FROM mod_finance.entries e
			WHERE e.tenant_id = core.rls_tenant_id() AND e.kind = 'out' AND e.invoice_id IS NULL AND e.swap_id IS NULL AND e.rest_of IS NULL AND e.split_id IS NULL AND COALESCE(e.parts, 1) = 1
				AND e.category_id = ANY($1::text[]) AND COALESCE(e.meant_on, e.belongs_on) IN ($2::date, $3::date, $4::date))
		SELECT id, title FROM (
			SELECT DISTINCT ON (k.name) k.id::text, k.title, k.amount FROM known k
			WHERE k.month = $3 AND EXISTS (SELECT 1 FROM known o WHERE o.name = k.name AND o.month = $4) AND NOT EXISTS (SELECT 1 FROM known o WHERE o.name = k.name AND o.month = $2)
			ORDER BY k.name, k.amount DESC) missing
		ORDER BY amount DESC, title LIMIT $5`, ids, month, one, two, mostUsual)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, u *usual) error { return row.Scan(&u.id, &u.title) })
	if err != nil {
		return nil, err
	}
	for _, missing := range all {
		step := point("usual", map[string]any{"title": missing.title, "month": monthName(tx, month), "one": monthName(tx, two), "two": monthName(tx, one)}, false)
		if tx.Can(write) {
			step.Turns = []sdk.Turn{{Kind: entryKind, With: map[string]string{"month": month, "like": missing.id}, Label: "finance.close.add"}}
		}
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		steps = []sdk.Check{point("usual_done", nil, true)}
	}

	return steps, nil
}

func receiptsCame(ctx context.Context, tx sdk.Tx, set categorySet, month string) ([]sdk.Check, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	where := hiding(tx, set)
	where.And(lacksReceipt, set.withoutReceipts(), today)
	where.And(`e.belongs_on = ?::date`, month)
	var count int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*)::int FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`+where.String(), where.Args...).Scan(&count); err != nil {
		return nil, err
	}
	one := point("receipts", map[string]any{"count": count}, count == 0)
	if count > 0 {
		one.Go = &sdk.Go{Label: sdk.Notice{Key: "finance.close.see_receipts"}, List: payables, Query: map[string][]string{"tab": {tabNoReceipt}, "belongs": {month + ".." + lastDay(month)}}}
	}

	return []sdk.Check{one}, nil
}

func billsMade(ctx context.Context, tx sdk.Tx, _ categorySet, month string) ([]sdk.Check, error) {
	if tx.Bills(contractKey) == nil { // There are no contracts, or the person does not see what they are worth.
		return nil, nil
	}
	waiting, _, err := billsOf(ctx, tx, month)
	if err != nil {
		return nil, err
	}
	one := point("bills", map[string]any{"count": len(waiting), "month": monthName(tx, month)}, len(waiting) == 0)
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	if !one.Done && month >= sdk.AddMonths(monthOf(today), -3, 0) { // The page of the charges goes back no further.
		one.Go = &sdk.Go{Label: sdk.Notice{Key: "finance.close.see_bills"}, Kind: invoiceKind, List: "ready", Query: map[string][]string{"month": {month}}}
	}

	return []sdk.Check{one}, nil
}

// closePage is where somebody closes a month, and opens it again.
func closePage(ctx context.Context, tx sdk.Tx, q sdk.SumsQuery) (*sdk.Report, error) {
	l, report, _, err := openLedger(ctx, tx, q, false)
	if err != nil {
		return nil, err
	}
	report.Title, report.About = sdk.Notice{Key: "finance.close.title"}, &sdk.Notice{Key: "finance.close.about"}
	if l == nil {
		return report, nil
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	past, err := closingsOf(ctx, tx, "")
	if err != nil {
		return nil, err
	}
	now := monthOf(l.today)
	first, err := l.firstOfAll(ctx)
	if err != nil {
		return nil, err
	}
	over := monthsOf(max(first, sdk.AddMonths(now, -monthsBack, 0)), sdk.AddMonths(now, -1, 0))
	slices.Reverse(over)
	if len(over) == 0 {
		report.Blocks = []sdk.ReportBlock{{Says: []sdk.Say{{Text: sdk.Notice{Key: "finance.close.none_over", Values: map[string]any{"month": monthName(tx, now)}}}}}}

		return report, nil
	}
	month := over[0] // The last one still open, as almost always.
	for _, one := range over {
		if !shut[one] {
			month = one

			break
		}
	}
	choice := sdk.SumsChoice{Name: "month", Label: "finance.sums.month", Value: month[:7]}
	for _, one := range over {
		choice.Options = append(choice.Options, sdk.Option{Value: one[:7], Text: monthName(tx, one)})
		if q.Values["month"] == one[:7] {
			month, choice.Value = one, one[:7]
		}
	}
	report.Choices = []sdk.SumsChoice{choice}
	if err := l.read(ctx, []string{month}); err != nil {
		return nil, err
	}
	gained, name := l.gained(l.months), monthName(tx, month)
	state := sdk.Notice{Key: "finance.close.is_open"}
	if shut[month] {
		state.Key = "finance.close.is_closed"
	}
	worth := max(gained, -gained)
	top := sdk.ReportBlock{Measures: []sdk.Measure{{Label: "finance.close.result_" + resultKey(gained), Amount: &worth, About: state}}}
	if shut[month] {
		top.Title = &sdk.Notice{Key: "finance.close.closed_title", Values: map[string]any{"month": name}}
		top.Lines = []sdk.Notice{{Key: "finance.close.closed_about", Values: map[string]any{"month": name}}}
		if tx.Can(closeMonths) {
			top.Turns = []sdk.Turn{{Ask: "reopen", ID: month, Label: "finance.close.reopen"}}
			if tx.Can(write) {
				top.Turns = append([]sdk.Turn{{Ask: "late", ID: month, Label: "finance.close.late"}}, top.Turns...)
			}
		}
		report.Blocks = []sdk.ReportBlock{top}
	} else {
		steps, err := toCheck(ctx, tx, month)
		if err != nil {
			return nil, err
		}
		look := sdk.ReportBlock{Title: &sdk.Notice{Key: "finance.close.look", Values: map[string]any{"month": name}}, Steps: steps}
		pending := pendingOf(steps)
		look.Lines = []sdk.Notice{{Key: "finance.close.pending", Values: map[string]any{"count": pending}}}
		if tx.Can(closeMonths) {
			look.Act = &sdk.Turn{Ask: "close", ID: month, Label: "finance.close.act"}
		} else {
			look.Lines = append(look.Lines, sdk.Notice{Key: "finance.close.who"})
		}
		report.Blocks = []sdk.ReportBlock{top, look}
	}
	story, table, err := l.pastOf(ctx, past, month)
	if err != nil {
		return nil, err
	}
	if len(story) > 0 {
		report.Blocks = append(report.Blocks, sdk.ReportBlock{Title: &sdk.Notice{Key: "finance.close.story", Values: map[string]any{"month": name}}, Lines: story})
	}
	if table != nil {
		report.Blocks = append(report.Blocks, sdk.ReportBlock{Table: table})
	}

	return report, nil
}

// firstOfAll is the first month with an entry in any currency, because a month closes for all of them.
func (l *ledger) firstOfAll(ctx context.Context) (first string, err error) {
	err = l.tx.QueryRow(ctx, `SELECT LEAST(COALESCE(DATE_TRUNC('month', MIN(e.belongs_on))::date, $1::date), $1::date)::text FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id()`, monthOf(l.today)).Scan(&first)

	return first, err
}

// pastOf tells what happened to a month, and lists the closed ones, in the currency of the page.
func (l *ledger) pastOf(ctx context.Context, past []closure, month string) (story []sdk.Notice, table *sdk.ReportTable, err error) {
	people, moments := []string{}, []string{}
	for _, one := range past {
		people, moments = append(people, one.By), append(moments, one.At)
		if one.isOpen() {
			people, moments = append(people, one.OpenedBy), append(moments, one.OpenedAt)
		}
	}
	if len(past) == 0 {
		return nil, nil, nil
	}
	names, err := l.tx.People(ctx, people...)
	if err != nil {
		return nil, nil, err
	}
	when, err := l.tx.Moments(ctx, moments...)
	if err != nil {
		return nil, nil, err
	}
	at := map[string]string{}
	for n, moment := range moments {
		at[moment] = when[n]
	}
	table = &sdk.ReportTable{Label: sdk.Notice{Key: "finance.close.closed_months"}, Columns: []sdk.ReportColumn{{Label: &sdk.Notice{Key: "finance.close.column_result"}}, {Label: &sdk.Notice{Key: "finance.close.column_by"}, Words: true}}}
	for _, one := range past {
		amount := one.worth[l.currency]
		if one.Month == month {
			if one.isOpen() {
				story = append(story, sdk.Notice{Key: "finance.close.was_reopened", Values: map[string]any{"person": names[one.OpenedBy].Name, "at": at[one.OpenedAt], "reason": one.Reason}})
			}
			story = append(story, sdk.Notice{Key: "finance.close.was_closed_" + resultKey(amount), Values: map[string]any{"person": names[one.By].Name, "at": at[one.At], "amount": l.money(max(amount, -amount)), "count": one.Pending}})
		}
		if one.isOpen() {
			continue
		}
		cell := sdk.ReportCell{Amount: &amount}
		if amount < 0 {
			cell.Tone = sdk.ToneDanger
		}
		table.Rows = append(table.Rows, sdk.ReportRow{Text: monthName(l.tx, one.Month), Cells: []sdk.ReportCell{cell, {Texts: []sdk.Notice{{Key: "finance.close.by", Values: map[string]any{"person": names[one.By].Name, "at": at[one.At]}}}}}})
	}
	if len(table.Rows) == 0 {
		table = nil
	}

	return story, table, nil
}

// closable reads a month that somebody asks about. Only one that is over, and as open or closed as the question wants.
func closable(ctx context.Context, tx sdk.Tx, month string, closed bool) error {
	if !sees(tx) || !isMonth(month) {
		return sdk.ErrNotFound
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return err
	}
	if month >= monthOf(today) || shut[month] != closed {
		return sdk.ErrNotFound
	}

	return nil
}

func closingAsks() []sdk.Ask { return []sdk.Ask{closeAsk(), reopenAsk(), lateAsk()} }

func closeAsk() sdk.Ask {
	return sdk.Ask{
		Name: "close", Permission: closeMonths,
		Form: func(ctx context.Context, tx sdk.Tx, month string) (*sdk.AskForm, error) {
			if err := closable(ctx, tx, month, false); err != nil {
				return nil, err
			}
			form := &sdk.AskForm{Fields: []sdk.Field{}}
			worth, err := resultsIn(ctx, tx, month)
			if err != nil {
				return nil, err
			}
			for _, one := range worth {
				form.About = append(form.About, sdk.Notice{Key: "finance.close.with_" + resultKey(one.AmountMinor), Values: map[string]any{"month": monthName(tx, month), "amount": tx.Amount(max(one.AmountMinor, -one.AmountMinor), one.Currency)}})
			}
			steps, err := toCheck(ctx, tx, month)
			if err != nil {
				return nil, err
			}
			if pending := pendingOf(steps); pending > 0 {
				form.About = append(form.About, sdk.Notice{Key: "finance.close.still", Values: map[string]any{"count": pending}})
				for _, one := range steps {
					if !one.Done {
						form.About = append(form.About, one.Text)
					}
				}
			}
			form.About = append(form.About, sdk.Notice{Key: "finance.close.then"})

			return form, nil
		},
		Run: func(ctx context.Context, tx sdk.Tx, month string, _ sdk.Values) (*sdk.Goes, error) {
			// Whoever writes an entry holds it with others, so that no amount enters between the sum and the closing.
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mod_finance.closings:' || core.rls_tenant_id()::text, 0))`); err != nil {
				return nil, err
			}
			if err := closable(ctx, tx, month, false); err != nil {
				return nil, err
			}
			set, err := categoriesOf(ctx, tx)
			if err != nil {
				return nil, err
			}
			outside := []string{}
			for _, c := range set {
				if c.part == partOutside {
					outside = append(outside, c.id)
				}
			}
			worth, err := resultsIn(ctx, tx, month)
			if err != nil {
				return nil, err
			}
			steps, err := toCheck(ctx, tx, month)
			if err != nil {
				return nil, err
			}
			id, who := sdk.NewID(), tx.Person()
			if _, err := tx.Exec(ctx, `INSERT INTO mod_finance.closings (id, tenant_id, month, outside, pending, closed_by) VALUES ($1, $2, $3, $4, $5, $6)`, id, who.TenantID, month, outside, pendingOf(steps), who.MembershipID); err != nil {
				return nil, err
			}
			for _, one := range worth {
				if _, err := tx.Exec(ctx, `INSERT INTO mod_finance.closing_results (tenant_id, closing_id, currency, amount) VALUES ($1, $2, $3, $4)`, who.TenantID, id, one.Currency, one.AmountMinor); err != nil {
					return nil, err
				}
			}
			tx.Say("finance.entry.ask_close_done", map[string]any{"month": monthName(tx, month)})

			return nil, nil
		},
	}
}

func reasonField() sdk.Field {
	return sdk.Field{Name: "reason", Kind: sdk.FieldTextArea, Label: "finance.close.reason", Hint: "finance.close.reason_help", Required: true, Max: 500}
}

func reopen(ctx context.Context, tx sdk.Tx, month, reason string) error {
	if err := closable(ctx, tx, month, true); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return &sdk.FieldError{Field: "reason", Key: "finance.errors.reason"}
	}
	count, err := tx.Exec(ctx, `
		UPDATE mod_finance.closings SET reopened_at = NOW(), reopened_by = $2, reason = $3
		WHERE tenant_id = core.rls_tenant_id() AND month = $1 AND reopened_at IS NULL`, month, tx.Person().MembershipID, strings.TrimSpace(reason))
	if err == nil && count == 0 {
		err = sdk.ErrNotFound
	}

	return err
}

func reopenAsk() sdk.Ask {
	return sdk.Ask{
		Name: "reopen", Permission: closeMonths,
		Form: func(ctx context.Context, tx sdk.Tx, month string) (*sdk.AskForm, error) {
			return &sdk.AskForm{About: []sdk.Notice{{Key: "finance.close.reopen_about", Values: map[string]any{"month": monthName(tx, month)}}}, Fields: []sdk.Field{reasonField()}}, closable(ctx, tx, month, true)
		},
		Run: func(ctx context.Context, tx sdk.Tx, month string, values sdk.Values) (*sdk.Goes, error) {
			tx.Say("finance.entry.ask_reopen_done", map[string]any{"month": monthName(tx, month)})

			return nil, reopen(ctx, tx, month, values.Get("reason"))
		},
	}
}

// lateAsk is for an expense of a closed month that arrives after it. It opens the form of the expense with what somebody chose.
func lateAsk() sdk.Ask {
	return sdk.Ask{
		Name: "late", Permission: closeMonths,
		Form: func(ctx context.Context, tx sdk.Tx, month string) (*sdk.AskForm, error) {
			if err := closable(ctx, tx, month, true); err != nil {
				return nil, err
			}
			shut, err := closedOf(ctx, tx)
			if err != nil {
				return nil, err
			}
			why := reasonField()
			why.When, why.Is = "where", []string{openItAnew}
			names := map[string]any{"month": monthName(tx, month), "open": monthName(tx, shut.open(month))}
			next, err := tx.Text("finance.close.late_next", names)
			if err != nil {
				return nil, err
			}
			again, err := tx.Text("finance.close.late_reopen", names)

			return &sdk.AskForm{
				About: []sdk.Notice{{Key: "finance.close.late_next_about", Values: names}, {Key: "finance.close.late_reopen_about", Values: names}},
				Fields: []sdk.Field{
					{Name: "where", Kind: sdk.FieldSelect, Label: "finance.close.late_where", Required: true, Value: []string{countThen}, Options: []sdk.Option{{Value: countThen, Text: next}, {Value: openItAnew, Text: again}}},
					why,
				},
			}, err
		},
		Run: func(ctx context.Context, tx sdk.Tx, month string, values sdk.Values) (*sdk.Goes, error) {
			if !tx.Can(write) {
				return nil, sdk.ErrNotFound
			}
			if values.Get("where") == openItAnew {
				if err := reopen(ctx, tx, month, values.Get("reason")); err != nil {
					return nil, err
				}
			} else if err := closable(ctx, tx, month, true); err != nil {
				return nil, err
			}
			tx.Say("finance.entry.ask_late_done", map[string]any{"month": monthName(tx, month)})

			return &sdk.Goes{Kind: entryKind, With: map[string]string{"month": month}}, nil
		},
	}
}
