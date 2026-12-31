package projects

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

const taskKind = "task"

var priorities = []string{"low", "normal", "high", "urgent"}

func tasks() sdk.Resource {
	return sdk.Resource{
		Kind: taskKind, Path: "projects-tasks", Icon: sdk.IconTasks, Read: read, Write: write, OfClient: true, OfPerson: true, Inline: true, Own: true,
		Statuses: taskStatuses, StatusesOf: currentStatuses, StatusEditor: statusEditor(), ListEditor: channelEditor(), Refills: []string{sdk.TemplateField, "start", "relation", "flow"},
		Actions: append([]sdk.Action{
			// Each one checks that the person does the task, or may change any.
			{Name: "checklist", Quiet: true, Run: taskChecklist},
			{Name: "link_add", Quiet: true, Run: addLink},
			{Name: "link_remove", Quiet: true, Run: removeLink},
			{Name: "note_save", Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
				if _, err := findTask(ctx, tx, id); err != nil {
					return err
				}

				return saveNote(ctx, tx, ofTask(id), values)
			}},
			{Name: "note_delete", Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
				return deleteNote(ctx, tx, ofTask(id), values)
			}},
			{Name: sdk.PartAdd, Quiet: true, Run: addParts},
			{Name: sdk.PartMove, Quiet: true, Run: movePart},
			{Name: sdk.PartFrom, Quiet: true, Run: partFrom},
			{Name: sdk.PartOut, Permission: write, Run: partOut, Quiet: true},
			{Name: sdk.PartInto, Permission: write, Run: partInto, Quiet: true},
			{Name: sdk.FinishAll, Quiet: true, Run: finish},
			{Name: sdk.Cancel, Permission: write, Quiet: true, Run: cancelTask},
			{Name: reopen, Quiet: true, Run: reopenTask},
			{Name: shift, Quiet: true, Run: shiftParts},
			{Name: keepSum, Quiet: true, Run: forgetOwnHours},
			{Name: sdk.FlowUse, Permission: write, Quiet: true, Run: useFlow},
			{Name: sdk.DatesMove, Quiet: true, Run: moveDates},
			{Name: sdk.DatesKeep, Quiet: true, Run: keepDates},
			{Name: sdk.StepFree, Permission: write, Quiet: true, Run: freeStep},
			{Name: sdk.StepBack, Quiet: true, Run: sendBack},
			// For whoever sees the task.
			{Name: sdk.Follow, Run: follow},
			{Name: sdk.Unfollow, Run: unfollow},
		}, slices.Concat(repeatActions(taskAction), templateActions(taskKind, keepTask, func(ctx context.Context, tx sdk.Tx, id string) error {
			_, err := findTask(ctx, tx, id)

			return err
		}, func(ctx context.Context, tx sdk.Tx, id string) error {
			_, err := lockTask(ctx, tx, id)

			return err
		}))...),
		Delete: &sdk.Deletion{Permission: write, Run: deleteTask, Skip: func(ctx context.Context, tx sdk.Tx, id string) error {
			if _, err := lockWhole(ctx, tx, id); err != nil {
				return err
			}

			return bearNow(ctx, tx, ofTask(id), false)
		}},
		Talk:   &sdk.Talk{Crowd: taskCrowd},
		Files:  &sdk.Files{Keeps: keepsTaskFiles, OfClient: tasksOfClient, Clients: clientsOfTasks},
		Timed:  timedTasks(),
		Briefs: taskBriefs, Day: taskDay, Topics: topics(), Rules: taskRules(),
		Notices: []sdk.NoticeKind{sdk.NoticeAssigned, sdk.NoticeRepeat, sdk.NoticeStatus, sdk.NoticeDue, sdk.NoticeDone},
		List:    listTasks, Board: taskBoard, Show: showTask, Form: taskForm, Save: saveTask, SetStatus: setTaskStatus, Copy: copyTask, Portal: taskPortal(),
		Matching: matchingTasks, Search: searchTasks, SearchTexts: searchInTasks, Bulk: taskBulk(), ExportMany: exportTasks, ExportHelp: "projects.bulk.export_help",
		Wholes: findWholes, Import: importTasks(), Works: taskWorks(),
	}
}

