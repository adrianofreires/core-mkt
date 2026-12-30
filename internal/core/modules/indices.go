package modules

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the price indices of the Country Packs (EM-110). Somebody presses a button, the Core asks the service, and the
// months stay in core.index_months: a change calculates its percentage from them, and never from what a browser says.

// LookupIndices is the switch of the indices, beside those of the numbers.
const LookupIndices = "indices"

// indexTexts are those that a pack with indices has.
var indexTexts = []string{"switch", "switch_about", "off", "hint", "unknown", "title", "title_many", "told", "source", "down"}

func (p *Pack) checkIndices() error {
	if p.Indices == nil {
		return nil
	}
	if len(p.Indices.List) == 0 || p.Indices.Service == "" {
		return fmt.Errorf("the price indices have no service or no index")
	}
	seen := map[string]bool{}
	for _, index := range p.Indices.List {
		key := sdk.NumberKey(index.Name)
		if key == "" || seen[key] || index.Publisher == "" || index.URL == nil || index.Read == nil {
			return fmt.Errorf("the price index %q is not complete, or is there twice", index.Name)
		}
		seen[key] = true
	}

	return nil
}

// switches are what an agency lets people search outside: kinds of number, and the indices.
func (p *Pack) switches() (all []string) {
	for _, format := range p.Formats() {
		if format.Lookup != nil {
			all = append(all, format.Kind())
		}
	}
	if p.Indices != nil {
		all = append(all, LookupIndices)
	}

	return all
}

func (r *request) Indices(ctx context.Context) ([]sdk.IndexAbout, error) {
	if r.indices != nil {
		return r.indices, nil
	}
	all := []sdk.IndexAbout{}
	for _, pack := range r.reg.Packs(r.who.Principal) {
		if pack.Indices == nil {
			continue
		}
		on, err := pack.Lookups(ctx, r)
		if err != nil {
			return nil, err
		}
		for _, index := range pack.Indices.List {
			all = append(all, sdk.IndexAbout{Name: index.Name, Publisher: index.Publisher, Texts: pack.ID + ".index.", On: slices.Contains(on, LookupIndices)})
		}
	}
	r.indices = all

	return all, nil
}

// indexKey names an index of a pack.
type indexKey struct{ module, name string }

type knownMonths struct {
	months []sdk.IndexMonth
	asked  map[string]string // The day, by month.
}

// packIndex returns the index of a span, and its pack, among those that the agency uses.
func (r *Registry) packIndex(p *auth.Principal, name string) (*Pack, *sdk.PriceIndex) {
	for _, pack := range r.Packs(p) {
		if pack.Indices == nil {
			continue
		}
		if at := slices.IndexFunc(pack.Indices.List, func(index sdk.PriceIndex) bool { return index.Name == name }); at >= 0 {
			return pack, &pack.Indices.List[at]
		}
	}

	return nil, nil
}

func (r *request) IndexRun(ctx context.Context, span sdk.IndexSpan) (sdk.IndexRun, error) {
	pack, index := r.reg.packIndex(r.who.Principal, span.Name)
	if index == nil {
		return sdk.IndexRun{}, sdk.ErrNotFound
	}
	known, err := r.monthsOf(ctx, indexKey{pack.ID, index.Name})
	if err != nil {
		return sdk.IndexRun{}, err
	}
	run := span.Run(known.months)
	if run.Missing != "" {
		return run, nil
	}
	oldest := ""
	for _, one := range run.Months {
		if day := known.asked[one.Month]; oldest == "" || day < oldest {
			oldest = day
		}
	}
	day, err := r.Date(oldest)
	if err != nil {
		return run, err
	}
	run.Source, err = r.Text(pack.ID+".index.source", map[string]any{"name": index.Name, "from": sdk.MonthText(run.From), "to": sdk.MonthText(run.To), "day": day})

	return run, err
}

// monthsOf reads what the agency keeps of an index, once for the many records of a change.
func (r *request) monthsOf(ctx context.Context, key indexKey) (known *knownMonths, err error) {
	if known = r.known[key]; known != nil {
		return known, nil
	}
	type row struct {
		sdk.IndexMonth
		asked string
	}
	known = &knownMonths{asked: map[string]string{}}
	err = rls.AsSystem(ctx, r.tx, func() error {
		rows, err := r.tx.QueryContext(ctx, `
			SELECT TO_CHAR(month, 'YYYY-MM'), rate, asked_on::text FROM core.index_months WHERE tenant_id = $1 AND module_id = $2 AND name = $3 ORDER BY month`,
			r.tenant(), key.module, key.name)
		all, err := sdk.Collect(rows, err, func(s sdk.Scanner, one *row) error { return s.Scan(&one.Month, &one.Rate, &one.asked) })
		for _, one := range all {
			known.months = append(known.months, one.IndexMonth)
			known.asked[one.Month] = one.asked
		}

		return err
	})
	if r.known == nil {
		r.known = map[indexKey]*knownMonths{}
	}
	r.known[key] = known

	return known, err
}

