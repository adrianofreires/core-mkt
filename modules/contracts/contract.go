package contracts

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxTitle = 160
	maxGrace = 90
	recent   = 50
)

// What happens on the last day.
const (
	endsWithWarning = "warn"
	endsInRenewal   = "renew"
	endsOpen        = "open"
)

// contract is a row, with its lines when load read them. An empty End is a contract without a last day.
type contract struct {
	ID, Code, Title                               string
	ClientID, PayerID, CompanyID, TypeID, OwnerID string
	Currency, AtEnd, State                        string
	// Template is the one that it began with, only while somebody creates it.
	Template                 string
	Fine, Interest, Discount int64
	Grace, Revision          int
	// Adjust is how the text says that the price rises: with an index, whose name is AdjustName, by AdjustRate, or not at all.
	Adjust, AdjustName   string
	AdjustRate           int64
	AdjustMonths, Notice int
	// AdjustOn is when the next one may be: see nextRise.
	AdjustOn string
	// Kept says that it left the draft once, and SignedOn when, for one that is signed now.
	Kept     bool
	Round    round
	SignedOn string
	// Stops is who does not want it to go on after End.
	Stops, StopsNote string
	// ClosedWhy is why it ended. End is then its last day, and EndedBefore the one that it had.
	ClosedWhy, ClosedNote, AskedOn, EndedBefore string
	Penalty                                     int64
	// Deal is what it said on the first day, with what changed in Later. End is the last day that it has now.
	sdk.Deal
	Terms []term
	// Draft is the addendum that does not count yet, and Refused those that never will.
	Draft   *term
	Refused []term
	Skips   []skip
	// ShownTo is the client who sees it in the portal since ShownOn, or empty: see shown.
	ShownTo, ShownOn string
}

const selectContracts = `
	SELECT c.id::text, c.code, c.title, c.client_id::text, COALESCE(c.payer_id::text, ''), COALESCE(c.company_id::text, ''), c.type_id, c.owner_id::text,
		c.currency, c.starts_on::text, COALESCE(c.ends_on::text, ''), c.at_end, c.every, c.due_day, c.due_when, c.part, c.split, COALESCE(c.split_from::text, ''),
		c.fine, c.interest, c.grace_days, c.discount, c.state, c.revision,
		c.adjust, c.adjust_name, c.adjust_rate, c.adjust_months, c.notice_days, COALESCE(c.adjust_on::text, ''), c.kept,
		COALESCE((SELECT s.signed_on::text FROM mod_contracts.signatures s WHERE s.contract_id = c.id AND s.term_id IS NULL AND s.voids IS NULL
			AND NOT EXISTS (SELECT 1 FROM mod_contracts.signatures v WHERE v.voids = s.id) ORDER BY s.id DESC LIMIT 1), ''),
		c.stops, c.stops_note, c.closed_why, c.closed_note, COALESCE(c.asked_on::text, ''), COALESCE(c.ended_before::text, ''), c.penalty, COALESCE(c.shown_to::text, ''), COALESCE(c.shown_on::text, ''), ` + roundColumns + `
	FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id()`

func scan(row sdk.Scanner, c *contract) error {
	return row.Scan(append([]any{&c.ID, &c.Code, &c.Title, &c.ClientID, &c.PayerID, &c.CompanyID, &c.TypeID, &c.OwnerID,
		&c.Currency, &c.Start, &c.End, &c.AtEnd, &c.Every, &c.Day, &c.When, &c.Part, &c.Split, &c.First,
		&c.Fine, &c.Interest, &c.Grace, &c.Discount, &c.State, &c.Revision,
		&c.Adjust, &c.AdjustName, &c.AdjustRate, &c.AdjustMonths, &c.Notice, &c.AdjustOn, &c.Kept, &c.SignedOn,
		&c.Stops, &c.StopsNote, &c.ClosedWhy, &c.ClosedNote, &c.AskedOn, &c.EndedBefore, &c.Penalty, &c.ShownTo, &c.ShownOn}, c.Round.into()...)...)
}

func scanID(row sdk.Scanner, id *string) error { return row.Scan(id) }

type lineOf struct {
	of string
	sdk.DealLine
}

type partOf struct {
	of string
	sdk.Installment
}

