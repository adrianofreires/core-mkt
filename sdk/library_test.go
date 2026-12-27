package sdk

import (
	"errors"
	"strings"
	"testing"
)

func TestThePlanOfATemplate(t *testing.T) {
	stage := PlanStage{ID: NewID(), Name: " Do  it ", Color: "#0D9488", From: 1, To: 5}
	task := PlanTask{ID: NewID(), Title: "Write", Stage: stage.ID, Due: 3, Details: []Notice{{Key: "x"}}}
	read := func(change func(p *Plan)) (Plan, error) {
		p := Plan{Stages: []PlanStage{stage}, Tasks: []PlanTask{task}}
		change(&p)

		return Values{"plan": {EncodePlan(p)}}.Plan("plan")
	}
	p, err := read(func(*Plan) {})
	if err != nil || len(p.Stages) != 1 || p.Tasks[0].Stage != stage.ID || p.Tasks[0].Details != nil {
		t.Fatalf("got %+v, %v", p, err)
	}
	for name, change := range map[string]func(p *Plan){
		"no name":          func(p *Plan) { p.Stages[0].Name = " " },
		"a long name":      func(p *Plan) { p.Tasks[0].Title = strings.Repeat("a", 161) },
		"another color":    func(p *Plan) { p.Stages[0].Color = "red" },
		"ends before":      func(p *Plan) { p.Stages[0].From = 6 },
		"day zero":         func(p *Plan) { p.Stages[0].From = 0 },
		"the same stage":   func(p *Plan) { p.Stages = append(p.Stages, p.Stages[0]) },
		"the same task":    func(p *Plan) { p.Tasks = append(p.Tasks, p.Tasks[0]) },
		"an unknown stage": func(p *Plan) { p.Tasks[0].Stage = NewID() },
		"negative time":    func(p *Plan) { p.Tasks[0].Minutes = -1 },
	} {
		if _, err := read(change); !errors.Is(err, ErrPlan) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
