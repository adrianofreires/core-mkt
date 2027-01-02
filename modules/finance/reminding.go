package finance

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The reminders of the invoices (EM-159): the system writes to a client before an invoice is due, and after it is late, in an agency
// that turned it on, on the days that it chose. Only a client who already received that invoice by e-mail hears of it again, and never
// one who paid, or whom the system will charge. An invoice has one reminder for each of those days, and another due date starts again.

const (
	remindChore = "remind"
	// remindWithin is for how many days a reminder may still go after its own day, such as after a holiday. It is never one of an old debt.
	remindWithin = 5
)

// The days that an agency may choose, counted from the one when an invoice is due, and those that come ready.
var (
	remindOffers = []int{-7, -3, -1, 0, 3, 7, 15, 30}
	remindUsual  = []int{-3, 3, 7}
)

// reminding is what an agency chose. Since is the civil date from which it counts.
type reminding struct {
	days      []int
	by, since string
	ran       string // The last day on which it looked, or empty.
}

// remindingOf returns it, or nil when it is off.
func remindingOf(ctx context.Context, tx sdk.Tx) (*reminding, error) {
	r, days := &reminding{}, ""
	err := tx.QueryRow(ctx, `
		SELECT ARRAY_TO_STRING(m.days, ','), m.set_by::text, (m.set_at AT TIME ZONE (SELECT a.default_timezone FROM core.tenants a WHERE a.id = m.tenant_id))::date::text, COALESCE(m.ran_on::text, '')
		FROM mod_finance.auto_reminders m WHERE m.tenant_id = core.rls_tenant_id()`).Scan(&days, &r.by, &r.since, &r.ran)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for one := range strings.SplitSeq(days, ",") {
		day, err := strconv.Atoi(one)
		if err != nil {
			return nil, err
		}
		r.days = append(r.days, day)
	}

	return r, nil
}

// remindersNow says on which days the system reminds the clients, for who may change it, or nil.
func remindersNow(ctx context.Context, tx sdk.Tx) (*sdk.PayReminders, error) {
	if !mayTurn(tx) {
		return nil, nil
	}
	now := &sdk.PayReminders{Days: remindUsual, Offers: remindOffers}
	r, err := remindingOf(ctx, tx)
	if err != nil || r == nil {
		return now, err
	}
	people, err := tx.People(ctx, r.by)
	now.Days, now.ReadyAuto = r.days, sdk.ReadyAuto{On: true, By: people[r.by].Name, Since: r.since}

	return now, err
}

// setReminders keeps the days, and none turns it off. Other days start today, so that nobody hears of what had its turn before.
func setReminders(ctx context.Context, tx sdk.Tx, days []int) error {
	if !mayTurn(tx) {
		return sdk.ErrNotFound
	}
	days = slices.Compact(slices.Sorted(slices.Values(days)))
	texts := []string{}
	for _, day := range days {
		if !slices.Contains(remindOffers, day) {
			return sdk.ErrNotFound
		}
		texts = append(texts, strconv.Itoa(day))
	}
	if before, err := remindingOf(ctx, tx); err != nil || before != nil && slices.Equal(before.days, days) {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_finance.auto_reminders WHERE tenant_id = $1`, tx.Person().TenantID); err != nil || len(days) == 0 {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO mod_finance.auto_reminders (tenant_id, days, set_by) VALUES ($1, STRING_TO_ARRAY($2, ',')::smallint[], $3)`,
		tx.Person().TenantID, strings.Join(texts, ","), tx.Person().MembershipID)

	return err
}

// ready returns the reminder whose turn it is on a day, and the day of the next one, or an empty text. Each one may be missing. A
// late client hears only on a day with work, when somebody is there to answer.
func (r *reminding) ready(i invoice, today string, calendar sdk.WorkCalendar) (step int, now bool, next string) {
	done := r.days[0] - 1
	if i.remindedDue == i.Due {
		done = i.reminded
	}
	for _, day := range r.days {
		on := sdk.AddDays(i.Due, day)
		if day <= done || on < r.since {
			continue
		}
		last := sdk.AddDays(on, remindWithin)
		if day <= 0 {
			last = min(last, i.Due)
		}
		switch {
		case on <= today && today <= last:
			step, now = day, true
		case on > today && next == "":
			next = on
		}
	}
	if now && step > 0 && !calendar.Works(today) {
		if on, last := nextWork(calendar, today), sdk.AddDays(i.Due, step+remindWithin); on <= last && (next == "" || on < next) {
			next = on
		}

		return 0, false, next
	}
	if next > i.Due {
		next = nextWork(calendar, sdk.AddDays(next, -1))
	}

	return step, now, next
}

// nextWork is the first day with work after another one. An agency that never works has the next one.
func nextWork(calendar sdk.WorkCalendar, day string) string {
	for n := 1; n <= 31; n++ {
		if on := sdk.AddDays(day, n); calendar.Works(on) {
			return on
		}
	}

	return sdk.AddDays(day, 1)
}