// task is a row of mod_projects.tasks. What is missing is empty.
type task struct {
	// custom are the custom fields of the template that a new task starts with.
	custom                 string
	ID, Title, Description string
	ProjectID, ClientID    string
	Status, Priority       string
	StartsOn, DueOn        string
	Minutes                int64
	People, Followers      []string
	Everyone               bool
	AuthorID               string // A membership.
	StageID                string // Always empty for a subtask, which is where its task is.
	// Pieces and AirsAt, such as 2026-03-01T09:00, say where the work is published and when. A subtask has none.
	Pieces []piece
	AirsAt string
	// ServiceID and Service are what the agency sold and this task delivers, with the name that it had.
	ServiceID, Service string
	// Of the main task, for a subtask. Whoever does not see it knows only its title.
	ParentID, ParentTitle string
	ParentPeople          []string
	SeesParent            bool
	ParentStage           string
	// FlowID, Flow, and Dated are the workflow of a main task, with the name that it had. SlipStep is the one that
	// ended or ends later, on SlipDay, until someone decides about the next ones.
	FlowID, Flow      string
	Dated             bool
	SlipStep, SlipDay string
	// WaitsOn is the open step before this one, unless someone Freed it. BackBy sent it back, a membership.
	WaitsOn         string
	Freed           bool
	BackBy, BackWhy string
	// DoneOn is only for a new task that comes from another tool: the civil date when it was done.
	DoneOn string
	// Born reports that a repetition creates it, for the author of the one before.
	Born bool
}

const taskColumns = `t.id::text, t.title, t.description, COALESCE(t.project_id::text, ''), COALESCE(t.client_id::text, ''), t.status, t.priority,
		COALESCE(t.starts_on::text, ''), COALESCE(t.due_on::text, ''), t.estimated_minutes,
		ARRAY_TO_STRING(t.people, ','), ARRAY_TO_STRING(t.followers, ','), t.everyone, t.author_id::text,
		COALESCE(t.parent_id::text, ''), COALESCE(t.parent_title, ''),
		COALESCE(t.flow_id::text, ''), COALESCE(t.flow_name, ''), t.flow_dated, COALESCE(t.slip_step::text, ''), COALESCE(t.slip_day::text, ''),
		COALESCE(t.waits_on::text, ''), t.freed, COALESCE(t.back_by::text, ''), COALESCE(t.back_why, ''),
		COALESCE(t.stage_id::text, ''), t.pieces::text, COALESCE(to_char(t.airs_at, 'YYYY-MM-DD"T"HH24:MI'), ''), COALESCE(t.service_id::text, ''), COALESCE(t.service_name, ''),
		(SELECT ARRAY_TO_STRING(m.people, ',') || '|' || COALESCE(m.stage_id::text, '') FROM mod_projects.tasks m WHERE m.id = t.parent_id)`

const selectTasks = `SELECT ` + taskColumns + ` FROM mod_projects.tasks t`

func scanTask(row sdk.Scanner, t *task) error {
	var people, followers, pieces string
	var above sql.NullString // Without a main task that the person sees, it is NULL.
	err := row.Scan(&t.ID, &t.Title, &t.Description, &t.ProjectID, &t.ClientID, &t.Status, &t.Priority,
		&t.StartsOn, &t.DueOn, &t.Minutes, &people, &followers, &t.Everyone, &t.AuthorID, &t.ParentID, &t.ParentTitle,
		&t.FlowID, &t.Flow, &t.Dated, &t.SlipStep, &t.SlipDay, &t.WaitsOn, &t.Freed, &t.BackBy, &t.BackWhy, &t.StageID, &pieces, &t.AirsAt, &t.ServiceID, &t.Service, &above)
	if err != nil {
		return err
	}
	doers, phase, _ := strings.Cut(above.String, "|")
	t.ParentPeople, t.ParentStage, t.SeesParent = split(doers), phase, above.Valid
	t.People, t.Followers = split(people), split(followers)
	t.Pieces, err = scanPieces(pieces)

	return err
}

func findTask(ctx context.Context, tx sdk.Tx, id string) (t task, err error) {
	return t, scanTask(tx.QueryRow(ctx, selectTasks+` WHERE t.id = $1`, id), &t)
}

