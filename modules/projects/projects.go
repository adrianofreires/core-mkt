// Package projects is the module of projects: what the agency does for each client, who does it, and by
// when. Like any module, it uses nothing of the Core but the SDK.
package projects

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	read  = "projects.read"
	write = "projects.write"
	erase = "projects.delete"
	// configure changes what the whole agency uses, such as the statuses of tasks.
	configure = "projects.settings"
	kind      = "project"
)

//go:embed module.json
var manifest []byte

//go:embed lang/*.json
var texts embed.FS

//go:embed migrations/0001_projects.sql
var createProjects string

//go:embed migrations/0002_tasks.sql
var createTasks string

//go:embed migrations/0003_statuses.sql
var createStatuses string

//go:embed migrations/0004_subtasks.sql
var createSubtasks string

//go:embed migrations/0005_imports.sql
var allowImports string

//go:embed migrations/0006_repeats.sql
var createRepeats string

//go:embed migrations/0007_stages.sql
var createStages string

//go:embed migrations/0008_channels.sql
var createChannels string

//go:embed migrations/0009_templates.sql
var createTemplates string

//go:embed migrations/0010_flows.sql
var createFlows string

//go:embed migrations/0011_texts.sql
var searchInTexts string

//go:embed migrations/0012_portal.sql
var openToClients string

//go:embed migrations/0013_cancelled.sql
var closeWithoutDoing string

//go:embed migrations/0014_works.sql
var addWorks string

type module struct{ manifest sdk.Manifest }

// New returns the module.
func New() sdk.Module {
	m := module{}
	if err := json.Unmarshal(manifest, &m.manifest); err != nil {
		panic(fmt.Errorf("projects: module.json: %w", err)) // The file is part of the program.
	}

	return m
}

func (m module) Manifest() sdk.Manifest { return m.manifest }

func (module) Migrations() []sdk.Migration {
	return []sdk.Migration{
		{ModuleID: "projects", Version: "0001", Name: "projects", UpSQL: createProjects},
		{ModuleID: "projects", Version: "0002", Name: "tasks", UpSQL: createTasks},
		{ModuleID: "projects", Version: "0003", Name: "statuses", UpSQL: createStatuses},
		{ModuleID: "projects", Version: "0004", Name: "subtasks", UpSQL: createSubtasks},
		{ModuleID: "projects", Version: "0005", Name: "imports", UpSQL: allowImports},
		{ModuleID: "projects", Version: "0006", Name: "repeats", UpSQL: createRepeats},
		{ModuleID: "projects", Version: "0007", Name: "stages", UpSQL: createStages},
		{ModuleID: "projects", Version: "0008", Name: "channels", UpSQL: createChannels},
		{ModuleID: "projects", Version: "0009", Name: "templates", UpSQL: createTemplates},
		{ModuleID: "projects", Version: "0010", Name: "flows", UpSQL: createFlows},
		{ModuleID: "projects", Version: "0011", Name: "texts", UpSQL: searchInTexts},
		{ModuleID: "projects", Version: "0012", Name: "portal", UpSQL: openToClients},
		{ModuleID: "projects", Version: "0013", Name: "cancelled", UpSQL: closeWithoutDoing},
		{ModuleID: "projects", Version: "0014", Name: "works", UpSQL: addWorks},
	}
}

func (module) Translations() fs.FS { return texts }

func (module) ClientWork() sdk.ClientWork { return clientWork() }

func (module) OnTenantEnable(context.Context, string) error { return nil }

var statuses = []sdk.Status{
	{Value: "planned", Label: "projects.status.planned", Icon: sdk.IconPlanned},
	{Value: "active", Label: "projects.status.active", Icon: sdk.IconActive},
	{Value: "paused", Label: "projects.status.paused", Icon: sdk.IconPaused, Tone: sdk.ToneWarning},
	{Value: "done", Label: "projects.status.done", Icon: sdk.IconDone, Tone: sdk.TonePositive},
	{Value: "cancelled", Label: "projects.status.cancelled", Icon: sdk.IconCancelled},
}

