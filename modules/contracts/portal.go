package contracts

import (
	"cmp"
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// What a client sees of a contract in the portal (EM-113) is what both sides agreed on: the services, the amounts, the dates,
// and what changed. The column shown_to has the client and not a yes, and the policy contracts_portal decides it. What the
// agency only knows by itself never goes there: who answers for it, why it wrote an addendum, why it let an adjustment pass,
// and what it noted about the end.

// endingSoon is how many days before the last one the client hears of it, and endsFor starts the ID of that chore.
const (
	endingSoon = 30
	endsFor    = "ends:"
)

func portal() *sdk.Portal {
	return &sdk.Portal{
		// Whoever writes a contract sees its values, and only they decide that the client does.
		Area: "contracts", Path: "contracts", Permission: write, Papers: true, Sees: sees,
		Views: portalViews, Show: showInPortal, List: portalContracts, Open: portalContract,
		Crowd: func(ctx context.Context, tx sdk.Tx, id string) ([]string, error) {
			found, err := some(ctx, tx, []string{id})
			if err != nil || len(found) == 0 {
				return nil, cmp.Or(err, sdk.ErrNotFound)
			}

			return []string{found[0].OwnerID}, nil
		},
	}
}

func portalViews(ctx context.Context, tx sdk.Tx, ids ...string) (map[string]sdk.PortalView, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	found, err := some(ctx, tx, ids)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	if err := load(ctx, tx, found, sees(tx)); err != nil {
		return nil, err
	}
	clients := []string{}
	for _, c := range found {
		clients = append(clients, c.ClientID)
	}
	known, err := tx.ClientsByID(ctx, clients...)
	views := map[string]sdk.PortalView{}
	for _, c := range found {
		view := sdk.PortalView{Client: c.ClientID, Marked: c.shown(), Since: c.ShownOn, State: c.portalState(today)}
		switch {
		case known[c.ClientID].Lead:
			view.Why = "contracts.contract.portal_lead"
		case c.State == draft:
			view.Why = "contracts.contract.portal_not_yet"
		}
		if c.State == awaiting || c.State == refused {
			view.Waits = append(view.Waits, sdk.PortalPaper{Kind: kind, ID: c.ID})
		}
		if c.Draft != nil && c.Draft.State != draft {
			view.Waits = append(view.Waits, sdk.PortalPaper{Kind: kindAddendum, ID: c.Draft.ID})
		}
		view.Shown = view.Marked && view.Why == ""
		views[c.ID] = view
	}

	return views, err
}

// shown reports whether somebody showed the contract to the client that it has now.
func (c contract) shown() bool { return c.ShownTo != "" && c.ShownTo == c.ClientID }

func showInPortal(ctx context.Context, tx sdk.Tx, id string, on bool) (string, error) {
	c, err := lock(ctx, tx, id)
	if err != nil {
		return "", err
	}
	views, err := portalViews(ctx, tx, id)
	if err != nil {
		return c.Title, err
	}
	switch view := views[id]; {
	case !sees(tx):
		return c.Title, sdk.ErrNotFound
	case view.Marked == on:
		return c.Title, sdk.ErrUnchanged
	case on && view.Why != "":
		return c.Title, &sdk.FieldError{Field: "portal", Key: view.Why}
	}
	day, err := tx.Today(ctx)
	if err != nil {
		return c.Title, err
	}
	word := "portal_hidden"
	if on {
		word = "portal_shown"
	}
	if err := (changes{{action: word}}).log(ctx, tx, id); err != nil {
		return c.Title, err
	}
	_, err = tx.Exec(ctx, `UPDATE mod_contracts.contracts SET shown_to = CASE WHEN $2 THEN client_id END, shown_on = CASE WHEN $2 THEN $3::date END WHERE id = $1`, id, on, day)

	return c.Title, err
}

// portalState is what the client reads of a situation.
func (c contract) portalState(today string) sdk.PortalState {
	switch c.situation(today) {
	case draft, awaiting:
		return sdk.PortalWaiting
	case refused, "over", "closed":
		return sdk.PortalEnded
	}

	return sdk.PortalRunning
}

// From here on, everything runs as a contact, for whom the policies hide the drafts. A person who sees a contract in the
// portal sees its values, so full is always true.

func portalContracts(ctx context.Context, tx sdk.Tx, q sdk.PortalQuery) (*sdk.PortalList, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectContracts+` ORDER BY c.starts_on DESC, c.id DESC`)
	found, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	if err := load(ctx, tx, found, true); err != nil {
		return nil, err
	}
	list := &sdk.PortalList{}
	for _, c := range found {
		if q.IDs != nil && !slices.Contains(q.IDs, c.ID) {
			continue
		}
		item, err := c.inPortal(tx, today)
		if err != nil {
			return nil, err
		}
		over := item.State == sdk.PortalEnded
		if over {
			list.Ended++
		} else {
			list.Open++
		}
		if q.Every || over == q.Done {
			list.Items = append(list.Items, item)
		}
	}

	return list.Cut(q.Limit), nil
}

// inPortal is what a list says about a contract.
func (c contract) inPortal(tx sdk.Tx, today string) (sdk.PortalItem, error) {
	state := c.portalState(today)
	dates := sdk.PeriodCell(c.Start, c.End)
	item := sdk.PortalItem{ID: c.ID, Title: c.Title, Code: c.Code, State: state, Dates: &dates, Says: &sdk.Notice{Key: "contracts.portal.says_" + string(state)}}
	switch {
	case c.State == refused:
		item.Says.Key = "contracts.portal.says_refused"
	case c.situation(today) == "coming":
		says, err := dated(tx, "contracts.portal.says_coming", c.Start)
		if err != nil {
			return item, err
		}
		item.Says = &says
	}
	if c.State == awaiting {
		item.Waits = append(item.Waits, sdk.PortalPaper{Kind: kind, ID: c.ID})
	}
	if c.held() {
		item.Waits = append(item.Waits, sdk.PortalPaper{Kind: kindAddendum, ID: c.Draft.ID})
	}

	return item, nil
}

