package contracts

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The kinds of change to a contract that is signed (EM-105).
const (
	termAdjust   = "adjust"
	termRenew    = "renew"
	termAddendum = "addendum"
)

const (
	draft   = "draft"
	outside = "outside"
	// soon is how many days before a date the page and the list start to say it, and sooner for a renewal, whose notice
	// comes before.
	soon   = 60
	sooner = 90
)

// term is a change to a contract. Its Lines are all that repeats from Start on, and what an addendum charges once. End is the
// last day that the contract has with it.
type term struct {
	ID, Kind, State         string
	EndedBefore             string
	Source, Reason, Follows string
	Number, Revision        int
	// Kept says that somebody signed it once.
	Kept    bool
	Round   round
	Percent int64
	// Index has the months from which Percent came, when somebody searched them.
	Index []sdk.IndexMonth
	// ByHand is false for a renewal that the system made.
	ByHand bool
	sdk.Deal
}

// loadTerms reads the changes of some contracts. Whoever does not see the values gets only their kinds and their days, and
// never a draft.
func loadTerms(ctx context.Context, tx sdk.Tx, at map[string]*contract, ids []string, full bool) error {
	type row struct {
		of string
		term
		index string
	}
	rows, err := tx.Query(ctx, `
		SELECT contract_id::text, id::text, kind, state, COALESCE(ended_before::text, ''), CASE WHEN $2 THEN source ELSE '' END, CASE WHEN $2 THEN reason ELSE '' END,
			COALESCE(follows::text, ''), number, revision, CASE WHEN $2 THEN percent ELSE 0 END, CASE WHEN $2 THEN index_months ELSE '[]' END::text, created_by IS NOT NULL,
			starts_on::text, COALESCE(ends_on::text, ''), due_day, split, COALESCE(split_from::text, ''), kept, `+roundColumns+`
		FROM mod_contracts.terms WHERE contract_id = ANY($1::uuid[]) AND ($2 OR state = 'signed') ORDER BY contract_id, signed_at, id`, ids, full)
	found, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error {
		return s.Scan(append([]any{&r.of, &r.ID, &r.Kind, &r.State, &r.EndedBefore, &r.Source, &r.Reason, &r.Follows, &r.Number, &r.Revision, &r.Percent, &r.index, &r.ByHand,
			&r.Start, &r.End, &r.Day, &r.Split, &r.First, &r.Kept}, r.Round.into()...)...)
	})
	if err != nil || len(found) == 0 {
		return err
	}
	terms := map[string]*term{}
	for i := range found {
		found[i].Lines = []sdk.DealLine{}
		if err := json.Unmarshal([]byte(found[i].index), &found[i].Index); err != nil {
			return err
		}
		terms[found[i].ID] = &found[i].term
	}
	rows, err = tx.Query(ctx, `SELECT term_id::text, `+lineColumns+` FROM mod_contracts.term_lines WHERE contract_id = ANY($1::uuid[]) ORDER BY term_id, position`, ids, full)
	lines, err := sdk.Collect(rows, err, scanLine)
	if err != nil {
		return err
	}
	for _, one := range lines {
		if t := terms[one.of]; t != nil {
			t.Lines = append(t.Lines, one.DealLine)
		}
	}
	rows, err = tx.Query(ctx, `SELECT term_id::text, due_on::text, amount FROM mod_contracts.term_installments WHERE contract_id = ANY($1::uuid[]) AND $2 ORDER BY term_id, position`, ids, full)
	parts, err := sdk.Collect(rows, err, scanPart)
	if err != nil {
		return err
	}
	for _, one := range parts {
		if t := terms[one.of]; t != nil {
			t.Parts = append(t.Parts, one.Installment)
		}
	}
	for _, one := range found {
		c := at[one.of]
		one.Every, one.When, one.Part = c.Every, c.When, c.Part
		switch {
		case one.over():
			c.Refused = append(c.Refused, one.term)

			continue
		case !one.joined():
			c.Draft = &one.term

			continue
		}
		c.Terms, c.Later = append(c.Terms, one.term), append(c.Later, one.Deal)
	}

	return nil
}

