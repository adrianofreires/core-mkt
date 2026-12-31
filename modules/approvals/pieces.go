package approvals

import (
	"context"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxName = 160
	recent  = 50
)

type piece struct {
	ID, Name, ClientID, TaskID, Channel, DueOn string
	Reviewers, Approved                        []string
	NeedsAll, Decided, Archived                bool
	State, AuthorID                            string
	Version                                    int
	// ShownTo is the client that received it, or empty. Asked is how many contacts have to approve.
	ShownTo         string
	Asked, Answered int
}

const selectPieces = `
	SELECT p.id::text, p.name, p.client_id::text, CASE WHEN p.record_key = '` + taskKey + `' THEN p.record_id::text ELSE '' END, p.channel, COALESCE(p.due_on::text, ''),
		ARRAY_TO_STRING(p.reviewers, ' '), ARRAY_TO_STRING(p.approved, ' '), p.needs_all, p.decided, p.archived_at IS NOT NULL, p.state, p.author_id::text, p.version,
		COALESCE(p.shown_to::text, ''), p.asked, p.answered
	FROM mod_approvals.pieces p WHERE p.tenant_id = core.rls_tenant_id()`

func scan(row sdk.Scanner, p *piece) error {
	var reviewers, approved string
	err := row.Scan(&p.ID, &p.Name, &p.ClientID, &p.TaskID, &p.Channel, &p.DueOn, &reviewers, &approved, &p.NeedsAll, &p.Decided, &p.Archived, &p.State, &p.AuthorID, &p.Version, &p.ShownTo, &p.Asked, &p.Answered)
	p.Reviewers, p.Approved = strings.Fields(reviewers), strings.Fields(approved)

	return err
}

func scanID(row sdk.Scanner, id *string) error { return row.Scan(id) }

func find(ctx context.Context, tx sdk.Tx, id string) (p piece, err error) {
	return p, scan(tx.QueryRow(ctx, selectPieces+` AND p.id = $1`, id), &p)
}

// lock is find for a change. Whoever changes the same piece waits.
func lock(ctx context.Context, tx sdk.Tx, id string) (p piece, err error) {
	return p, scan(tx.QueryRow(ctx, selectPieces+` AND p.id = $1 FOR UPDATE`, id), &p)
}

func some(ctx context.Context, tx sdk.Tx, ids []string) ([]piece, error) {
	rows, err := tx.Query(ctx, selectPieces+` AND p.id = ANY($1::uuid[])`, ids)

	return sdk.Collect(rows, err, scan)
}

// approved reports that the team approved the last version, so that who reviews it no longer changes.
func (p piece) approved() bool {
	return p.State == sdk.ReviewApproved || p.State == sdk.ReviewWithClient || p.State == sdk.ReviewClientApproved
}

// waits reports that the piece needs a decision of someone.
func (p piece) waits(member string) bool {
	return p.State == sdk.ReviewWaiting && !p.Archived && slices.Contains(p.Reviewers, member) && !slices.Contains(p.Approved, member)
}

// channels are where a piece goes, with its format. The text of each one is approvals.channel.<name>.
var channels = []string{
	"instagram_post", "instagram_carousel", "instagram_story", "instagram_reel", "facebook_post", "tiktok_video", "youtube_video", "youtube_thumbnail", "youtube_short", "linkedin_post",
	"google_ad", "meta_ad", "site_banner", "site_page", "blog_post", "email", "whatsapp", "print", "other",
}

func channelOptions() []sdk.Option {
	options := []sdk.Option{}
	for _, one := range channels {
		options = append(options, sdk.Option{Value: one, Label: "approvals.channel." + one, Icon: sdk.ChannelIcon(one, "")})
	}

	return options
}

func (p piece) channelCell() sdk.Cell {
	if p.Channel == "" {
		return sdk.NoValue("approvals.piece.no_channel")
	}

	return channelCell(p.Channel)
}

func channelCell(channel string) sdk.Cell {
	cell := sdk.LabelCell("approvals.channel." + channel)
	cell.Icon = sdk.ChannelIcon(channel, "")

	return cell
}

