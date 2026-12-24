package modules

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxText   = 20000 // Of a field whose module gives no limit.
	maxHours  = 100000
	maxTags   = 10
	maxTagLen = 30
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
	values, invalid := sdk.Values{}, []Invalid{}
	for _, field := range fields {
		checked, key, details := checkField(field, sent)
		if key != "" {
			invalid = append(invalid, Invalid{field.Name, key, details})
		}
		values[field.Name] = checked
	}

	return values, invalid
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
	}

	if len(values) == 0 {
		if field.Kind == sdk.FieldSelect && !allowed("") {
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
	case sdk.FieldDate:
		if day, err := time.Parse(time.DateOnly, value); err != nil || day.Year() < 1900 || day.Year() > 9999 {
			return nil, "core.form.date", nil
		}
	case sdk.FieldHours:
		hours, err := strconv.ParseFloat(value, 64)
		if err != nil || !(hours >= 0 && hours <= maxHours) {
			return nil, "core.form.hours", map[string]any{"max": maxHours}
		}
		values = []string{strconv.Itoa(int(math.Round(hours * 60)))}
	default:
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

func checkTags(names []string) (tags []string, problem string, details map[string]any) {
	for _, name := range names {
		if slices.ContainsFunc(tags, func(other string) bool { return strings.EqualFold(other, name) }) {
			continue
		}
		if utf8.RuneCountInString(name) > maxTagLen {
			return nil, "core.form.tag_too_long", map[string]any{"max": maxTagLen}
		}
		tags = append(tags, name)
	}
	if len(tags) > maxTags {
		return nil, "core.form.too_many_tags", map[string]any{"max": maxTags}
	}

	return tags, "", nil
}