func remindChores(ctx context.Context, tx sdk.Tx, today string) ([]sdk.Chore, error) {
	rows, err := tx.Query(ctx, `SELECT '`+remindChore+`', m.set_by::text FROM mod_finance.auto_reminders m WHERE m.tenant_id = core.rls_tenant_id() AND `+morning+` AND (m.ran_on IS NULL OR m.ran_on < $1::date)`, today)

	return sdk.Collect(rows, err, func(row sdk.Scanner, c *sdk.Chore) error { return row.Scan(&c.ID, &c.By) })
}

// runReminders sends those of a day. Another server that looks at the same time finds nothing.
func runReminders(ctx context.Context, tx sdk.Tx, today string) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT tenant_id::text FROM mod_finance.auto_reminders WHERE tenant_id = core.rls_tenant_id() AND (ran_on IS NULL OR ran_on < $1::date) FOR UPDATE SKIP LOCKED`, today).Scan(&id)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	r, err := remindingOf(ctx, tx)
	if err != nil {
		return err
	}
	calendar, err := tx.Calendar(ctx)
	if err != nil {
		return err
	}
	last := len(r.days) - 1
	rows, err := tx.Query(ctx, `SELECT i.id::text`+fromInvoices+` AND `+isDebt+` AND NOT i.quiet AND i.due_on BETWEEN $1::date AND $2::date ORDER BY i.id`,
		sdk.AddDays(today, -r.days[last]-remindWithin), sdk.AddDays(today, max(0, -r.days[0])))
	ids, err := sdk.Collect(rows, err, scanID)
	if err != nil {
		return err
	}
	for _, one := range ids {
		if err := r.remind(ctx, tx, one, today, calendar); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE mod_finance.auto_reminders SET ran_on = $2::date WHERE tenant_id = $1`, id, today)

	return err
}

func (r *reminding) remind(ctx context.Context, tx sdk.Tx, id, today string, calendar sdk.WorkCalendar) error {
	i, err := lockInvoice(ctx, tx, id)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	step, now, _ := r.ready(i, today, calendar)
	if !now || !i.owes() || i.Quiet {
		return nil
	}
	silent, err := tx.RemindPage(ctx, invoiceKind, id)
	if err != nil || silent != "" && silent != sdk.PaySilentRecent { // It may change until the turn of this one is over.
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE mod_finance.invoices SET reminded_step = $2, reminded_due = due_on WHERE id = $1`, id, step); err != nil || silent != "" {
		return err
	}

	return changes{{action: "reminded"}}.log(ctx, tx, "invoice_id", id)
}

// remindFacts say when the client hears of the invoice again, or why they do not.
func (i invoice) remindFacts(ctx context.Context, tx sdk.Tx, r *reminding, today string) ([]sdk.Fact, error) {
	if r == nil || !i.owes() {
		return nil, nil
	}
	say := func(cell sdk.Cell) []sdk.Fact { return []sdk.Fact{{Label: "finance.invoice.remind_next", Cell: cell}} }
	if i.Quiet {
		return say(sdk.NoValue("finance.invoice.remind_quiet")), nil
	}
	silent, err := tx.PageReminds(ctx, invoiceKind, i.ID)
	if err != nil {
		return nil, err
	}
	if silent != "" && silent != sdk.PaySilentRecent {
		return say(sdk.NoValue("finance.invoice.remind_" + string(silent))), nil
	}
	calendar, err := tx.Calendar(ctx)
	if err != nil {
		return nil, err
	}
	if r.ran >= today { // It looks once a day.
		today = sdk.AddDays(r.ran, 1)
	}
	_, now, next := r.ready(i, today, calendar)
	if now && silent == "" {
		return say(sdk.DateCell(today)), nil
	}
	if next == "" {
		return say(sdk.NoValue("finance.invoice.remind_over")), nil
	}

	return say(sdk.DateCell(next)), nil
}

// quietTurn is the button that stops the reminders of an invoice, or lets them go on.
func (i invoice) quietTurn() sdk.Turn {
	if i.Quiet {
		return sdk.Turn{Ask: "quiet", With: map[string]string{"as": "off"}, Label: "finance.invoice.turn_remind", Now: true}
	}

	return sdk.Turn{Ask: "quiet", With: map[string]string{"as": "on"}, Label: "finance.invoice.turn_quiet", Now: true}
}

// quietAsk answers it at once: the same button takes it back.
func quietAsk() sdk.Ask {
	return sdk.Ask{
		Name: "quiet", Permission: write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			_, err := findInvoice(ctx, tx, id)

			return &sdk.AskForm{Fields: []sdk.Field{{Name: "as", Kind: sdk.FieldHidden, Options: []sdk.Option{{Value: "on"}, {Value: "off"}}, Value: []string{"on"}}}}, err
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) (*sdk.Goes, error) {
			i, err := lockInvoice(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if i.Void != "" {
				return nil, sdk.ErrNotFound
			}
			to := i
			if to.Quiet = values.Get("as") == "on"; !to.Quiet {
				tx.Say("finance.invoice.ask_remind_done", nil)
			}

			return nil, to.update(ctx, tx, i)
		},
	}
}
