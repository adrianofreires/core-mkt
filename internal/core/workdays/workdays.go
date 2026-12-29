// Package workdays keeps the days on which each agency works, and its holidays (EM-77).
package workdays

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// MaxName is how long the name of a holiday may be.
	MaxName = 80
	// maxDays is how many days in a row one holiday takes.
	maxDays = 60
	// most is how many holidays an agency keeps, because every count of days reads them all.
	most = 300
)

// Of returns the days on which the agency works. The transaction may be that of anyone in the agency. added are the
// holidays of its Country Packs, so ask modules.Registry.Calendar, which knows them. The ones that somebody typed come
// first: on a day with both, theirs is the name.
func Of(ctx context.Context, tx *sql.Tx, tenant string, added []sdk.Holiday) (c sdk.WorkCalendar, err error) {
	var week string
	if err := tx.QueryRowContext(ctx, `SELECT to_json(work_days)::text FROM core.tenants WHERE id = $1`, tenant).Scan(&week); err != nil {
		return c, fmt.Errorf("workdays: read the week: %w", err)
	}
	if err := json.Unmarshal([]byte(week), &c.Week); err != nil {
		return c, fmt.Errorf("workdays: read the week: %w", err)
	}
	all, err := read(ctx, tx, tenant)
	c.Holidays = []sdk.Holiday{}
	for _, one := range all {
		c.Holidays = append(c.Holidays, one.Holiday)
	}
	c.Holidays = append(c.Holidays, added...)

	return c, err
}

// Holiday is one of the list of an agency.
type Holiday struct {
	ID string `json:"id"`
	sdk.Holiday
	// Source is the module that brought it, or empty for one that somebody typed. No module does: those of a Country Pack
	// are calculated, and never stored (EM-96).
	Source string `json:"source"`
}

func read(ctx context.Context, tx *sql.Tx, tenant string) ([]Holiday, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, name, first_day::text, last_day::text, yearly, source FROM core.holidays
		WHERE tenant_id = $1 ORDER BY first_day, id`, tenant)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, h *Holiday) error {
		return row.Scan(&h.ID, &h.Name, &h.From, &h.To, &h.Yearly, &h.Source)
	})
	if err != nil {
		return nil, fmt.Errorf("workdays: read the holidays: %w", err)
	}

	return all, nil
}

// Store changes the holidays of an agency. The caller checks CanManageAgency.
type Store struct{ db *sql.DB }

// NewStore returns a store that logs in as erp_app.
func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) asMember(ctx context.Context, p *auth.Principal, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, nil, fn)
}

// List returns every holiday of the agency, and the days of the week on which it works.
func (s *Store) List(ctx context.Context, p *auth.Principal) (all []Holiday, week []int, err error) {
	err = s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) (err error) {
		if all, err = read(ctx, tx, p.TenantID); err != nil {
			return err
		}
		calendar, err := Of(ctx, tx, p.TenantID, nil)
		week = calendar.Week

		return err
	})

	return all, week, err
}

func refuse(field, key string) error { return &sdk.FieldError{Field: field, Key: key} }

// check returns the holiday as it is saved.
func check(h sdk.Holiday) (sdk.Holiday, error) {
	h.Name = strings.Join(strings.Fields(h.Name), " ")
	if h.To == "" {
		h.To = h.From
	}
	from, wrongFrom := time.Parse(time.DateOnly, h.From)
	to, wrongTo := time.Parse(time.DateOnly, h.To)
	switch {
	case h.Name == "" || len([]rune(h.Name)) > MaxName:
		return h, refuse("name", "core.form.required")
	case wrongFrom != nil || from.Year() < 1900 || from.Year() > 9000:
		return h, refuse("from", "core.holidays.day_missing")
	case wrongTo != nil || to.Before(from):
		return h, refuse("to", "core.holidays.last_before")
	case to.Sub(from) >= maxDays*24*time.Hour:
		return h, refuse("to", "core.holidays.too_long")
	}

	return h, nil
}

// free refuses a holiday on a day that already is one, whose name the browser shows.
func free(h sdk.Holiday, id string, all []Holiday) error {
	others := sdk.WorkCalendar{}
	for _, one := range all {
		if one.ID != id {
			others.Holidays = append(others.Holidays, one.Holiday)
		}
	}
	day, _ := time.Parse(time.DateOnly, h.From) // check has read it.
	for ; day.Format(time.DateOnly) <= h.To; day = day.AddDate(0, 0, 1) {
		if others.HolidayOn(day.Format(time.DateOnly)) != nil {
			return refuse("from", "core.holidays.taken")
		}
	}

	return nil
}

// Create adds a holiday that somebody typed. It returns a [sdk.FieldError] for one that it does not take, and
// auth.ErrForbidden when p may no longer do it.
func (s *Store) Create(ctx context.Context, p *auth.Principal, h sdk.Holiday, ip string) error {
	h, err := check(h)
	if err != nil {
		return err
	}

	return s.change(ctx, p, func(ctx context.Context, tx *sql.Tx, all []Holiday) error {
		if len(all) >= most {
			return refuse("name", "core.holidays.too_many")
		}
		if err := free(h, "", all); err != nil {
			return err
		}
		id := sdk.NewID()
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.holidays (id, tenant_id, name, first_day, last_day, yearly, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $7)`, id, p.TenantID, h.Name, h.From, h.To, h.Yearly, p.UserID); err != nil {
			return fmt.Errorf("workdays: add a holiday: %w", err)
		}

		return auth.AuditChange(ctx, tx, p, "core.holidays.created", "holiday", id, ip, map[string]any{
			"name": h.Name, "from": h.From, "to": h.To, "yearly": h.Yearly,
		})
	})
}

