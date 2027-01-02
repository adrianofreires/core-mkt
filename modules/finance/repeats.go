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

// The answers about whether an expense repeats.
const (
	repeatNo    = "" // As from a form that hides the question.
	repeatMonth = "month"
	repeatYear  = "year"

	repeatFrom = "repeat_from"
)

// series is an expense that comes back. Its last entry is what the next one copies, so whoever corrects the amount of one
// also corrects those after it, and never those before.
//
// The next one of an account exists from the day of the last one on, so that what is still to pay always has it. That of a card
// is born on its own day, because a purchase only exists after somebody bought.
type series struct {
	ID, EntryID string
	Months, Day int
	Base        string
	Lag         int
	Until, Born string
	SetBy       string
}

const selectSeries = `
	SELECT r.id::text, r.entry_id::text, r.months, r.day, r.base::text, r.lag, COALESCE(r.until::text, ''), COALESCE(r.born_on::text, ''), r.set_by::text
	FROM mod_finance.repeats r WHERE r.tenant_id = core.rls_tenant_id()`

func scanSeries(row sdk.Scanner, s *series) error {
	return row.Scan(&s.ID, &s.EntryID, &s.Months, &s.Day, &s.Base, &s.Lag, &s.Until, &s.Born, &s.SetBy)
}

// seriesOf returns the repetition of an entry that the person sees, or nil.
func seriesOf(ctx context.Context, tx sdk.Tx, e entry) (*series, error) {
	if e.Series == "" {
		return nil, nil
	}
	var s series

	return &s, scanSeries(tx.QueryRow(ctx, selectSeries+` AND r.id = $1`, e.Series), &s)
}

func (s *series) unit() string {
	switch {
	case s == nil:
		return repeatNo
	case s.Months == 12:
		return repeatYear
	}

	return repeatMonth
}

// turn is the day of an entry in its series. Paying late does not change it.
func (e entry) turn() string { return cmp.Or(e.Due, e.Paid) }

// next is the day after the base, or nothing after the last one.
func (s series) next() string {
	day := sdk.AddMonths(s.Base, s.Months, s.Day)
	if s.Until != "" && day > s.Until {
		return ""
	}

	return day
}

func (s *series) schedule(card bool) {
	if s.Born = s.next(); s.Born != "" && !card {
		s.Born = s.Base
	}
}

// monthsBetween counts from the month of a day to that of another.
func monthsBetween(from, to string) int {
	count := func(day string) int {
		year, _ := strconv.Atoi(day[:4]) // PostgreSQL or the form wrote both.
		month, _ := strconv.Atoi(day[5:7])

		return year*12 + month
	}

	return count(to) - count(from)
}