func portalContract(ctx context.Context, tx sdk.Tx, id string) (*sdk.PortalItem, error) {
	c, err := one(ctx, tx, id, "", true)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	item, err := c.inPortal(tx, today)
	if err != nil {
		return nil, err
	}
	if c.counts() {
		item.Paper = &sdk.PortalPaper{Kind: kind, ID: c.ID, Label: "contracts.contract.portal_download"}
	}
	now := c.on(max(today, c.Start))
	table := lookup{sees: true, today: today}.services(now)
	table.Label, table.Table.Open = "contracts.portal.services", true
	if item.State == sdk.PortalEnded {
		table.Label = "contracts.portal.services_then"
	}
	item.Table = &table
	if item.Facts, err = c.agreedOn(ctx, tx, item.State == sdk.PortalEnded); err != nil {
		return nil, err
	}
	if c.counts() {
		item.Past, err = c.pastFor(tx)
	}

	return &item, err
}

func monthlyCell(sum int64, currency string) sdk.Cell {
	return sdk.WorthCell([]sdk.Worth{{Label: "contracts.worth.month", Amount: sum, Currency: currency}})
}

// agreedOn has what both sides wrote about the dates and the price. The rules about the future leave with a contract that ended.
func (c contract) agreedOn(ctx context.Context, tx sdk.Tx, over bool) (facts []sdk.Fact, err error) {
	add := func(label string, cell sdk.Cell) {
		facts = append(facts, sdk.Fact{Label: "contracts.portal." + label, Cell: cell})
	}
	companies, err := tx.Companies(ctx)
	if err != nil {
		return nil, err
	}
	if name := (lookup{companies: companies}).company(c.CompanyID); name != "" {
		add("company", sdk.TextCell(name))
	}
	add("dates", sdk.PeriodCell(c.Start, c.End))
	if over {
		return facts, nil
	}
	switch {
	case c.End == "":
	case c.Stops != "", c.ClosedWhy != "":
		add("at_end", sdk.LabelCell("contracts.portal.at_end_warn"))
	default:
		add("at_end", sdk.LabelCell("contracts.portal.at_end_"+c.AtEnd))
	}
	if c.Adjust != "" {
		rule, err := c.rule(tx)
		if err != nil {
			return nil, err
		}
		add("adjust", sdk.TextCell(rule))
		if c.inForce() && c.AdjustOn != "" {
			add("adjust_on", sdk.DateCell(c.AdjustOn))
		}
	}
	if c.Notice > 0 {
		add("notice", sdk.Cell{Kind: "text", Label: "contracts.portal.notice_days", Values: map[string]any{"count": c.Notice}})
	}

	return facts, nil
}

// pastFor has the changes, the last one first. The reason of an addendum is not there: the form promises that only the team
// reads it.
func (c contract) pastFor(tx sdk.Tx) (all []sdk.PortalPast, err error) {
	for _, one := range slices.Backward(c.periods()) {
		from, err := dated(tx, "contracts.portal.from", cmp.Or(one.Start, c.Start))
		if err != nil {
			return nil, err
		}
		change := sdk.PortalPast{Title: one.name(tx), Lines: []sdk.Cell{{Kind: "text", Label: from.Key, Values: from.Values}}}
		if sum := one.Sum(sdk.BillMonthly, sdk.MoneyAgency); sum > 0 {
			change.Lines = append(change.Lines, monthlyCell(sum, c.Currency))
			if one.Kind == "start" {
				change.Title = sdk.LabelCell("contracts.portal.start")
			}
		}
		if one.Source != "" {
			change.Lines = append(change.Lines, sdk.TextCell(one.Source))
		}
		if one.Kind == termAddendum {
			change.Paper = &sdk.PortalPaper{Kind: kindAddendum, ID: one.ID, Label: "contracts.portal.addendum"}
		}
		all = append(all, change)
	}

	return all, nil
}

// The client hears that a contract ends, once for each last day, and only when it really ends.
const isDueToTell = `c.shown_to = c.client_id AND ` + isSigned + ` AND (c.at_end = 'warn' OR c.stops <> '' OR c.closed_why <> '')
	AND c.ends_on BETWEEN $1::date AND $1::date + $2::int AND c.end_told_for IS DISTINCT FROM c.ends_on`

func endings(ctx context.Context, tx sdk.Tx, today string) ([]sdk.Chore, error) {
	if hears, err := tx.ClientsHear(ctx, kind, sdk.NewsEnding); err != nil || !hears {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT '`+endsFor+`' || c.id, c.owner_id::text FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id() AND `+isDueToTell+` ORDER BY c.ends_on, c.id LIMIT 200`, today, endingSoon)

	return sdk.Collect(rows, err, func(row sdk.Scanner, c *sdk.Chore) error { return row.Scan(&c.ID, &c.By) })
}

func tellEnding(ctx context.Context, tx sdk.Tx, today, id string) error {
	var due string
	if err := tx.QueryRow(ctx, `SELECT c.id::text FROM mod_contracts.contracts c WHERE `+isDueToTell+` AND c.id = $3 FOR UPDATE SKIP LOCKED`, today, endingSoon, id).Scan(&due); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE mod_contracts.contracts SET end_told_for = ends_on WHERE id = $1`, id); err != nil {
		return err
	}

	return tx.TellClient(ctx, kind, id, sdk.NewsEnding)
}
