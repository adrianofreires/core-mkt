package modules

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Rule is an automation that comes ready with a kind of record.
type Rule struct {
	*Resource
	sdk.Rule
}

// Key names the rule, such as projects.task.due.
func (r Rule) Key() string { return r.ListKey() + "." + r.Rule.Name }

// Rules returns those of the modules that the agency uses. The transaction may be of anyone in it.
func (r *Registry) Rules(ctx context.Context, tx *sql.Tx, tenant string) (rules []Rule, err error) {
	enabled, err := r.enabled(ctx, tx, tenant)
	if err != nil {
		return nil, err
	}
	for _, res := range r.resources {
		if res.Module != CoreID && !slices.Contains(enabled, res.Module) {
			continue
		}
		for _, rule := range res.Rules {
			rules = append(rules, Rule{res, rule})
		}
	}

	return rules, nil
}

// FindMatches asks a rule for the records of the whole agency. tx is of the system.
func (r *Registry) FindMatches(ctx context.Context, tx *sql.Tx, who Who, rule Rule, q sdk.RuleQuery) (found []sdk.RuleMatch, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		found, err = rule.Find(ctx, r.inside(tx, who, rule.Module), q)

		return err
	})

	return found, err
}

// Topics lists the events that the records of this installation publish, by their names in core.outbox_events.
func (r *Registry) Topics() (names []string) {
	for _, res := range r.resources {
		for _, topic := range res.Topics {
			names = append(names, topic.EventName(res.ListKey()))
		}
	}

	return names
}

// Actions lists what an automation may do to a record.
func (r *Registry) Actions() (actions []sdk.ActionRef) {
	for _, res := range r.resources {
		for _, action := range res.Bulk {
			if action.Version > 0 {
				actions = append(actions, sdk.ActionRef{Key: res.ListKey(), Name: action.Name, Version: action.Version})
			}
		}
	}

	return actions
}

// topic returns the latest version of a topic.
func (r *Resource) topic(name string) (latest sdk.Topic, ok bool) {
	for _, topic := range r.Topics {
		if topic.Name == name && topic.Version > latest.Version {
			latest, ok = topic, true
		}
	}

	return latest, ok
}

func (r *Resource) checkAutomation() error {
	seen := map[string]bool{}
	for _, topic := range r.Topics {
		name := topic.EventName(r.Kind)
		if !kindRe.MatchString(topic.Name) || topic.Version < 1 || seen[name] {
			return fmt.Errorf("the topic %q needs a lowercase name and a version of its own, from 1", topic.Name)
		}
		seen[name] = true
	}
	if len(r.Rules) > 0 && r.Briefs == nil {
		return errors.New("Rules need Briefs")
	}
	for _, rule := range r.Rules {
		if !kindRe.MatchString(rule.Name) || seen[rule.Name] || rule.Find == nil || len(rule.Roles) == 0 {
			return fmt.Errorf("the rule %q needs a lowercase name of its own, Roles, and Find", rule.Name)
		}
		seen[rule.Name] = true
		if rule.Days != nil && !slices.Contains(rule.Days.Choices, rule.Days.Start) {
			return fmt.Errorf("the rule %q starts with days that nobody can choose", rule.Name)
		}
	}

	return nil
}
