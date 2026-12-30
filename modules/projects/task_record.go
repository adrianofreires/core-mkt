package projects

import (
	"cmp"
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

func showTask(ctx context.Context, tx sdk.Tx, id, _ string) (*sdk.Record, error) {
	t, err := findTask(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	known, err := lookUpTasks(ctx, tx, today, t)
	if err != nil {
		return nil, err
	}
	record := &sdk.Record{Title: t.Title, Status: t.Status, Own: t.isFor(tx), Tabs: []sdk.Tab{}}
	record.Pending = known.items[id][1] - known.items[id][0]
	record.PartOf, record.Parts = t.wholeOf(), known.partsIn(tx, t, nil)
	if tx.Can(write) {
		switch {
		case t.ParentID != "":
			record.Goes = sdk.PartOut
		case len(record.Parts) == 0:
			record.Goes = sdk.PartInto
		}
	}
	if t.ParentID != "" {
		record.Note = "projects.task.part_note"
		if record.Step, err = placeOf(ctx, tx, known, t); err != nil {
			return nil, err
		}
	}
	if p, ok := known.projects[t.ProjectID]; ok {
		record.Parent = &sdk.Parent{Kind: kind, ID: p.ID, Title: p.Name, Tab: "tasks"}
	}
	if !record.Own {
		record.Hint = "projects.task.read_only"
		if slices.Contains(t.Followers, tx.Person().MembershipID) {
			record.Hint = "projects.task.you_follow"
		}
	}
	if t.ParentID == "" && tx.Can(configure) {
		record.Keeping = &sdk.Keeping{About: sdk.Notice{Key: "projects.template.keep_task"}}
	}
	record.Facts = known.facts(t, record.Own, tx.Can(write))
	past, err := pastFacts(ctx, tx, t)
	if err != nil {
		return nil, err
	}
	record.Facts = append(past, record.Facts...)
	record.Following = followingOf(t, known, tx.Person().MembershipID)
	if t.ParentID == "" && (record.Own || known.repeats[id]) {
		s, err := seriesOf(ctx, tx, ofTask(id))
		if err != nil {
			return nil, err
		}
		if s != nil || tx.Can(write) && isOpen(t) {
			record.Repeating = repeating(s, t.StartsOn, t.DueOn, tx.Can(write), false, today)
		}
	}

	if !record.Own {
		record.Panels = append(record.Panels, sdk.Panel{
			Kind: sdk.PanelText, Label: "projects.project.about", Text: t.Description, Empty: "projects.project.no_description",
		})
	}
	if t.ParentID == "" {
		parts, err := partsPanel(ctx, tx, known, t)
		if err != nil {
			return nil, err
		}
		record.Panels = append(record.Panels, parts)
	}
	lists, err := checklistsPanel(ctx, tx, ofTask(id), record.Own)
	if err != nil {
		return nil, err
	}
	lists.Splits = record.Own && t.ParentID == "" && len(record.Parts) < maxParts
	links := sdk.Panel{Kind: sdk.PanelLinks, Label: "projects.task.links"}
	if record.Own {
		links.Add, links.Remove = "link_add", "link_remove"
	}
	if links.Entries, err = linksOf(ctx, tx, id); err != nil {
		return nil, err
	}
	notes, err := notesPanel(ctx, tx, ofTask(id))
	if err != nil {
		return nil, err
	}
	events, err := activityPanel(ctx, tx, ofTask(id))
	record.Panels = append(record.Panels, lists)
	if record.Own || len(links.Entries) > 0 {
		record.Panels = append(record.Panels, links)
	}
	record.Panels = append(record.Panels, notes, events)

	return record, err
}

// pastFacts are what the history says of the task now: the date that it had at first, when it is another one, and why
// somebody cancelled it.
func pastFacts(ctx context.Context, tx sdk.Tx, t task) ([]sdk.Fact, error) {
	facts := []sdk.Fact{}
	why, err := whyCancelled(ctx, tx, t)
	if err != nil {
		return nil, err
	}
	if why != "" {
		facts = append(facts, sdk.Fact{Label: "projects.task.cancel_reason", Cell: sdk.TextCell(why)})
	}
	first, err := firstDue(ctx, tx, t)
	if err != nil || first == "" {
		return facts, err
	}
	cell := sdk.DateCell(first)
	if t.DueOn != "" {
		days, label := daysBetween(first, t.DueOn), "projects.task.due_later"
		if days < 0 {
			days, label = -days, "projects.task.due_earlier"
		}
		cell.Mark = &sdk.Mark{Label: label, Count: days}
	}

	return append(facts, sdk.Fact{Label: "projects.task.first_due", Cell: cell}), nil
}

// firstDue returns the date that a task had at first, or an empty text when it still has that one.
func firstDue(ctx context.Context, tx sdk.Tx, t task) (first string, err error) {
	err = tx.QueryRow(ctx, `
		SELECT COALESCE((SELECT details ->> 'from' FROM mod_projects.activity
			WHERE task_id = $1 AND action = 'changed_due' AND details ->> 'from' <> '' ORDER BY id LIMIT 1), '')`, t.ID).Scan(&first)
	if first == t.DueOn {
		first = ""
	}

	return first, err
}

// dueBefore says the first date of a task next to the one that it has now.
func dueBefore(ctx context.Context, tx sdk.Tx, t task) (*sdk.Notice, error) {
	first, err := firstDue(ctx, tx, t)
	if err != nil || first == "" {
		return nil, err
	}
	date, err := tx.Date(first)

	return &sdk.Notice{Key: "projects.task.due_was", Values: map[string]any{"date": date}}, err
}

// facts has what nobody changes on the page. Whoever only reads the task gets the rest as facts too.
func (l taskLookup) facts(t task, canChange, canMove bool) []sdk.Fact {
	facts := []sdk.Fact{}
	if t.FlowID != "" && isOpen(t) { // Whose turn it is.
		if at := slices.IndexFunc(l.inside[t.ID], isOpen); at >= 0 {
			now := l.inside[t.ID][at]
			with := sdk.NoValue("projects.task.nobody")
			if len(now.People) > 0 {
				with = sdk.PeopleCell(namesOf(l.people, now.People))
			}
			facts = append(facts, sdk.Fact{Label: "projects.step.with", Cell: with})
		}
	}
	people := func(ids []string) sdk.Cell {
		if len(ids) == 0 {
			return sdk.NoValue("projects.task.nobody")
		}

		return sdk.PeopleCell(namesOf(l.people, ids))
	}
	if !canChange {
		start, spent := sdk.NoValue("projects.project.no_start"), sdk.NoValue("projects.project.no_hours")
		if t.StartsOn != "" {
			start = sdk.DateCell(t.StartsOn)
		}
		if inside := l.inside[t.ID]; len(inside) > 0 {
			spent = sdk.HoursCell(sumOf(inside))
			spent.Mark = &sdk.Mark{Label: "projects.task.hours_sum"}
		} else if t.Minutes > 0 {
			spent = sdk.HoursCell(t.Minutes)
		}
		facts = append(facts,
			sdk.Fact{Label: "projects.task.people", Cell: people(t.People)},
			sdk.Fact{Label: "projects.task.followers", Cell: people(t.Followers)},
			sdk.Fact{Label: "projects.project.start", Cell: start},
			sdk.Fact{Label: "projects.project.due", Cell: l.due(t)},
			sdk.Fact{Label: "projects.task.priority", Cell: sdk.LabelCell("projects.priority." + t.Priority)},
			sdk.Fact{Label: "projects.project.hours", Cell: spent},
		)
		if len(t.Pieces) > 0 {
			facts = append(facts, sdk.Fact{Label: "projects.task.pieces", Cell: sdk.AmountsCell(l.channels.amounts(t.Pieces))})
		}
		if t.Service != "" {
			facts = append(facts, sdk.Fact{Label: "projects.task.service", Cell: sdk.TextCell(t.Service)})
		}
		if t.AirsAt != "" {
			facts = append(facts, sdk.Fact{Label: "projects.task.airs", Cell: sdk.MomentCell(t.AirsAt)})
		}
		if tags := l.tags[t.ID]; len(tags) > 0 {
			facts = append(facts, sdk.Fact{Label: "projects.project.tags", Cell: sdk.TagsCell(tags)})
		}
	}
	client := t.ClientID
	if p, ok := l.projects[t.ProjectID]; ok {
		client = p.ClientID
	}
	if client != "" {
		facts = append(facts, sdk.Fact{Label: "projects.project.client", Cell: sdk.ClientCell(l.clients[client])})
	}

	if p, ok := l.projects[t.ProjectID]; ok && t.ParentID != "" {
		facts = append(facts, sdk.Fact{Label: "projects.project.one", Cell: sdk.TextCell(p.Name)})
	}

	// Whoever may put it in another one has a field for that.
	if s, ok := l.stages[cmp.Or(t.StageID, t.ParentStage)]; ok && (t.ParentID != "" || !canMove) {
		facts = append(facts, sdk.Fact{Label: "projects.task.stage", Cell: sdk.TextCell(s.Name)})
	}

	return append(facts, sdk.Fact{Label: "projects.task.author", Cell: sdk.PersonCell(l.people[t.AuthorID])})
}