// lockTask is findTask for a change, by someone who may change the task. A change to a step may reach the others, also
// those that the person does not see, so the main task is always the first one that anybody locks.
func lockTask(ctx context.Context, tx sdk.Tx, id string) (t task, err error) {
	if err := tx.WholeAgency(ctx, func() error {
		_, err := tx.Exec(ctx, `
			SELECT 1 FROM mod_projects.tasks WHERE id = (SELECT p.parent_id FROM mod_projects.tasks p WHERE p.id = $1) FOR UPDATE`, id)

		return err
	}); err != nil {
		return t, err
	}
	if err := scanTask(tx.QueryRow(ctx, selectTasks+` WHERE t.id = $1 FOR UPDATE`, id), &t); err != nil {
		return t, err
	}
	if !t.isFor(tx) {
		return t, sdk.ErrNotFound
	}

	return t, nil
}

// isFor reports whether the person may change the task: who does it, or its main task, may, and who changes
// any project. Followers only read.
func (t task) isFor(tx sdk.Tx) bool {
	me := tx.Person().MembershipID

	return tx.Can(write) || slices.Contains(t.People, me) || slices.Contains(t.ParentPeople, me)
}

// relation is what the task belongs to, as the form has it.
func (t task) relation() string {
	switch {
	case t.ProjectID != "":
		return "project:" + t.ProjectID
	case t.ClientID != "":
		return "client:" + t.ClientID
	}

	return ""
}

// isRelation reports whether a value could be one, for what comes from an address.
func isRelation(value string) bool {
	kind, id, _ := strings.Cut(value, ":")

	return (kind == "project" || kind == "client") && sdk.IsID(id)
}

func (t *task) relate(value string) {
	if value != t.relation() { // A stage is of one project.
		t.StageID = ""
	}
	t.ProjectID, t.ClientID = "", ""
	if id, ok := strings.CutPrefix(value, "project:"); ok {
		t.ProjectID = id
	} else if id, ok := strings.CutPrefix(value, "client:"); ok {
		t.ClientID = id
	}
}

// keepTeam leaves in the task only who works on its project. Nobody does it and follows it.
func (t *task) keepTeam(ctx context.Context, tx sdk.Tx) error {
	if t.ProjectID != "" {
		known, err := projectsByID(ctx, tx, t.ProjectID)
		if err != nil {
			return err
		}
		if p, ok := known[t.ProjectID]; ok {
			t.People, t.Followers = intersect(t.People, p.Team), intersect(t.Followers, p.Team)
		}
	}
	t.Followers = slices.DeleteFunc(slices.Clone(t.Followers), func(id string) bool { return slices.Contains(t.People, id) })

	return nil
}

// insertTask creates a task and the first line of its history.
func insertTask(ctx context.Context, tx sdk.Tx, t *task, tags []string) error {
	if err := t.keepTeam(ctx, tx); err != nil {
		return err
	}
	if err := takeStatus(ctx, tx, t.Status); err != nil {
		return err
	}
	if err := takeChannels(ctx, tx, t.Pieces); err != nil {
		return err
	}
	if err := putTask(ctx, tx, t, tags); err != nil {
		return err
	}

	if err := tellTask(ctx, tx, task{}, *t); err != nil {
		return err
	}
	if t.Born {
		return logInProject(ctx, tx, *t, "task_born")
	}

	return logInProject(ctx, tx, *t, "task_added")
}

// putTask is insertTask for a task whose people and status the caller has checked, and without telling its
// project.
func putTask(ctx context.Context, tx sdk.Tx, t *task, tags []string) error {
	if err := putTasks(ctx, tx, []*task{t}); err != nil {
		return err
	}
	if len(tags) == 0 {
		return nil
	}

	return tx.AddTags(ctx, taskKind, map[string][]string{t.ID: tags})
}

