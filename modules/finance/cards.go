package finance

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Credit cards (EM-121). A purchase counts for the profit in the month of the work, as any other expense, and its money only
// leaves an account when somebody pays the bill. A bill is a transfer to the card that waits for its payment. It adds up its
// purchases, and [recount] is the only place that writes how much it is.

const (
	cardKind = "card"
	maxParts = 24
	lastDays = 31
	upcoming = 3 // How many bills after the usual one somebody may choose for a purchase.
)

func (a account) isCard() bool { return a.Kind == cardKind }

// banks are the accounts that have money, and cards those that owe it.
func (s accountSet) banks() accountSet {
	return slices.DeleteFunc(slices.Clone(s), account.isCard)
}

func (s accountSet) cards() accountSet {
	return slices.DeleteFunc(slices.Clone(s), func(a account) bool { return !a.isCard() })
}

func (s accountSet) ids() []string {
	all := []string{}
	for _, a := range s {
		all = append(all, a.ID)
	}

	return all
}

// billOf returns the month in which the bill of a purchase is due. One of the closing day still enters in it.
func (a account) billOf(day string) string {
	month := monthOf(day)
	if day > sdk.AddMonths(month, 0, a.ClosesDay) {
		month = sdk.AddMonths(month, 1, 1)
	}
	if a.DueDay <= a.ClosesDay {
		month = sdk.AddMonths(month, 1, 1)
	}

	return month
}

// dueIn is the day of a month on which the bill of the card is due.
func (a account) dueIn(month string) string { return sdk.AddMonths(month, 0, a.DueDay) }

// isPurchase says that an entry is on a card, and isBill that it is what the agency pays for a card.
func (e entry) isPurchase() bool { return e.Parts > 0 }
func (e entry) isBill() bool     { return e.Bill != "" }

// side is where the money of an entry goes: a bill takes it from an account as an expense does, without being one.
func (e entry) side() string {
	if e.isBill() {
		return kindOut
	}

	return e.Kind
}

// lockCard holds the bills of a card until the transaction ends. Who sees only some clients may not lock the card itself.
func lockCard(ctx context.Context, tx sdk.Tx, id string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mod_finance.card:' || $1::text, 0))`, id)

	return err
}

// charge is a part of a purchase in a bill.
type charge struct {
	entry, bill string
	month       string // Of the bill.
	due, paid   string
	part        int
	amount      int64
}

const selectCharges = `
	SELECT c.entry_id::text, c.bill_id::text, b.bill_on::text, b.due_on::text, COALESCE(b.paid_on::text, ''), c.part, c.amount
	FROM mod_finance.charges c JOIN mod_finance.entries b ON b.tenant_id = c.tenant_id AND b.id = c.bill_id
	WHERE c.tenant_id = core.rls_tenant_id()`

func scanCharge(row sdk.Scanner, c *charge) error {
	return row.Scan(&c.entry, &c.bill, &c.month, &c.due, &c.paid, &c.part, &c.amount)
}

// chargesOf are the parts of a purchase that the person has just seen. The bills themselves are only for who sees the whole
// agency, but not when each part is due.
func chargesOf(ctx context.Context, tx sdk.Tx, id string) (all []charge, err error) {
	err = tx.WholeAgency(ctx, func() error {
		rows, err := tx.Query(ctx, selectCharges+` AND c.entry_id = $1 ORDER BY c.part`, id)
		all, err = sdk.Collect(rows, err, scanCharge)

		return err
	})

	return all, err
}

// chargesIn are the parts that a bill has, by purchase.
func chargesIn(ctx context.Context, tx sdk.Tx, bill string) (map[string]charge, error) {
	rows, err := tx.Query(ctx, selectCharges+` AND c.bill_id = $1`, bill)
	found, err := sdk.Collect(rows, err, scanCharge)
	all := map[string]charge{}
	for _, c := range found {
		all[c.entry] = c
	}

	return all, err
}

