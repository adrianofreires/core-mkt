// Package approvals has the pieces that an agency makes for its clients. Its team approves each one before anyone else sees
// it (EM-88), and then the client does (EM-91). The module only knows what a piece is and who reviews it. The versions, the comments on a point of an
// image, and the decisions are of the Core: see sdk.Review.
package approvals

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	read      = "approvals.read"
	write     = "approvals.write"
	erase     = "approvals.delete"
	configure = "approvals.settings"
	outward   = "approvals.client"
	kind      = "piece"
	// area is that of the portal, and its address there.
	area = "approvals"

	// taskKey is the kind of record on whose page the pieces show too. The module works without it.
	taskKey = "projects.task"
)

//go:embed module.json
var manifest []byte

//go:embed lang/*.json
var texts embed.FS

//go:embed migrations/0001_pieces.sql
var createPieces string

//go:embed migrations/0002_client.sql
var addClient string

type module struct{ manifest sdk.Manifest }

// New returns the module.
func New() sdk.Module {
	m := module{}
	if err := json.Unmarshal(manifest, &m.manifest); err != nil {
		panic(fmt.Errorf("approvals: module.json: %w", err)) // The file is part of the program.
	}

	return m
}

func (m module) Manifest() sdk.Manifest { return m.manifest }

func (module) Migrations() []sdk.Migration {
	return []sdk.Migration{
		{ModuleID: "approvals", Version: "0001", Name: "pieces", UpSQL: createPieces},
		{ModuleID: "approvals", Version: "0002", Name: "client", UpSQL: addClient},
	}
}

func (module) Translations() fs.FS { return texts }

func (module) OnTenantEnable(context.Context, string) error { return nil }

var statuses = []sdk.Status{
	{Value: sdk.ReviewDraft, Label: "approvals.state.draft", Icon: sdk.IconPlanned},
	{Value: sdk.ReviewWaiting, Label: "approvals.state.review", Icon: sdk.IconTodo},
	{Value: sdk.ReviewChanges, Label: "approvals.state.changes", Icon: sdk.IconRestore, Tone: sdk.ToneWarning},
	{Value: sdk.ReviewApproved, Label: "approvals.state.approved", Icon: sdk.IconDone, Tone: sdk.TonePositive},
	{Value: sdk.ReviewWithClient, Label: "approvals.state.client", Icon: sdk.IconShow, Tone: sdk.TonePortal},
	{Value: sdk.ReviewClientChanges, Label: "approvals.state.client_changes", Icon: sdk.IconRestore, Tone: sdk.ToneWarning},
	{Value: sdk.ReviewClientApproved, Label: "approvals.state.client_approved", Icon: sdk.IconDone, Tone: sdk.TonePositive},
}

// What happens to a piece, besides being created and deleted.
const (
	topicSent     = "sent"
	topicApproved = "approved"
	topicChanges  = "changes_asked"

	topicToClient       = "sent_to_client"
	topicBack           = "taken_back"
	topicClientApproved = "client_approved"
	topicClientChanges  = "client_changes_asked"
)

func topics() (all []sdk.Topic) {
	for _, name := range []string{
		sdk.TopicCreated, topicSent, topicApproved, topicChanges, topicToClient, topicBack, topicClientApproved, topicClientChanges, sdk.TopicReopened, sdk.TopicDeleted,
	} {
		all = append(all, sdk.Topic{Name: name, Version: 1})
	}

	return all
}

func (module) Resources() []sdk.Resource {
	return []sdk.Resource{{
		Kind: kind, Path: "approvals", Icon: sdk.IconImage, Read: read, Write: write, Statuses: statuses, Inline: true, OfClient: true, Beside: []string{taskKey},
		List: list, Matching: matching, Search: search, Show: show, Form: form, Save: save, Bulk: bulk(),
		Delete: &sdk.Deletion{Permission: erase, Run: remove},
		Actions: []sdk.Action{
			{Name: "archive", Permission: write, Run: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) error {
				_, err := archive(ctx, tx, id, true)

				return err
			}},
			{Name: "restore", Permission: write, Run: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) error {
				_, err := archive(ctx, tx, id, false)

				return err
			}},
		},
		ListEditor: reasonEditor(),
		Review:     &sdk.Review{Of: reviewing, Moved: moved, Reasons: reasonsOffered, Waiting: waiting, Client: &sdk.ClientReview{Area: area, Path: area, Permission: outward, Read: forClient}},
		Briefs:     briefs, Notices: []sdk.NoticeKind{sdk.NoticeAssigned, sdk.NoticeStatus}, Day: day,
		Talk:   &sdk.Talk{Crowd: crowd},
		Files:  &sdk.Files{Keeps: keeps, OfClient: ofClient, Clients: clientsOf},
		Topics: topics(),
	}}
}