// putTasks creates many tasks in one statement, each with its history. The main task of a part exists.
func putTasks(ctx context.Context, tx sdk.Tx, tasks []*task) error {
	who := tx.Person()
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		t.ID = sdk.NewID()
		if !t.Born {
			t.AuthorID = who.MembershipID
		}
		t.People, t.Followers = list(t.People), list(t.Followers)
		if t.Pieces == nil {
			t.Pieces = []piece{}
		}
		ids[i] = t.ID
	}
	rows, err := json.Marshal(tasks)
	if err != nil {
		return err
	}
	authors, err := authorsOf(ctx, tx, tasks)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.tasks (id, tenant_id, project_id, client_id, title, description, status, priority, starts_on, due_on,
			estimated_minutes, people, followers, everyone, done_at, author_id, created_by, updated_by, parent_id, parent_title, stage_id, pieces, airs_at,
			flow_id, flow_name, flow_dated, waits_on, service_id, service_name, place)
		SELECT n."ID", $1, NULLIF(n."ProjectID", '')::uuid, NULLIF(n."ClientID", '')::uuid, n."Title", n."Description", n."Status", n."Priority",
			NULLIF(n."StartsOn", '')::date, NULLIF(n."DueOn", '')::date, n."Minutes", n."People", n."Followers", n."Everyone",
			CASE WHEN n."Status" = 'done' THEN LEAST(NOW(), (NULLIF(n."DoneOn", '')::date + TIME '12:00') AT TIME ZONE 'UTC') END, n."AuthorID",
			($4::jsonb ->> n."AuthorID"::text)::uuid, $2,
			NULLIF(n."ParentID", '')::uuid, CASE WHEN n."ParentID" <> '' THEN n."ParentTitle" END, NULLIF(n."StageID", '')::uuid, n."Pieces", NULLIF(n."AirsAt", '')::timestamp,
			NULLIF(n."FlowID", '')::uuid, NULLIF(n."Flow", ''), n."Dated", NULLIF(n."WaitsOn", '')::uuid,
			NULLIF(n."ServiceID", '')::uuid, CASE WHEN n."ServiceID" <> '' THEN n."Service" END,
			CASE WHEN n."ParentID" = '' THEN 0 ELSE ROW_NUMBER() OVER (PARTITION BY n."ParentID" ORDER BY n.at)
				+ COALESCE((SELECT MAX(p.place) FROM mod_projects.tasks p WHERE p.parent_id = NULLIF(n."ParentID", '')::uuid), 0) END
		FROM ROWS FROM (jsonb_to_recordset($3::jsonb) AS ("ID" uuid, "ProjectID" text, "ClientID" text, "Title" text, "Description" text,
			"Status" text, "Priority" text, "StartsOn" text, "DueOn" text, "Minutes" bigint, "People" uuid[], "Followers" uuid[],
			"Everyone" boolean, "ParentID" text, "ParentTitle" text, "DoneOn" text, "AuthorID" uuid, "StageID" text, "Pieces" jsonb, "AirsAt" text,
			"FlowID" text, "Flow" text, "Dated" boolean, "WaitsOn" text, "ServiceID" text, "Service" text)) WITH ORDINALITY
			n ("ID", "ProjectID", "ClientID", "Title", "Description", "Status", "Priority", "StartsOn", "DueOn", "Minutes", "People", "Followers",
			"Everyone", "ParentID", "ParentTitle", "DoneOn", "AuthorID", "StageID", "Pieces", "AirsAt", "FlowID", "Flow", "Dated", "WaitsOn", "ServiceID", "Service", at)`,
		who.TenantID, who.UserID, string(rows), authors); err != nil {
		return err
	}

	action := "task_created"
	if len(tasks) > 0 && tasks[0].Born {
		action = "task_born"
	}

	if err := publishAll(ctx, tx, taskKind, sdk.TopicCreated, ids...); err != nil {
		return err
	}

	return logTasks(ctx, tx, ids, action)
}

// authorsOf returns the user of the author of each task, by membership, as JSON. Another person's only comes
// up in work that nobody asks for at the time, such as the next task of a repetition.
func authorsOf(ctx context.Context, tx sdk.Tx, tasks []*task) (string, error) {
	who := tx.Person()
	users := map[string]string{who.MembershipID: who.UserID}
	var others []string
	for _, t := range tasks {
		if _, known := users[t.AuthorID]; !known && !slices.Contains(others, t.AuthorID) {
			others = append(others, t.AuthorID)
		}
	}
	if len(others) > 0 {
		people, err := tx.People(ctx, others...)
		if err != nil {
			return "", err
		}
		for id, person := range people {
			users[id] = person.UserID
		}
	}
	found, err := json.Marshal(users)

	return string(found), err
}

// updateTask saves what the caller changed in a task that it has locked. tags is nil when they stay.
func updateTask(ctx context.Context, tx sdk.Tx, before, t task, tags *[]string) error {
	if err := t.keepTeam(ctx, tx); err != nil {
		return err
	}
	var all changes
	all.add("title", before.Title, t.Title)
	all.add("description", before.Description, t.Description)
	all.add("relation", before.relation(), t.relation())
	all.add("task_status", before.Status, t.Status)
	all.add("priority", before.Priority, t.Priority)
	all.add("start", before.StartsOn, t.StartsOn)
	all.add("due", before.DueOn, t.DueOn)
	all.add("hours", strconv.FormatInt(before.Minutes, 10), strconv.FormatInt(t.Minutes, 10))
	if !slices.Equal(before.Pieces, t.Pieces) {
		if err := takeChannels(ctx, tx, t.Pieces); err != nil {
			return err
		}
		set, err := channelsOf(ctx, tx)
		if err != nil {
			return err
		}
		from, err := set.spoken(tx, before.Pieces)
		if err != nil {
			return err
		}
		to, err := set.spoken(tx, t.Pieces)
		if err != nil {
			return err
		}
		all.add("pieces", from, to)
	}
	all.add("air", before.AirsAt, t.AirsAt)
	all.addSet("people", before.People, t.People)
	all.addSet("followers", before.Followers, t.Followers)
	all.add("everyone", strconv.FormatBool(before.Everyone), strconv.FormatBool(t.Everyone))
	if tags != nil {
		had, err := tx.TagsOf(ctx, taskKind, t.ID)
		if err != nil {
			return err
		}
		all.addTags(had[t.ID], *tags)
		if err := tx.SetTags(ctx, taskKind, t.ID, *tags); err != nil {
			return err
		}
	}
	if len(all) == 0 && t.StageID == before.StageID {
		return nil
	}
	if t.Status != before.Status {
		if t.WaitsOn != "" {
			return &sdk.FieldError{Field: "status", Key: "projects.errors.step_waits"}
		}
		if err := takeStatus(ctx, tx, t.Status); err != nil {
			return err
		}
	}

	if isOpen(before) && !isOpen(t) {
		if err := tx.StopTimer(ctx, taskKind, t.ID); err != nil {
			return err
		}
	}

	// The history goes first, because the person may leave the task with this change.
	if err := all.log(ctx, tx, ofTask(t.ID)); err != nil {
		return err
	}
	if t.StageID != before.StageID {
		known, err := stagesByID(ctx, tx, before.StageID, t.StageID)
		if err != nil {
			return err
		}
		if err := logStage(ctx, tx, []string{t.ID}, known[before.StageID], known[t.StageID]); err != nil {
			return err
		}
	}
	if t.Status != before.Status && (!isOpen(t) || !isOpen(before)) {
		action := "task_finished"
		if isOpen(t) {
			action = "task_reopened"
		} else if t.Status == cancelled {
			action = "task_cancelled"
		}
		if err := logInProject(ctx, tx, t, action); err != nil {
			return err
		}
	}
	if t.Pieces == nil {
		t.Pieces = []piece{}
	}
	pieces, err := json.Marshal(t.Pieces)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE mod_projects.tasks SET project_id = NULLIF($2, '')::uuid, client_id = NULLIF($3, '')::uuid,
			shown_to = CASE WHEN project_id::text IS NOT DISTINCT FROM NULLIF($2, '') AND client_id::text IS NOT DISTINCT FROM NULLIF($3, '')
				OR shown_to = COALESCE(NULLIF($3, '')::uuid, (SELECT p.client_id FROM mod_projects.projects p WHERE p.id = NULLIF($2, '')::uuid)) THEN shown_to END,
			title = $4, description = $5,
			status = $6, priority = $7, starts_on = NULLIF($8, '')::date, due_on = NULLIF($9, '')::date, estimated_minutes = $10,
			people = $11::uuid[], followers = $12::uuid[], everyone = $13,
			done_at = CASE WHEN $6 IN ('done', 'cancelled') THEN COALESCE(done_at, NOW()) END, stage_id = NULLIF($15, '')::uuid,
			pieces = $16::jsonb, airs_at = NULLIF($17, '')::timestamp,
			freed = freed AND $6 NOT IN ('done', 'cancelled'), back_by = CASE WHEN $6 NOT IN ('done', 'cancelled') THEN back_by END,
			back_why = CASE WHEN $6 NOT IN ('done', 'cancelled') THEN back_why END, updated_at = NOW(), updated_by = $14
		WHERE id = $1`,
		t.ID, t.ProjectID, t.ClientID, t.Title, t.Description, t.Status, t.Priority, t.StartsOn, t.DueOn, t.Minutes,
		list(t.People), list(t.Followers), t.Everyone, tx.Person().UserID, t.StageID, string(pieces), t.AirsAt)
	if err != nil {
		return err
	}
	if err := tellTask(ctx, tx, before, t); err != nil {
		return err
	}
	if t.ParentID != "" {
		if isOpen(before) == isOpen(t) {
			return nil
		}

		return settle(ctx, tx, t.ParentID, "")
	}
	if t.Title != before.Title {
		if err := renameNext(ctx, tx, ofTask(t.ID), before.Title, t.Title); err != nil {
			return err
		}
	}
	if err := followWhole(ctx, tx, before, t); err != nil || isOpen(t) || !isOpen(before) {
		return err
	}

	return bearNow(ctx, tx, ofTask(t.ID), true)
}

