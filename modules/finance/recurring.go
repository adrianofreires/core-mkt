package finance

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The invoices that come back every month or every year, for a client without a contract here (EM-152). What a contract charges comes
// back with it, and never here too. The rule is the one of the expenses ([series]), and each time is an invoice of its own: the next one
// copies what the last one charges, exists from the day when that one is due, and is already in the forecast before it.

const (
	// invoiceChore starts the ID of the chore of a repetition.
	invoiceChore = "invoice:"

	selectInvoiceSeries = `
		SELECT r.id::text, r.invoice_id::text, r.months, r.day, r.base::text, r.lag, COALESCE(r.until::text, ''), COALESCE(r.born_on::text, ''), r.set_by::text
		FROM mod_finance.invoice_repeats r WHERE r.tenant_id = core.rls_tenant_id()`
)

// mayRepeat reports whether the repetition of an invoice is a question at all.
func (i invoice) mayRepeat() bool { return i.Source == "" && i.Void == "" }

// series returns the repetition of an invoice that the person sees, when it is the last one, or nil.
func (i invoice) series(ctx context.Context, tx sdk.Tx) (*series, error) {
	s, err := i.anySeries(ctx, tx)
	if s != nil && s.EntryID != i.ID {
		return nil, err
	}

	return s, err
}

func (i invoice) anySeries(ctx context.Context, tx sdk.Tx) (*series, error) {
	if i.Series == "" {
		return nil, nil
	}
	var s series

	return &s, scanSeries(tx.QueryRow(ctx, selectInvoiceSeries+` AND r.id = $1`, i.Series), &s)
}

