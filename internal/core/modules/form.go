package modules

import (
	"cmp"
	"errors"
	"math"
	"math/big"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxText  = 20000 // Of a field whose module gives no limit.
	maxHours = 100000
)

// Invalid is a value that a form refuses, and the text that says why.
type Invalid struct {
	Field  string
	Key    string
	Values map[string]any
}

// CheckForm reads what a person sent for the fields of a form. A module receives only the values that
// its own fields allow, so a client or a person out of someone's reach never arrives there.
func CheckForm(fields []sdk.Field, sent map[string][]string) (sdk.Values, []Invalid) {
	return check(fields, fields, sent)
}

// CheckSome is CheckForm for a page that changes one field at a time: a field that nobody sent keeps
// the value that it has, and is not among the values.
func CheckSome(fields []sdk.Field, sent map[string][]string) (sdk.Values, []Invalid) {
	var some []sdk.Field
	for _, field := range fields {
		if _, ok := sent[field.Name]; ok {
			some = append(some, field)
		}
	}

	return check(fields, some, sent)
}

func check(all, some []sdk.Field, sent map[string][]string) (sdk.Values, []Invalid) {
	values, invalid := sdk.Values{}, []Invalid{}
	for _, field := range some {
		if field.Kind == sdk.FieldShown {
			continue
		}
		if !exists(all, field, sent) {
			continue
		}
		field.Options = within(all, field, sent)
		checked, key, details := checkField(field, sent)
		if key != "" {
			invalid = append(invalid, Invalid{field.Name, key, details})
		}
		values[field.Name] = checked
	}

	return values, invalid
}

// exists says whether the other values of a form leave a field in it: see When in [sdk.Field].
func exists(all []sdk.Field, field sdk.Field, sent map[string][]string) bool {
	if field.When == "" {
		return true
	}
	if at := slices.IndexFunc(all, func(other sdk.Field) bool { return other.Name == field.When }); at >= 0 && compared(all[at]) && !exists(all, all[at], sent) {
		return false // The choice about a difference that is gone stays in the form.
	}
	chosen := chosenIn(all, sent, field.When)
	if compared(field) {
		return compares(field, chosen)
	}
	if field.Is == nil {
		return chosen != ""
	}

	return slices.Contains(field.Is, chosen)
}

func compared(field sdk.Field) bool { return field.Over != "" || field.Under != "" }

func compares(field sdk.Field, number string) bool {
	now, ok := new(big.Rat).SetString(number)
	limit, known := new(big.Rat).SetString(cmp.Or(field.Over, field.Under))
	if !ok || !known {
		return false
	}
	if field.Over != "" {
		return now.Cmp(limit) > 0
	}

	return now.Cmp(limit) < 0
}

// chosenIn returns what a field has with what a person sent, or what it had if they did not send it.
func chosenIn(all []sdk.Field, sent map[string][]string, name string) string {
	values, ok := sent[name]
	at := slices.IndexFunc(all, func(field sdk.Field) bool { return field.Name == name })
	if !ok && at >= 0 {
		values = all[at].Value
	}
	if len(values) == 0 {
		return ""
	}
	if at >= 0 && all[at].Kind == sdk.FieldFlow {
		flow, _ := sdk.Values(map[string][]string{name: values}).Flow(name) // Its own check refuses a wrong one.

		return flow.From
	}

	return strings.TrimSpace(values[0])
}

// within returns the options that the field named in Within leaves.
func within(all []sdk.Field, field sdk.Field, sent map[string][]string) []sdk.Option {
	at := slices.IndexFunc(all, func(other sdk.Field) bool { return other.Name == field.Within })
	if field.Within == "" || at < 0 {
		return field.Options
	}
	other := all[at]
	chosen, ok := sent[other.Name]
	if !ok {
		chosen = other.Value
	}
	members := chosen
	if other.Kind == sdk.FieldSelect {
		members = nil
		for _, option := range other.Options {
			if len(chosen) > 0 && option.Value == strings.TrimSpace(chosen[0]) {
				members = option.Members
			}
		}
		if len(members) == 0 {
			return field.Options
		}
	}

	return slices.DeleteFunc(slices.Clone(field.Options), func(option sdk.Option) bool {
		return option.Value != "" && !slices.Contains(members, option.Value)
	})
}

