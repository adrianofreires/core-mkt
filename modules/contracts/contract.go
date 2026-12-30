package contracts

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxTitle  = 160
	maxPieces = 999
	maxGrace  = 90
	recent    = 50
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
	sdk.Deal
	Pieces []piece
}

// piece is how many pieces per month go to a channel.
type piece struct {
	channel, name string
	count         int
}

const selectContracts = `
	SELECT c.id::text, c.code, c.title, c.client_id::text, COALESCE(c.payer_id::text, ''), COALESCE(c.company_id::text, ''), c.type_id, c.owner_id::text,
		c.currency, c.starts_on::text, COALESCE(c.ends_on::text, ''), c.at_end, c.every, c.due_day, c.due_when, c.part, c.split, COALESCE(c.split_from::text, ''),
		c.fine, c.interest, c.grace_days, c.discount, c.state, c.revision
	FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id()`

func scan(row sdk.Scanner, c *contract) error {
	return row.Scan(&c.ID, &c.Code, &c.Title, &c.ClientID, &c.PayerID, &c.CompanyID, &c.TypeID, &c.OwnerID,
		&c.Currency, &c.Start, &c.End, &c.AtEnd, &c.Every, &c.Day, &c.When, &c.Part, &c.Split, &c.First,
		&c.Fine, &c.Interest, &c.Grace, &c.Discount, &c.State, &c.Revision)
}

func scanID(row sdk.Scanner, id *string) error { return row.Scan(id) }

// load reads the lines, the parts, and the pieces of some contracts. For who does not see the values, the query itself
// leaves every amount out, so nothing after it can say one.
func load(ctx context.Context, tx sdk.Tx, found []contract) error {
	at, ids := map[string]*contract{}, []string{}
	for i := range found {
		found[i].Lines = []sdk.DealLine{}
		at[found[i].ID], ids = &found[i], append(ids, found[i].ID)
	}
	if len(ids) == 0 {
		return nil
	}
	type line struct {
		of string
		sdk.DealLine
	}
	rows, err := tx.Query(ctx, `
		SELECT contract_id::text, COALESCE(service_id::text, ''), name, includes, excludes, term, needs, money, bill, quantity,
			CASE WHEN $2 THEN price ELSE 0 END, CASE WHEN $2 THEN percent ELSE 0 END, base, CASE WHEN $2 THEN least ELSE 0 END
		FROM mod_contracts.contract_lines WHERE contract_id = ANY($1::uuid[]) ORDER BY contract_id, position`, ids, sees(tx))
	lines, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *line) error {
		return row.Scan(&l.of, &l.Service, &l.Name, &l.Includes, &l.Excludes, &l.Term, &l.Needs, &l.Money, &l.Bill, &l.Quantity, &l.Price, &l.Percent, &l.Base, &l.Least)
	})
	if err != nil {
		return err
	}
	for _, one := range lines {
		at[one.of].Lines = append(at[one.of].Lines, one.DealLine)
	}

	type part struct {
		of string
		sdk.Installment
	}
	rows, err = tx.Query(ctx, `
		SELECT contract_id::text, due_on::text, amount FROM mod_contracts.installments
		WHERE contract_id = ANY($1::uuid[]) AND $2 ORDER BY contract_id, position`, ids, sees(tx))
	parts, err := sdk.Collect(rows, err, func(row sdk.Scanner, p *part) error { return row.Scan(&p.of, &p.Due, &p.Amount) })
	if err != nil {
		return err
	}
	for _, one := range parts {
		at[one.of].Parts = append(at[one.of].Parts, one.Installment)
	}

	type counted struct {
		of string
		piece
	}
	rows, err = tx.Query(ctx, `SELECT contract_id::text, channel, name, count FROM mod_contracts.contract_pieces WHERE contract_id = ANY($1::uuid[]) ORDER BY contract_id, position`, ids)
	pieces, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *counted) error { return row.Scan(&c.of, &c.channel, &c.name, &c.count) })
	for _, one := range pieces {
		at[one.of].Pieces = append(at[one.of].Pieces, one.piece)
	}

	return err
}

// find returns sdk.ErrNotFound for a contract that does not exist and for one that the person does not see.
func find(ctx context.Context, tx sdk.Tx, id string) (contract, error) { return one(ctx, tx, id, "") }

// lock is find for a change. Whoever changes the same contract waits.
func lock(ctx context.Context, tx sdk.Tx, id string) (contract, error) {
	return one(ctx, tx, id, " FOR UPDATE")
}

func one(ctx context.Context, tx sdk.Tx, id, how string) (contract, error) {
	found := make([]contract, 1)
	if err := scan(tx.QueryRow(ctx, selectContracts+` AND c.id = $1`+how, id), &found[0]); err != nil {
		return contract{}, err
	}
	err := load(ctx, tx, found)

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
	sees      bool
}

func lookUp(ctx context.Context, tx sdk.Tx, found ...contract) (l lookup, err error) {
	clients, people := []string{}, []string{}
	for _, c := range found {
		clients, people = append(clients, c.ClientID, c.PayerID), append(people, c.OwnerID)
	}
	missing := func(id string) bool { return id == "" }
	clients, people = slices.DeleteFunc(clients, missing), slices.DeleteFunc(people, missing)
	l.sees = sees(tx)
	if l.clients, err = tx.ClientsByID(ctx, clients...); err != nil {
		return l, err
	}
	if l.people, err = tx.People(ctx, people...); err != nil {
		return l, err
	}
	if l.companies, err = tx.Companies(ctx); err != nil {
		return l, err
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

// worth is what the agency charges, by how it charges it.
func (c contract) worth() (parts []sdk.Worth) {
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
		SELECT service_id::text, count(DISTINCT contract_id) FROM mod_contracts.contract_lines
		WHERE tenant_id = core.rls_tenant_id() AND service_id IS NOT NULL GROUP BY 1`)
	counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.id, &c.times) })
	used := map[string]int64{}
	for _, one := range counts {
		used[one.id] = one.times
	}

	return used, err
}