// saveForInvoice writes a series. It needs [sdk.Tx.WholeAgency].
func (s series) saveForInvoice(ctx context.Context, tx sdk.Tx) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_finance.invoice_repeats (id, tenant_id, invoice_id, months, day, base, lag, until, born_on, set_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')::date, NULLIF($9, '')::date, $10)
		ON CONFLICT (id) DO UPDATE SET invoice_id = EXCLUDED.invoice_id, months = EXCLUDED.months, base = EXCLUDED.base, until = EXCLUDED.until, born_on = EXCLUDED.born_on, set_by = EXCLUDED.set_by`,
		s.ID, tx.Person().TenantID, s.EntryID, s.Months, s.Day, s.Base, s.Lag, s.Until, s.Born, s.SetBy)

	return err
}

// repeats does what the person answered about the repetition of an invoice.
func (i invoice) repeats(ctx context.Context, tx sdk.Tx, wanted, until string) error {
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	var s *series
	if i.Series != "" { // Before the next ones may be born.
		s = &series{}
		if err := tx.WholeAgency(ctx, func() error {
			return scanSeries(tx.QueryRow(ctx, selectInvoiceSeries+` AND r.id = $1 FOR UPDATE`, i.Series), s)
		}); err != nil {
			return err
		}
	}
	var all changes
	all.add("repeat", s.unit(), wanted)
	if wanted == repeatNo {
		if s == nil {
			return nil
		}

		return i.stopRepeating(ctx, tx)
	}
	months := 1
	if wanted == repeatYear {
		months = 12
	}
	if s == nil {
		s = &series{ID: sdk.NewID(), EntryID: i.ID, Base: i.Due, Lag: monthsBetween(i.Due, i.Belongs)}
		s.Day, _ = strconv.Atoi(s.Base[8:])
		all.add("repeat_until", "", until)
		// Nobody said that the client owes the months between an old invoice and today.
		for next := sdk.AddMonths(s.Base, months, s.Day); next <= today; next = sdk.AddMonths(s.Base, months, s.Day) {
			s.Base = next
		}
	} else {
		all.add("repeat_until", s.Until, until)
	}
	if until != "" && until <= s.Base {
		return &sdk.FieldError{Field: "repeat_until", Key: "finance.errors.repeat_until"}
	}
	s.Months, s.Until, s.SetBy = months, until, tx.Person().MembershipID
	s.schedule(false)
	if err := tx.WholeAgency(ctx, func() error { return s.saveForInvoice(ctx, tx) }); err != nil {
		return err
	}
	if i.Series == "" {
		if _, err := tx.Exec(ctx, `UPDATE mod_finance.invoices SET series_id = $2 WHERE id = $1`, i.ID, s.ID); err != nil {
			return err
		}
	}

	return all.log(ctx, tx, "invoice_id", i.ID)
}

// stopRepeating ends a repetition. The invoices that exist stay.
func (i invoice) stopRepeating(ctx context.Context, tx sdk.Tx) error {
	s, err := i.anySeries(ctx, tx)
	if err != nil || s == nil {
		return err
	}
	if err := tx.WholeAgency(ctx, func() error {
		_, err := tx.Exec(ctx, `DELETE FROM mod_finance.invoice_repeats WHERE tenant_id = core.rls_tenant_id() AND id = $1`, s.ID)

		return err
	}); err != nil {
		return err
	}

	return changes{{"repeat", s.unit(), repeatNo}}.log(ctx, tx, "invoice_id", i.ID)
}

// repeatInvoiceFields ask whether an invoice comes back.
func repeatInvoiceFields(s *series) []sdk.Field {
	fields := repeatFields(s, false)
	fields[0].Hint, fields[1].Hint = "finance.invoice.repeat_help", "finance.invoice.repeat_until_help"

	return fields
}

func repeatForm(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt) (*sdk.AskForm, error) {
	s, err := i.anySeries(ctx, tx)
	if err != nil {
		return nil, err
	}

	return &sdk.AskForm{About: []sdk.Notice{{Key: "finance.invoice.repeat_about"}}, Fields: repeatInvoiceFields(s)}, nil
}

func keepRepeat(ctx context.Context, tx sdk.Tx, i invoice, _ []receipt, values sdk.Values) error {
	return i.repeats(ctx, tx, values.Get("repeat"), values.Get("repeat_until"))
}

// repeatFacts are what the page of an invoice says about its repetition.
func (i invoice) repeatFacts(ctx context.Context, tx sdk.Tx) ([]sdk.Fact, error) {
	s, err := i.anySeries(ctx, tx)
	if err != nil || s == nil {
		return nil, err
	}
	facts := []sdk.Fact{{Label: "finance.entry.repeat", Cell: sdk.LabelCell("finance.entry.repeat_" + s.unit())}}
	if s.Until != "" {
		facts = append(facts, sdk.Fact{Label: "finance.entry.repeat_until", Cell: sdk.DateCell(s.Until)})
	}
	if s.EntryID == i.ID {
		cell := sdk.NoValue("finance.invoice.repeat_last")
		if day := s.next(); day != "" {
			cell = sdk.DateCell(day)
		}

		return append(facts, sdk.Fact{Label: "finance.invoice.repeat_next", Cell: cell}), nil
	}
	last, err := findInvoice(ctx, tx, s.EntryID)
	if errors.Is(err, sdk.ErrNotFound) { // It is of another client now, whom the person does not see.
		return facts, nil
	}
	if err != nil {
		return nil, err
	}
	day, err := tx.Date(last.Due)

	return append(facts, sdk.Fact{Label: "finance.invoice.repeat_latest", Cell: sdk.RecordCell(day, "/app/finance-invoices/"+last.ID)}), err
}

func invoiceChores(ctx context.Context, tx sdk.Tx, today string) ([]sdk.Chore, error) {
	rows, err := tx.Query(ctx, `
		SELECT '`+invoiceChore+`' || r.id::text, r.set_by::text FROM mod_finance.invoice_repeats r
		WHERE r.tenant_id = core.rls_tenant_id() AND r.born_on <= $1::date ORDER BY r.born_on, r.id LIMIT 200`, today)
	scan := func(row sdk.Scanner, c *sdk.Chore) error { return row.Scan(&c.ID, &c.By) }
	all, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT '`+mailsChore+`', m.set_by::text FROM mod_finance.auto_mails m WHERE m.tenant_id = core.rls_tenant_id() AND `+morning+` AND EXISTS (SELECT 1 FROM mod_finance.invoices i WHERE`+toMail+`)`, today, mailDays)
	mails, err := sdk.Collect(rows, err, scan)

	return append(all, mails...), err
}

