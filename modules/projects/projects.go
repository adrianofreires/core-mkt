// Package projects is the module of projects: what the agency does for each client, who does it, and by
// when. Like any module, it uses nothing of the Core but the SDK.
package projects

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	read  = "projects.read"
	write = "projects.write"
	kind  = "project"
)

//go:embed module.json
var manifest []byte

//go:embed lang/*.json
var texts embed.FS

//go:embed migrations/0001_projects.sql
var createProjects string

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
	return []sdk.Migration{{ModuleID: "projects", Version: "0001", Name: "projects", UpSQL: createProjects}}
}

func (module) Translations() fs.FS { return texts }

func (module) OnTenantEnable(context.Context, string) error { return nil }

func (module) Resources() []sdk.Resource {
	return []sdk.Resource{{
		Kind: kind, Path: "projects", Icon: sdk.IconFolder, Read: read, Write: write,
		Statuses: []sdk.Status{
			{Value: "planned", Label: "projects.status.planned", Icon: sdk.IconPlanned},
			{Value: "active", Label: "projects.status.active", Icon: sdk.IconActive},
			{Value: "paused", Label: "projects.status.paused", Icon: sdk.IconPaused, Tone: sdk.ToneWarning},
			{Value: "done", Label: "projects.status.done", Icon: sdk.IconDone, Tone: sdk.TonePositive},
			{Value: "cancelled", Label: "projects.status.cancelled", Icon: sdk.IconCancelled},
		},
		Exports: []sdk.Option{
			{Value: "project", Label: "projects.export.project"},
			{Value: "activity", Label: "projects.export.activity"},
		},
		Actions: []sdk.Action{
			{Name: "team_add", Permission: write, Run: addToTeam},
			{Name: "team_remove", Permission: write, Run: removeFromTeam},
			// Whoever only reads a project may still take notes about it.
			{Name: "note_save", Run: saveNote},
			{Name: "note_delete", Run: deleteNote},
		},
		List: list, Show: show, Form: form, Save: save, SetStatus: setStatus, Export: export,
	}}
}

// project is a row of mod_projects.projects. Dates and the client are empty when they are missing.
type project struct {
	ID, Code, Name, Description string
	ClientID, Status            string
	StartsOn, DueOn             string
	Minutes                     int64
	LeadID                      string
	Team                        []string
}

const selectProjects = `
	SELECT p.id::text, p.code, p.name, p.description, COALESCE(p.client_id::text, ''), p.status,
		COALESCE(p.starts_on::text, ''), COALESCE(p.due_on::text, ''), p.estimated_minutes, p.lead_id::text,
		ARRAY_TO_STRING(p.team, ',')
	FROM mod_projects.projects p`

func scan(row sdk.Scanner, p *project) error {
	var team string
	err := row.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.ClientID, &p.Status, &p.StartsOn, &p.DueOn, &p.Minutes, &p.LeadID, &team)
	p.Team = split(team)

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

func log(ctx context.Context, tx sdk.Tx, projectID, action string, details map[string]string) error {
	if details == nil {
		details = map[string]string{}
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO mod_projects.activity (id, tenant_id, project_id, actor_id, action, details) VALUES ($1, $2, $3, $4, $5, $6)`,
		sdk.NewID(), tx.Person().TenantID, projectID, tx.Person().MembershipID, action, string(raw))

	return err
}