func setTaskStatus(ctx context.Context, tx sdk.Tx, id, status, seen string) (string, error) {
	before, err := lockTask(ctx, tx, id)
	if err != nil {
		return "", err
	}
	t := before
	t.Status = status
	if seen != "" {
		if err := notSeen(ctx, tx, before, t, sdk.Values{"status": {seen}}); err != nil {
			return "", err
		}
	}

	if err := updateTask(ctx, tx, before, t, nil); err != nil {
		return "", err
	}

	return t.Title, afterStep(ctx, tx, before, t)
}

func deleteTask(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
	t, err := lockPart(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	if t.SeesParent {
		if err := log(ctx, tx, ofTask(t.ParentID), "part_deleted", map[string]string{"title": t.Title}); err != nil {
			return "", "", err
		}
	}
	if t.ParentID != "" {
		if err := settle(ctx, tx, t.ParentID, id); err != nil {
			return "", "", err
		}
	}
	parts, err := lockParts(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	ids := []string{id}
	for _, part := range parts {
		ids = append(ids, part.ID)
	}
	if len(parts) > 0 {
		tx.Say("projects.task.parts_deleted", map[string]any{"name": t.Title, "count": len(parts)})
	}
	if err := logInProject(ctx, tx, t, "task_deleted"); err != nil {
		return "", "", err
	}
	if err := tx.Forget(ctx, taskKind, ids...); err != nil {
		return "", "", err
	}
	_, err = tx.Exec(ctx, `DELETE FROM mod_projects.tasks WHERE id = $1`, id)

	return t.Title, "", err
}

func copyTask(ctx context.Context, tx sdk.Tx, id string) (string, error) {
	t, err := findTask(ctx, tx, id)
	if err != nil {
		return "", err
	}
	if t.Title, err = copyName(tx, "projects.project.copy_name", t.Title); err != nil {
		return "", err
	}

	if t.ParentID != "" {
		if _, err := lockWhole(ctx, tx, t.ParentID); err != nil {
			return "", err
		}
		if err := room(ctx, tx, t.ParentID, 1); err != nil {
			return "", err
		}
		if t.WaitsOn, err = lastOpen(ctx, tx, t.ParentID); err != nil {
			return "", err
		}
	}
	if t.ID, err = again(ctx, tx, id, t); err != nil {
		return "", err
	}
	parts, err := copyParts(ctx, tx, id, t, 0)
	if parts > 0 {
		tx.Say("projects.task.copied_parts", map[string]any{"name": t.Title, "count": parts})
	}

	return t.Title, err
}

// again creates t as the same work of the task that has the ID, not started: with its tags, links, and
// checklists, and without its notes and its history. It returns the ID.
func again(ctx context.Context, tx sdk.Tx, original string, t task) (string, error) {
	tags, err := tx.TagsOf(ctx, taskKind, original)
	if err != nil {
		return "", err
	}
	lists, err := checklistsOf(ctx, tx, "task_id", original)
	if err != nil {
		return "", err
	}
	links, err := linksOf(ctx, tx, original)
	if err != nil {
		return "", err
	}
	t.Status = todo
	if t.People, err = active(ctx, tx, t.People); err != nil {
		return "", err
	}
	if t.Followers, err = active(ctx, tx, t.Followers); err != nil {
		return "", err
	}
	if err := insertTask(ctx, tx, &t, tagNames(tags[original])); err != nil {
		return "", err
	}
	for _, link := range links {
		if err := insertLink(ctx, tx, t.ID, link.Title, link.Text); err != nil {
			return "", err
		}
	}

	if err := tx.CopyRate(ctx, taskKind, original, t.ID); err != nil {
		return "", err
	}
	if err := tx.CopyFields(ctx, taskKind, map[string]string{t.ID: original}); err != nil {
		return "", err
	}

	return t.ID, addChecklists(ctx, tx, ofTask(t.ID), lists[original])
}

// active leaves out who no longer works in the agency.
func active(ctx context.Context, tx sdk.Tx, ids []string) ([]string, error) {
	people, err := tx.People(ctx, ids...)

	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !people[id].Active }), err
}

