package projects

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// Values of the filters that are not a status or an ID.
const (
	open   = "open" // Not finished and not cancelled.
	nobody = "none" // Without a client, or without people.
)

func byText(a, b sdk.Option) int {
	return cmp.Or(strings.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text)), strings.Compare(a.Value, b.Value))
}

// idsIn runs a query that returns IDs.
func idsIn(ctx context.Context, tx sdk.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, query, args...)

	return sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
}

func peopleChoices(ctx context.Context, tx sdk.Tx, ids []string) ([]sdk.Option, error) {
	known, err := tx.People(ctx, ids...)
	options := []sdk.Option{}
	for _, person := range known {
		options = append(options, sdk.PersonOption(person))
	}
	slices.SortFunc(options, byText)

	return options, err
}

func clientChoices(ctx context.Context, tx sdk.Tx, ids []string) ([]sdk.Option, error) {
	known, err := tx.ClientsByID(ctx, ids...)
	options := []sdk.Option{}
	for _, client := range known {
		options = append(options, sdk.ClientOption(client))
	}
	slices.SortFunc(options, byText)

	return options, err
}

func tagChoices(ctx context.Context, tx sdk.Tx) ([]sdk.Option, error) {
	all, err := tx.Tags(ctx)
	options := []sdk.Option{}
	for _, tag := range all {
		options = append(options, sdk.TagOption(tag))
	}

	return options, err
}

func statusChoices(statuses []sdk.Status) []sdk.Option {
	options := []sdk.Option{{Value: open, Label: "projects.filters.open", Icon: sdk.IconTasks}}
	for _, status := range statuses {
		options = append(options, sdk.StatusOption(status))
	}

	return options
}

func dayFilter(q sdk.ListQuery, name, label, none string, late bool) sdk.Filter {
	filter := sdk.Filter{Name: name, Label: label, Dates: true, Late: late, None: none, Options: []sdk.Option{}}
	if choice := sdk.DayChoice(q.Filters[name]); choice != "" {
		filter.Value = []string{choice}
	}

	return filter
}

// narrowed reports that the person changed the filters, or searches.
func narrowed(q sdk.ListQuery) bool { return q.Search != "" || len(q.Filters) > 0 }

// withTags adds the filter of tags.
func withTags(ctx context.Context, tx sdk.Tx, where *sdk.Where, kind, column string, tags []string) error {
	if len(tags) == 0 {
		return nil
	}
	tagged, err := tx.WithTag(ctx, kind, tags...)
	where.And(column+" = ANY(?::uuid[])", tagged)

	return err
}