// IndexSearch is a request about one index, for all the spans of a form.
type IndexSearch struct {
	Service  string
	Index    sdk.PriceIndex
	From, To string
	Spans    []sdk.IndexSpan

	module string
}

// IndexSearches says what to ask for some spans: once for each index, with all their months. A span that may go back takes
// the earlier months too, so that the same answer says until when there are numbers. It returns none for an index that the
// agency does not search.
func (r *Registry) IndexSearches(ctx context.Context, tx sdk.Tx, spans []sdk.IndexSpan) (all []IndexSearch, err error) {
	about, err := tx.Indices(ctx)
	if err != nil {
		return nil, err
	}
	for _, span := range spans {
		at := slices.IndexFunc(about, func(one sdk.IndexAbout) bool { return one.Name == span.Name && one.On })
		if at < 0 || sdk.AddToMonth(span.From, 0) == "" || sdk.AddToMonth(span.To, 0) == "" {
			continue
		}
		from := span.From
		if !span.Fixed {
			from = span.Back(sdk.IndexBack).From
		}
		if at = slices.IndexFunc(all, func(one IndexSearch) bool { return one.Index.Name == span.Name }); at < 0 {
			pack, index := r.packIndex(tx.(*request).who.Principal, span.Name)
			at, all = len(all), append(all, IndexSearch{Service: pack.Indices.Service, Index: *index, From: from, To: span.To, module: pack.ID})
		}
		one := &all[at]
		one.From, one.To, one.Spans = min(one.From, from), max(one.To, span.To), append(one.Spans, span)
	}

	return all, nil
}

// KeepIndex keeps the months that came for a search.
func KeepIndex(ctx context.Context, tx sdk.Tx, search IndexSearch, months []sdk.IndexMonth) error {
	r := tx.(*request)
	today, err := r.Today(ctx)
	if err != nil {
		return err
	}
	delete(r.known, indexKey{search.module, search.Index.Name})

	return rls.AsSystem(ctx, r.tx, func() error {
		// What the service took back is not a number anymore.
		if _, err := r.tx.ExecContext(ctx, `DELETE FROM core.index_months WHERE tenant_id = $1 AND module_id = $2 AND name = $3 AND month BETWEEN $4::date AND $5::date`,
			r.tenant(), search.module, search.Index.Name, search.From+"-01", search.To+"-01"); err != nil {
			return err
		}
		names, rates := []string{}, []int64{}
		for _, one := range months {
			names, rates = append(names, one.Month+"-01"), append(rates, one.Rate)
		}
		_, err := r.tx.ExecContext(ctx, `
			INSERT INTO core.index_months (tenant_id, module_id, name, month, rate, asked_on)
			SELECT $1, $2, $3, m.month, m.rate, $6::date FROM UNNEST($4::date[], $5::int[]) m (month, rate)
			ON CONFLICT (tenant_id, module_id, name, month) DO UPDATE SET rate = EXCLUDED.rate, asked_on = EXCLUDED.asked_on`,
			r.tenant(), search.module, search.Index.Name, names, rates, today)

		return err
	})
}

// BulkFields are the fields of a change to many records, for who may start it.
func (r *Registry) BulkFields(ctx context.Context, db *sql.DB, who Who, res *Resource, name string, ids []string) (fields []sdk.Field, err error) {
	res = r.Current(res)
	at := slices.IndexFunc(res.Bulk, func(action sdk.Bulk) bool { return action.Name == name })
	if at < 0 || !res.Offers(who.Principal, res.Bulk[at]) || res.Bulk[at].Fields == nil ||
		len(ids) == 0 || len(ids) > MaxBulk || slices.ContainsFunc(ids, func(id string) bool { return !sdk.IsID(id) }) {
		return nil, sdk.ErrNotFound
	}
	err = r.Read(ctx, db, who, res, func(ctx context.Context, tx sdk.Tx) (err error) {
		fields, err = res.Bulk[at].Fields(ctx, tx, ids)

		return err
	})

	return fields, err
}

// Unsaid asks each Country Pack of the agency what a document should say before people sign it. They are keys of texts.
func Unsaid(tx sdk.Tx, text string) (keys []string) {
	r := tx.(*request)
	for _, pack := range r.reg.Packs(r.who.Principal) {
		if pack.Unsaid != nil {
			if key := pack.Unsaid(sdk.PlainText(text)); key != "" {
				keys = append(keys, key)
			}
		}
	}

	return keys
}
