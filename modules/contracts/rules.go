package contracts

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

const roleOwner = "owner"

// rules are the automations of the agency about contracts (EM-106). A day that passes without anybody seeing it costs money, so
// those about one start turned on. None of them says an amount.
func rules() []sdk.Rule {
	roles := []sdk.RuleRole{{Name: roleOwner, Start: true}, {Name: sdk.RuleOwners}}
	ahead := func(start int, choices ...int) *sdk.RuleDays {
		return &sdk.RuleDays{Choices: choices, Start: start, Calendar: true}
	}
	since := func(start int, choices ...int) *sdk.RuleDays {
		return &sdk.RuleDays{Choices: choices, Start: start, Calendar: true, Back: true}
	}

	return []sdk.Rule{
		{Name: "ending", On: true, Repeats: true, Days: ahead(60, 30, 45, 60, 90), Roles: roles, Find: findDue(`c.ends_on`, `c.at_end = 'warn' AND c.stops = ''`)},
		{Name: "notice", On: true, Repeats: true, Once: true, Days: ahead(15, 7, 15, 30), Roles: roles, Find: findDue(`c.ends_on - c.notice_days`, `c.at_end = 'renew' AND c.stops = ''`)},
		{Name: "adjust", On: true, Repeats: true, Days: ahead(30, 15, 30, 45, 60), Roles: roles, Find: findDue(`c.adjust_on`, `COALESCE(NOT `+isOver+`, true)`)},
		{Name: "over", On: true, Repeats: true, Roles: roles, Find: findDue(`c.ends_on`, isOver)},
		{Name: "idle", Repeats: true, Once: true, Days: since(15, 7, 15, 30), Roles: roles, Find: findIdle},
		{Name: "waiting", On: true, Repeats: true, Days: since(7, 3, 7, 15), Roles: roles, Find: findWaiting},
		{Name: "no_pdf", Repeats: true, Days: since(7, 7, 15, 30), Roles: roles, Find: findWithoutPDF},
	}
}

// isOver finds a contract whose last day passed while nobody decided. $1 is today.
const isOver = `(c.ends_on < $1::date AND (c.at_end = 'warn' OR c.stops <> ''))`

// findDue finds the contracts in force with a day until that of the rule. What is over has its own rule, and any other day that
// passed is still something to do only for an adjustment.
func findDue(day, condition string) func(context.Context, sdk.Tx, sdk.RuleQuery) ([]sdk.RuleMatch, error) {
	from := `>= $1::date`
	switch {
	case condition == isOver:
		from = `< $1::date`
	case day == `c.adjust_on`:
		from = `IS NOT NULL`
	}

	return func(ctx context.Context, tx sdk.Tx, q sdk.RuleQuery) ([]sdk.RuleMatch, error) {
		return matchesOf(ctx, tx, `(`+day+`)::text`, isSigned+` AND c.closed_why = '' AND `+day+` `+from+` AND `+day+` <= $2::date AND `+condition, q)
	}
}

// findIdle finds the drafts, also of an addendum, that nobody changes. The history has a line for every change, also to the text.
func findIdle(ctx context.Context, tx sdk.Tx, q sdk.RuleQuery) ([]sdk.RuleMatch, error) {
	const last = `(GREATEST(c.created_at, (SELECT MAX(a.created_at) FROM mod_contracts.activity a WHERE a.contract_id = c.id))
		AT TIME ZONE (SELECT z.default_timezone FROM core.tenants z WHERE z.id = c.tenant_id))::date`

	return matchesOf(ctx, tx, last+`::text`, `(c.state = 'draft' OR c.closed_why = '' AND EXISTS (SELECT 1 FROM mod_contracts.terms t WHERE t.contract_id = c.id AND t.state = 'draft'))
		AND $1::date IS NOT NULL AND `+last+` <= $2::date`, q)
}

// findWaiting finds what people were asked to sign, also an addendum, and where nothing happened for so many days, or whose day
// passed.
func findWaiting(ctx context.Context, tx sdk.Tx, q sdk.RuleQuery) ([]sdk.RuleMatch, error) {
	return matchesOf(ctx, tx, `(SELECT MIN(w.since)::text FROM (SELECT c.waits_since AS since WHERE `+isStuck("c")+`
		UNION ALL SELECT t.waits_since FROM mod_contracts.terms t WHERE t.contract_id = c.id AND `+isStuck("t")+`) w)`,
		`(`+isStuck("c")+` OR c.closed_why = '' AND EXISTS (SELECT 1 FROM mod_contracts.terms t WHERE t.contract_id = c.id AND `+isStuck("t")+`))`, q)
}

