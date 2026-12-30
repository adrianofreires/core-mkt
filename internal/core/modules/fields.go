package modules

import (
	"cmp"
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/currencies"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the settings do with the custom fields. The caller checks that the person manages the agency.

// Registers are the kinds of record that have custom fields, and that the person reads.
func (r *Registry) Registers(p *auth.Principal) (all []*Resource) {
	for _, res := range slices.Concat(r.resources, r.unlisted) {
		if res.Customs() && res.Allows(p) {
			all = append(all, res)
		}
	}
	// Those of the Core come first, as in the menu.
	slices.SortStableFunc(all, func(a, b *Resource) int { return cmp.Compare(order(a), order(b)) })

	return all
}

func order(res *Resource) int {
	if res.Module == "core" {
		return 0
	}

	return 1
}

// FieldUse is a custom field, with how many records have a value in it and in each of its options.
type FieldUse struct {
	custom.Field
	Used int            `json:"used"`
	Uses map[string]int `json:"uses"`
}

// FieldUses lists the custom fields of a kind of record, also those that are off.
func FieldUses(ctx context.Context, tx sdk.Tx, res *Resource) ([]FieldUse, error) {
	r, all := tx.(*request), []FieldUse{}
	fields, err := custom.Fields(ctx, r.tx, r.tenant(), res.ListKey())
	if err != nil || len(fields) == 0 {
		return all, err
	}
	uses, err := custom.UsesOf(ctx, r.tx, r.tenant(), res.ListKey())
	for _, field := range fields {
		one := FieldUse{field, uses.Records[field.ID], map[string]int{}}
		for i, option := range field.Options {
			if count := uses.Options[option.ID]; count > 0 {
				one.Uses[option.ID] = count
			}
			one.Options[i] = option
		}
		if one.Default != nil {
			one.Default = shown(field, field.Default)
		}
		all = append(all, one)
	}

	return all, err
}

// Samples are the inputs of each kind of field, for the default value of one that does not exist yet. That of a choice
// has no options, and another record has no default.
func Samples(ctx context.Context, tx sdk.Tx, res *Resource) (map[custom.Kind]sdk.Field, error) {
	c, err := tx.(*request).customs(ctx, res)
	if err != nil {
		return nil, err
	}
	samples := map[custom.Kind]sdk.Field{}
	kinds := slices.Clone(custom.Kinds)
	for _, local := range c.reg.LocalKinds(c.who.Principal) {
		kinds = append(kinds, local.Kind)
	}
	for _, kind := range kinds {
		if kind == custom.Record {
			continue
		}
		in, err := c.input(ctx, custom.Field{Kind: kind}, nil)
		if err != nil {
			return nil, err
		}
		in.Name, in.Group = "default", ""
		samples[kind] = in
	}

	return samples, nil
}

// SaveField creates or changes a custom field. The default value comes as a form sends it.
func SaveField(ctx context.Context, tx sdk.Tx, res *Resource, field custom.Field, after string) (custom.Field, error) {
	r := tx.(*request)
	field.Key = res.ListKey()
	if err := custom.Lock(ctx, r.tx, r.tenant(), field.Key); err != nil {
		return field, err
	}
	if field.Kind == custom.Record {
		if target := r.reg.byKey(field.Target); target == nil || !target.Targets() || !target.Allows(r.who.Principal) {
			return field, &sdk.FieldError{Field: "target", Key: "core.form.choose"}
		}
	}
	if field.Kind == custom.Money {
		var err error
		if field.Currency, err = r.currencyOf(ctx, field); err != nil {
			return field, err
		}
	}
	if field.Kind.Local() && r.reg.formatOf(r.who.Principal, field.Kind) == nil {
		// Its module is off. A field that already is of this kind may still change its name.
		all, err := custom.Fields(ctx, r.tx, r.tenant(), field.Key)
		if err != nil {
			return field, err
		}
		if before := custom.Find(all, field.ID); before == nil || before.Kind != field.Kind {
			return field, &sdk.FieldError{Field: "kind", Key: "core.form.choose"}
		}
	}
	usual, err := r.usual(ctx, res, field)
	if err != nil {
		return field, err
	}
	field.Default = usual
	names, err := r.nativeNames(ctx, res)
	if err != nil {
		return field, err
	}

	return custom.Save(ctx, r.tx, r.who.Principal, field, after, names, r.who.IP)
}

// currencyOf is that of the values that do not say one: the main one of the agency when the field came, for good.
func (r *request) currencyOf(ctx context.Context, field custom.Field) (string, error) {
	all, err := custom.Fields(ctx, r.tx, r.tenant(), field.Key)
	if err != nil {
		return "", err
	}
	if before := custom.Find(all, field.ID); before != nil && before.Currency != "" {
		return before.Currency, nil
	}

	agency, err := currencies.Of(ctx, r.tx, r.tenant())
	if err != nil {
		return "", err
	}

	return agency[0], nil
}

// usual checks the default value as a form would.
func (r *request) usual(ctx context.Context, res *Resource, field custom.Field) ([]string, error) {
	// A record that everyone would get by default would be a link that nobody chose.
	if len(field.Default) == 0 || field.Kind == custom.Record || !slices.Contains(custom.Kinds, field.Kind) && !field.Kind.Local() {
		return []string{}, nil
	}
	c, err := r.customs(ctx, res)
	if err != nil {
		return nil, err
	}
	in, err := c.input(ctx, field, nil)
	if err != nil {
		return nil, err
	}
	in.Required = false
	values, invalid := CheckForm([]sdk.Field{in}, sdk.Values{in.Name: field.Default})
	if len(invalid) > 0 {
		return nil, &sdk.FieldError{Field: "default", Key: invalid[0].Key, Values: invalid[0].Values}
	}

	return kept(field, values[in.Name]), nil
}

// nativeNames are the names of the fields that these records already have, in the language of the person: two with the
// same name would confuse everyone in a form and in a file.
func (r *request) nativeNames(ctx context.Context, res *Resource) ([]string, error) {
	labels, as := []string{}, r.as(res)
	if res.base.form != nil {
		fields, err := res.base.form(ctx, as, sdk.Target{Operation: sdk.Create})
		if err != nil {
			return nil, err
		}
		for _, field := range fields {
			if field.Kind != sdk.FieldCustom && field.Kind != sdk.FieldHidden {
				labels = append(labels, field.Label)
			}
		}
	}
	if res.base.take != nil {
		fields, err := res.base.take(ctx, as)
		if err != nil {
			return nil, err
		}
		for _, field := range fields {
			labels = append(labels, field.Label)
		}
	}
	names := []string{}
	for _, label := range slices.Compact(slices.Sorted(slices.Values(labels))) {
		if label == "" {
			continue
		}
		name, err := r.Text(label, nil)
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}

	return names, nil
}

// OfferedFor is [Registry.Offered] for a field that the browser names.
func (r *Registry) OfferedFor(ctx context.Context, tx sdk.Tx, id, text string) ([]sdk.Option, error) {
	run := tx.(*request)
	if !sdk.IsID(id) {
		return r.offeredBeside(ctx, run, id, text)
	}
	key, err := custom.KeyOf(ctx, run.tx, run.tenant(), id)
	if err != nil {
		return nil, sdk.ErrNotFound
	}
	res := r.byKey(key)
	if res == nil || !res.Allows(run.who.Principal) {
		return nil, sdk.ErrNotFound
	}
	fields, err := custom.Fields(ctx, run.tx, run.tenant(), key)
	if err != nil {
		return nil, err
	}

	return r.Offered(ctx, tx, *custom.Find(fields, id), text)
}