func kindOf(bill string, all []sdk.DealLine) (some []sdk.DealLine) {
	for _, line := range all {
		if (line.Bill == sdk.BillOnce) == (bill == sdk.BillOnce) {
			some = append(some, line)
		}
	}

	return some
}

// standing are the lines that go on, and once those that are charged one time.
func standing(all []sdk.DealLine) []sdk.DealLine { return kindOf("", all) }
func once(all []sdk.DealLine) []sdk.DealLine     { return kindOf(sdk.BillOnce, all) }

// on is the contract as somebody would write it on a day: what repeats then, and all that is charged once.
func (c contract) on(day string) contract {
	if len(c.Later) == 0 {
		return c
	}
	if c.End != "" {
		day = min(day, c.End)
	}
	now := c.On(day)
	lines := append(standing(now.Lines), once(c.Lines)...)
	for _, later := range c.Later {
		if c.End == "" || later.Start <= c.End {
			lines = append(lines, once(later.Lines)...)
		}
	}
	c.Lines, c.Day, c.Later = lines, now.Day, nil

	return c
}

// last is what repeats after the last change, whenever that begins.
func (c contract) last() sdk.Deal {
	if len(c.Terms) == 0 {
		return c.Deal
	}

	return c.Terms[len(c.Terms)-1].Deal
}

func (c contract) lastID() string {
	if len(c.Terms) == 0 {
		return ""
	}

	return c.Terms[len(c.Terms)-1].ID
}

// before is what repeated until a change.
func (c contract) before(id string) sdk.Deal {
	now := c.Deal
	for _, t := range c.Terms {
		if t.ID == id {
			break
		}
		now = t.Deal
	}

	return now
}

// agreed is the last day that the signed contract says, before any change.
func (c contract) agreed() string {
	switch {
	case len(c.Terms) > 0:
		return c.Terms[0].EndedBefore
	case c.ClosedWhy != "":
		return c.EndedBefore
	}

	return c.End
}

// signed is the contract as its text has it, whatever changed later.
func (c contract) signed() contract {
	c.End, c.Later = c.agreed(), nil

	return c
}

func (c contract) inForce() bool { return c.counts() && c.ClosedWhy == "" }

// goesOn says that the text of the contract lets it pass its last day.
func (c contract) goesOn() bool { return c.AtEnd != endsWithWarning && c.Stops == "" }

// lastRise is when the amounts rose for the last time, or when the contract began.
func (c contract) lastRise() string {
	day := c.Start
	for _, t := range c.Terms {
		if t.Percent != 0 {
			day = t.Start
		}
	}

	return day
}

// nextRise is when the next adjustment may be, or empty.
func (c contract) nextRise() string {
	if c.Adjust == "" || !c.inForce() {
		return ""
	}
	day := sdk.AddMonths(c.riseBase(), c.AdjustMonths, 0)
	if c.End != "" && day > c.End && !c.goesOn() {
		return ""
	}

	return day
}

// The situations of a contract. One that not everyone signed has its state.
var situations = []string{draft, awaiting, refused, "coming", "running", "ending", "over", "closed"}

// situation says where a contract is on a day. situationIs chooses the same ones in the database.
func (c contract) situation(today string) string {
	ends := c.End != "" && !c.goesOn()
	switch {
	case !c.counts():
		return c.State
	case c.ClosedWhy != "" && c.End < today:
		return "closed"
	case c.ClosedWhy != "":
		return "ending"
	case c.Start > today:
		return "coming"
	case ends && c.End < today:
		return "over"
	case ends && c.End <= sdk.AddDays(today, soon):
		return "ending"
	}

	return "running"
}

// situationIs is the name of the situation of a contract in a query, with days.today and days.soon.
const situationIs = `CASE WHEN c.state <> 'outside' THEN c.state
	WHEN c.closed_why <> '' THEN CASE WHEN c.ends_on < days.today THEN 'closed' ELSE 'ending' END
	WHEN c.starts_on > days.today THEN 'coming'
	WHEN c.ends_on IS NULL OR c.at_end <> 'warn' AND c.stops = '' THEN 'running'
	WHEN c.ends_on < days.today THEN 'over'
	WHEN c.ends_on <= days.soon THEN 'ending'
	ELSE 'running' END`