func (module) Resources() []sdk.Resource {
	return []sdk.Resource{{
		Kind: kind, Path: "projects", Icon: sdk.IconFolder, Read: read, Write: write, OfClient: true, OfPerson: true,
		Statuses: statuses, Library: templates(), Works: works(), Refills: []string{sdk.TemplateField, "start", "lead"},
		Exports: []sdk.Option{
			{Value: "project", Label: "projects.export.project"},
			{Value: "description", Label: "projects.project.about"},
			{Value: "stages", Label: "projects.tabs.stages"},
			{Value: "tasks", Label: "projects.tabs.tasks"},
			{Value: "checklists", Label: "projects.export.checklists"},
			{Value: "activity", Label: "projects.tabs.activity"},
		},
		Actions: append([]sdk.Action{
			{Name: "team_add", Permission: write, Run: addToTeam},
			{Name: "team_remove", Permission: write, Run: removeFromTeam},
			// Whoever only reads a project may still take notes about it.
			{Name: "note_save", Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
				if _, err := find(ctx, tx, id); err != nil {
					return err
				}

				return saveNote(ctx, tx, ofProject(id), values)
			}},
			{Name: "note_delete", Run: func(ctx context.Context, tx sdk.Tx, id string, values sdk.Values) error {
				return deleteNote(ctx, tx, ofProject(id), values)
			}},
			{Name: "checklist", Quiet: true, Run: projectChecklist},
			{Name: "task_add", Permission: write, Quiet: true, Run: addQuickly},
			{Name: sdk.StageSave, Permission: write, Quiet: true, Run: saveStage},
			{Name: sdk.StageMove, Permission: write, Quiet: true, Run: moveStage},
			{Name: sdk.StageDelete, Permission: write, Quiet: true, Run: deleteStage},
			{Name: shiftStage, Permission: write, Quiet: true, Run: shiftTasks},
		}, slices.Concat(repeatActions(projectAction), templateActions(kind, keepProject, func(ctx context.Context, tx sdk.Tx, id string) error {
			_, err := find(ctx, tx, id)

			return err
		}, lockRunning))...),
		Delete: &sdk.Deletion{Permission: erase, Typed: true, Run: deleteProject, Skip: func(ctx context.Context, tx sdk.Tx, id string) error {
			if _, err := lock(ctx, tx, id); err != nil {
				return err
			}

			return bearNow(ctx, tx, ofProject(id), false)
		}},
		Talk:   &sdk.Talk{Tab: talkTab, Crowd: projectCrowd},
		Files:  &sdk.Files{Tab: filesTab, Keeps: keepsProjectFiles, Inside: tasksWithFiles, OfClient: projectsOfClient, Clients: clientsOfProjects},
		Briefs: projectBriefs, Day: projectDay, Topics: topics(), Notices: []sdk.NoticeKind{sdk.NoticeAssigned, sdk.NoticeRepeat, sdk.NoticeDeadline, sdk.NoticeStage},
		List: listProjects, Show: show, Form: form, Save: save, SetStatus: setStatus, Export: export, Document: document,
		Matching: matchingProjects, Search: searchProjects, SearchTexts: searchInProjects, Bulk: projectBulk(), ExportMany: exportProjects,
		Import: importProjects(), Portal: projectPortal(),
	}, tasks()}
}

// project is a row of mod_projects.projects. Dates and the client are empty when they are missing.
type project struct {
	// custom are the custom fields of the template that a new project starts with.
	custom                      string
	ID, Code, Name, Description string
	ClientID, Status            string
	StartsOn, DueOn             string
	Minutes                     int64
	LeadID                      string
	Team                        []string
	Tabs                        []string
	HidesTasks                  bool
}

// tabs are the parts of a project that its team may hide.
var tabs = []string{"tasks", "checklist", "notes", "activity"}

func (p project) has(tab string) bool { return slices.Contains(p.Tabs, tab) }

// runs reports whether the person may change the checklists of the project: its team may.
func (p project) runs(tx sdk.Tx) bool {
	return tx.Can(write) || slices.Contains(p.Team, tx.Person().MembershipID)
}

const selectProjects = `
	SELECT p.id::text, p.code, p.name, p.description, COALESCE(p.client_id::text, ''), p.status,
		COALESCE(p.starts_on::text, ''), COALESCE(p.due_on::text, ''), p.estimated_minutes, p.lead_id::text,
		ARRAY_TO_STRING(p.team, ','), ARRAY_TO_STRING(p.tabs, ','), p.hides_tasks
	FROM mod_projects.projects p`

func scan(row sdk.Scanner, p *project) error {
	var team, tabs string
	err := row.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.ClientID, &p.Status, &p.StartsOn, &p.DueOn, &p.Minutes, &p.LeadID, &team, &tabs, &p.HidesTasks)
	p.Team, p.Tabs = split(team), split(tabs)

	return err
}

// find returns a project that the person sees.
func find(ctx context.Context, tx sdk.Tx, id string) (p project, err error) {
	return p, scan(tx.QueryRow(ctx, selectProjects+` WHERE p.id = $1`, id), &p)
}

// lock is find for a change: nobody else changes the project until this transaction ends.
func lock(ctx context.Context, tx sdk.Tx, id string) (p project, err error) {
	return p, scan(tx.QueryRow(ctx, selectProjects+` WHERE p.id = $1 FOR UPDATE`, id), &p)
}

// projectsByID finds those that the person sees. An empty ID is none.
func projectsByID(ctx context.Context, tx sdk.Tx, ids ...string) (map[string]project, error) {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !sdk.IsID(id) })
	found := map[string]project{}
	if len(ids) == 0 {
		return found, nil
	}
	rows, err := tx.Query(ctx, selectProjects+` WHERE p.id = ANY($1::uuid[])`, ids)
	all, err := sdk.Collect(rows, err, scan)
	for _, p := range all {
		found[p.ID] = p
	}

	return found, err
}
