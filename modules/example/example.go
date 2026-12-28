// Package example is the module of docs/modules.md: the smallest one that passes the seven gates of
// certification and has everything that a real one needs. It keeps ideas of campaigns. No installation has it,
// because it is not in modules.yaml.
package example

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	read  = "example.read"
	write = "example.write"
	erase = "example.delete"
	kind  = "idea"
)

//go:embed module.json
var manifest []byte

//go:embed lang/*.json
var texts embed.FS

//go:embed migrations/0001_ideas.sql
var createIdeas string

type module struct{ manifest sdk.Manifest }

// New returns the module.
func New() sdk.Module {
	m := module{}
	if err := json.Unmarshal(manifest, &m.manifest); err != nil {
		panic(fmt.Errorf("example: module.json: %w", err)) // The file is part of the program.
	}

	return m
}

func (m module) Manifest() sdk.Manifest { return m.manifest }

// Migrations never change once they left in a version: a correction is a new one, at the end.
func (module) Migrations() []sdk.Migration {
	return []sdk.Migration{{ModuleID: "example", Version: "0001", Name: "ideas", UpSQL: createIdeas}}
}

func (module) Translations() fs.FS { return texts }

func (module) OnTenantEnable(context.Context, string) error { return nil }

var statuses = []sdk.Status{
	{Value: "open", Label: "example.status.open", Icon: sdk.IconPlanned},
	{Value: "approved", Label: "example.status.approved", Icon: sdk.IconDone, Tone: sdk.TonePositive},
	{Value: "dropped", Label: "example.status.dropped", Icon: sdk.IconCancelled},
}

func (module) Resources() []sdk.Resource {
	return []sdk.Resource{{
		Kind: kind, Path: "example", Icon: sdk.IconFolder, Read: read, Write: write,
		Statuses: statuses, SetStatus: setStatus,
		List: list, Search: search, SearchTexts: searchTexts, Show: show, Form: form, Save: save,
		Delete: &sdk.Deletion{Permission: erase, Run: remove},
	}}
}