// leave takes whoever is not in the team out of the open tasks of a project, and returns how many of
// them nobody does any more.
func leave(ctx context.Context, tx sdk.Tx, projectID string, team []string) (alone int, err error) {
	rows, err := tx.Query(ctx, selectTasks+`
		WHERE t.project_id = $1 AND t.done_at IS NULL AND NOT (t.people || t.followers) <@ $2::uuid[] ORDER BY t.id FOR UPDATE`, projectID, team)
	affected, err := sdk.Collect(rows, err, scanTask)
	if err != nil {
		return 0, err
	}
	for _, t := range affected {
		var all changes
		people, followers := intersect(t.People, team), intersect(t.Followers, team)
		all.addSet("people", t.People, people)
		all.addSet("followers", t.Followers, followers)
		if err := all.log(ctx, tx, ofTask(t.ID)); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE mod_projects.tasks SET people = $2::uuid[], followers = $3::uuid[], updated_at = NOW(), updated_by = $4 WHERE id = $1`,
			t.ID, list(people), list(followers), tx.Person().UserID); err != nil {
			return 0, err
		}
		if len(people) == 0 && len(t.People) > 0 {
			alone++
		}
	}

	return alone, nil
}

func addLink(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	if _, err := lockTask(ctx, tx, id); err != nil {
		return err
	}
	links, err := linksOf(ctx, tx, id)
	if err != nil {
		return err
	}
	typed := strings.TrimSpace(values.Get("url"))
	if typed != "" && !strings.Contains(typed, ":") {
		typed = "https://" + typed
	}
	address, ok := sdk.WebAddress(typed)
	title := strings.TrimSpace(values.Get("title"))
	switch {
	case !ok, len(address) > 2000:
		return &sdk.FieldError{Field: "url", Key: "projects.errors.link"}
	case len([]rune(title)) > maxLinkTitle:
		return &sdk.FieldError{Field: "title", Key: "projects.errors.too_long"}
	case len(links) >= maxLinks:
		return &sdk.FieldError{Field: "url", Key: "projects.errors.too_many_links"}
	}
	if title == "" {
		_, rest, _ := strings.Cut(address, ":")
		title, _, _ = strings.Cut(strings.TrimLeft(rest, "/"), "/")
	}
	if err := insertLink(ctx, tx, id, title, address); err != nil {
		return err
	}

	return log(ctx, tx, ofTask(id), "link_added", map[string]string{"title": title})
}

const (
	maxLinks     = 50
	maxLinkTitle = 80
)

func insertLink(ctx context.Context, tx sdk.Tx, taskID, title, url string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.links (id, tenant_id, task_id, title, url, created_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		sdk.NewID(), tx.Person().TenantID, taskID, title, url, tx.Person().UserID)

	return err
}

func removeLink(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
	if _, err := lockTask(ctx, tx, id); err != nil {
		return err
	}
	link := values.Get("id")
	if !sdk.IsID(link) {
		return sdk.ErrNotFound
	}
	var title string
	if err := tx.QueryRow(ctx, `DELETE FROM mod_projects.links WHERE id = $1 AND task_id = $2 RETURNING title`, link, id).Scan(&title); err != nil {
		return err
	}

	return log(ctx, tx, ofTask(id), "link_removed", map[string]string{"title": title})
}

func linksOf(ctx context.Context, tx sdk.Tx, id string) ([]sdk.Entry, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, title, url, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM mod_projects.links WHERE task_id = $1 ORDER BY id`, id)

	return sdk.Collect(rows, err, func(row sdk.Scanner, e *sdk.Entry) error { return row.Scan(&e.ID, &e.Title, &e.Text, &e.At) })
}

func intersect(ids, team []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !slices.Contains(team, id) })
}

// list is what PostgreSQL takes for an array: nil would be NULL.
func list(ids []string) []string {
	if ids == nil {
		return []string{}
	}

	return ids
}

func number(text string) int64 {
	n, _ := strconv.ParseInt(text, 10, 64)

	return n
}

func idsOf(tasks []task) []string {
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}

	return ids
}