func inSituation(where *sdk.Where, today string, chosen []string) {
	where.And(`(SELECT `+situationIs+` FROM (SELECT ?::date AS today, ?::date AS soon) days) = ANY(?::text[])`, today, sdk.AddDays(today, soon), chosen)
}

// settle keeps what the life of a contract changes, and calculates again when the next adjustment may be.
func (c contract) settle(ctx context.Context, tx sdk.Tx) error {
	_, err := tx.Exec(ctx, `
		UPDATE mod_contracts.contracts SET state = $2, kept = kept OR $2 = 'outside', ends_on = NULLIF($3, '')::date, adjust_on = NULLIF($4, '')::date, stops = $5, stops_note = $6,
			closed_why = $7, closed_note = $8, asked_on = NULLIF($9, '')::date, penalty = $10, ended_before = NULLIF($11, '')::date,
			revision = revision + 1, updated_at = NOW(), updated_by = $12
		WHERE id = $1`,
		c.ID, c.State, c.End, c.nextRise(), c.Stops, c.StopsNote, c.ClosedWhy, c.ClosedNote, c.AskedOn, c.Penalty, c.EndedBefore, tx.Person().UserID)

	return err
}

// add puts a change that needs no signature at the end of a contract.
func (c *contract) add(ctx context.Context, tx sdk.Tx, t term) error {
	t.State, t.EndedBefore = joined, c.End
	if err := t.write(ctx, tx, c.ID, true); err != nil {
		return err
	}
	c.join(t)

	return c.settle(ctx, tx)
}

// join is what a change does to a contract that is not saved yet.
func (c *contract) join(t term) {
	c.Terms, c.Later, c.End = append(slices.Clone(c.Terms), t), append(slices.Clone(c.Later), t.Deal), t.End
}

// leave takes the last change away.
func (c *contract) leave() {
	at := len(c.Terms) - 1
	c.End, c.Terms, c.Later = c.Terms[at].EndedBefore, c.Terms[:at], c.Later[:at]
}

func (t *term) write(ctx context.Context, tx sdk.Tx, contractID string, fresh bool) error {
	who := tx.Person()
	if fresh {
		t.ID = sdk.NewID()
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_contracts.terms (id, tenant_id, contract_id, kind, state, number, starts_on, due_day, ended_before, signed_at, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, '')::date, CASE WHEN $5 = 'signed' THEN clock_timestamp() END, CASE WHEN $10 THEN $11::uuid END)`,
			t.ID, who.TenantID, contractID, t.Kind, t.State, t.Number, t.Start, t.Day, t.EndedBefore, t.ByHand, who.UserID); err != nil {
			return err
		}
	} else {
		for _, table := range []string{"term_lines", "term_installments"} {
			if _, err := tx.Exec(ctx, `DELETE FROM mod_contracts.`+table+` WHERE term_id = $1`, t.ID); err != nil {
				return err
			}
		}
	}
	if err := insertLines(ctx, tx, contractID, t.ID, t.Deal); err != nil {
		return err
	}
	index, err := json.Marshal(append([]sdk.IndexMonth{}, t.Index...))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE mod_contracts.terms SET starts_on = $2, ends_on = NULLIF($3, '')::date, due_day = $4, split = $5, split_from = NULLIF($6, '')::date, percent = $7, source = $8, reason = $9,
			follows = NULLIF($10, '')::uuid, revision = CASE WHEN $11 THEN 1 ELSE revision + 1 END, index_months = $12::jsonb, updated_at = NOW()
		WHERE id = $1`, t.ID, t.Start, t.End, t.Day, t.Split, t.First, t.Percent, t.Source, t.Reason, t.Follows, fresh, string(index))

	return err
}

// rises gives some lines a new price. A commission has only its least amount.
func rises(lines []sdk.DealLine, percent int64, chosen func(at int, line sdk.DealLine) bool) []sdk.DealLine {
	all := slices.Clone(lines)
	raise := func(amount int64) int64 { return (amount*(100_00+percent) + 50_00) / 100_00 }
	for i := range all {
		if chosen(i, all[i]) {
			all[i].Price, all[i].Least = raise(all[i].Price), raise(all[i].Least)
		}
	}

	return all
}