// lineColumns are those of a line, without the amounts when $2 is false.
const lineColumns = `id::text, pieces, COALESCE(service_id::text, ''), name, includes, excludes, term, needs, money, bill, quantity,
	CASE WHEN $2 THEN price ELSE 0 END, CASE WHEN $2 THEN percent ELSE 0 END, base, CASE WHEN $2 THEN least ELSE 0 END`

func scanLine(row sdk.Scanner, l *lineOf) error {
	var pieces []byte
	if err := row.Scan(&l.of, &l.ID, &pieces, &l.Service, &l.Name, &l.Includes, &l.Excludes, &l.Term, &l.Needs, &l.Money, &l.Bill, &l.Quantity, &l.Price, &l.Percent, &l.Base, &l.Least); err != nil {
		return err
	}

	return json.Unmarshal(pieces, &l.Pieces)
}

func scanPart(row sdk.Scanner, p *partOf) error { return row.Scan(&p.of, &p.Due, &p.Amount) }

// load reads the lines, the parts, and the changes of some contracts. For who does not see the values, the query itself
// leaves every amount out, so nothing after it can say one.
func load(ctx context.Context, tx sdk.Tx, found []contract, full bool) error {
	at, ids := map[string]*contract{}, []string{}
	for i := range found {
		found[i].Lines = []sdk.DealLine{}
		at[found[i].ID], ids = &found[i], append(ids, found[i].ID)
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT contract_id::text, `+lineColumns+` FROM mod_contracts.contract_lines WHERE contract_id = ANY($1::uuid[]) ORDER BY contract_id, position`, ids, full)
	lines, err := sdk.Collect(rows, err, scanLine)
	if err != nil {
		return err
	}
	for _, one := range lines {
		at[one.of].Lines = append(at[one.of].Lines, one.DealLine)
	}

	rows, err = tx.Query(ctx, `SELECT contract_id::text, due_on::text, amount FROM mod_contracts.installments WHERE contract_id = ANY($1::uuid[]) AND $2 ORDER BY contract_id, position`, ids, full)
	parts, err := sdk.Collect(rows, err, scanPart)
	if err != nil {
		return err
	}
	for _, one := range parts {
		at[one.of].Parts = append(at[one.of].Parts, one.Installment)
	}

	if err := loadSkips(ctx, tx, at, ids, full); err != nil {
		return err
	}

	return loadTerms(ctx, tx, at, ids, full)
}

// find returns sdk.ErrNotFound for a contract that does not exist and for one that the person does not see.
func find(ctx context.Context, tx sdk.Tx, id string) (contract, error) {
	return one(ctx, tx, id, "", sees(tx))
}

// lock is find for a change. Whoever changes the same contract waits.
func lock(ctx context.Context, tx sdk.Tx, id string) (contract, error) {
	return one(ctx, tx, id, " FOR UPDATE", sees(tx))
}

func one(ctx context.Context, tx sdk.Tx, id, how string, full bool) (contract, error) {
	found := make([]contract, 1)
	if err := scan(tx.QueryRow(ctx, selectContracts+` AND c.id = $1`+how, id), &found[0]); err != nil {
		return contract{}, err
	}
	err := load(ctx, tx, found, full)

	return found[0], err
}

func some(ctx context.Context, tx sdk.Tx, ids []string) ([]contract, error) {
	rows, err := tx.Query(ctx, selectContracts+` AND c.id = ANY($1::uuid[]) ORDER BY c.id DESC`, ids)

	return sdk.Collect(rows, err, scan)
}

// lookup holds what the Core knows about some contracts.
type lookup struct {
	clients   map[string]sdk.Client
	people    map[string]sdk.Person
	companies []sdk.Company
	types     typeSet
	// channels are those of the tasks as the agency calls them now, for the contracts that have pieces.
	channels map[string]string
	sees     bool
	today    string
}

func lookUp(ctx context.Context, tx sdk.Tx, found ...contract) (l lookup, err error) {
	clients, people := []string{}, []string{}
	for _, c := range found {
		clients, people = append(clients, c.ClientID, c.PayerID), append(people, c.OwnerID)
	}
	missing := func(id string) bool { return id == "" }
	clients, people = slices.DeleteFunc(clients, missing), slices.DeleteFunc(people, missing)
	l.sees = sees(tx)
	if l.today, err = tx.Today(ctx); err != nil {
		return l, err
	}
	if l.clients, err = tx.ClientsByID(ctx, clients...); err != nil {
		return l, err
	}
	if l.people, err = tx.People(ctx, people...); err != nil {
		return l, err
	}
	if l.companies, err = tx.Companies(ctx); err != nil {
		return l, err
	}
	if slices.ContainsFunc(found, contract.countsPieces) {
		if l.channels, err = channelsOf(ctx, tx); err != nil {
			return l, err
		}
	}
	l.types, err = typesOf(ctx, tx)

	return l, err
}

func (l lookup) company(id string) string {
	for _, one := range l.companies {
		if one.ID == id {
			return one.Name
		}
	}

	return ""
}

// worth is what the agency charges on a day, by how it charges it.
func (c contract) worth(day string) (parts []sdk.Worth) {
	c = c.on(day)
	if sum := c.Sum(sdk.BillMonthly, sdk.MoneyAgency); sum > 0 {
		parts = append(parts, sdk.Worth{Label: "contracts.worth.month", Amount: sum, Currency: c.Currency})
	}
	if sum := c.Sum(sdk.BillOnce, sdk.MoneyAgency); sum > 0 {
		parts = append(parts, sdk.Worth{Label: "contracts.worth.once", Amount: sum, Currency: c.Currency})
	}
	for _, share := range c.Shares() {
		parts = append(parts, sdk.Worth{Label: "contracts.worth.share", Percent: share.Percent, Currency: c.Currency})
	}

	return parts
}

func briefs(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
	found, err := some(ctx, tx, ids)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	clients := []string{}
	for _, c := range found {
		clients = append(clients, c.ClientID)
	}
	known, err := tx.ClientsByID(ctx, clients...)
	all := map[string]sdk.Brief{}
	for _, c := range found {
		all[c.ID] = sdk.Brief{Title: c.Title, Place: known[c.ClientID].Name, Due: c.End}
	}

	return all, err
}

func crowd(ctx context.Context, tx sdk.Tx, id string) (sdk.Crowd, error) {
	found, err := some(ctx, tx, []string{id})
	if err != nil {
		return sdk.Crowd{}, err
	}
	if len(found) == 0 {
		return sdk.Crowd{}, sdk.ErrNotFound
	}

	return sdk.Crowd{All: []string{found[0].OwnerID}, Near: []string{found[0].OwnerID}}, nil
}

// keeps lets whoever writes contracts change the files of those that they see.
func keeps(ctx context.Context, tx sdk.Tx, ids []string) ([]string, error) {
	if !tx.Can(write) {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT c.id::text FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id() AND c.id = ANY($1::uuid[])`, ids)

	return sdk.Collect(rows, err, scanID)
}

