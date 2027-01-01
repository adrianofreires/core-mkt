package finance

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The invoices that nobody has to confirm (EM-133). An agency turns it on, and then the system creates, once a day, only what is
// the same as the last invoice of the contract that exists. Whatever is new, such as an adjustment, waits for a person once.

// billsChore is the ID of the chore. Every other one is a series of [module.RunChore].
const billsChore = "bills"

func mayTurn(tx sdk.Tx) bool { return tx.Can(write) && tx.Person().DataScope == sdk.DataScopeAll }

// aloneNow says whether it is on, for who may change it, or nil.
func aloneNow(ctx context.Context, tx sdk.Tx) (*sdk.ReadyAuto, error) {
	return autoOf(ctx, tx, "auto_bills")
}

func turnAlone(ctx context.Context, tx sdk.Tx, on bool) error {
	return turnAuto(ctx, tx, "auto_bills", on)
}

// autoOf reads one of the tables with a row for each agency that turned something on.
func autoOf(ctx context.Context, tx sdk.Tx, table string) (*sdk.ReadyAuto, error) {
	if !mayTurn(tx) {
		return nil, nil
	}
	var by, since string
	err := tx.QueryRow(ctx, `
		SELECT b.set_by::text, (b.set_at AT TIME ZONE (SELECT a.default_timezone FROM core.tenants a WHERE a.id = b.tenant_id))::date::text
		FROM mod_finance.`+table+` b WHERE b.tenant_id = core.rls_tenant_id()`).Scan(&by, &since)
	if errors.Is(err, sdk.ErrNotFound) {
		return &sdk.ReadyAuto{}, nil
	}
	if err != nil {
		return nil, err
	}
	people, err := tx.People(ctx, by)

	return &sdk.ReadyAuto{On: true, By: people[by].Name, Since: since}, err
}

func turnAuto(ctx context.Context, tx sdk.Tx, table string, on bool) error {
	if !mayTurn(tx) {
		return sdk.ErrNotFound
	}
	if !on {
		_, err := tx.Exec(ctx, `DELETE FROM mod_finance.`+table+` WHERE tenant_id = $1`, tx.Person().TenantID)

		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO mod_finance.`+table+` (tenant_id, set_by) VALUES ($1, $2) ON CONFLICT (tenant_id) DO NOTHING`, tx.Person().TenantID, tx.Person().MembershipID)

	return err
}

func aloneChores(ctx context.Context, tx sdk.Tx, today string) ([]sdk.Chore, error) {
	rows, err := tx.Query(ctx, `SELECT 'bills', set_by::text FROM mod_finance.auto_bills WHERE tenant_id = core.rls_tenant_id() AND (ran_on IS NULL OR ran_on < $1::date)`, today)

	return sdk.Collect(rows, err, func(row sdk.Scanner, c *sdk.Chore) error { return row.Scan(&c.ID, &c.By) })
}

// runAlone creates the invoices of a day. It leaves what another server holds.
func runAlone(ctx context.Context, tx sdk.Tx, today string) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT tenant_id::text FROM mod_finance.auto_bills WHERE tenant_id = core.rls_tenant_id() AND (ran_on IS NULL OR ran_on < $1::date) FOR UPDATE SKIP LOCKED`, today).Scan(&id)
	if errors.Is(err, sdk.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if tx.Bills(contractKey) != nil {
		for _, month := range monthsToBill(today) {
			if err := createAlone(ctx, tx, today, month); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec(ctx, `UPDATE mod_finance.auto_bills SET ran_on = $2::date WHERE tenant_id = $1`, id, today)

	return err
}

func createAlone(ctx context.Context, tx sdk.Tx, today, month string) error {
	waiting, _, err := billsOf(ctx, tx, month)
	if err != nil || len(waiting) == 0 {
		return err
	}
	p, err := prepare(ctx, tx, waiting)
	if err != nil {
		return err
	}
	keys := []string{}
	for _, one := range waiting {
		keys = append(keys, one.Key)
	}
	// What somebody cancelled comes back only by hand.
	rows, err := tx.Query(ctx, `SELECT source FROM mod_finance.invoices WHERE tenant_id = core.rls_tenant_id() AND source = ANY($1::text[])`, keys)
	cancelled, err := sdk.Collect(rows, err, scanID)
	if err != nil {
		return err
	}
	answers := []sdk.ReadyAnswer{}
	for _, one := range waiting {
		if slices.Contains(cancelled, one.Key) || one.Due < today || !p.last[lastKey(one.Record, one.Once())].same(one) {
			continue
		}
		item, err := p.item(ctx, tx, one)
		if err != nil {
			return err
		}
		values := sdk.Values{}
		complete := item.Blocked == nil
		for _, field := range item.Fields {
			values[field.Name] = field.Value
			complete = complete && (!field.Required || strings.TrimSpace(values.Get(field.Name)) != "")
		}
		// Another account may be the only one left, which is for a person to choose.
		if complete && values.Get("account") == p.last[lastKey(one.Record, false)].account {
			answers = append(answers, sdk.ReadyAnswer{ID: item.ID, Seen: item.Seen, Does: sdk.ReadyMake, Values: values})
		}
	}
	if len(answers) == 0 {
		return nil
	}

	return makeBills(ctx, tx, month, answers, true)
}

// same says that a charge has nothing that nobody has seen yet.
func (b before) same(one sdk.Bill) bool {
	return !one.Once() && !one.Partial && !one.Mixed && len(one.Shares) == 0 && b.source != "" &&
		b.amount == one.Amount && b.theirs == one.Theirs && b.currency == one.Currency && b.client == one.ClientID &&
		b.fine == one.Fine && b.interest == one.Interest && (b.discount == one.Discount || one.Amount == 0) // A discount is only of the work.
}
