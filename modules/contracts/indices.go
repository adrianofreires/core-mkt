package contracts

import (
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the index by which a contract rises, when a Country Pack knows where to find it (EM-110). Without one, or with
// another index, somebody types the percentage, as always.

// span has the months of the index that the next adjustment of a contract uses, or is nil when nobody can search them. notice
// says why, when that helps.
//
// The first months start before the contract, because an index comes out only after its month: one that begins in January and
// rises in the next January uses the twelve that ended in December. After an adjustment whose months are known, the next one
// goes on from the last of them, so that none counts twice, and none is lost.
func (c contract) span(ctx context.Context, tx sdk.Tx) (span *sdk.IndexSpan, notice *sdk.Notice, err error) {
	if c.Adjust != "index" {
		return nil, nil, nil
	}
	all, err := tx.Indices(ctx)
	if err != nil || len(all) == 0 {
		return nil, nil, err
	}
	at := slices.IndexFunc(all, func(one sdk.IndexAbout) bool { return one.Knows(c.AdjustName) })
	if at < 0 {
		if at = slices.IndexFunc(all, func(one sdk.IndexAbout) bool { return one.On }); at < 0 {
			return nil, nil, nil
		}

		return nil, &sdk.Notice{Key: all[at].Texts + "unknown", Values: map[string]any{"name": c.AdjustName}}, nil
	}
	index := all[at]
	if !index.On {
		return nil, &sdk.Notice{Key: index.Texts + "off"}, nil
	}
	base := c.riseBase()
	span = &sdk.IndexSpan{Name: index.Name, Publisher: index.Publisher, Texts: index.Texts, From: sdk.AddToMonth(base[:7], -1)}
	for _, t := range c.Terms {
		if t.Percent != 0 && t.Start == base {
			if span.Fixed = len(t.Index) > 0; span.Fixed {
				span.From = sdk.AddToMonth(t.Index[len(t.Index)-1].Month, 1)
			}
		}
	}
	span.To = sdk.AddToMonth(span.From, c.AdjustMonths-1)

	return span, nil, nil
}

// search puts the button in a question about the percentage, or says why there is none.
func (c contract) search(ctx context.Context, tx sdk.Tx, asked *sdk.AskForm) error {
	span, notice, err := c.span(ctx, tx)
	if notice != nil {
		asked.About = append(asked.About, *notice)
	}
	if span != nil {
		asked.Fields = append(asked.Fields, sdk.Field{Name: "found", Kind: sdk.FieldIndex, Spans: []sdk.IndexSpan{*span}, Value: []string{""}})
	}

	return err
}

// found keeps the months of a percentage that came from a search. until is the last of them. When somebody wrote another
// number after the search, it is theirs: neither the months nor the line about where it came from stay.
func (c contract) found(ctx context.Context, tx sdk.Tx, t *term, until string) error {
	if until == "" {
		return nil
	}
	span, _, err := c.span(ctx, tx)
	if err != nil || span == nil {
		return err
	}
	used, ok := span.Until(until)
	if !ok {
		return &sdk.FieldError{Field: "percent", Key: "contracts.errors.changed_meanwhile"}
	}
	run, err := tx.IndexRun(ctx, used)
	switch {
	case err != nil || run.Missing != "":
		return err
	case run.Percent == t.Percent:
		t.Index = run.Months
	case t.Source == run.Source:
		t.Source = c.AdjustName
	}

	return nil
}

// ownRun is what the index of a contract accumulated in its own months, for a change to many contracts, or nil when nobody can
// search it. A month that is not out leaves the contract for later.
func (c contract) ownRun(ctx context.Context, tx sdk.Tx) (*sdk.IndexRun, error) {
	span, _, err := c.span(ctx, tx)
	if err != nil || span == nil {
		return nil, err
	}
	run, err := tx.IndexRun(ctx, *span)
	if err != nil {
		return nil, err
	}
	if run.Missing != "" {
		return nil, &sdk.Refusal{Key: "contracts.bulk.missing", Values: map[string]any{"name": span.Name, "month": sdk.MonthText(run.Missing)}}
	}

	return &run, nil
}

// months writes the months of a change, one on each line.
func (t term) months(tx sdk.Tx) string {
	lines := []string{}
	for _, one := range t.Index {
		lines = append(lines, sdk.MonthText(one.Month)+": "+tx.Percent(one.Rate))
	}

	return strings.Join(lines, "\n")
}

// suggestions are the names of the indices that somebody may search, and a line that says so.
func suggestions(ctx context.Context, tx sdk.Tx) (names []sdk.Option, about string, err error) {
	all, err := tx.Indices(ctx)
	if err != nil {
		return nil, "", err
	}
	for _, one := range all {
		if one.On {
			names = append(names, sdk.Option{Value: one.Name})
			if about == "" {
				about, err = tx.Text(one.Texts+"hint", nil)
			}
		}
	}

	return names, about, err
}