// place puts each part of a purchase in a bill, from the one of a month on. A bill that somebody paid never changes. Whoever
// calls it holds the card.
func place(ctx context.Context, tx sdk.Tx, e entry, card account, first string) error {
	weights := make([]int64, e.Parts)
	for i := range weights {
		weights[i] = 1
	}
	amounts, err := sdk.Allocate(e.Amount, weights)
	if err != nil {
		return err
	}
	if amounts[len(amounts)-1] == 0 {
		return &sdk.FieldError{Field: "parts", Key: "finance.errors.too_many_parts"}
	}
	bills := []string{}
	err = tx.WholeAgency(ctx, func() error {
		for i, amount := range amounts {
			bill, err := openBill(ctx, tx, card, sdk.AddMonths(first, i, 1))
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mod_finance.charges (tenant_id, entry_id, part, bill_id, amount) VALUES ($1, $2, $3, $4, $5)`, tx.Person().TenantID, e.ID, i+1, bill, amount); err != nil {
				return err
			}
			bills = append(bills, bill)
		}

		return nil
	})
	if err != nil {
		return err
	}

	return recount(ctx, tx, bills)
}

// openBill returns the bill of a month, which the first purchase creates.
func openBill(ctx context.Context, tx sdk.Tx, card account, month string) (string, error) {
	rows, err := tx.Query(ctx, selectEntries+` AND e.to_account_id = $1 AND e.bill_on = $2::date`, card.ID, month)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return "", err
	}
	if len(found) > 0 {
		if found[0].Paid != "" {
			return "", &sdk.FieldError{Field: "paid_on", Key: "finance.errors.bill_paid"}
		}

		return found[0].ID, nil
	}
	title, err := tx.Text("finance.entry.bill_of", map[string]any{"card": card.Name, "month": monthName(tx, month)})
	if err != nil {
		return "", err
	}
	id, who := sdk.NewID(), tx.Person()
	_, err = tx.Exec(ctx, `
		INSERT INTO mod_finance.entries (id, tenant_id, kind, title, account_id, currency, amount, to_account_id, to_currency, to_amount, belongs_on, due_on, bill_on, created_by, updated_by)
		VALUES ($1, $2, 'move', $3, $4, $5, 1, $6, $5, 1, $7, $8, $7, $9, $9)`, id, who.TenantID, title, card.PaysFrom, card.Currency, card.ID, month, card.dueIn(month), who.UserID)

	return id, err
}

// takeOut removes a purchase from its bills, and returns those that need [recount]. It refuses while one of them is paid,
// because what the agency paid does not change.
func takeOut(ctx context.Context, tx sdk.Tx, id string) ([]string, error) {
	all, err := chargesOf(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	bills := []string{}
	for _, c := range all {
		if c.paid != "" {
			return nil, &sdk.FieldError{Field: "form", Key: "finance.errors.bill_paid"}
		}
		bills = append(bills, c.bill)
	}

	return bills, tx.WholeAgency(ctx, func() error {
		_, err := tx.Exec(ctx, `DELETE FROM mod_finance.charges WHERE tenant_id = core.rls_tenant_id() AND entry_id = $1`, id)

		return err
	})
}

// recount writes how much each bill is. One without purchases goes away.
func recount(ctx context.Context, tx sdk.Tx, bills []string) error {
	return tx.WholeAgency(ctx, func() error {
		if _, err := tx.Exec(ctx, `
			UPDATE mod_finance.entries b SET amount = s.total, to_amount = s.total, updated_at = NOW(), updated_by = $2
			FROM (SELECT bill_id, SUM(amount)::bigint AS total FROM mod_finance.charges WHERE tenant_id = core.rls_tenant_id() AND bill_id = ANY($1::uuid[]) GROUP BY bill_id) s
			WHERE b.tenant_id = core.rls_tenant_id() AND b.id = s.bill_id AND b.bill_on IS NOT NULL`, bills, tx.Person().UserID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			DELETE FROM mod_finance.entries b WHERE b.tenant_id = core.rls_tenant_id() AND b.id = ANY($1::uuid[]) AND b.bill_on IS NOT NULL
				AND NOT EXISTS (SELECT 1 FROM mod_finance.charges c WHERE c.tenant_id = b.tenant_id AND c.bill_id = b.id)`, bills)

		return err
	})
}

// moveBills follows a change to a card: what nobody paid yet takes its new day and the account that pays now.
func moveBills(ctx context.Context, tx sdk.Tx, card account) error {
	if err := lockCard(ctx, tx, card.ID); err != nil {
		return err
	}

	return tx.WholeAgency(ctx, func() error {
		rows, err := tx.Query(ctx, selectEntries+` AND e.to_account_id = $1 AND e.bill_on IS NOT NULL AND e.paid_on IS NULL ORDER BY e.id FOR UPDATE`, card.ID)
		found, err := sdk.Collect(rows, err, scan)
		if err != nil {
			return err
		}
		for _, before := range found {
			e := before
			e.AccountID, e.Due = card.PaysFrom, card.dueIn(e.Bill)
			if err := e.update(ctx, tx, before); err != nil {
				return err
			}
		}

		return nil
	})
}

