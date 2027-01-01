// Package contracts has what an agency agreed with its clients (EM-103): the services, what each one costs, and when it
// is charged. sdk.Deal calculates the charges, and nothing here receives money: that is of the finances.
//
// Whoever sees a contract does not always see its values. [sees] decides it, and nothing that says an amount leaves
// without it: not a list, a search, a history, an export, or a file.
package contracts

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	read      = "contracts.read"
	values    = "contracts.values"
	write     = "contracts.write"
	erase     = "contracts.delete"
	configure = "contracts.settings"
	canSend   = "contracts.send"
	kind      = "contract"

	// channelsKey is the kind of record whose names are the channels of the pieces. The module works without it.
	channelsKey = "projects.task"
)

//go:embed module.json
var manifest []byte

//go:embed lang/*.json
var texts embed.FS

//go:embed migrations/0001_contracts.sql
var createContracts string

//go:embed migrations/0002_templates.sql
var addTemplates string

//go:embed migrations/0003_terms.sql
var addTerms string

//go:embed migrations/0004_services.sql
var addServices string

//go:embed migrations/0005_signing.sql
var addSigning string

//go:embed migrations/0006_indices.sql
var addIndices string

//go:embed migrations/0007_page.sql
var addPage string

//go:embed migrations/0008_portal.sql
var addPortal string

type module struct{ manifest sdk.Manifest }

// New returns the module.
func New() sdk.Module {
	m := module{}
	if err := json.Unmarshal(manifest, &m.manifest); err != nil {
		panic(fmt.Errorf("contracts: module.json: %w", err)) // The file is part of the program.
	}

	return m
}

func (m module) Manifest() sdk.Manifest { return m.manifest }

func (module) Migrations() []sdk.Migration {
	return []sdk.Migration{
		{ModuleID: "contracts", Version: "0001", Name: "contracts", UpSQL: createContracts},
		{ModuleID: "contracts", Version: "0002", Name: "templates", UpSQL: addTemplates},
		{ModuleID: "contracts", Version: "0003", Name: "terms", UpSQL: addTerms},
		{ModuleID: "contracts", Version: "0004", Name: "services", UpSQL: addServices},
		{ModuleID: "contracts", Version: "0005", Name: "signing", UpSQL: addSigning},
		{ModuleID: "contracts", Version: "0006", Name: "indices", UpSQL: addIndices},
		{ModuleID: "contracts", Version: "0007", Name: "page", UpSQL: addPage},
		{ModuleID: "contracts", Version: "0008", Name: "portal", UpSQL: addPortal},
	}
}

func (module) Translations() fs.FS { return texts }

func (module) OnTenantEnable(context.Context, string) error { return nil }

// sees reports whether the person may know the values. Whoever writes a contract writes them, so they do.
func sees(tx sdk.Tx) bool { return tx.Can(values) || tx.Can(write) }

func (module) Resources() []sdk.Resource {
	return []sdk.Resource{{
		Kind: kind, Path: "contracts", Icon: sdk.IconContract, Read: read, Write: write, OfClient: true,
		List: list, Matching: matching, Search: search, Show: show, Form: form, Save: save,
		Delete:     &sdk.Deletion{Permission: erase, Typed: true, Run: remove},
		ListEditor: typeEditor(), Bills: bills(),
		Exports: exports, Export: export, ExportMany: exportMany,
		Briefs: briefs, Notices: []sdk.NoticeKind{sdk.NoticeStatus, sdk.NoticeDeadline}, Talk: &sdk.Talk{Tab: "comments", Crowd: crowd},
		// A file of a contract says how much it costs.
		Files:        &sdk.Files{Tab: "files", Sees: sees, Keeps: keeps, OfClient: ofClient, Clients: clientsOf},
		ServicesUsed: servicesUsed, CurrenciesUsed: currenciesUsed,
		Portal: portal(),
		Paper:  text(), Library: templates(), Refills: []string{sdk.TemplateField, "client", "currency", "start"},
		Actions: append(extras(), sdk.Action{Name: sdk.TemplateKeep, Permission: configure, Run: keepTemplate}),
		Bulk:    bulk(),
		Rules:   rules(), Day: day,
		Asks: asks(), Tells: telling(), Overview: &sdk.Overview{Sees: sees, Read: overview},
	}, addenda()}
}
