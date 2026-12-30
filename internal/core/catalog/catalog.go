// Package catalog has the services that the agency sells, with the price that each one usually has (EM-103).
//
// The policies show the table to nobody, because prices are not for everybody: [Store] first checks who asks, and a
// module asks through sdk.Tx, which leaves that check to the module. Whoever takes a service from here keeps a copy, so
// a change to the catalog never reaches a contract that exists.
package catalog

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// MaxServices is how many an agency may have, and MaxImport how many come from a file at once.
	MaxServices = 500
	MaxImport   = MaxServices
)

// Item is a service in the settings.
type Item struct {
	sdk.Service
	Removed bool `json:"removed"`
}

// Store reads and writes the catalog of an agency. Its methods answer auth.ErrForbidden to whoever does not manage it.
type Store struct{ db *sql.DB }

// NewStore returns a store that logs in as erp_app.
func NewStore(db *sql.DB) *Store { return &Store{db} }

func (s *Store) within(ctx context.Context, p *auth.Principal, opts *sql.TxOptions, fn func(context.Context, *sql.Tx) error) error {
	if !p.CanManageServices() {
		return auth.ErrForbidden
	}

	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, opts, func(ctx context.Context, tx *sql.Tx) error {
		return rls.AsSystem(ctx, tx, func() error { return fn(ctx, tx) })
	})
}

// List returns every service by name, with those out of the catalog at the end.
func (s *Store) List(ctx context.Context, p *auth.Principal) (all []Item, err error) {
	err = s.within(ctx, p, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) (err error) {
		all, err = read(ctx, tx, p.TenantID)

		return err
	})

	return all, err
}

func read(ctx context.Context, tx *sql.Tx, tenant string) ([]Item, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, name, includes, excludes, term, needs, money, bill, price, currency, more_prices, percent, base, COALESCE(template::text, ''), removed_at IS NOT NULL
		FROM core.services WHERE tenant_id = $1 ORDER BY removed_at IS NOT NULL, LOWER(name), id`, tenant)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, i *Item) error {
		var first sdk.Money
		var more []byte
		if err := row.Scan(&i.ID, &i.Name, &i.Includes, &i.Excludes, &i.Term, &i.Needs, &i.Money, &i.Bill, &first.AmountMinor, &first.Currency, &more, &i.Percent, &i.Base, &i.Template, &i.Removed); err != nil {
			return err
		}
		if err := json.Unmarshal(more, &i.Prices); err != nil {
			return err
		}
		if first.AmountMinor > 0 {
			i.Prices = slices.Insert(i.Prices, 0, first)
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("catalog: read: %w", err)
	}

	return all, nil
}

// Offered are the services that a form offers, for whoever the caller lets see their prices.
func Offered(ctx context.Context, tx *sql.Tx, tenant string) (all []sdk.Service, err error) {
	all = []sdk.Service{}
	err = rls.AsSystem(ctx, tx, func() error {
		items, err := read(ctx, tx, tenant)
		for _, one := range items {
			if !one.Removed {
				all = append(all, one.Service)
			}
		}

		return err
	})

	return all, err
}

func refuse(field, key string) error { return &sdk.FieldError{Field: field, Key: key} }

// check cleans a service as a line of a deal does, so that whatever the catalog has fits in a contract. now is what the
// catalog had, or nil, and all are the currencies of the agency: a price in another one stays only while it was there.
func check(s, now *sdk.Service, all []string) error {
	if s.Bill == sdk.BillShare {
		s.Money, s.Prices = sdk.MoneyAgency, nil
	}
	s.Prices = slices.DeleteFunc(slices.Clone(s.Prices), func(one sdk.Money) bool { return one.AmountMinor == 0 })
	highest, seen := int64(0), []string{}
	for _, one := range s.Prices {
		had := now != nil && sdk.In(now.Prices, one.Currency) > 0
		if slices.Contains(seen, one.Currency) || !had && !slices.Contains(all, one.Currency) {
			return refuse("prices", "core.form.choose")
		}
		if one.AmountMinor < 0 {
			return &sdk.FieldError{Field: "prices", Key: "core.deal.too_much", Values: map[string]any{"line": 0}}
		}
		seen, highest = append(seen, one.Currency), max(highest, one.AmountMinor)
	}
	order := currencies.With(all, seen...)
	slices.SortFunc(s.Prices, func(a, b sdk.Money) int {
		return cmp.Compare(slices.Index(order, a.Currency), slices.Index(order, b.Currency))
	})
	deal := sdk.NewDeal()
	deal.Lines = []sdk.DealLine{{Name: s.Name, Scope: s.Scope, Money: s.Money, Bill: s.Bill, Quantity: 1, Price: highest, Percent: s.Percent, Base: s.Base}}
	deal, problem, _, err := sdk.ReadDeal(deal.Value())
	if err != nil {
		return refuse("form", "core.form.choose")
	}
	if problem != "" {
		field := map[string]string{"core.deal.name_missing": "name", "core.deal.percent_wrong": "percent", "core.deal.too_much": "prices"}[problem]
		if field == "" {
			field = "form"
		}

		return &sdk.FieldError{Field: field, Key: problem, Values: map[string]any{"line": 0}}
	}
	line := deal.Lines[0]
	s.Name, s.Scope, s.Percent, s.Base = strings.Join(strings.Fields(line.Name), " "), line.Scope, line.Percent, line.Base
	if s.Money != sdk.MoneyAgency { // Nobody of the team delivers it.
		s.Template = ""
	}
	if s.Template != "" && !sdk.IsID(s.Template) {
		return refuse("template", "core.form.choose")
	}

	return nil
}

// lock makes the changes to the catalog of one agency happen one at a time.
func lock(ctx context.Context, tx *sql.Tx, tenant string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.services:' || $1::text, 0))`, tenant)

	return err
}