func form(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
	p := piece{ClientID: target.With["client"]}
	if target.With["beside_key"] == taskKey {
		p.TaskID = target.With["beside"]
	}
	if target.Operation != sdk.Create {
		var err error
		if p, err = find(ctx, tx, target.ID); err != nil {
			return nil, err
		}
	}
	tasks, err := tx.Others(ctx, taskKey, p.TaskID)
	if err != nil {
		return nil, err
	}
	task, seen := tasks[p.TaskID]
	if p.ClientID == "" {
		p.ClientID = task.Client
	}
	mine, err := tx.Clients(ctx)
	if err != nil {
		return nil, err
	}
	if p.ID != "" && !slices.ContainsFunc(mine, func(c sdk.Client) bool { return c.ID == p.ClientID }) {
		known, err := tx.ClientsByID(ctx, p.ClientID)
		if err != nil {
			return nil, err
		}
		mine = append(mine, known[p.ClientID])
	}
	clients := []sdk.Option{}
	for _, client := range mine {
		clients = append(clients, sdk.ClientOption(client))
	}
	if !slices.ContainsFunc(clients, func(one sdk.Option) bool { return one.Value == p.ClientID }) {
		p.ClientID = "" // That of a task whose client the person does not see.
		clients = append([]sdk.Option{{Label: "approvals.piece.choose_client"}}, clients...)
	}
	team, err := tx.Team(ctx)
	if err != nil {
		return nil, err
	}
	known, err := tx.People(ctx, p.Reviewers...)
	if err != nil {
		return nil, err
	}
	for _, id := range p.Reviewers { // Who left the agency stays until somebody takes them out.
		if one, ok := known[id]; ok && !one.Active {
			team = append(team, one)
		}
	}
	reviewers := []sdk.Option{}
	for _, person := range team {
		reviewers = append(reviewers, sdk.PersonOption(person))
	}
	taskField := sdk.Field{Name: "task", Kind: sdk.FieldRecord, Label: "approvals.piece.task", Source: sdk.OthersPath(taskKey), Value: []string{}, Half: true}
	if seen {
		taskField.Options, taskField.Value = []sdk.Option{{Value: p.TaskID, Text: task.Title}}, []string{p.TaskID}
	}
	all := []string{}
	if p.NeedsAll {
		all = []string{"1"}
	}
	fields := []sdk.Field{
		{Name: "name", Kind: sdk.FieldText, Label: "approvals.piece.name", Required: true, Max: maxName, Value: []string{p.Name}},
		{Name: "client", Kind: sdk.FieldSelect, Label: "approvals.piece.client", Required: true, Options: clients, Value: []string{p.ClientID}, Half: true},
		taskField,
		{Name: "channel", Kind: sdk.FieldSelect, Label: "approvals.piece.channel", Options: append([]sdk.Option{{Label: "approvals.piece.no_channel"}}, channelOptions()...), Value: []string{p.Channel}, Half: true},
		{Name: "due", Kind: sdk.FieldDate, Label: "approvals.piece.due", Value: []string{p.DueOn}, Half: true},
		{Name: "reviewers", Kind: sdk.FieldPeople, Label: "approvals.piece.reviewers", Options: reviewers, Value: p.Reviewers},
		{Name: "needs_all", Kind: sdk.FieldCheck, Label: "approvals.piece.needs_all", Hint: "approvals.piece.needs_all_help", Value: all},
	}
	if p.TaskID != "" && !seen && p.ID != "" { // It has one that the person does not see, and nobody loses it without knowing.
		fields = slices.DeleteFunc(fields, func(one sdk.Field) bool { return one.Name == "task" })
	}
	for i := range fields {
		if fields[i].Value == nil {
			fields[i].Value = []string{}
		}
	}

	return fields, nil
}

