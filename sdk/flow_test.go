package sdk

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestTheValueOfAFlow(t *testing.T) {
	read := func(f Flow) (Flow, error) { return Values{"flow": {EncodeFlow(f)}}.Flow("flow") }
	two := []FlowStep{{Title: " Texto ", Who: "Ana", Start: "2030-01-07"}, {Title: "Arte", Days: 3}}
	got, err := read(Flow{Steps: two})
	if err != nil || got.Steps[0] != (FlowStep{Title: "Texto", Days: 1}) || got.Steps[1].Days != 3 {
		t.Errorf("got %+v, %v", got, err)
	}
	if got, err = (Values{}).Flow("flow"); err != nil || got.Steps != nil {
		t.Errorf("got %+v, %v for no value", got, err)
	}
	if _, err = read(Flow{From: "x"}); err != nil {
		t.Errorf("a flow of a template without changes: %v", err)
	}

	for name, tt := range map[string]struct {
		flow Flow
		want error
	}{
		"one step":       {Flow{Steps: two[:1]}, ErrFlowSteps},
		"a nameless one": {Flow{Steps: append(slices.Clone(two), FlowStep{Title: " "})}, ErrFlowSteps},
		"too many":       {Flow{Steps: slices.Repeat(two, MaxFlowSteps)}, ErrFlow},
		"a long name":    {Flow{Steps: append(slices.Clone(two), FlowStep{Title: strings.Repeat("é", maxStepName+1)})}, ErrFlow},
		"too many days":  {Flow{Steps: append(slices.Clone(two), FlowStep{Title: "x", Days: MaxFlowDays + 1})}, ErrFlow},
		"less than zero": {Flow{Steps: append(slices.Clone(two), FlowStep{Title: "x", Minutes: -1})}, ErrFlow},
	} {
		if _, err := read(tt.flow); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", name, err, tt.want)
		}
	}
	if _, err := (Values{"flow": {"{"}}).Flow("flow"); !errors.Is(err, ErrFlow) {
		t.Errorf("got %v for what is not a flow", err)
	}
}
