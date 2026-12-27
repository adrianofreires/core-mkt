package sdk

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
)

// Library has the templates of a module: what a new record starts with, such as the stages and the tasks of a
// project. It gets a section in the settings. Whoever uses a template gets a copy, so changing it later never
// touches the work that began with it.
//
// The kinds that start with one offer it in a field of their form: see [Field.Refills].
type Library struct {
	Icon       Icon
	Permission string
	// Shelves are the kinds of templates, in the order of the screen.
	Shelves []Shelf
	// List has the templates of a shelf, by name.
	List func(ctx context.Context, tx Tx, shelf string) ([]Template, error)
	// Form returns the name of a template and its fields. Without an ID, it is a new one. The section of each
	// field is the title beside it.
	Form func(ctx context.Context, tx Tx, shelf, id string) (name string, fields []Field, err error)
	// Save, Copy, and Delete return the name of the template.
	Save   func(ctx context.Context, tx Tx, shelf, id string, values Values) (name string, err error)
	Copy   func(ctx context.Context, tx Tx, shelf, id string) (name string, err error)
	Delete func(ctx context.Context, tx Tx, shelf, id string) (name string, err error)
}

// Shelf is a kind of template. Its texts are shelf_<name>, shelf_<name>_new, and shelf_<name>_none, and
// shelf_<name>_use with Kind.
type Shelf struct {
	Name string
	Icon Icon
	// Kind is that of the records which start with one, through their field [TemplateField], or empty.
	Kind string
}

// Template is one of a [Library], in its list.
type Template struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Details say what it has, such as "3 tasks", and Colors are those of its stages.
	Details []Notice `json:"details,omitempty"`
	Colors  []string `json:"colors,omitempty"`
	// Users are the names of the other templates that have this one inside.
	Users []string `json:"users,omitempty"`
}

// TemplateField is the field of a form that chooses a template.
const TemplateField = "template"

// The names of the actions about templates.
const (
	// TemplateKeep saves a record as a template, with the values "name" and "people": see [Keeping].
	TemplateKeep = "template_keep"
	// ChecklistKeep saves the checklist of the value "list" as a template, with the value "name".
	ChecklistKeep = "checklist_keep"
	// ChecklistFrom adds a checklist from the template of the value "template".
	ChecklistFrom = "checklist_from"
)

// Keeping lets a person save a record as a template.
type Keeping struct {
	// About says what goes into it.
	About Notice `json:"about"`
	// People asks whether to keep who does each thing.
	People bool `json:"people,omitzero"`
}

// Plan is the value of a [FieldPlan]: stages, and what there is to do in each one, with days in place of dates.
// The first day is 1.
type Plan struct {
	Stages []PlanStage `json:"stages"`
	Tasks  []PlanTask  `json:"tasks"`
}

// PlanStage is a stage of a [Plan], from the day From to the day To.
type PlanStage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about"`
	Color string `json:"color"`
	From  int    `json:"from"`
	To    int    `json:"to"`
}

// PlanTask is a task of a [Plan].
type PlanTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Stage is the ID of one of the plan, or empty.
	Stage string `json:"stage"`
	// Person is one of the options of the field.
	Person  string `json:"person"`
	Minutes int64  `json:"minutes"`
	// Due is the day when it is due, or 0.
	Due int `json:"due"`
	// Template is the ID of the one that gives it the rest, or empty.
	Template string `json:"template"`
	// Details say what else it has. They only show.
	Details []Notice `json:"details,omitempty"`
}

// What a plan may have.
const (
	MaxPlanStages = 30
	MaxPlanTasks  = 300
	MaxPlanDays   = 3650
)

var planColor = regexp.MustCompile(`^#[0-9A-F]{6}$`)

// ErrPlan refuses a plan that the screen of the Core could not have sent.
var ErrPlan = &FieldError{Field: "plan", Key: "core.templates.wrong_plan"}

// Plan returns the value of a FieldPlan. The Core checks the people and the templates.
func (v Values) Plan(name string) (p Plan, err error) {
	value := v.Get(name)
	if value == "" {
		return p, nil
	}
	if json.Unmarshal([]byte(value), &p) != nil || len(p.Stages) > MaxPlanStages || len(p.Tasks) > MaxPlanTasks {
		return Plan{}, ErrPlan
	}
	stages, tasks := []string{""}, []string{}
	for i := range p.Stages {
		s := &p.Stages[i]
		if !IsID(s.ID) || slices.Contains(stages, s.ID) || !short(&s.Name, 60) || !about(&s.About) || !planColor.MatchString(s.Color) ||
			s.From < 1 || s.To < s.From || s.To > MaxPlanDays {
			return Plan{}, ErrPlan
		}
		stages = append(stages, s.ID)
	}
	for i := range p.Tasks {
		t := &p.Tasks[i]
		if !IsID(t.ID) || slices.Contains(tasks, t.ID) || !short(&t.Title, 160) || !slices.Contains(stages, t.Stage) ||
			t.Minutes < 0 || t.Minutes > 100000*60 || t.Due < 0 || t.Due > MaxPlanDays {
			return Plan{}, ErrPlan
		}
		t.Details = nil
		tasks = append(tasks, t.ID)
	}

	return p, nil
}

// EncodePlan makes the value of a FieldPlan.
func EncodePlan(p Plan) string {
	if p.Stages == nil {
		p.Stages = []PlanStage{}
	}
	if p.Tasks == nil {
		p.Tasks = []PlanTask{}
	}
	value, _ := json.Marshal(p) // Texts and numbers always become JSON.

	return string(value)
}
