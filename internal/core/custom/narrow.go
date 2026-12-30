package custom

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// None is the value of a filter for the records without a value.
	None = "none"
	// Contains comes before the text that a filter looks for, so that nobody mistakes it for None.
	Contains = "~"
	// Incomplete is the name of the filter for the records that lack a required field, and Lacking its value.
	Incomplete = "incomplete"
	Lacking    = "yes"
)

// Asked is what a person chose in the filter of a field.
type Asked struct {
	Field
	// Of are the options that pass, and Without lets through the records without a value.
	Of      []string
	Without bool
	// Text is what a text contains.
	Text string
	// Day is one of sdk.DayChoice, and From and To are the ends of a range of numbers or hours, each one maybe empty.
	Day      string
	From, To string
	// base is the currency of the values that do not say one, and Field.Currency that of the range.
	base string
}

// Ask reads the values of a filter as the address has them. It is nil when they choose nothing, or are wrong.
func (f Field) Ask(chosen []string) *Asked {
	asked := &Asked{Field: f, Without: slices.Contains(chosen, None), base: f.Currency}
	rest := slices.DeleteFunc(slices.Clone(chosen), func(one string) bool { return one == None })
	switch {
	case slices.Contains([]Kind{Date, Moment, Period}, f.Kind):
		if asked.Day = sdk.DayChoice(rest); asked.Day == sdk.DayLate {
			asked.Day = ""
		}
	case slices.Contains([]Kind{Number, Money, Percent, Duration, Time}, f.Kind):
		if len(rest) > 0 {
			// The same number is another amount in another currency: 100..500 EUR finds only euros.
			text, code, _ := strings.Cut(rest[0], " ")
			asked.Field = f.In(code)
			asked.From, asked.To = asked.rangeOf(text)
		}
	case f.Kind.Local(), slices.Contains([]Kind{Text, Long, Rich, Email, Phone, Link}, f.Kind):
		if len(rest) > 0 {
			asked.Text = strings.TrimSpace(strings.TrimPrefix(rest[0], Contains))
		}
	default:
		asked.Of = rest
	}
	if !asked.Without && !asked.some() {
		return nil
	}

	return asked
}

// some reports whether some records with a value pass.
func (a *Asked) some() bool { return len(a.Of) > 0 || a.Text != "" || a.Day != "" || a.From+a.To != "" }

// rangeOf reads a range such as 100..500, which may be open on one side, and returns it as the values are kept.
func (f Field) rangeOf(text string) (from, to string) {
	from, to, ok := strings.Cut(text, "..")
	if !ok {
		return "", ""
	}
	ends := []*string{&from, &to}
	for _, end := range ends {
		if *end == "" {
			continue
		}
		if f.Kind == Time {
			_, err := time.Parse("15:04", *end)
			ok = err == nil
		} else {
			*end, ok = f.Keep(*end)
		}
		if !ok {
			return "", ""
		}
	}

	return from, to
}

// Range returns a range as a person wrote it, and always with the currency of an amount.
func (a *Asked) Range() string {
	text := a.Show(a.From) + ".." + a.Show(a.To)
	if a.Kind == Money {
		text += " " + a.Currency
	}

	return text
}

// condition is what a value has to be, on the column v.value.
func (a *Asked) condition(where *sdk.Where, today string) {
	switch {
	case len(a.Of) > 0:
		where.And(`v.value && ?::text[]`, a.Of)
	case a.Text != "" && a.Kind == Rich:
		where.And(`STRPOS(core.search_rich(v.value[1]), core.search_text(?)) > 0`, a.Text)
	case a.Text != "" && a.Kind == Phone:
		digits := strings.Map(func(c rune) rune {
			if c >= '0' && c <= '9' {
				return c
			}

			return -1
		}, a.Text)
		where.And(`STRPOS(v.value[1], ?) > 0 OR ? <> '' AND STRPOS(REGEXP_REPLACE(v.value[1], '[^0-9]', '', 'g'), ?) > 0`, a.Text, digits, digits)
	case a.Text != "" && a.Kind.Local(): // With or without its marks.
		key := sdk.NumberKey(a.Text)
		where.And(`? <> '' AND STRPOS(UPPER(REGEXP_REPLACE(v.value[1], '[[:space:][:punct:]]', '', 'g')), ?) > 0`, key, key)
	case a.Text != "":
		where.And(`STRPOS(core.search_text(v.value[1]), core.search_text(?)) > 0`, a.Text)
	case a.From+a.To != "" && a.Kind == Time:
		where.And(`v.value[1] BETWEEN ? AND COALESCE(NULLIF(?, ''), '24:00')`, a.From, a.To)
	case a.From+a.To != "":
		if a.Kind == Money {
			where.And(`COALESCE(v.value[2], ?) = ?`, a.base, a.Currency)
		}
		where.And(`v.value[1]::numeric BETWEEN COALESCE(NULLIF(?, '')::numeric, '-Infinity') AND COALESCE(NULLIF(?, '')::numeric, 'Infinity')`, a.From, a.To)
	case a.Kind == Period:
		// The two overlap.
		from, to := bounds(a.Day)
		where.And(`COALESCE(NULLIF(v.value[1], '')::date, '-infinity') <= `+to+` AND COALESCE(NULLIF(v.value[2], '')::date, 'infinity') >= `+from, ends(a.Day, today)...)
	default:
		where.Day(`LEFT(v.value[1], 10)::date`, a.Day, today, "false")
	}
}