// save writes a series. It needs [sdk.Tx.WholeAgency].
func (s series) save(ctx context.Context, tx sdk.Tx) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_finance.repeats (id, tenant_id, entry_id, months, day, base, lag, until, born_on, set_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')::date, NULLIF($9, '')::date, $10)
		ON CONFLICT (id) DO UPDATE SET entry_id = EXCLUDED.entry_id, months = EXCLUDED.months, day = EXCLUDED.day, base = EXCLUDED.base,
			lag = EXCLUDED.lag, until = EXCLUDED.until, born_on = EXCLUDED.born_on, set_by = EXCLUDED.set_by`,
		s.ID, tx.Person().TenantID, s.EntryID, s.Months, s.Day, s.Base, s.Lag, s.Until, s.Born, s.SetBy)

	return err
}

// repeats does what the person answered about the repetition of an expense, after its entry is saved.
func (e entry) repeats(ctx context.Context, tx sdk.Tx, before entry, card bool, values sdk.Values, today string) error {
	wanted, until := values.Get("repeat"), values.Get("repeat_until")
	if e.Kind != kindOut {
		return nil
	}
	s, err := lockSeries(ctx, tx, e.Series)
	if err != nil {
		return err
	}
	var all changes
	all.add("repeat", s.unit(), wanted)
	if wanted == repeatNo {
		if s == nil {
			return nil
		}

		if err := e.stop(ctx, tx, *s); err != nil {
			return err
		}

		return all.log(ctx, tx, "entry_id", e.ID)
	}
	months := 1
	if wanted == repeatYear {
		months = 12
	}
	if s == nil {
		s = &series{ID: sdk.NewID(), EntryID: e.ID, Months: months, Base: e.turn(), Lag: monthsBetween(e.turn(), cmp.Or(e.Meant, e.Belongs))}
		s.Day, _ = strconv.Atoi(s.Base[8:])
		if until != "" && until <= e.turn() {
			return &sdk.FieldError{Field: "repeat_until", Key: "finance.errors.repeat_until"}
		}
		// Nobody said that the months between an old expense and today were not paid, so they do not become debts.
		for next := sdk.AddMonths(s.Base, months, s.Day); next <= today; next = sdk.AddMonths(s.Base, months, s.Day) {
			s.Base = next
		}
	} else {
		all.add("repeat_until", s.Until, until)
		if s.EntryID == e.ID && e.Belongs != before.Belongs {
			s.Lag = monthsBetween(e.turn(), e.Belongs)
		}
	}
	s.Months, s.Until, s.SetBy = months, until, tx.Person().MembershipID
	s.schedule(card)
	if err := tx.WholeAgency(ctx, func() error { return s.save(ctx, tx) }); err != nil {
		return err
	}
	if e.Series == "" {
		if _, err := tx.Exec(ctx, `UPDATE mod_finance.entries SET series_id = $2 WHERE id = $1`, e.ID, s.ID); err != nil {
			return err
		}
	}
	if err := all.log(ctx, tx, "entry_id", e.ID); err != nil {
		return err
	}
	if before.Series != "" && s.EntryID == e.ID && before.turn() != e.turn() && e.turn() != s.Base {
		if err := offerNext(tx, e); err != nil {
			return err
		}
	}

	return tx.WholeAgency(ctx, func() error { return bear(ctx, tx, *s, today) })
}

// lockSeries holds a repetition for a change. Whoever changes a card holds it first, as [module.RunChore] does.
func lockSeries(ctx context.Context, tx sdk.Tx, id string) (*series, error) {
	if id == "" {
		return nil, nil
	}
	var s series
	err := tx.WholeAgency(ctx, func() error { return scanSeries(tx.QueryRow(ctx, selectSeries+` AND r.id = $1 FOR UPDATE`, id), &s) })

	return &s, err
}

// stop ends a repetition. What already exists stays, and the person hears of the one that still waits.
func (e entry) stop(ctx context.Context, tx sdk.Tx, s series) error {
	if err := tx.WholeAgency(ctx, func() error {
		_, err := tx.Exec(ctx, `DELETE FROM mod_finance.repeats WHERE tenant_id = core.rls_tenant_id() AND id = $1`, s.ID)

		return err
	}); err != nil || s.EntryID == e.ID {
		return err
	}
	last, err := find(ctx, tx, s.EntryID)
	if errors.Is(err, sdk.ErrNotFound) || err == nil && last.Paid != "" {
		return nil
	}
	if err != nil {
		return err
	}
	day, err := tx.Date(last.Due)
	if err != nil {
		return err
	}
	tx.Say("finance.entry.repeat_left", map[string]any{"date": day})
	tx.Offer(sdk.Offer{Label: "finance.entry.repeat_open", ID: last.ID})

	return nil
}

// offerNext says that only this one moved, and offers to move the next ones too.
func offerNext(tx sdk.Tx, e entry) error {
	day, err := tx.Date(e.turn())
	if err != nil {
		return err
	}
	tx.Say("finance.entry.repeat_stays", map[string]any{"date": day})
	tx.Offer(sdk.Offer{Label: "finance.entry.repeat_from", ID: e.ID, Action: repeatFrom})

	return nil
}

// follow makes the next ones follow the day that the last one has now.
func follow(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) error {
	e, err := lock(ctx, tx, id)
	if err != nil {
		return err
	}
	s, err := lockSeries(ctx, tx, e.Series)
	if err != nil {
		return err
	}
	if s == nil || s.EntryID != e.ID {
		return sdk.ErrNotFound
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	s.Base, s.SetBy = e.turn(), tx.Person().MembershipID
	s.Day, _ = strconv.Atoi(s.Base[8:])
	s.schedule(e.isPurchase())

	return tx.WholeAgency(ctx, func() error {
		if err := s.save(ctx, tx); err != nil {
			return err
		}

		return bear(ctx, tx, *s, today)
	})
}

// bear creates every entry of a series whose time has come. After the server was off it creates each one that is missing,
// because the agency owes them all. It needs [sdk.Tx.WholeAgency], and whoever calls it holds the card and the series.
func bear(ctx context.Context, tx sdk.Tx, s series, today string) error {
	for s.Born != "" && s.Born <= today {
		var e entry
		if err := scan(tx.QueryRow(ctx, selectEntries+` AND e.id = $1`, s.EntryID), &e); err != nil {
			return err
		}
		from, card := e.ID, e.isPurchase()
		day := s.next()
		e.ID, e.Note, e.Series, e.Due, e.Paid = sdk.NewID(), "", s.ID, day, ""
		e.Receipt, e.RestOf = "", "" // Each time has its own.
		// What a payment left to pay is a part of this one, and not of what it costs each time.
		var rest int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(e.amount), 0)::bigint FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.rest_of = $1`, from).Scan(&rest); err != nil {
			return err
		}
		e.Amount += rest
		if card {
			e.Due, e.Paid = "", day
		}
		e.Belongs, e.Meant = sdk.AddMonths(monthOf(day), s.Lag, 1), ""
		if err := e.elsewhere(ctx, tx); err != nil {
			return err
		}
		if err := e.insert(ctx, tx); err != nil {
			return err
		}
		if card {
			if err := placeNext(ctx, tx, e); err != nil {
				return err
			}
		}
		if err := tx.CopyFields(ctx, entryKind, map[string]string{e.ID: from}); err != nil {
			return err
		}
		s.EntryID, s.Base = e.ID, day
		s.schedule(card)
		if err := s.save(ctx, tx); err != nil {
			return err
		}
	}

	return nil
}

