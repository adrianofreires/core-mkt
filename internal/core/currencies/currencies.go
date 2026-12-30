// Package currencies says in which ones an agency charges (EM-107). Nothing in the system converts an amount from one to
// another, and nothing adds up two of them.
package currencies

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// MaxOthers is how many an agency may have besides the main one, as in the database.
const MaxOthers = 20

// Of returns those of an agency, with the main one first.
func Of(ctx context.Context, tx *sql.Tx, tenant string) ([]string, error) {
	var main, others string
	if err := tx.QueryRowContext(ctx, `
		SELECT default_currency, ARRAY_TO_STRING(other_currencies, ' ') FROM core.tenants WHERE id = $1`, tenant).Scan(&main, &others); err != nil {
		return nil, fmt.Errorf("currencies: read: %w", err)
	}

	return append([]string{cmp.Or(main, "USD")}, strings.Fields(others)...), nil
}

// With are the choices for an amount that already is in another currency, which stays after the agency takes it away.
func With(all []string, now ...string) []string {
	all = slices.Clone(all)
	for _, one := range now {
		if one != "" && !slices.Contains(all, one) {
			all = append(all, one)
		}
	}

	return all
}

// Use counts what has an amount in each currency. Text is a key that takes {count}.
type Use struct {
	Text   string           `json:"text"`
	Counts map[string]int64 `json:"counts"`
}

// Used counts the services, the clients and, for whoever sees them, the values of an hour of an agency.
func Used(ctx context.Context, tx *sql.Tx, tenant string, rates bool) (all []Use, err error) {
	type row struct {
		code  string
		count int64
	}
	err = rls.AsSystem(ctx, tx, func() error {
		for _, one := range []struct {
			text, query string
			shown       bool
		}{
			{"core.agency.currency_services", `
				SELECT code, count(*) FROM (
					SELECT currency::text AS code FROM core.services WHERE tenant_id = $1 AND removed_at IS NULL AND price > 0
					UNION ALL
					SELECT p->>'currency' FROM core.services, JSONB_ARRAY_ELEMENTS(more_prices) p WHERE tenant_id = $1 AND removed_at IS NULL) s
				GROUP BY code`, true},
			{"core.agency.currency_clients", `
				SELECT p.default_currency::text, count(*) FROM core.parties p
				WHERE p.tenant_id = $1 AND p.default_currency IS NOT NULL AND p.deleted_at IS NULL AND p.status = 'active'
				  AND EXISTS (SELECT 1 FROM core.party_roles r WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'client')
				GROUP BY 1`, true},
			{"core.agency.currency_rates", `
				SELECT code, count(*) FROM (
					SELECT currency::text AS code FROM core.hour_values WHERE tenant_id = $1 AND rate > 0
					UNION ALL
					SELECT currency::text FROM core.work_terms WHERE tenant_id = $1 AND rate > 0) r
				GROUP BY code`, rates},
		} {
			if !one.shown {
				continue
			}
			rows, err := tx.QueryContext(ctx, one.query, tenant)
			found, err := sdk.Collect(rows, err, func(s sdk.Scanner, r *row) error { return s.Scan(&r.code, &r.count) })
			if err != nil {
				return err
			}
			use := Use{one.text, map[string]int64{}}
			for _, r := range found {
				use.Counts[r.code] = r.count
			}
			all = append(all, use)
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("currencies: count the uses: %w", err)
	}

	return all, nil
}
