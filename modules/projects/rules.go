package projects

import (
	"context"

	"github.com/adrianofreires/core-mkt/sdk"
)

// The roles of a task in the rules.
const (
	roleWho    = "who"
	roleFollow = "follow"
	roleLead   = "lead"
	roleAuthor = "author"
)

// What the rule of the tasks without someone or something looks for.
const (
	noPerson = "person"
	noDue    = "due"
)

// taskRules are the automations of the agency about tasks. They only look at what someone can work on now: no step
// that waits for another one, and nothing of a project that is over.
func taskRules() []sdk.Rule {
	who := sdk.RuleRole{Name: roleWho, Morning: true}
	follow := sdk.RuleRole{Name: roleFollow}
	lead := sdk.RuleRole{Name: roleLead, Hint: "projects.task.rule_to_lead_help"}
	starts := func(role sdk.RuleRole) sdk.RuleRole {
		role.Start = true

		return role
	}

	return []sdk.Rule{
		{
			Name: "due", Days: &sdk.RuleDays{Choices: []int{1, 2, 3, 5, 7, 10}, Start: 3}, Roles: []sdk.RuleRole{starts(who), follow, lead},
			Find: func(ctx context.Context, tx sdk.Tx, q sdk.RuleQuery) ([]sdk.RuleMatch, error) {
				return findTasks(ctx, tx, q, `t.due_on BETWEEN $1::date AND $2::date`)
			},
		},
		{
			// The summary of the morning already tells it to who does the task.
			Name: "late", Repeats: true, Roles: []sdk.RuleRole{who, follow, starts(lead)},
			Find: func(ctx context.Context, tx sdk.Tx, q sdk.RuleQuery) ([]sdk.RuleMatch, error) {
				return findTasks(ctx, tx, q, `t.due_on < LEAST($1::date, $2::date)`)
			},
		},
		{
			// A subtask often has neither, and its task answers for it.
			Name: "bare", Days: &sdk.RuleDays{Choices: []int{0, 1, 2, 5}, Start: 1, Back: true}, Repeats: true, Checks: []string{noPerson, noDue},
			Roles: []sdk.RuleRole{starts(sdk.RuleRole{Name: roleAuthor}), starts(lead)},
			Find: func(ctx context.Context, tx sdk.Tx, q sdk.RuleQuery) ([]sdk.RuleMatch, error) {
				found, err := findTasks(ctx, tx, q, `t.parent_id IS NULL
					AND (CARDINALITY(t.people) = 0 AND 'person' = ANY($3::text[]) OR t.due_on IS NULL AND 'due' = ANY($3::text[]))
					AND (t.created_at AT TIME ZONE (SELECT a.default_timezone FROM core.tenants a WHERE a.id = t.tenant_id))::date <= LEAST($1::date, $2::date)`)
				for i := range found {
					found[i].Mark = "" // What it lacks stays the same thing to do, whatever its date.
				}

				return found, err
			},
		},
	}
}

// findTasks returns the open tasks of the agency that a condition finds, the oldest due date first. The condition
// receives today and the day of the rule.
func findTasks(ctx context.Context, tx sdk.Tx, q sdk.RuleQuery, condition string) ([]sdk.RuleMatch, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, COALESCE(t.due_on::text, ''), CARDINALITY(t.people) = 0 AND 'person' = ANY($3::text[]), t.due_on IS NULL AND 'due' = ANY($3::text[]),
			ARRAY_TO_STRING(t.people, ','), ARRAY_TO_STRING(t.followers, ','), COALESCE(p.lead_id::text, ''), t.author_id::text
		FROM mod_projects.tasks t LEFT JOIN mod_projects.projects p ON p.id = t.project_id
		WHERE t.tenant_id = core.rls_tenant_id() AND t.done_at IS NULL AND t.waits_on IS NULL
		  AND (p.id IS NULL OR p.status NOT IN ('done', 'cancelled')) AND `+condition+`
		ORDER BY t.due_on, t.id`, q.Today, q.Day, list(q.Checks))

	return sdk.Collect(rows, err, func(row sdk.Scanner, m *sdk.RuleMatch) error {
		var alone, undated bool
		var people, followers, lead, author string
		if err := row.Scan(&m.ID, &m.Due, &alone, &undated, &people, &followers, &lead, &author); err != nil {
			return err
		}
		m.Mark = m.Due // Another date is news.
		if alone {
			m.Checks = append(m.Checks, noPerson)
		}
		if undated {
			m.Checks = append(m.Checks, noDue)
		}
		m.To = map[string][]string{roleWho: split(people), roleFollow: split(followers), roleLead: split(lead), roleAuthor: split(author)}

		return nil
	})
}