func save(ctx context.Context, tx sdk.Tx, target sdk.Target, values sdk.Values) (string, error) {
	who := tx.Person()
	before := piece{AuthorID: who.MembershipID, State: sdk.ReviewDraft}
	if target.Operation == sdk.Edit {
		var err error
		if before, err = lock(ctx, tx, target.ID); err != nil {
			return "", err
		}
	}
	p := before
	for name, to := range map[string]*string{"name": &p.Name, "client": &p.ClientID, "task": &p.TaskID, "channel": &p.Channel, "due": &p.DueOn} {
		if values.Has(name) {
			*to = values.Get(name)
		}
	}
	if values.Has("reviewers") {
		p.Reviewers = values["reviewers"]
	}
	if values.Has("needs_all") {
		p.NeedsAll = values.Get("needs_all") != ""
	}
	if len(p.Reviewers) < 2 {
		p.NeedsAll = false
	}
	if err := check(ctx, tx, before, p); err != nil {
		return "", err
	}
	reviewers := append([]string{}, p.Reviewers...)
	if target.Operation == sdk.Edit {
		if _, err := tx.Exec(ctx, `
			UPDATE mod_approvals.pieces SET name = $2, client_id = $3, record_key = CASE WHEN $4 <> '' THEN $5 END, record_id = NULLIF($4, '')::uuid, channel = $6,
				due_on = NULLIF($7, '')::date, reviewers = $8::uuid[], needs_all = $9, updated_at = NOW(), updated_by = $10
			WHERE id = $1`, p.ID, p.Name, p.ClientID, p.TaskID, taskKey, p.Channel, p.DueOn, reviewers, p.NeedsAll, who.UserID); err != nil {
			return "", err
		}
		if added := without(p.Reviewers, before.Reviewers); p.State == sdk.ReviewWaiting && len(added) > 0 {
			tx.Tell(sdk.Event{Notice: sdk.NoticeAssigned, Kind: kind, ID: p.ID, To: added})
		}
		if before.DueOn != p.DueOn {
			if err := tx.DueChanged(ctx, kind, p.ID, p.DueOn); err != nil {
				return "", err
			}
		}

		return p.ID, keep(ctx, tx, before, p)
	}
	p.ID = sdk.NewID()
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_approvals.pieces (id, tenant_id, name, client_id, record_key, record_id, channel, due_on, reviewers, needs_all, author_id, created_by, updated_by)
		VALUES ($1, $2, $3, $4, CASE WHEN $5 <> '' THEN $6 END, NULLIF($5, '')::uuid, $7, NULLIF($8, '')::date, $9::uuid[], $10, $11, $12, $12)`,
		p.ID, who.TenantID, p.Name, p.ClientID, p.TaskID, taskKey, p.Channel, p.DueOn, reviewers, p.NeedsAll, p.AuthorID, who.UserID); err != nil {
		return "", err
	}

	return p.ID, tx.Publish(ctx, sdk.Happening{Kind: kind, ID: p.ID, Topic: sdk.TopicCreated})
}

func without(ids, others []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return slices.Contains(others, id) })
}

func check(ctx context.Context, tx sdk.Tx, before, p piece) error {
	sameTeam := len(without(p.Reviewers, before.Reviewers))+len(without(before.Reviewers, p.Reviewers)) == 0
	switch {
	case p.State != sdk.ReviewDraft && len(p.Reviewers) == 0:
		return &sdk.FieldError{Field: "reviewers", Key: "approvals.errors.no_reviewer"}
	case p.approved() && (!sameTeam || p.NeedsAll != before.NeedsAll):
		return &sdk.FieldError{Field: "reviewers", Key: "approvals.errors.approved"}
	case before.ShownTo != "" && p.ClientID != before.ClientID:
		return &sdk.FieldError{Field: "client", Key: "approvals.errors.client_has_it"}
	}
	if p.TaskID == "" || p.TaskID == before.TaskID && p.ClientID == before.ClientID {
		return nil
	}
	tasks, err := tx.Others(ctx, taskKey, p.TaskID)
	if err != nil {
		return err
	}
	task, seen := tasks[p.TaskID]
	if !seen {
		if p.TaskID == before.TaskID {
			return nil
		}

		return &sdk.FieldError{Field: "task", Key: "approvals.errors.no_task"}
	}
	if task.Client != "" && task.Client != p.ClientID {
		return &sdk.FieldError{Field: "client", Key: "approvals.errors.other_client"}
	}

	return nil
}

// keep writes in the history what changed.
func keep(ctx context.Context, tx sdk.Tx, before, p piece) error {
	all := map[bool]string{true: "yes", false: "no"}
	for _, one := range [][3]string{
		{"name", before.Name, p.Name}, {"client", before.ClientID, p.ClientID}, {"task", before.TaskID, p.TaskID}, {"channel", before.Channel, p.Channel}, {"due", before.DueOn, p.DueOn},
		{"reviewers", strings.Join(before.Reviewers, " "), strings.Join(p.Reviewers, " ")}, {"needs_all", all[before.NeedsAll], all[p.NeedsAll]},
		{"archived", all[before.Archived], all[p.Archived]},
	} {
		if one[1] == one[2] {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mod_approvals.piece_changes (id, tenant_id, piece_id, actor_id, field, before, after) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			sdk.NewID(), tx.Person().TenantID, p.ID, tx.Person().MembershipID, one[0], one[1], one[2]); err != nil {
			return err
		}
	}

	return nil
}

func archive(ctx context.Context, tx sdk.Tx, id string, away bool) (string, error) {
	p, err := lock(ctx, tx, id)
	if err != nil {
		return "", err
	}
	if p.Archived == away {
		return p.Name, sdk.ErrUnchanged
	}
	if away && p.State == sdk.ReviewWithClient {
		return p.Name, &sdk.FieldError{Field: "form", Key: "approvals.errors.with_client"}
	}
	before := p
	p.Archived = away
	if _, err := tx.Exec(ctx, `UPDATE mod_approvals.pieces SET archived_at = CASE WHEN $2 THEN NOW() END, updated_at = NOW(), updated_by = $3 WHERE id = $1`, id, away, tx.Person().UserID); err != nil {
		return "", err
	}

	return p.Name, keep(ctx, tx, before, p)
}

// remove deletes a piece that nobody decided about. The others are the proof of a decision, and go to the archive.
func remove(ctx context.Context, tx sdk.Tx, id string) (title, code string, err error) {
	p, err := lock(ctx, tx, id)
	if err != nil {
		return "", "", err
	}
	if p.Decided {
		return p.Name, "", &sdk.FieldError{Field: "form", Key: "approvals.errors.decided"}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_approvals.pieces WHERE id = $1`, id); err != nil {
		return "", "", err
	}

	return p.Name, "", tx.Forget(ctx, kind, id)
}

