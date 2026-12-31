package projects

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxChannels    = 50
	maxChannelName = 40
	maxPieces      = 999
)

// piece is how many pieces of a task go to a channel.
type piece struct {
	Channel string `json:"channel"`
	Count   int    `json:"count"`
}

// channel is a place where the work of the agency is published. Without a name, it has the one of the module.
type channel struct {
	id, name string
	off      bool
}

// agencyChannels are those of an agency that never changed them.
var agencyChannels = []channel{
	{id: "instagram"}, {id: "facebook"}, {id: "tiktok"}, {id: "youtube"}, {id: "linkedin"}, {id: "google-ads"},
	{id: "meta-ads"}, {id: "blog"}, {id: "email"}, {id: "whatsapp"}, {id: "print"},
}

func (c channel) label() string {
	if c.name != "" {
		return ""
	}

	return "projects.channel." + strings.ReplaceAll(c.id, "-", "_")
}

func (c channel) icon() sdk.Icon { return sdk.ChannelIcon(c.id, c.name) }

func (c channel) called(tx sdk.Tx) (string, error) {
	if c.name != "" {
		return c.name, nil
	}

	return tx.Text(c.label(), nil)
}

type channelSet []channel

func channelsOf(ctx context.Context, tx sdk.Tx) (channelSet, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, COALESCE(name, ''), off FROM mod_projects.channels WHERE tenant_id = core.rls_tenant_id() ORDER BY position, id`)
	set, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *channel) error { return row.Scan(&c.id, &c.name, &c.off) })
	if len(set) == 0 {
		return agencyChannels, err
	}

	return set, err
}

func (s channelSet) at(id string) int {
	return slices.IndexFunc(s, func(c channel) bool { return c.id == id })
}

// options are those that a task may have: the ones in use, and the ones that it already has.
func (s channelSet) options(has []piece) []sdk.Option {
	options := []sdk.Option{}
	for _, c := range s {
		if !c.off || slices.ContainsFunc(has, func(p piece) bool { return p.Channel == c.id }) {
			options = append(options, sdk.Option{Value: c.id, Label: c.label(), Text: c.name, Icon: c.icon()})
		}
	}

	return options
}

func (s channelSet) amounts(pieces []piece) []sdk.Amount {
	amounts := []sdk.Amount{}
	for _, p := range pieces {
		if at := s.at(p.Channel); at >= 0 {
			amounts = append(amounts, sdk.Amount{Label: s[at].label(), Text: s[at].name, Icon: s[at].icon(), Count: p.Count})
		}
	}

	return amounts
}

// spoken is what a task has, as a text for an export or for the history. The importer reads it too.
func (s channelSet) spoken(tx sdk.Tx, pieces []piece) (string, error) {
	var all []string
	for _, p := range pieces {
		at := s.at(p.Channel)
		if at < 0 {
			continue
		}
		name, err := s[at].called(tx)
		if err != nil {
			return "", err
		}
		all = append(all, name+": "+strconv.Itoa(p.Count))
	}

	return strings.Join(all, ", "), nil
}

func totalOf(pieces []piece) (total int) {
	for _, p := range pieces {
		total += p.Count
	}

	return total
}

// piecesOf reads a field of pieces, which the Core has checked.
func piecesOf(values sdk.Values, field string) []piece {
	pieces := []piece{}
	channels, counts := values.Amounts(field)
	for i, id := range channels {
		pieces = append(pieces, piece{id, counts[i]})
	}

	return pieces
}

func piecesValue(pieces []piece) []string {
	value := []string{}
	for _, p := range pieces {
		value = append(value, sdk.EncodeRow(p.Channel, strconv.Itoa(p.Count)))
	}

	return value
}

func piecesField(options []sdk.Option, pieces []piece) sdk.Field {
	return sdk.Field{
		Name: "pieces", Kind: sdk.FieldAmounts, Label: "projects.task.pieces", Options: options, Value: piecesValue(pieces), Max: maxPieces,
		Columns: []sdk.Field{{Name: "channel", Label: "projects.task.channel", Hint: "projects.task.channel_add"}, {Name: "count", Label: "projects.task.pieces_many"}},
	}
}

func airsField(t task) sdk.Field {
	field := sdk.Field{Name: "airs", Kind: sdk.FieldMoment, Label: "projects.task.airs", Hint: "projects.task.airs_help", Value: []string{t.AirsAt}}
	if t.airsEarly() {
		field.Hint, field.Below, field.Tone = "", &sdk.Notice{Key: "projects.task.airs_early"}, sdk.ToneWarning
	}

	return field
}

// airsEarly reports that the work goes live before it has to be ready.
func (t task) airsEarly() bool {
	return t.AirsAt != "" && t.DueOn != "" && t.AirsAt[:len(t.DueOn)] < t.DueOn
}

const momentLayout = "2006-01-02T15:04"

// laterMoment is later for a date with its time.
func laterMoment(at string, days int) string {
	if at == "" {
		return ""
	}
	moment, _ := time.Parse(momentLayout, at) // It comes from the database.

	return moment.AddDate(0, 0, days).Format(momentLayout)
}

// holdChannels is holdStatuses for the channels.
func holdChannels(ctx context.Context, tx sdk.Tx, alone bool) error {
	lock := "pg_advisory_xact_lock_shared"
	if alone {
		lock = "pg_advisory_xact_lock"
	}
	_, err := tx.Exec(ctx, `SELECT `+lock+`(hashtextextended('mod_projects.channels:' || core.rls_tenant_id()::text, 0))`)

	return err
}

// takeChannels refuses to give a task a channel that someone has just taken away.
func takeChannels(ctx context.Context, tx sdk.Tx, pieces []piece) error {
	if len(pieces) == 0 {
		return nil
	}
	if err := holdChannels(ctx, tx, false); err != nil {
		return err
	}
	set, err := channelsOf(ctx, tx)
	if err != nil {
		return err
	}
	for _, p := range pieces {
		if set.at(p.Channel) < 0 {
			return &sdk.FieldError{Field: "pieces", Key: "projects.errors.channel_gone"}
		}
	}

	return nil
}

func channelEditor() *sdk.ListEditor {
	return &sdk.ListEditor{Name: "channels", Icon: sdk.IconShare, Permission: configure, Max: maxChannels, Items: listChannels, Save: saveChannels}
}

func listChannels(ctx context.Context, tx sdk.Tx) ([]sdk.ListItem, error) {
	set, err := channelsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	used := map[string]int{}
	if err := tx.WholeAgency(ctx, func() error {
		type count struct {
			channel string
			tasks   int
		}
		rows, err := tx.Query(ctx, `
			SELECT x->>'channel', count(*) FROM mod_projects.tasks t, jsonb_array_elements(t.pieces) x
			WHERE t.tenant_id = core.rls_tenant_id() AND t.pieces <> '[]' GROUP BY 1`)
		counts, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *count) error { return row.Scan(&c.channel, &c.tasks) })
		for _, one := range counts {
			used[one.channel] = one.tasks
		}

		return err
	}); err != nil {
		return nil, err
	}
	all, err := libraryOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	for id, count := range all.channels() {
		used[id] += count
	}
	items := []sdk.ListItem{}
	for _, c := range set {
		name, err := c.called(tx)
		if err != nil {
			return nil, err
		}
		items = append(items, sdk.ListItem{Value: c.id, Name: name, Off: c.off, Used: used[c.id], Icon: c.icon()})
	}

	return items, nil
}

// channels counts the templates that use each channel.
func (l library) channels() map[string]int {
	used := map[string]int{}
	for _, t := range l {
		mine := map[string]bool{}
		for _, p := range t.Pieces {
			mine[p.Channel] = true
		}
		for _, one := range t.Tasks {
			if one.Work != nil {
				for _, p := range one.Work.Pieces {
					mine[p.Channel] = true
				}
			}
		}
		for id := range mine {
			used[id]++
		}
	}

	return used
}

func saveChannels(ctx context.Context, tx sdk.Tx, change sdk.ListChange) error {
	if err := holdChannels(ctx, tx, true); err != nil {
		return err
	}
	now, err := listChannels(ctx, tx)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(now, change.Seen, sdk.ListItem.Same) {
		return &sdk.FieldError{Field: "items", Key: "projects.errors.channels_changed"}
	}
	set, err := channelsOf(ctx, tx)
	if err != nil {
		return err
	}
	next, err := checkChannels(set, now, change.Items)
	if err != nil {
		return err
	}

	kept := []string{}
	for at, c := range next {
		kept = append(kept, c.id)
		if _, err := tx.Exec(ctx, `
			INSERT INTO mod_projects.channels (tenant_id, id, name, position, off, updated_by) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6)
			ON CONFLICT (tenant_id, id) DO UPDATE SET name = EXCLUDED.name, position = EXCLUDED.position, off = EXCLUDED.off,
				updated_at = NOW(), updated_by = EXCLUDED.updated_by`,
			tx.Person().TenantID, c.id, c.name, at, c.off, tx.Person().UserID); err != nil {
			return err
		}
	}
	for _, one := range now {
		if one.Used > 0 && !slices.Contains(kept, one.Value) {
			return &sdk.FieldError{Field: "items", Key: "projects.errors.channel_in_use"}
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM mod_projects.channels WHERE tenant_id = core.rls_tenant_id() AND NOT id = ANY($1::text[])`, kept)

	return err
}