// billChoices are the bills in which a purchase may start: the bank decides it, and not always as the closing day says.
func billChoices(tx sdk.Tx, card account, day, now string) ([]sdk.Option, error) {
	usual := card.billOf(day)
	months := []string{}
	for n := -1; n <= upcoming; n++ {
		months = append(months, sdk.AddMonths(usual, n, 1))
	}
	if !slices.Contains(months, now) {
		months = append(months, now)
	}
	slices.Sort(months)
	options := []sdk.Option{}
	for _, month := range months {
		due, err := tx.Date(card.dueIn(month))
		if err != nil {
			return nil, err
		}
		options = append(options, sdk.Option{Value: month, Text: due})
	}

	return options, nil
}

// rebill puts a purchase that somebody changed in its bills again, when the change is about them.
func rebill(ctx context.Context, tx sdk.Tx, e, before entry, card account, chosen string) error {
	all, err := chargesOf(ctx, tx, e.ID)
	if err != nil {
		return err
	}
	first := all[0].month
	if chosen != "" && chosen != first {
		first = chosen
	} else if e.Paid != before.Paid || e.AccountID != before.AccountID {
		first = card.billOf(e.Paid)
	}
	if first == all[0].month && e.Amount == before.Amount && e.Parts == before.Parts && e.AccountID == before.AccountID {
		return nil
	}
	left, err := takeOut(ctx, tx, e.ID)
	if err != nil {
		return err
	}
	if err := place(ctx, tx, e, card, first); err != nil {
		return err
	}
	if err := recount(ctx, tx, left); err != nil {
		return err
	}

	var changed changes
	changed.add("bill", all[0].due, card.dueIn(first))

	return changed.log(ctx, tx, "entry_id", e.ID)
}

// reckon compares what the bank charged with the purchases of a bill. What nobody wrote down becomes an expense of the card,
// in the category that the person says, so that the profit has it too. A bank that charged less means that some purchase is
// wrong, or in another bill, and only a person knows which.
func (e *entry) reckon(ctx context.Context, tx sdk.Tx, card account, values sdk.Values) error {
	charged, err := amountIn("charged", values.Get("charged"), card)
	if err != nil || charged == e.Amount {
		return err
	}
	if charged < e.Amount {
		return &sdk.FieldError{Field: "charged", Key: "finance.errors.bill_less"}
	}
	category := values.Get("difference")
	if category == "" {
		return &sdk.FieldError{Field: "difference", Key: "finance.errors.bill_difference"}
	}
	title, err := tx.Text("finance.entry.bill_difference", map[string]any{"bill": e.Title})
	if err != nil {
		return err
	}
	if runes := []rune(title); len(runes) > maxTitle {
		title = string(runes[:maxTitle])
	}
	day := min(e.Paid, e.Due)
	rest := entry{
		ID: sdk.NewID(), Kind: kindOut, Title: title, AccountID: card.ID, Currency: card.Currency, Amount: charged - e.Amount,
		CategoryID: category, Belongs: monthOf(day), Paid: day, Parts: 1,
	}
	if err := rest.elsewhere(ctx, tx); err != nil {
		return err
	}
	if err := rest.insert(ctx, tx); err != nil {
		return err
	}
	if err := place(ctx, tx, rest, card, e.Bill); err != nil {
		return err
	}
	e.Amount, e.ToAmount = charged, charged

	return nil
}

// billFacts are what the page of a purchase says about when its money leaves.
func (e entry) billFacts(tx sdk.Tx, all []charge) (facts []sdk.Fact, err error) {
	if e.Parts > 1 {
		times, err := tx.Text("finance.entry.times", map[string]any{"count": e.Parts})
		if err != nil {
			return nil, err
		}
		facts = append(facts, sdk.Fact{Label: "finance.entry.parts", Cell: sdk.TextCell(times)}, sdk.Fact{Label: "finance.entry.part_amount", Cell: sdk.MoneyCell(all[0].amount, e.Currency)})
	}
	label := "finance.entry.bill_first"
	if e.Parts == 1 {
		label = "finance.entry.bill_due"
	}

	return append(facts, sdk.Fact{Label: label, Cell: sdk.DateCell(all[0].due)}), nil
}