func checkField(field sdk.Field, sent map[string][]string) (values []string, problem string, details map[string]any) {
	for _, value := range sent[field.Name] {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	allowed := func(value string) bool {
		return slices.ContainsFunc(field.Options, func(option sdk.Option) bool { return option.Value == value })
	}

	switch field.Kind {
	case sdk.FieldHidden:
		// With options, it is a choice that has only one, or that nobody has to make now.
		if len(field.Options) == 0 {
			break
		}
		if len(values) == 0 {
			values = field.Value
		}
		if len(values) != 1 || !allowed(values[0]) {
			return nil, "core.form.choose", nil
		}

		return values, "", nil
	case sdk.FieldTags:
		return checkTags(values)
	case sdk.FieldPeople:
		if leader := sent[field.Leader]; len(leader) > 0 {
			values = append(slices.Clone(leader[:1]), values...)
		}
		var people []string
		for _, value := range values {
			if allowed(value) && !slices.Contains(people, value) {
				people = append(people, value)
			}
		}

		return people, "", nil
	case sdk.FieldChoices:
		values = slices.DeleteFunc(values, func(value string) bool { return !allowed(value) })
		if len(values) == 0 && field.Required {
			return nil, "core.form.choose", nil
		}

		return values, "", nil
	case sdk.FieldRows:
		return checkRows(field, values)
	case sdk.FieldAmounts:
		return checkAmounts(field, values, allowed)
	case sdk.FieldRich:
		text, problem, details := checkRich(values)
		if problem == "" && len(text) == 0 && field.Required {
			problem = "core.form.required"
		}

		return text, problem, details
	case sdk.FieldPaper:
		text := sdk.PaperText(sdk.Values{field.Name: values}.Get(field.Name))
		if len(text) > sdk.MaxPaper {
			return nil, "core.paper.too_long", nil
		}

		return []string{text}, "", nil
	case sdk.FieldDeal:
		return checkDeal(field, values)
	case sdk.FieldPayWays:
		sent := strings.Join(values, ",")
		ways, ok := sdk.ReadPayWays(sent, field.Pays)
		if !ok && sent == strings.Join(field.Value, ",") { // Somebody disconnected a service, and nobody touched it here.
			ways, ok = sdk.PayWays(sent), true
		}
		if !ok {
			return nil, "core.form.pay_ways", nil
		}

		return []string{string(ways)}, "", nil
	case sdk.FieldPlan:
		return checkPlan(field, values, allowed)
	case sdk.FieldFlow:
		return checkFlow(field, values, allowed)
	case sdk.FieldChecklists:
		if _, err := (sdk.Values{field.Name: values}).Checklists(field.Name); err != nil {
			return nil, sdk.ErrChecklist.Key, nil
		}

		return values, "", nil
	}

	if len(values) == 0 {
		if field.Kind == sdk.FieldSelect && (field.Required || !allowed("")) {
			return nil, "core.form.choose", nil
		}
		if field.Required {
			return nil, "core.form.required", nil
		}

		return nil, "", nil
	}
	values = values[:1]
	value := values[0]
	switch field.Kind {
	case sdk.FieldSelect:
		if !allowed(value) {
			return nil, "core.form.choose", nil
		}
	case sdk.FieldCheck:
		values = []string{"1"}
	case sdk.FieldDate:
		if day, err := time.Parse(time.DateOnly, value); err != nil || day.Year() < 1900 || day.Year() > 9999 {
			return nil, "core.form.date", nil
		}
	case sdk.FieldMoment:
		if at, err := time.Parse("2006-01-02T15:04", value); err != nil || at.Year() < 1900 || at.Year() > 9999 {
			return nil, "core.form.moment", nil
		}
	case sdk.FieldTime:
		if _, err := time.Parse("15:04", value); err != nil {
			return nil, "core.form.time", nil
		}
	case sdk.FieldHours:
		hours, err := strconv.ParseFloat(value, 64)
		if err != nil || !(hours >= 0 && hours <= maxHours) {
			return nil, "core.form.hours", map[string]any{"max": maxHours}
		}
		values = []string{strconv.Itoa(int(math.Round(hours * 60)))}
	case sdk.FieldNumber:
		if number, err := strconv.Atoi(value); err != nil || number < field.Min || number > field.Max {
			return nil, "core.form.number", map[string]any{"min": field.Min, "max": field.Max}
		}
	case sdk.FieldDecimal:
		number, ok := sdk.Decimal(value, field.Decimals)
		if !ok {
			return nil, "core.form.decimal", map[string]any{"places": field.Decimals}
		}
		// A duration, which becomes minutes.
		if hours, err := strconv.ParseFloat(number, 64); field.Unit == "h" && (err != nil || hours < 0 || hours > maxHours) {
			return nil, "core.form.hours", map[string]any{"max": maxHours}
		}
		values = []string{number}
	case sdk.FieldMoney:
		_, code, _ := strings.Cut(value, " ")
		if !slices.Contains(field.Currencies, code) {
			return nil, "core.form.choose", nil
		}
		money, ok := sdk.ReadMoney(value)
		if !ok {
			return nil, "core.form.decimal", map[string]any{"places": sdk.CurrencyPlaces(code)}
		}
		values = []string{sdk.MoneyText(money)}
	case sdk.FieldPeriod:
		from, to, ok := sdk.Period(value)
		if !ok {
			return nil, "core.form.period", nil
		}
		values = []string{from + ".." + to}
	case sdk.FieldColor:
		color, ok := sdk.Color(value)
		if !ok {
			return nil, "core.form.color", nil
		}
		values = []string{color}
	case sdk.FieldFormat:
		written, ok := field.Format.Check(value)
		if !ok && len(field.Value) > 0 && sdk.NumberKey(value) == sdk.NumberKey(field.Value[0]) {
			written, ok = field.Value[0], true // From before the module checked it: nobody touched it.
		}
		if !ok {
			return nil, field.Format.Label + "_wrong", nil
		}
		values = []string{written}
	case sdk.FieldRecord:
		if !sdk.IsID(value) {
			return nil, "core.form.choose", nil
		}
	case sdk.FieldIndex:
		if sdk.AddToMonth(value, 0) != value {
			return nil, "core.form.choose", nil
		}
	default:
		if problem := checkContact(field.Kind, value); problem != "" {
			return nil, problem, nil
		}
		longest := field.Max
		if longest == 0 {
			longest = maxText
		}
		if utf8.RuneCountInString(value) > longest {
			return nil, "core.form.too_long", map[string]any{"max": longest}
		}
	}

	return values, "", nil
}

// checkContact checks what a person writes to reach someone: it has to open when somebody clicks on it.
func checkContact(kind sdk.FieldKind, value string) (problem string) {
	switch kind {
	case sdk.FieldEmail:
		if address, err := mail.ParseAddress(value); err != nil || address.Address != value {
			return "core.form.email"
		}
	case sdk.FieldPhone:
		digits := dialled(value)
		if len(digits) < 3 || strings.ContainsFunc(value, func(c rune) bool { return !strings.ContainsRune("0123456789+()-. x/#*", c) }) {
			return "core.form.phone"
		}
	case sdk.FieldLink:
		if _, ok := sdk.WebAddress(value); !ok {
			return "core.form.link"
		}
	}

	return ""
}

func checkRich(values []string) (text []string, problem string, details map[string]any) {
	if len(values) == 0 {
		return nil, "", nil
	}
	if len(values[0]) > sdk.MaxRich {
		return nil, "core.form.rich_too_long", nil
	}
	if clean := sdk.Rich(values[0]); clean != "" {
		text = []string{clean}
	}

	return text, "", nil
}

// checkRows checks each cell of each row as the field of its column.
func checkRows(field sdk.Field, values []string) (rows []string, problem string, details map[string]any) {
	if len(values) > field.Max {
		return nil, "core.form.too_many_rows", map[string]any{"max": field.Max}
	}
	for _, sent := range (sdk.Values{field.Name: values}).Rows(field.Name) {
		if len(sent) != len(field.Columns) {
			return nil, "core.form.choose", nil
		}
		row := make([]string, len(sent))
		for i, column := range field.Columns {
			value, problem, details := checkField(column, map[string][]string{column.Name: {sent[i]}})
			if problem != "" {
				return nil, problem, details
			}
			row[i] = sdk.Values{column.Name: value}.Get(column.Name)
		}
		rows = append(rows, sdk.EncodeRow(row...))
	}

	return rows, "", nil
}

func checkAmounts(field sdk.Field, values []string, allowed func(string) bool) (rows []string, problem string, details map[string]any) {
	seen := map[string]bool{}
	for _, row := range (sdk.Values{field.Name: values}).Rows(field.Name) {
		if len(row) != 2 || !allowed(row[0]) || seen[row[0]] {
			return nil, "core.form.choose", nil
		}
		seen[row[0]] = true
		count, err := strconv.Atoi(row[1])
		if err != nil || count < 1 || count > field.Max {
			return nil, "core.form.number", map[string]any{"min": 1, "max": field.Max}
		}
		rows = append(rows, sdk.EncodeRow(row[0], strconv.Itoa(count)))
	}
	if len(rows) == 0 && field.Required {
		return nil, "core.form.required", nil
	}

	return rows, "", nil
}

func checkPlan(field sdk.Field, values []string, allowed func(string) bool) (plan []string, problem string, details map[string]any) {
	p, err := (sdk.Values{field.Name: values}).Plan(field.Name)
	if err != nil {
		return nil, sdk.ErrPlan.Key, nil
	}
	for i := range p.Tasks {
		t := &p.Tasks[i]
		if t.Person != "" && !allowed(t.Person) {
			return nil, "core.form.choose", nil
		}
		// Someone may have deleted it meanwhile.
		if !slices.ContainsFunc(field.Templates, func(one sdk.PlanTask) bool { return one.Template == t.Template }) {
			t.Template = ""
		}
	}

	return []string{sdk.EncodePlan(p)}, "", nil
}

func checkFlow(field sdk.Field, values []string, allowed func(string) bool) (flow []string, problem string, details map[string]any) {
	if len(values) == 0 && len(field.Flows) > 0 {
		return nil, "", nil
	}
	f, err := (sdk.Values{field.Name: append(values, "{}")}).Flow(field.Name)
	if refused, ok := errors.AsType[*sdk.FieldError](err); ok {
		return nil, refused.Key, nil
	}
	at := slices.IndexFunc(field.Flows, func(one sdk.FlowOption) bool { return one.ID == f.From })
	if (at < 0) != (f.From == "") || f.From == "" && len(field.Flows) > 0 {
		return nil, "core.form.choose", nil
	}
	if at >= 0 {
		f.Dated = field.Flows[at].Dated
	}
	if slices.ContainsFunc(f.Steps, func(s sdk.FlowStep) bool { return s.Person != "" && !allowed(s.Person) }) {
		return nil, "core.form.choose", nil
	}

	return []string{sdk.EncodeFlow(f)}, "", nil
}

func checkTags(names []string) (tags []string, problem string, details map[string]any) {
	for _, name := range names {
		if slices.ContainsFunc(tags, func(other string) bool { return strings.EqualFold(other, name) }) {
			continue
		}
		if utf8.RuneCountInString(name) > sdk.MaxTagName {
			return nil, "core.form.tag_too_long", map[string]any{"max": sdk.MaxTagName}
		}
		tags = append(tags, name)
	}
	if len(tags) > sdk.MaxTags {
		return nil, "core.form.too_many_tags", map[string]any{"max": sdk.MaxTags}
	}

	return tags, "", nil
}