// bearInvoices creates every invoice of a repetition whose time has come. It leaves what somebody holds for the next time.
func bearInvoices(ctx context.Context, tx sdk.Tx, today, id string) error {
	if err := lockCategories(ctx, tx, false); err != nil {
		return err
	}
	var s series
	err := scanSeries(tx.QueryRow(ctx, selectInvoiceSeries+` AND r.id = $1 AND r.born_on <= $2::date FOR UPDATE SKIP LOCKED`, id, today), &s)
	if errors.Is(err, sdk.ErrNotFound) { // Somebody else has it, or it is done.
		return nil
	}
	if err != nil {
		return err
	}
	shut, err := closedOf(ctx, tx)
	if err != nil {
		return err
	}
	for s.Born != "" && s.Born <= today {
		i, err := findInvoice(ctx, tx, s.EntryID)
		if err != nil {
			return err
		}
		clients, err := tx.ClientsByID(ctx, i.ClientID)
		if err != nil {
			return err
		}
		if clients[i.ClientID].Archived { // The agency does not work for them any more.
			return i.stopRepeating(ctx, tx)
		}
		from, day, month := i.ID, s.next(), i.Belongs
		i.Belongs = sdk.AddMonths(monthOf(day), s.Lag, 1)
		i.Title = short(nextTitle(tx, i.Title, [][2]string{{month, i.Belongs}, {monthOf(i.Due), monthOf(day)}}))
		// The client cannot be late with what did not exist yet.
		i.ID, i.Due, i.Belongs, i.Note, i.Credit = sdk.NewID(), max(day, today), shut.open(i.Belongs), "", 0
		i.Fiscal, i.Void, i.Coming, i.Disputed, i.Alone = "", "", "", false, true
		i.paidWork, i.paidTheirs, i.paidTax, i.paidFee, i.gotten, i.backWork, i.backTheirs, i.payments, i.refunds, i.last = 0, 0, 0, 0, 0, 0, 0, 0, 0, ""
		if i.Number, err = nextNumber(ctx, tx); err != nil {
			return err
		}
		if err := i.insert(ctx, tx); err != nil {
			return err
		}
		if err := tx.CopyFields(ctx, invoiceKind, map[string]string{i.ID: from}); err != nil {
			return err
		}
		s.EntryID, s.Base = i.ID, day
		s.schedule(false)
		if err := s.saveForInvoice(ctx, tx); err != nil {
			return err
		}
	}

	return nil
}

// nextTitle writes the month of the next invoice where the title has that of the last one, such as in "Social media, March 2027". Each
// pair is a month of the last one and that of the next one, and the first pair that the title has is the one that counts.
func nextTitle(tx sdk.Tx, title string, pairs [][2]string) string {
	for _, pair := range pairs {
		from, to := pair[0], pair[1]
		numbers := strings.NewReplacer(from[5:7]+"/"+from[:4], to[5:7]+"/"+to[:4])
		if next := numbers.Replace(title); next != title {
			return next
		}
		before, err := tx.Text("finance.month."+from[5:7], nil)
		if err != nil {
			return title
		}
		after, err := tx.Text("finance.month."+to[5:7], nil)
		if err != nil {
			return title
		}
		if next, found := swapWord(title, before, after); found {
			next, _ = swapWord(next, from[:4], to[:4])

			return next
		}
	}

	return title
}

// swapWord changes a whole word of a text, and keeps whether it starts with a capital letter.
func swapWord(text, from, to string) (string, bool) {
	lower, from := strings.ToLower(text), strings.ToLower(from)
	if len(lower) != len(text) { // Some letters of other alphabets change their size, and then the places do not match.
		return text, false
	}
	for start := 0; ; {
		at := strings.Index(lower[start:], from)
		if at < 0 || from == "" {
			return text, false
		}
		at += start
		end := at + len(from)
		left, _ := utf8.DecodeLastRuneInString(text[:at])
		right, _ := utf8.DecodeRuneInString(text[end:])
		if isWord(left) || isWord(right) {
			start = end

			continue
		}
		first, size := utf8.DecodeRuneInString(to)
		if was, _ := utf8.DecodeRuneInString(text[at:]); unicode.IsUpper(was) {
			first = unicode.ToUpper(first)
		} else {
			first = unicode.ToLower(first)
		}

		return text[:at] + string(first) + to[size:] + text[end:], true
	}
}

func isWord(r rune) bool { return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