// hidesTeam says whether a bill has something of the team that the person may not see, so that the purchases do not add up.
func hidesTeam(ctx context.Context, tx sdk.Tx, bill string, set categorySet) (some bool, err error) {
	hidden := set.hidden(tx)
	if len(hidden) == 0 {
		return false, nil
	}
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM mod_finance.charges c JOIN mod_finance.entries p ON p.tenant_id = c.tenant_id AND p.id = c.entry_id
			WHERE c.tenant_id = core.rls_tenant_id() AND c.bill_id = $1 AND p.category_id = ANY($2::text[]))`, bill, hidden).Scan(&some)

	return some, err
}

// span turns a choice of a filter of dates into its first and last day, or into nothing.
func span(choice, today string) (from, to string) {
	switch choice {
	case sdk.DayToday:
		return today, today
	case sdk.DayWeek:
		return today, sdk.AddDays(today, 7)
	case sdk.DayMonth:
		return monthOf(today), lastDay(monthOf(today))
	}
	from, to, ok := strings.Cut(choice, "..")
	if !ok {
		return "", ""
	}

	return cmp.Or(from, "-infinity"), cmp.Or(to, "infinity")
}

// cardFields ask in how many parts a purchase is. The bill is a question only for one that exists: the closing day answers it.
func (e entry) cardFields(ctx context.Context, tx sdk.Tx, fields []sdk.Field, card account, edits bool) ([]sdk.Field, error) {
	parts := sdk.Field{Name: "parts", Kind: sdk.FieldSelect, Label: "finance.entry.parts", Hint: "finance.entry.parts_help", Required: true, Value: []string{strconv.Itoa(max(e.Parts, 1))}, Half: true}
	for n := 1; n <= max(maxParts, e.Parts); n++ {
		text, err := tx.Text("finance.entry.times", map[string]any{"count": n})
		if err != nil {
			return nil, err
		}
		parts.Options = append(parts.Options, sdk.Option{Value: strconv.Itoa(n), Text: text})
	}
	fields = append(fields, parts)
	if !edits {
		return fields, nil
	}
	all, err := chargesOf(ctx, tx, e.ID)
	if err != nil {
		return nil, err
	}
	options, err := billChoices(tx, card, e.Paid, all[0].month)
	if err != nil {
		return nil, err
	}

	return append(fields, sdk.Field{Name: "bill", Kind: sdk.FieldSelect, Label: "finance.entry.bill_first", Hint: "finance.entry.bill_first_help", Required: true, Options: options, Value: []string{all[0].month}, Half: true}), nil
}

// billForm has what a person decides about a bill. How much it is comes from its purchases.
func billForm(e entry, accounts accountSet, today string) []sdk.Field {
	banks := []sdk.Option{}
	for _, a := range accounts.banks() {
		if a.ID == e.AccountID || a.State == stateActive && a.Currency == e.Currency {
			banks = append(banks, sdk.Option{Value: a.ID, Text: a.Name})
		}
	}
	paid := "no"
	if e.Paid != "" {
		paid = "yes"
	}

	return []sdk.Field{
		{Name: "title", Kind: sdk.FieldText, Label: "finance.entry.name", Required: true, Max: maxTitle, Value: []string{e.Title}},
		{Name: "account", Kind: sdk.FieldSelect, Label: "finance.account.pays_from", Hint: "finance.entry.account_stays", Required: true, Options: banks, Value: []string{e.AccountID}, Half: true},
		{Name: "paid", Kind: sdk.FieldSelect, Label: "finance.entry.bill_paid", Hint: "finance.entry.bill_paid_help", Required: true, Value: []string{paid}, Half: true, Options: []sdk.Option{
			{Value: "yes", Label: "finance.entry.paid_yes"}, {Value: "no", Label: "finance.entry.paid_no"},
		}},
		{Name: "paid_on", Kind: sdk.FieldDate, Label: "finance.entry.paid_on", Required: true, Value: []string{cmp.Or(e.Paid, today)}, Half: true, When: "paid", Is: []string{"yes"}},
		{Name: "note", Kind: sdk.FieldRich, Label: "finance.entry.note", Value: []string{e.Note}},
	}
}

func (e entry) saveBill(ctx context.Context, tx sdk.Tx, values sdk.Values, today string) error {
	before := e
	e.Title, e.Note, e.AccountID, e.Paid = values.Get("title"), values.Get("note"), values.Get("account"), ""
	if values.Get("paid") == "yes" {
		e.Paid = values.Get("paid_on")
	}
	if e.Paid > today {
		return &sdk.FieldError{Field: "paid_on", Key: "finance.errors.paid_later"}
	}

	return e.update(ctx, tx, before)
}