// placeNext puts a purchase that nobody typed in the first bill that is not paid yet.
func placeNext(ctx context.Context, tx sdk.Tx, e entry) error {
	accounts, err := accountsOf(ctx, tx)
	if err != nil {
		return err
	}
	card := accounts.find(e.AccountID)
	month := card.billOf(e.Paid)
	for {
		var paid bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM mod_finance.entries e WHERE e.tenant_id = core.rls_tenant_id() AND e.to_account_id = $1 AND e.bill_on = $2::date AND e.paid_on IS NOT NULL)`,
			card.ID, month).Scan(&paid); err != nil {
			return err
		}
		if !paid {
			return place(ctx, tx, e, card, month)
		}
		month = sdk.AddMonths(month, 1, 1)
	}
}

// Chores implements sdk.ChoreRunner.
func (module) Chores(ctx context.Context, tx sdk.Tx, today string) ([]sdk.Chore, error) {
	rows, err := tx.Query(ctx, `
		SELECT r.id::text, r.set_by::text FROM mod_finance.repeats r
		WHERE r.tenant_id = core.rls_tenant_id() AND r.born_on <= $1::date ORDER BY r.born_on, r.id LIMIT 200`, today)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *sdk.Chore) error { return row.Scan(&c.ID, &c.By) })
	if err != nil {
		return nil, err
	}
	bills, err := aloneChores(ctx, tx, today)
	if err != nil {
		return nil, err
	}
	invoices, err := invoiceChores(ctx, tx, today)

	if err != nil {
		return nil, err
	}
	reminders, err := remindChores(ctx, tx, today)

	return slices.Concat(all, bills, invoices, reminders), err
}

// RunChore creates the next one of a series. It holds the card before the series, as people do, and leaves what somebody holds
// for the next time.
func (module) RunChore(ctx context.Context, tx sdk.Tx, today, id string) error {
	if id == billsChore {
		return runAlone(ctx, tx, today)
	}
	if of, ok := strings.CutPrefix(id, invoiceChore); ok {
		return bearInvoices(ctx, tx, today, of)
	}
	if id == mailsChore {
		return runMails(ctx, tx, today)
	}
	if id == remindChore {
		return runReminders(ctx, tx, today)
	}
	var card string
	err := tx.QueryRow(ctx, `
		SELECT CASE WHEN e.parts IS NULL THEN '' ELSE e.account_id::text END FROM mod_finance.repeats r
		JOIN mod_finance.entries e ON e.tenant_id = r.tenant_id AND e.id = r.entry_id WHERE r.tenant_id = core.rls_tenant_id() AND r.id = $1`, id).Scan(&card)
	if err == nil && card != "" {
		err = lockCard(ctx, tx, card)
	}
	var s series
	if err == nil {
		err = scanSeries(tx.QueryRow(ctx, selectSeries+` AND r.id = $1 AND r.born_on <= $2::date FOR UPDATE SKIP LOCKED`, id, today), &s)
	}
	if errors.Is(err, sdk.ErrNotFound) { // Somebody else has it, or it is done.
		return nil
	}
	if err != nil {
		return err
	}

	return bear(ctx, tx, s, today)
}

// repeatFields ask whether an expense comes back.
func repeatFields(s *series, purchase bool) []sdk.Field {
	about, until := "finance.entry.repeat_help", ""
	if purchase {
		about = "finance.entry.repeat_card_help"
	}
	if s != nil {
		until = s.Until
	}

	return []sdk.Field{
		{Name: "repeat", Kind: sdk.FieldSelect, Label: "finance.entry.repeat", Hint: about, Value: []string{s.unit()}, Half: true, Options: []sdk.Option{
			{Value: repeatNo, Label: "finance.entry.repeat_no"}, {Value: repeatMonth, Label: "finance.entry.repeat_month"}, {Value: repeatYear, Label: "finance.entry.repeat_year"},
		}},
		{Name: "repeat_until", Kind: sdk.FieldDate, Label: "finance.entry.repeat_until", Hint: "finance.entry.repeat_until_help", Value: []string{until}, Half: true, When: "repeat", Is: []string{repeatMonth, repeatYear}},
	}
}

// repeatFacts are what the page of an entry says about its repetition.
func repeatFacts(ctx context.Context, tx sdk.Tx, e entry) ([]sdk.Fact, error) {
	s, err := seriesOf(ctx, tx, e)
	if err != nil || s == nil {
		return nil, err
	}
	facts := []sdk.Fact{{Label: "finance.entry.repeat", Cell: sdk.LabelCell("finance.entry.repeat_" + s.unit())}}
	if s.Until != "" {
		facts = append(facts, sdk.Fact{Label: "finance.entry.repeat_until", Cell: sdk.DateCell(s.Until)})
	}
	if s.EntryID == e.ID {
		cell := sdk.NoValue("finance.entry.repeat_last")
		if day := s.next(); day != "" {
			cell = sdk.DateCell(day)
		}

		return append(facts, sdk.Fact{Label: "finance.entry.repeat_next", Cell: cell}), nil
	}
	last, err := find(ctx, tx, s.EntryID)
	if errors.Is(err, sdk.ErrNotFound) { // It has another client now, whom the person does not see.
		return facts, nil
	}
	if err != nil {
		return nil, err
	}
	day, err := tx.Date(last.turn())

	return append(facts, sdk.Fact{Label: "finance.entry.repeat_latest", Cell: sdk.RecordCell(day, "/app/finance/"+last.ID)}), err
}

// removeOne says what becomes of the repetition of the entry that goes away.
func removeOne(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
	e, err := find(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	s, err := seriesOf(ctx, tx, e)
	if err != nil {
		return "", "", err
	}
	if title, code, err = remove(ctx, tx, id); err != nil || s == nil {
		return title, code, err
	}
	key := "finance.entry.repeat_goes_on"
	if s.EntryID == id {
		key = "finance.entry.repeat_over"
	}
	tx.Say(key, map[string]any{"name": title})

	return title, code, nil
}
