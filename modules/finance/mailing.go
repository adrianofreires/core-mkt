package finance

import (
	"context"
	"errors"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The system sends the invoices that it created on its own, in an agency that turned it on (EM-152). One that a person made waits for
// that person. Each one goes once, and never after somebody sent it or copied its link. What cannot go tells who turned it on.

const (
	mailsChore = "mails"
	// mailDays is how long before the day when it is due an invoice goes: enough for the client to pay without a hurry.
	mailDays = 10
	// morning is the condition of the hours in which an e-mail may go. Nobody wants an invoice at midnight.
	morning = `EXTRACT(HOUR FROM NOW() AT TIME ZONE (SELECT a.default_timezone FROM core.tenants a WHERE a.id = m.tenant_id)) BETWEEN 8 AND 19`
	// toMail are the invoices that wait for it, on the day $1. What existed before somebody turned it on stays with the team.
	toMail = ` i.tenant_id = m.tenant_id AND i.alone AND i.mailed_on IS NULL AND i.void_reason IS NULL AND i.created_at >= m.set_at
		AND i.due_on BETWEEN $1::date AND $1::date + $2::int`
)

// mailsNow says whether it is on, for who may change it, or nil.
func mailsNow(ctx context.Context, tx sdk.Tx) (*sdk.ReadyAuto, error) {
	return autoOf(ctx, tx, "auto_mails")
}

func turnMails(ctx context.Context, tx sdk.Tx, on bool) error {
	return turnAuto(ctx, tx, "auto_mails", on)
}

// runMails sends one day of them. Another server that looks at the same time finds nothing.
func runMails(ctx context.Context, tx sdk.Tx, today string) error {
	rows, err := tx.Query(ctx, `
		UPDATE mod_finance.invoices SET mailed_on = $1::date WHERE id IN (
			SELECT i.id FROM mod_finance.auto_mails m JOIN mod_finance.invoices i ON`+toMail+` AND m.tenant_id = core.rls_tenant_id() ORDER BY i.due_on, i.id LIMIT 200 FOR UPDATE OF i SKIP LOCKED) RETURNING id::text`, today, mailDays)
	ids, err := sdk.Collect(rows, err, scanID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		i, err := findInvoice(ctx, tx, id)
		if err != nil {
			return err
		}
		if !i.owes() {
			continue
		}
		sent, err := tx.PageSent(ctx, invoiceKind, id)
		if err != nil {
			return err
		}
		if sent {
			continue
		}
		err = tx.SendPage(ctx, invoiceKind, id)
		if _, refused := errors.AsType[*sdk.Refusal](err); refused {
			tx.Tell(sdk.Event{Notice: sdk.NoticeStatus, Kind: invoiceKind, ID: id, To: []string{tx.Person().MembershipID}, Change: &sdk.Change{Label: "finance.invoice.not_mailed"}})

			continue
		}
		if err != nil {
			return err
		}
		if err := (changes{{action: "mailed"}}).log(ctx, tx, "invoice_id", id); err != nil {
			return err
		}
	}

	return nil
}

// invoiceBriefs are for the notices and the reminders.
func invoiceBriefs(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
	rows, err := tx.Query(ctx, selectInvoices+` AND i.id = ANY($1::uuid[])`, ids)
	found, err := sdk.Collect(rows, err, scanInvoice)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	clients, err := tx.ClientsByID(ctx, clientsOwing(found)...)
	all := map[string]sdk.Brief{}
	for _, i := range found {
		all[i.ID] = sdk.Brief{Title: i.Title, Place: clients[i.ClientID].Name, Due: i.Due}
	}

	return all, err
}