// bounds are the ends of a choice of dates, whose values are those of ends: first the last day, then the first.
func bounds(choice string) (from, to string) {
	switch choice {
	case sdk.DayToday:
		return `?::date`, `?::date`
	case sdk.DayWeek:
		return `?::date`, `?::date + 7`
	case sdk.DayMonth:
		return `DATE_TRUNC('month', ?::date)`, `DATE_TRUNC('month', ?::date) + INTERVAL '1 month - 1 day'`
	}

	return `COALESCE(NULLIF(?, '')::date, '-infinity')`, `COALESCE(NULLIF(?, '')::date, 'infinity')`
}

func ends(choice, today string) []any {
	if from, to, ok := strings.Cut(choice, ".."); ok {
		return []any{to, from}
	}

	return []any{today, today}
}

// Narrowed returns what is left of the records of a kind after these filters. lacking has the fields that a record needs
// to be complete, for the filter of the incomplete ones, or is nil. The records of others are incomplete for another
// reason, and it is nil when nothing else counts. It returns nil when there is nothing to leave out.
func Narrowed(ctx context.Context, tx *sql.Tx, tenant, key, today string, asked []*Asked, lacking []Field, others map[string][]string) (*sdk.Narrow, error) {
	if len(asked) == 0 && len(lacking) == 0 && others == nil {
		return nil, nil
	}
	left := &sdk.Narrow{Whole: len(lacking) > 0}
	if others != nil && len(lacking) == 0 {
		left.Only = slices.AppendSeq([]string{}, maps.Keys(others))
	}
	read := func(where *sdk.Where, group string) (ids []string, err error) {
		// Only the values of these fields become numbers and dates: PostgreSQL may otherwise start with the others.
		rows, err := tx.QueryContext(ctx, `
			WITH v AS MATERIALIZED (SELECT record_id, value FROM core.custom_values WHERE tenant_id = $1 AND record_key = $2 AND field_id = ANY($3::uuid[]))
			SELECT v.record_id::text FROM v WHERE true`+where.String()+group, where.Args...)

		return sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
	}
	err := rls.AsSystem(ctx, tx, func() error {
		for _, one := range asked {
			passes := []string{}
			if one.some() {
				where := sdk.NewWhere(tenant, key, []string{one.ID})
				one.condition(where, today)
				ids, err := read(where, "")
				if err != nil {
					return err
				}
				passes = ids
			}
			if !one.Without {
				if left.Only == nil {
					left.Only = passes
				} else {
					left.Only = both(left.Only, passes)
				}

				continue
			}
			has, err := read(sdk.NewWhere(tenant, key, []string{one.ID}), "")
			if err != nil {
				return err
			}
			left.Except = append(left.Except, without(has, passes)...)
		}
		if len(lacking) == 0 {
			return nil
		}
		ids := make([]string, len(lacking))
		for i, field := range lacking {
			ids[i] = field.ID
		}
		where := sdk.NewWhere(tenant, key, ids)
		complete, err := read(where, ` GROUP BY v.record_id HAVING count(*) = `+where.Arg(len(ids)))
		left.Except = append(left.Except, slices.DeleteFunc(complete, func(id string) bool { return others[id] != nil })...)

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("custom: filter: %w", err)
	}

	return left, nil
}

func both(a, b []string) []string {
	has := set(b)

	return slices.DeleteFunc(a, func(id string) bool { return !has[id] })
}

func without(a, b []string) []string {
	has := set(b)

	return slices.DeleteFunc(a, func(id string) bool { return has[id] })
}

func set(ids []string) map[string]bool {
	has := make(map[string]bool, len(ids))
	for _, id := range ids {
		has[id] = true
	}

	return has
}

// CurrenciesOf returns those of the values of a field of money. It says nothing about any record.
func CurrenciesOf(ctx context.Context, tx *sql.Tx, tenant string, f Field) (codes []string, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT COALESCE(value[2], $4) FROM core.custom_values WHERE tenant_id = $1 AND record_key = $2 AND field_id = $3 ORDER BY 1`, tenant, f.Key, f.ID, f.Currency)
		codes, err = sdk.Collect(rows, err, func(row sdk.Scanner, code *string) error { return row.Scan(code) })

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("custom: read the currencies: %w", err)
	}

	return codes, nil
}

// Linked returns the record that each record points to with a field, by the ID of the one that points.
func Linked(ctx context.Context, tx *sql.Tx, tenant string, f Field, limit int) (map[string]string, error) {
	type pair struct{ from, to string }
	found := map[string]string{}
	err := rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT record_id::text, value[1] FROM core.custom_values WHERE tenant_id = $1 AND record_key = $2 AND field_id = $3 LIMIT $4`, tenant, f.Key, f.ID, limit)
		pairs, err := sdk.Collect(rows, err, func(row sdk.Scanner, p *pair) error { return row.Scan(&p.from, &p.to) })
		for _, one := range pairs {
			found[one.from] = one.to
		}

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("custom: read the links: %w", err)
	}

	return found, nil
}
