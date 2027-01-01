package modules

import (
	"context"
	"database/sql"
	"strings"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	services "github.com/adrianofreires/core-mkt/internal/core/catalog"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// What a module needs of the Core for a contract, a proposal, or an estimate (EM-103).

func (r *request) Services(ctx context.Context) ([]sdk.Service, error) {
	return services.Offered(ctx, r.tx, r.tenant())
}

// checkDeal keeps in a line only a service that the form offers, or that the record already had.
func checkDeal(field sdk.Field, values []string) (clean []string, problem string, details map[string]any) {
	value := ""
	if len(values) > 0 {
		value = values[0]
	}
	deal, problem, line, err := sdk.ReadDeal(value)
	switch {
	case err != nil:
		return nil, "core.form.choose", nil
	case problem != "":
		return nil, problem, map[string]any{"line": line}
	case field.Required && len(deal.Lines) == 0:
		return nil, "core.deal.no_lines", nil
	}
	known := map[string]bool{}
	if len(field.Value) > 0 {
		before, _, _, _ := sdk.ReadDeal(field.Value[0]) // Of the module.
		for _, one := range before.Lines {
			known[one.Service] = true
		}
	}
	keeps := false
	if field.Deal != nil {
		keeps = field.Deal.Keeps
		for _, one := range field.Deal.Services {
			known[one.ID] = true
		}
	}
	for i := range deal.Lines {
		one := &deal.Lines[i]
		if !known[one.Service] {
			one.Service = ""
		}
		one.Keep = one.Keep && keeps && one.Service == ""
	}

	return []string{deal.Value()}, "", nil
}

func (r *request) KeepServices(ctx context.Context, list []sdk.Service) ([]string, error) {
	return services.Keep(ctx, r.tx, r.who.Principal, list, r.who.IP)
}

func (r *request) Terms(ctx context.Context) (terms sdk.Terms, err error) {
	if terms.Currencies, err = currencies.Of(ctx, r.tx, r.tenant()); err != nil {
		return terms, err
	}
	terms.Currency = terms.Currencies[0]
	country, err := r.country(ctx)
	if err != nil {
		return terms, err
	}
	pack := r.reg.PackFor(r.who.Principal, country)
	if pack == nil || pack.Deals == nil {
		return terms, nil
	}
	terms.Home, terms.Foreign, terms.Fine, terms.Interest = pack.Deals.Currency, pack.Deals.Foreign, pack.Deals.Fine, pack.Deals.Interest

	return terms, nil
}

func (r *request) Amount(minor int64, code string) string {
	return symbolOf(r.who.Locale, code) + "\u00a0" + onPaper(r.who.Locale, sdk.AmountText(minor, code), sdk.CurrencyPlaces(code))
}

// symbolOf is how people of a language write a currency, such as R$. One without a symbol there has its code.
func symbolOf(locale, code string) string {
	tag, err := language.Parse(locale)
	unit, wrong := currency.ParseISO(code)
	if err != nil || wrong != nil {
		return code
	}

	return message.NewPrinter(tag).Sprint(currency.Symbol(unit))
}

func (r *request) Percent(hundredths int64) string {
	text := sdk.PercentText(hundredths)
	_, places, _ := strings.Cut(text, ".")

	return onPaper(r.who.Locale, text, len(places)) + "%"
}

// Companies leaves out everything about them that is personal, so no permission is needed.
func (r *request) Companies(ctx context.Context) (all []sdk.Company, err error) {
	err = rls.AsSystem(ctx, r.tx, func() error {
		rows, err := r.tx.QueryContext(ctx, `
			SELECT id::text, name, legal_name, document, is_default, archived_at IS NOT NULL FROM core.companies WHERE tenant_id = $1
			ORDER BY NOT is_default, archived_at IS NOT NULL, LOWER(name), id`, r.tenant())
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, c *sdk.Company) error {
			return row.Scan(&c.ID, &c.Name, &c.LegalName, &c.Document, &c.Default, &c.Archived)
		})

		return err
	})

	return all, err
}

func (r *request) Names(ctx context.Context, key string) ([]sdk.ListItem, error) {
	res := r.reg.byKey(key)
	if res == nil || res.ListEditor == nil || !r.reg.inUse(r.who.Principal, res.Module) {
		return nil, nil
	}

	return res.ListEditor.Items(ctx, r.reg.inside(r.tx, r.who, res.Module))
}

// ServicesUse says how many records of one kind have each service of the catalog. Text is a key that takes {count}.
type ServicesUse struct {
	Text   string           `json:"text"`
	Counts map[string]int64 `json:"counts"`
}

// ServicesUsed counts, in the whole agency, the records with each service, of every kind that the person may read.
func (r *Registry) ServicesUsed(ctx context.Context, db *sql.DB, who Who) (all []ServicesUse, err error) {
	all = []ServicesUse{}
	err = r.used(ctx, db, who, func(res *Resource) func(context.Context, sdk.Tx) (map[string]int64, error) { return res.ServicesUsed },
		func(res *Resource, counts map[string]int64) {
			all = append(all, ServicesUse{Text: res.Key(res.Module, "services_used"), Counts: counts})
		})

	return all, err
}

// CurrenciesUsed counts, in the whole agency, what has an amount in each currency, as far as the person may know.
func (r *Registry) CurrenciesUsed(ctx context.Context, db *sql.DB, who Who, rates bool) (all []currencies.Use, err error) {
	if err := rls.WithTenantTx(sdk.WithTenantContext(ctx, who.Principal.ToTenantContext()), db, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		all, err = currencies.Used(ctx, tx, who.Principal.TenantID, rates)

		return err
	}); err != nil {
		return nil, err
	}
	err = r.used(ctx, db, who, func(res *Resource) func(context.Context, sdk.Tx) (map[string]int64, error) { return res.CurrenciesUsed },
		func(res *Resource, counts map[string]int64) {
			all = append(all, currencies.Use{Text: res.Key(res.Module, "currencies_used"), Counts: counts})
		})

	return all, err
}

// used asks each kind of record that the person may read for a count, in the whole agency.
func (r *Registry) used(ctx context.Context, db *sql.DB, who Who, of func(*Resource) func(context.Context, sdk.Tx) (map[string]int64, error), add func(*Resource, map[string]int64)) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, who.Principal.ToTenantContext()), db, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		for _, res := range r.Resources() {
			count := of(res)
			if count == nil || !res.Allows(who.Principal) {
				continue
			}
			inside := r.inside(tx, who, res.Module)
			if err := inside.WholeAgency(ctx, func() error {
				counts, err := count(ctx, inside)
				add(res, counts)

				return err
			}); err != nil {
				return err
			}
		}

		return nil
	})
}