func bulk() []sdk.Bulk {
	said := func(key string) func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) {
		return func(context.Context, sdk.Tx, sdk.Values) (sdk.Notice, error) { return sdk.Notice{Key: key}, nil }
	}

	return []sdk.Bulk{
		{
			Name: "archive", Label: "approvals.bulk.archive", Title: "approvals.bulk.archive_title", Help: "approvals.bulk.archive_help", Button: "approvals.bulk.archive_button",
			Icon: sdk.IconArchive, Permission: write, Only: "active", Done: said("approvals.bulk.archived"),
			Each: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
				return archive(ctx, tx, id, true)
			},
		},
		{
			Name: "restore", Label: "approvals.bulk.restore", Title: "approvals.bulk.restore_title", Button: "approvals.bulk.restore_button",
			Icon: sdk.IconRestore, Permission: write, Only: "archived", Done: said("approvals.bulk.restored"),
			Each: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
				return archive(ctx, tx, id, false)
			},
		},
		{
			Name: "delete", Label: "core.records.delete", Title: "approvals.bulk.delete_title", Help: "approvals.piece.delete_help", Button: "core.bulk.delete",
			Icon: sdk.IconDelete, Permission: erase, Danger: true, Done: said("core.bulk.deleted"),
			Each: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (string, error) {
				title, _, err := remove(ctx, tx, id)

				return title, err
			},
		},
	}
}