func named(all []Item, name string) int {
	return slices.IndexFunc(all, func(i Item) bool { return !i.Removed && strings.EqualFold(i.Name, name) })
}

// save writes a service. main is the currency of one without a price.
func save(ctx context.Context, tx *sql.Tx, p *auth.Principal, s sdk.Service, main string) error {
	first, more := sdk.Money{Currency: main}, []sdk.Money{}
	if len(s.Prices) > 0 {
		first, more = s.Prices[0], append(more, s.Prices[1:]...)
	}
	others, err := json.Marshal(more)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.services (id, tenant_id, name, includes, excludes, term, needs, money, bill, price, currency, percent, base, template, created_by, updated_by, more_prices)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, NULLIF($14, '')::uuid, $15, $15, $16)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, includes = EXCLUDED.includes, excludes = EXCLUDED.excludes, term = EXCLUDED.term,
			needs = EXCLUDED.needs, money = EXCLUDED.money, bill = EXCLUDED.bill, price = EXCLUDED.price, currency = EXCLUDED.currency,
			percent = EXCLUDED.percent, base = EXCLUDED.base, more_prices = EXCLUDED.more_prices, template = EXCLUDED.template, updated_at = NOW(), updated_by = EXCLUDED.updated_by`,
		s.ID, p.TenantID, s.Name, s.Includes, s.Excludes, s.Term, s.Needs, s.Money, s.Bill, first.AmountMinor, first.Currency, s.Percent, s.Base, s.Template, p.UserID, string(others)); err != nil {
		return fmt.Errorf("catalog: save: %w", err)
	}

	return nil
}

// Save changes a service, or adds one when it has no ID. It returns a [sdk.FieldError] for what it does not
// take.
func (s *Store) Save(ctx context.Context, p *auth.Principal, one sdk.Service, ip string) error {
	return s.within(ctx, p, nil, func(ctx context.Context, tx *sql.Tx) error {
		if err := lock(ctx, tx, p.TenantID); err != nil {
			return err
		}
		all, err := read(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		action, details := "core.services.created", map[string]any{}
		at := slices.IndexFunc(all, func(i Item) bool { return i.ID == one.ID })
		if one.ID != "" && at < 0 {
			return auth.ErrNotFound
		}
		money, err := currencies.Of(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		var now *sdk.Service
		if at >= 0 && one.ID != "" {
			now = &all[at].Service
		}
		if err := check(&one, now, money); err != nil {
			return err
		}
		if twin := named(all, one.Name); twin >= 0 && all[twin].ID != one.ID {
			return refuse("name", "core.services.taken")
		}
		if one.ID == "" {
			if len(all) >= MaxServices {
				return refuse("form", "core.services.too_many")
			}
			one.ID = sdk.NewID()
		} else {
			names := changed(all[at].Service, one)
			if len(names) == 0 {
				return nil
			}
			action, details["fields"] = "core.services.changed", names
		}
		if err := save(ctx, tx, p, one, money[0]); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, action, "service", one.ID, ip, details)
	})
}

// changed are the names of the fields that differ. The audit trail has them, and never a price.
func changed(from, to sdk.Service) (names []string) {
	for _, one := range []struct {
		name string
		same bool
	}{
		{"name", from.Name == to.Name}, {"includes", from.Includes == to.Includes}, {"excludes", from.Excludes == to.Excludes},
		{"term", from.Term == to.Term}, {"needs", from.Needs == to.Needs}, {"bill", from.Bill == to.Bill}, {"money", from.Money == to.Money},
		{"price", slices.Equal(from.Prices, to.Prices)}, {"percent", from.Percent == to.Percent}, {"base", from.Base == to.Base},
		{"template", from.Template == to.Template},
	} {
		if !one.same {
			names = append(names, one.name)
		}
	}

	return names
}

// SetRemoved takes a service out of the catalog, or brings it back. The contracts that have it stay as they are.
func (s *Store) SetRemoved(ctx context.Context, p *auth.Principal, id string, removed bool, ip string) error {
	return s.within(ctx, p, nil, func(ctx context.Context, tx *sql.Tx) error {
		if err := lock(ctx, tx, p.TenantID); err != nil {
			return err
		}
		all, err := read(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(all, func(i Item) bool { return i.ID == id })
		switch {
		case at < 0:
			return auth.ErrNotFound
		case all[at].Removed == removed:
			return nil
		case !removed && named(all, all[at].Name) >= 0:
			return refuse("form", "core.services.taken")
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.services SET removed_at = CASE WHEN $3 THEN NOW() END, updated_at = NOW(), updated_by = $4 WHERE tenant_id = $1 AND id = $2`,
			p.TenantID, id, removed, p.UserID); err != nil {
			return fmt.Errorf("catalog: remove: %w", err)
		}
		action := "core.services.restored"
		if removed {
			action = "core.services.removed"
		}

		return auth.AuditChange(ctx, tx, p, action, "service", id, ip, map[string]any{})
	})
}