// checkChannels returns the channels to save. Each new one gets its ID.
func checkChannels(set channelSet, now, sent []sdk.ListItem) (next []channel, err error) {
	refuse := func(key string) ([]channel, error) {
		return nil, &sdk.FieldError{Field: "items", Key: "projects.errors." + key}
	}
	if len(sent) > maxChannels {
		return refuse("too_many_channels")
	}
	names, taken, inUse := map[string]bool{}, map[string]bool{}, false
	for _, one := range sent {
		name := strings.Join(strings.Fields(one.Name), " ")
		if name == "" || utf8.RuneCountInString(name) > maxChannelName {
			return refuse("channel_name")
		}
		if lower := strings.ToLower(name); names[lower] || taken[one.Value] {
			return refuse("channel_name_taken")
		} else {
			names[lower], taken[one.Value] = true, true
		}
		inUse = inUse || !one.Off
		at := set.at(one.Value)
		if at < 0 {
			next = append(next, channel{id: sdk.NewID(), name: name, off: one.Off})
			continue
		}
		c := set[at]
		if name != now[at].Name { // While nobody renames it, each person reads it in their own language.
			c.name = name
		}
		c.off = one.Off
		next = append(next, c)
	}
	if !inUse {
		return refuse("no_channels")
	}

	return next, nil
}