func show(ctx context.Context, tx sdk.Tx, id, _ string) (*sdk.Record, error) {
	p, err := find(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	l, err := lookUp(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	facts := []sdk.Fact{}
	if !tx.Can(write) { // Whoever may write changes these on the page.
		facts = append(facts, sdk.Fact{Label: "approvals.piece.client", Cell: sdk.ClientCell(l.clients[p.ClientID])}, sdk.Fact{Label: "approvals.piece.channel", Cell: p.channelCell()},
			sdk.Fact{Label: "approvals.piece.due", Cell: l.due(p)}, sdk.Fact{Label: "approvals.piece.reviewers", Cell: l.reviewers(p)})
	}
	if task, seen := l.tasks[p.TaskID]; seen {
		cell := sdk.TextCell(task.Title)
		cell.Href = task.Href
		facts = append(facts, sdk.Fact{Label: "approvals.piece.task", Cell: cell})
	}
	facts = append(facts, sdk.Fact{Label: "approvals.piece.author", Cell: sdk.PersonCell(l.people[p.AuthorID])})
	history, err := historyOf(ctx, tx, id)
	record := &sdk.Record{
		Title: p.Name, Status: p.State, Tab: "review", Tabs: []sdk.Tab{{Name: "review", Label: "approvals.piece.review"}}, Facts: facts,
		Panels: []sdk.Panel{history},
	}
	if p.Archived {
		record.Hint = "approvals.piece.is_archived"
	}

	return record, err
}

func historyOf(ctx context.Context, tx sdk.Tx, id string) (sdk.Panel, error) {
	panel := sdk.Panel{Kind: sdk.PanelEvents, Label: "approvals.piece.history"}
	type event struct{ id, person, field, from, to, at string }
	rows, err := tx.Query(ctx, `
		SELECT id::text, actor_id::text, field, before, after, to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
		FROM mod_approvals.piece_changes WHERE piece_id = $1 ORDER BY id DESC LIMIT $2`, id, recent)
	events, err := sdk.Collect(rows, err, func(row sdk.Scanner, e *event) error {
		return row.Scan(&e.id, &e.person, &e.field, &e.from, &e.to, &e.at)
	})
	if err != nil {
		return panel, err
	}
	people, clients, tasks := []string{}, []string{}, []string{}
	for _, e := range events {
		people = append(people, e.person)
		switch e.field {
		case "reviewers":
			people = slices.Concat(people, strings.Fields(e.from), strings.Fields(e.to))
		case "client":
			clients = append(clients, e.from, e.to)
		case "task":
			tasks = append(tasks, e.from, e.to)
		}
	}
	known, err := tx.People(ctx, people...)
	if err != nil {
		return panel, err
	}
	byClient, err := tx.ClientsByID(ctx, clients...)
	if err != nil {
		return panel, err
	}
	byTask, err := tx.Others(ctx, taskKey, tasks...)
	if err != nil {
		return panel, err
	}
	cell := func(field, value string) *sdk.Cell {
		cell := sdk.TextCell(value)
		switch {
		case value == "":
			cell = sdk.NoValue("approvals.activity.nothing")
		case field == "due":
			cell = sdk.DateCell(value)
		case field == "channel":
			cell = channelCell(value)
		case field == "client":
			cell = sdk.TextCell(byClient[value].Name)
		case field == "task":
			if cell = sdk.NoValue("approvals.activity.other_task"); byTask[value].Title != "" {
				cell = sdk.TextCell(byTask[value].Title)
			}
		case field == "reviewers":
			names := []string{}
			for _, id := range strings.Fields(value) {
				names = append(names, known[id].Name)
			}
			cell = sdk.PeopleCell(names)
		}

		return &cell
	}
	for _, e := range events {
		entry := sdk.Entry{ID: e.id, Person: known[e.person].Name, Label: "approvals.activity.changed_" + e.field, At: e.at, Mine: e.person == tx.Person().MembershipID}
		if e.field == "needs_all" || e.field == "archived" {
			entry.Label = "approvals.activity." + e.field + "_" + e.to
		} else {
			entry.From, entry.To = cell(e.field, e.from), cell(e.field, e.to)
		}
		panel.Entries = append(panel.Entries, entry)
	}

	return panel, nil
}