func isStuck(of string) string {
	return `(` + of + `.state = 'waiting' AND (` + of + `.waits_since <= $2::date OR ` + of + `.waits_until < $1::date))`
}

// findWithoutPDF finds what somebody signed outside so many days ago, and whose file is not there.
func findWithoutPDF(ctx context.Context, tx sdk.Tx, q sdk.RuleQuery) ([]sdk.RuleMatch, error) {
	found, err := matchesOf(ctx, tx, `(SELECT MAX(s.signed_on)::text FROM mod_contracts.signatures s WHERE s.contract_id = c.id AND s.voids IS NULL)`, isSigned+` AND $1::date IS NOT NULL
		AND (SELECT MAX(s.created_at) FROM mod_contracts.signatures s WHERE s.contract_id = c.id AND s.voids IS NULL)::date <= $2::date`, q)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	ids := []string{}
	for _, one := range found {
		ids = append(ids, one.ID)
	}
	missing, err := withoutPDF(ctx, tx, ids)

	return slices.DeleteFunc(found, func(one sdk.RuleMatch) bool { return !slices.Contains(missing, one.ID) }), err
}

// withoutPDF says which signed contracts have fewer files than signatures.
func withoutPDF(ctx context.Context, tx sdk.Tx, ids []string) (missing []string, err error) {
	files, err := tx.CountFiles(ctx, kind, "application/pdf", ids...)
	if err != nil {
		return nil, err
	}
	type signed struct {
		id    string
		count int
	}
	rows, err := tx.Query(ctx, `
		SELECT c.id::text, 1 + (SELECT count(*) FROM mod_contracts.terms t WHERE t.contract_id = c.id AND t.kind = 'addendum' AND t.state = 'signed')
		FROM mod_contracts.contracts c WHERE c.id = ANY($1::uuid[]) AND `+isSigned, ids)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, s *signed) error { return row.Scan(&s.id, &s.count) })
	for _, one := range all {
		if files[one.id] < one.count {
			missing = append(missing, one.id)
		}
	}

	return missing, err
}

// matchesOf runs in the whole agency. Another day is news.
func matchesOf(ctx context.Context, tx sdk.Tx, day, condition string, q sdk.RuleQuery) ([]sdk.RuleMatch, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text, COALESCE(`+day+`, '') AS day, c.owner_id::text FROM mod_contracts.contracts c WHERE c.tenant_id = core.rls_tenant_id() AND `+condition+` ORDER BY day, c.id`, q.Today, q.Day)

	return sdk.Collect(rows, err, func(row sdk.Scanner, m *sdk.RuleMatch) error {
		var owner string
		err := row.Scan(&m.ID, &m.Due, &owner)
		m.Mark, m.To = m.Due, map[string][]string{roleOwner: {owner}}

		return err
	})
}

// day has the contracts of the person that end, for the summary of the morning.
func day(ctx context.Context, tx sdk.Tx, q sdk.DayQuery) (work sdk.DayWork, err error) {
	read := func(condition string, value any) ([]sdk.DayItem, error) {
		rows, err := tx.Query(ctx, `
			SELECT c.id::text, c.ends_on::text FROM mod_contracts.contracts c
			WHERE c.tenant_id = core.rls_tenant_id() AND c.owner_id = core.rls_membership_id() AND `+isSigned+` AND c.closed_why = '' AND (c.at_end = 'warn' OR c.stops <> '') AND `+condition+`
			ORDER BY c.ends_on, c.id`, value)

		return sdk.Collect(rows, err, func(row sdk.Scanner, item *sdk.DayItem) error { return row.Scan(&item.ID, &item.Due) })
	}
	if work.Items, err = read(`c.ends_on <= $1::date + 1`, q.Today); err != nil {
		return work, err
	}
	work.Deadlines, err = read(`c.ends_on = ANY($1::date[])`, q.Deadlines)

	return work, err
}
