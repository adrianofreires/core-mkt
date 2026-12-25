package modules

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxSaved      = 30 // Of a person, in one list.
	maxSavedName  = 60
	maxSavedBytes = 8 << 10
)

// SavedFilter is a set of filters that a person keeps for themselves. Values are those of
// [sdk.ListQuery.Filters].
type SavedFilter struct {
	ID     string              `json:"id"`
	Name   string              `json:"name"`
	Values map[string][]string `json:"values"`
}

// SavedFilters lists those of the person for a list, by name.
func SavedFilters(ctx context.Context, tx sdk.Tx, res *Resource) ([]SavedFilter, error) {
	r := tx.(*request)
	rows, err := r.tx.QueryContext(ctx, `
		SELECT id::text, name, filters::text FROM core.saved_filters
		WHERE tenant_id = $1 AND membership_id = $2 AND list_key = $3 ORDER BY LOWER(name)`,
		r.tenant(), r.who.Principal.MembershipID, res.ListKey())

	return sdk.Collect(rows, err, func(row sdk.Scanner, f *SavedFilter) error {
		var values string
		if err := row.Scan(&f.ID, &f.Name, &values); err != nil {
			return err
		}

		return json.Unmarshal([]byte(values), &f.Values)
	})
}

// SaveFilter keeps the filters under a name. The same name takes the place of the one before.
func SaveFilter(ctx context.Context, db *sql.DB, who Who, res *Resource, name string, values map[string][]string) error {
	p := who.Principal
	if !res.Allows(p) {
		return sdk.ErrNotFound
	}
	name = strings.TrimSpace(name)
	text, err := json.Marshal(values)
	switch {
	case err != nil:
		return err
	case name == "":
		return &sdk.FieldError{Field: "name", Key: "core.form.required"}
	case utf8.RuneCountInString(name) > maxSavedName, len(text) > maxSavedBytes, len(values) == 0:
		return &sdk.FieldError{Field: "name", Key: "core.filters.too_long"}
	}

	return asMember(ctx, db, p, func(ctx context.Context, tx *sql.Tx) error {
		var others int
		if err := tx.QueryRowContext(ctx, `
			SELECT count(*) FROM core.saved_filters
			WHERE tenant_id = $1 AND membership_id = $2 AND list_key = $3 AND LOWER(name) <> LOWER($4)`,
			p.TenantID, p.MembershipID, res.ListKey(), name).Scan(&others); err != nil {
			return err
		}
		if others >= maxSaved {
			return &sdk.FieldError{Field: "name", Key: "core.filters.too_many"}
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.saved_filters (id, tenant_id, membership_id, list_key, name, filters) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id, membership_id, list_key, LOWER(name)) DO UPDATE
			SET name = EXCLUDED.name, filters = EXCLUDED.filters, updated_at = NOW()`,
			sdk.NewID(), p.TenantID, p.MembershipID, res.ListKey(), name, string(text))

		return err
	})
}

// DeleteFilter forgets a set of filters of the person.
func DeleteFilter(ctx context.Context, db *sql.DB, who Who, id string) error {
	return asMember(ctx, db, who.Principal, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			DELETE FROM core.saved_filters WHERE tenant_id = $1 AND membership_id = $2 AND id = $3`,
			who.Principal.TenantID, who.Principal.MembershipID, id)

		return err
	})
}