// Update changes a holiday. It also returns auth.ErrNotFound.
func (s *Store) Update(ctx context.Context, p *auth.Principal, id string, h sdk.Holiday, ip string) error {
	h, err := check(h)
	if err != nil {
		return err
	}

	return s.change(ctx, p, func(ctx context.Context, tx *sql.Tx, all []Holiday) error {
		before, err := find(all, id)
		if err != nil || before.Holiday == h {
			return err
		}
		if err := free(h, id, all); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.holidays SET name = $3, first_day = $4, last_day = $5, yearly = $6, updated_at = NOW(), updated_by = $7
			WHERE tenant_id = $1 AND id = $2`, p.TenantID, id, h.Name, h.From, h.To, h.Yearly, p.UserID); err != nil {
			return fmt.Errorf("workdays: change a holiday: %w", err)
		}

		return auth.AuditChange(ctx, tx, p, "core.holidays.changed", "holiday", id, ip, map[string]any{
			"name": auth.Change{From: before.Name, To: h.Name}, "from": auth.Change{From: before.From, To: h.From},
			"to": auth.Change{From: before.To, To: h.To}, "yearly": h.Yearly,
		})
	})
}

// Delete takes a holiday away: its days have work again. It returns auth.ErrNotFound.
func (s *Store) Delete(ctx context.Context, p *auth.Principal, id, ip string) error {
	return s.change(ctx, p, func(ctx context.Context, tx *sql.Tx, all []Holiday) error {
		before, err := find(all, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.holidays WHERE tenant_id = $1 AND id = $2`, p.TenantID, id); err != nil {
			return fmt.Errorf("workdays: delete a holiday: %w", err)
		}

		return auth.AuditChange(ctx, tx, p, "core.holidays.deleted", "holiday", id, ip, map[string]any{
			"name": before.Name, "from": before.From, "to": before.To,
		})
	})
}

func find(all []Holiday, id string) (Holiday, error) {
	for _, one := range all {
		if one.ID == id {
			return one, nil
		}
	}

	return Holiday{}, auth.ErrNotFound
}

// change runs fn with the holidays of now, one change at a time in each agency.
func (s *Store) change(ctx context.Context, p *auth.Principal, fn func(context.Context, *sql.Tx, []Holiday) error) error {
	return s.asMember(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}
		all, err := read(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}

		return fn(ctx, tx, all)
	})
}