// Import adds the services of a file, and leaves out those whose name the catalog already has. It is everything or
// nothing: a wrong line, counted from 0, refuses the file.
func (s *Store) Import(ctx context.Context, p *auth.Principal, list []sdk.Service, ip string) (added, had int, err error) {
	if len(list) > MaxImport {
		return 0, 0, refuse("form", "core.services.too_many")
	}
	err = s.within(ctx, p, nil, func(ctx context.Context, tx *sql.Tx) (err error) {
		added, had, err = add(ctx, tx, p, list, ip, nil)

		return err
	})

	return added, had, err
}

// add puts new services in the catalog. With ids, it says the ID that each one has, also when the catalog had it.
func add(ctx context.Context, tx *sql.Tx, p *auth.Principal, list []sdk.Service, ip string, ids []string) (added, had int, err error) {
	if err := lock(ctx, tx, p.TenantID); err != nil {
		return 0, 0, err
	}
	all, err := read(ctx, tx, p.TenantID)
	if err != nil {
		return 0, 0, err
	}
	money, err := currencies.Of(ctx, tx, p.TenantID)
	if err != nil {
		return 0, 0, err
	}
	for i, one := range list {
		var written *sdk.Service
		if ids != nil { // It comes from a contract, which may be in a currency that the agency no longer offers.
			known := one
			written = &known
		}
		if err := check(&one, written, money); err != nil {
			if wrong, ok := errors.AsType[*sdk.FieldError](err); ok {
				wrong.Field = fmt.Sprintf("lines.%d", i)
			}

			return 0, 0, err
		}
		if twin := named(all, one.Name); twin >= 0 {
			had++
			if ids != nil {
				ids[i] = all[twin].ID
			}

			continue
		}
		if len(all) >= MaxServices {
			return 0, 0, refuse("form", "core.services.too_many")
		}
		one.ID = sdk.NewID()
		if err := save(ctx, tx, p, one, money[0]); err != nil {
			return 0, 0, err
		}
		all, added = append(all, Item{Service: one}), added+1
		if ids != nil {
			ids[i] = one.ID
		}
		if err := auth.AuditChange(ctx, tx, p, "core.services.created", "service", one.ID, ip, map[string]any{}); err != nil {
			return 0, 0, err
		}
	}

	return added, had, nil
}

// Keep adds the services that somebody wrote in another form, and returns the ID of each one. One whose name the catalog
// already has stays as it is there. The caller runs it in the transaction of that form.
func Keep(ctx context.Context, tx *sql.Tx, p *auth.Principal, list []sdk.Service, ip string) (ids []string, err error) {
	if !p.CanManageServices() {
		return nil, auth.ErrForbidden
	}
	ids = make([]string, len(list))
	err = rls.AsSystem(ctx, tx, func() error {
		_, _, err := add(ctx, tx, p, list, ip, ids)

		return err
	})

	return ids, err
}