func ofClient(ctx context.Context, tx sdk.Tx, client string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id() AND c.client_id = $1`, client)

	return sdk.Collect(rows, err, scanID)
}

func clientsOf(ctx context.Context, tx sdk.Tx, ids []string) (map[string]string, error) {
	found, err := some(ctx, tx, ids)
	clients := map[string]string{}
	for _, c := range found {
		clients[c.ID] = c.ClientID
	}

	return clients, err
}

// servicesUsed counts the contracts that have each service of the catalog.
func servicesUsed(ctx context.Context, tx sdk.Tx) (map[string]int64, error) {
	type count struct {
		id    string
		times int64
	}
	rows, err := tx.Query(ctx, `
		SELECT service_id::text, count(DISTINCT contract_id) FROM (
			SELECT service_id, contract_id FROM mod_contracts.contract_lines WHERE tenant_id = core.rls_tenant_id()
			UNION ALL SELECT service_id, contract_id FROM mod_contracts.term_lines WHERE tenant_id = core.rls_tenant_id()
		) used WHERE service_id IS NOT NULL GROUP BY 1`)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.times) })
	used := map[string]int64{}
	for _, one := range counts {
		used[one.id] = one.times
	}

	return used, err
}

// currenciesUsed counts the contracts in each currency, for who may know their values.
func currenciesUsed(ctx context.Context, tx sdk.Tx) (map[string]int64, error) {
	used := map[string]int64{}
	if !sees(tx) {
		return used, nil
	}
	type count struct {
		code  string
		times int64
	}
	rows, err := tx.Query(ctx, `SELECT currency, count(*) FROM mod_contracts.contracts WHERE tenant_id = core.rls_tenant_id() GROUP BY 1`)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.code, &c.times) })
	for _, one := range counts {
		used[one.code] = one.times
	}

	return used, err
}