// piecesFact adds up the pieces of the tasks of a project that go live on a date, by channel.
func piecesFact(ctx context.Context, tx sdk.Tx, projectID string) (sdk.Fact, error) {
	fact := sdk.Fact{Label: "projects.project.pieces", Cell: sdk.NoValue("projects.project.no_pieces")}
	set, err := channelsOf(ctx, tx)
	if err != nil {
		return fact, err
	}
	rows, err := tx.Query(ctx, `
		SELECT x->>'channel', SUM((x->>'count')::int) FROM mod_projects.tasks t, jsonb_array_elements(t.pieces) x
		WHERE t.project_id = $1 AND t.airs_at IS NOT NULL GROUP BY 1`, projectID)
	sum, err := sdk.Collect(rows, err, func(row sdk.Scanner, p *piece) error { return row.Scan(&p.Channel, &p.Count) })
	slices.SortFunc(sum, func(a, b piece) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(set.at(a.Channel), set.at(b.Channel)))
	})
	if len(sum) > 0 {
		fact.Cell = sdk.AmountsCell(set.amounts(sum))
	}
	fact.Cell.Mark = &sdk.Mark{Label: "projects.project.pieces_help"}

	return fact, err
}

// scanPieces reads the column of the pieces.
func scanPieces(raw string) (pieces []piece, err error) {
	return pieces, json.Unmarshal([]byte(raw), &pieces)
}

// published are the marks of a task that goes somewhere, for a list.
func published(t task) (marks []sdk.Mark) {
	if total := totalOf(t.Pieces); total > 0 {
		marks = append(marks, sdk.Mark{Icon: sdk.IconShare, Label: "projects.task.pieces_count", Count: total})
	}
	if t.AirsAt != "" {
		marks = append(marks, sdk.Mark{Label: "projects.task.airs_at", At: t.AirsAt})
	}

	return marks
}