func ofAgency(_ int, line sdk.DealLine) bool {
	return line.Bill == sdk.BillMonthly && line.Money == sdk.MoneyAgency
}

// fits says whether the amounts are ones that a deal may have.
func fits(lines []sdk.DealLine) bool {
	var sum int64
	for _, line := range lines {
		if line.Price > sdk.MaxDealAmount || line.Least > sdk.MaxDealAmount || line.Amount() > sdk.MaxDealAmount {
			return false
		}
		sum += line.Amount()
	}

	return sum <= sdk.MaxDealAmount
}

// monthsOf is how many whole months a period has, or 0.
func monthsOf(start, end string) int {
	for months := 1; end != "" && months <= 12*sdk.MaxDealYears; months++ {
		switch last := sdk.DealEnd(start, months); {
		case last == end:
			return months
		case last > end:
			return 0
		}
	}

	return 0
}

// renewed is the next period of a contract, which begins after its last day.
func (c contract) renewed(months int) term {
	t := term{Kind: termRenew, Deal: c.last()}
	t.Lines, t.Parts, t.Split, t.First, t.Later = standing(t.Lines), nil, 1, "", nil
	t.Start = sdk.AddDays(c.End, 1)
	t.End = sdk.DealEnd(t.Start, months)

	return t
}

// sameAgain is the period that a contract has when it renews without anybody: as long as the first one, or without an end.
func (c contract) sameAgain() term {
	t := c.renewed(0)
	if t.End = ""; c.AtEnd == endsOpen {
		return t
	}
	start, end := c.Start, c.agreed()
	if end == "" { // It had no last day until an addendum gave it one.
		start, end = c.last().Start, c.End
	}
	if months := monthsOf(start, end); months > 0 {
		t.End = sdk.DealEnd(t.Start, months)

		return t
	}
	for t.End = t.Start; start < end; start = sdk.AddDays(start, 1) {
		t.End = sdk.AddDays(t.End, 1)
	}

	return t
}

const isDueToRenew = `c.ends_on < $1::date AND ` + isSigned + ` AND c.closed_why = '' AND c.stops = '' AND c.at_end <> 'warn'
	AND NOT EXISTS (SELECT 1 FROM mod_contracts.terms w WHERE w.contract_id = c.id AND w.state = 'waiting')`

// Chores implements sdk.ChoreRunner: a contract whose text says that it goes on does it on the day after its last one, or after
// the answers about an addendum, which was written over what it has now.
func (module) Chores(ctx context.Context, tx sdk.Tx, today string) ([]sdk.Chore, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text, c.owner_id::text FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id() AND `+isDueToRenew+` ORDER BY c.ends_on, c.id LIMIT 200`, today)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *sdk.Chore) error { return row.Scan(&c.ID, &c.By) })
	if err != nil {
		return nil, err
	}
	more, err := endings(ctx, tx, today)

	return append(all, more...), err
}

// RunChore renews one contract, once: a contract that ended long ago renews again the next time.
func (module) RunChore(ctx context.Context, tx sdk.Tx, today, id string) error {
	if of, ends := strings.CutPrefix(id, endsFor); ends {
		if err := tellEnding(ctx, tx, today, of); !errors.Is(err, sdk.ErrNotFound) {
			return err
		}

		return nil
	}
	var due string
	err := tx.QueryRow(ctx, `SELECT c.id::text FROM mod_contracts.contracts c WHERE `+isDueToRenew+` AND c.id = $2 FOR UPDATE SKIP LOCKED`, today, id).Scan(&due)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil // Somebody else has it, or it is not due anymore.
	}
	if err != nil {
		return err
	}
	// The system has no permissions, and what it writes needs the amounts.
	c, err := one(ctx, tx, id, "", true)
	if err != nil {
		return err
	}
	if err := c.add(ctx, tx, c.sameAgain()); err != nil {
		return err
	}

	return changes{{"renewed", "", c.End}}.log(ctx, tx, id)
}
