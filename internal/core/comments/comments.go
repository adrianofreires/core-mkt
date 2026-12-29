// Package comments keeps what the team writes about the records of any module (EM-64). Row-Level Security
// shows a comment to nobody, because only the module knows who sees a record: each function first asks it, as
// the person ([notices.Seen]), and only then reads or writes as the system. A record that the person does not
// see has no comments for them: it answers sdk.ErrNotFound.
package comments

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// Shown is how many conversations a page starts with, the latest ones, and most is how many it may ask for.
	Shown = 30
	most  = 1000
	// maxText is the length of a comment, in characters.
	maxText = 10000
	// regret is how long someone may bring back what they deleted. The page offers it only at once.
	regret = time.Hour
)

// Store keeps the comments of every kind of record.
type Store struct {
	DB  *sql.DB
	Reg *modules.Registry
}

// Refused says why a comment was not saved, with the key of a text.
type Refused struct {
	Key    string
	Values map[string]any
}

func (r *Refused) Error() string { return "comments: refused: " + r.Key }

// Comment is one as the page shows it.
type Comment struct {
	ID string `json:"id"`
	// Root is the comment that this one answers, or empty.
	Root   string `json:"root,omitempty"`
	Author string `json:"author"`
	Name   string `json:"name"`
	// Text is a rich text with mentions, and empty for one that is gone.
	Text   string `json:"text"`
	At     string `json:"at"`
	Edited string `json:"edited,omitempty"`
	Gone   bool   `json:"gone,omitzero"`
	// Aware are those who said that they have seen it.
	Aware []Person `json:"aware,omitempty"`
	// Number, Version, Place, and Resolved are of a conversation about a version: see sdk.Review.
	Number  int    `json:"number,omitempty"`
	Version int    `json:"version,omitempty"`
	Place   *Place `json:"place,omitempty"`
	// Resolved is when somebody said that it is done, and ResolvedBy their name.
	Resolved   string `json:"resolved,omitempty"`
	ResolvedBy string `json:"resolvedBy,omitempty"`
}

// Person is someone of the team. Role is empty where the page does not need it.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

// Talk is what the page of a record needs to show its comments.
type Talk struct {
	Key      string    `json:"key"`
	ID       string    `json:"id"`
	Path     string    `json:"path"`
	Tab      string    `json:"tab,omitempty"` // Of the page that has them.
	Texts    string    `json:"texts"`
	Me       string    `json:"me"`
	Comments []Comment `json:"comments"`
	// Earlier counts the conversations before these, and Count the comments of all of them.
	Earlier int `json:"earlier"`
	Count   int `json:"count"`
	// Moderates reports that the person may delete what others wrote.
	Moderates bool `json:"moderates"`
	// Resolves reports that the person may say that any conversation is done, and not only their own.
	Resolves bool `json:"resolves,omitzero"`
	// Focus is the comment that the address asks for, if it is there.
	Focus string `json:"focus,omitempty"`
}

// Query says what the page asks for: how many conversations, and a comment that has to be among them.
type Query struct {
	Conversations int
	Comment       string
}

// resource returns a kind of record that has comments.
func (s *Store) resource(key string) (*modules.Resource, error) {
	res := s.Reg.Find(key)
	if res == nil || res.Talk == nil {
		return nil, sdk.ErrNotFound
	}

	return res, nil
}

func (s *Store) as(ctx context.Context, who modules.Who, readOnly bool, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, who.Principal.ToTenantContext()), s.DB, &sql.TxOptions{ReadOnly: readOnly}, fn)
}

// Of returns the comments of a record.
func (s *Store) Of(ctx context.Context, who modules.Who, key, id string, q Query) (*Talk, error) {
	res, err := s.resource(key)
	if err != nil {
		return nil, err
	}
	p := who.Principal
	talk := &Talk{Key: key, ID: id, Path: "/app/" + res.Path + "/" + id, Tab: res.Talk.Tab, Texts: res.Key(res.Module, ""), Me: p.MembershipID, Moderates: p.CanManageAgency()}
	err = s.as(ctx, who, true, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := notices.Seen(ctx, tx, s.Reg, who, key, id); err != nil {
			return err
		}
		if res.Review != nil {
			of, err := modules.Reviewing(ctx, s.Reg.Inside(tx, who, res), res, id)
			if err != nil {
				return err
			}
			// The page has a mark for each one, and shows those of every version.
			talk.Resolves, q.Conversations = resolves(of, who), most
		}

		return rls.AsSystem(ctx, tx, func() error { return s.read(ctx, tx, who, talk, q) })
	})

	return talk, err
}

// alive leaves out what is gone, except for a comment that has answers.
const alive = ` c.tenant_id = $1 AND c.record_key = $2 AND c.record_id = $3 AND (c.deleted_at IS NULL OR c.root_id IS NULL AND EXISTS (
	SELECT 1 FROM core.comments r WHERE r.tenant_id = c.tenant_id AND r.root_id = c.id AND r.deleted_at IS NULL))`

func (s *Store) read(ctx context.Context, tx *sql.Tx, who modules.Who, talk *Talk, q Query) error {
	tenant := who.Principal.TenantID
	if q.Comment != "" {
		err := tx.QueryRowContext(ctx, `SELECT c.id::text FROM core.comments c WHERE`+alive+` AND c.id = $4 AND c.deleted_at IS NULL`, tenant, talk.Key, talk.ID, q.Comment).Scan(&talk.Focus)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	// The latest conversations, and as many before as it takes to reach the comment. One that is too far back
	// comes alone, before them.
	rows, err := tx.QueryContext(ctx, `
		WITH roots AS (
			SELECT c.id, row_number() OVER (ORDER BY c.id DESC) AS place, count(*) OVER () AS total FROM core.comments c WHERE`+alive+` AND c.root_id IS NULL
		), wanted AS (
			SELECT r.id, r.place FROM roots r JOIN core.comments f ON r.id = COALESCE(f.root_id, f.id) WHERE f.tenant_id = $1 AND f.id = NULLIF($6, '')::uuid
		), shown AS (
			SELECT id, total, count(*) OVER () AS here FROM roots
			WHERE place <= LEAST($5, GREATEST($4, (SELECT place FROM wanted))) OR id = (SELECT id FROM wanted)
		)
		SELECT c.id::text, COALESCE(c.root_id::text, ''), c.author_id::text, CASE WHEN c.deleted_at IS NULL THEN c.body ELSE '' END, c.created_at, c.edited_at,
			c.deleted_at IS NOT NULL, ARRAY_TO_STRING(ARRAY(SELECT m.membership_id::text FROM core.comment_marks m WHERE m.tenant_id = c.tenant_id AND m.comment_id = c.id ORDER BY m.created_at), ' '),
			s.total - s.here, COALESCE(c.number, 0), COALESCE(c.version, 0), c.place, c.resolved_at, COALESCE(c.resolved_by::text, '')
		FROM shown s JOIN core.comments c ON c.tenant_id = $1 AND s.id = COALESCE(c.root_id, c.id)
		WHERE`+alive+` ORDER BY c.id`, tenant, talk.Key, talk.ID, min(max(q.Conversations, Shown), most), most, talk.Focus)
	people := []string{who.Principal.MembershipID}
	marks := map[string][]string{}
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *Comment) error {
		var at time.Time
		var edited sql.NullTime
		var aware string
		var place []byte
		var resolved sql.NullTime
		if err := row.Scan(&c.ID, &c.Root, &c.Author, &c.Text, &at, &edited, &c.Gone, &aware, &talk.Earlier, &c.Number, &c.Version, &place, &resolved, &c.ResolvedBy); err != nil {
			return err
		}
		if place != nil {
			if err := json.Unmarshal(place, &c.Place); err != nil {
				return err
			}
		}
		if resolved.Valid {
			c.Resolved = resolved.Time.UTC().Format(time.RFC3339)
		}
		c.At = at.UTC().Format(time.RFC3339)
		if edited.Valid {
			c.Edited = edited.Time.UTC().Format(time.RFC3339)
		}
		marks[c.ID] = strings.Fields(aware)
		people = slices.Concat(people, []string{c.Author, c.ResolvedBy}, marks[c.ID], sdk.RichMentions(c.Text))

		return nil
	})
	if err != nil {
		return err
	}
	names, err := notices.CalledNames(ctx, tx, s.Reg, who, people)
	if err != nil {
		return err
	}
	for i := range found {
		c := &found[i]
		c.Name, c.ResolvedBy = names[c.Author], names[c.ResolvedBy]
		if c.Gone {
			c.Author, c.Name = "", ""

			continue
		}
		c.Text = sdk.RichTalk(c.Text, names)
		for _, one := range marks[c.ID] {
			c.Aware = append(c.Aware, Person{ID: one, Name: names[one]})
		}
	}
	talk.Comments = found
	if found == nil {
		talk.Comments = []Comment{}
	}
	counts, err := count(ctx, tx, tenant, talk.Key, talk.ID)
	talk.Count = counts[talk.ID]

	return err
}

func count(ctx context.Context, tx *sql.Tx, tenant, key string, ids ...string) (map[string]int, error) {
	type total struct {
		id    string
		count int
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT record_id::text, count(*) FROM core.comments
		WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[]) AND deleted_at IS NULL GROUP BY record_id`, tenant, key, ids)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, t *total) error { return row.Scan(&t.id, &t.count) })
	counts := map[string]int{}
	for _, one := range found {
		counts[one.id] = one.count
	}

	return counts, err
}

// Counts returns how many comments records have. The person sees them: the caller has read them as the person.
func Counts(ctx context.Context, tx sdk.Tx, key string, ids ...string) (counts map[string]int, err error) {
	raw, who := modules.Core(tx)
	err = rls.AsSystem(ctx, raw, func() error {
		counts, err = count(ctx, raw, who.Principal.TenantID, key, ids...)

		return err
	})

	return counts, err
}

// Circle is who a comment on a record may call.
type Circle struct {
	Sees []Person `json:"sees"`
	// Hidden are the others of the team, for whoever may let them in. They cannot be called.
	Hidden []Person `json:"hidden"`
	// All are the memberships that a call to everyone reaches, also the person.
	All []string `json:"all"`
}

// Circle returns it.
func (s *Store) Circle(ctx context.Context, who modules.Who, key, id string) (*Circle, error) {
	res, err := s.resource(key)
	if err != nil {
		return nil, err
	}
	circle := &Circle{Sees: []Person{}, Hidden: []Person{}, All: []string{}}
	err = s.as(ctx, who, true, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := notices.Seen(ctx, tx, s.Reg, who, key, id); err != nil {
			return err
		}
		crowd, err := s.Reg.Crowd(ctx, tx, who, res, id)
		if err != nil {
			return err
		}

		return rls.AsSystem(ctx, tx, func() error {
			team, err := auth.Members(ctx, tx, who.Principal.TenantID)
			if err != nil {
				return err
			}
			roles, err := s.roles(ctx, tx, who)
			if err != nil {
				return err
			}
			for _, one := range team {
				person := Person{one.MembershipID, one.FullName, roles[one.RoleID]}
				sees, err := notices.Sees(ctx, tx, s.Reg, one, key, id)
				switch {
				case err != nil:
					return err
				case !sees:
					if who.Principal.HasPermission(res.Write) {
						circle.Hidden = append(circle.Hidden, person)
					}

					continue
				case slices.Contains(crowd.All, person.ID):
					circle.All = append(circle.All, person.ID)
				}
				circle.Sees = append(circle.Sees, person)
			}

			return nil
		})
	})
	byName := func(a, b Person) int {
		return strings.Compare(strings.ToLower(a.Name)+a.ID, strings.ToLower(b.Name)+b.ID)
	}
	slices.SortFunc(circle.Sees, byName)
	slices.SortFunc(circle.Hidden, byName)
	slices.Sort(circle.All)

	return circle, err
}

// roles returns the names of the roles in the language of the person.
func (s *Store) roles(ctx context.Context, tx *sql.Tx, who modules.Who) (map[string]string, error) {
	type role struct{ id, key, name string }
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, COALESCE(name_key, ''), COALESCE(custom_name, '') FROM core.roles WHERE tenant_id = $1 AND deleted_at IS NULL`, who.Principal.TenantID)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, r *role) error { return row.Scan(&r.id, &r.key, &r.name) })
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, one := range found {
		if names[one.id] = one.name; one.name == "" && one.key != "" {
			if names[one.id], err = s.Reg.Texts().Translate(who.Locale, one.key, nil); err != nil {
				return nil, err
			}
		}
	}

	return names, nil
}

// clean returns what is saved of a comment, and who it calls. known are those that it called before, whom it
// may still name even if they do not see the record any more.
func (s *Store) clean(ctx context.Context, tx *sql.Tx, who modules.Who, key, id, text string, known []string) (body string, called []string, err error) {
	if len(text) > sdk.MaxRich {
		return "", nil, &Refused{"core.comments.too_long", map[string]any{"max": maxText}}
	}
	all := sdk.RichMentions(text)
	people := map[string]*auth.Principal{}
	fresh := slices.DeleteFunc(slices.Clone(all), func(one string) bool { return one == sdk.EveryoneID || slices.Contains(known, one) })
	if len(fresh) > 0 {
		if people, err = auth.Members(ctx, tx, who.Principal.TenantID, fresh...); err != nil {
			return "", nil, err
		}
	}
	for _, one := range fresh {
		sees := false
		if person := people[one]; person != nil {
			if sees, err = notices.Sees(ctx, tx, s.Reg, person, key, id); err != nil {
				return "", nil, err
			}
		}
		if !sees { // It says nothing about who: the page never offers them.
			return "", nil, &Refused{Key: "core.comments.cannot_call"}
		}
	}
	names, err := notices.CalledNames(ctx, tx, s.Reg, who, all)
	if err != nil {
		return "", nil, err
	}
	body = sdk.RichTalk(text, names)
	switch length := utf8.RuneCountInString(sdk.PlainText(body)); {
	case body == "":
		return "", nil, &Refused{Key: "core.comments.empty"}
	case length > maxText || len(body) > sdk.MaxRich:
		return "", nil, &Refused{"core.comments.too_long", map[string]any{"max": maxText}}
	}

	return body, slices.DeleteFunc(all, func(one string) bool { return slices.Contains(known, one) }), nil
}

// comment is a row that someone changes.
type comment struct {
	id, key, record, root, author, body, deletedBy string
	deletedAt                                      sql.NullTime
	number                                         int
	resolves                                       bool
}

// Add writes a comment, or an answer to one, and returns its ID. at is the place of a comment about a version, or nil.
func (s *Store) Add(ctx context.Context, who modules.Who, key, record, root, text string, at *At) (string, error) {
	res, err := s.resource(key)
	if err != nil {
		return "", err
	}
	id := sdk.NewID()
	err = s.as(ctx, who, false, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := notices.Seen(ctx, tx, s.Reg, who, key, record); err != nil {
			return err
		}
		crowd, err := s.Reg.Crowd(ctx, tx, who, res, record)
		if err != nil {
			return err
		}

		return rls.AsSystem(ctx, tx, func() error {
			tenant, me := who.Principal.TenantID, who.Principal.MembershipID
			if root != "" { // An answer to an answer goes to the same conversation, which stays while this one waits.
				if err := tx.QueryRowContext(ctx, `
					SELECT c.id::text FROM core.comments c WHERE`+alive+` AND c.root_id IS NULL
						AND c.id = (SELECT COALESCE(a.root_id, a.id) FROM core.comments a WHERE a.tenant_id = $1 AND a.id = $4) FOR SHARE OF c`,
					tenant, key, record, root).Scan(&root); errors.Is(err, sql.ErrNoRows) {
					return &Refused{Key: "core.comments.answered_gone"}
				} else if err != nil {
					return err
				}
			}
			body, called, err := s.clean(ctx, tx, who, key, record, text, nil)
			if err != nil {
				return err
			}
			var number, version, place any
			if res.Review != nil && root == "" {
				if number, version, place, err = s.put(ctx, tx, who, key, record, at); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.comments (id, tenant_id, author_id, record_key, record_id, root_id, body, number, version, place)
				VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::uuid, $7, $8, $9, $10)`,
				id, tenant, me, key, record, root, body, number, version, place); err != nil {
				return err
			}

			return s.done(ctx, tx, who, res, comment{id: id, key: key, record: record, root: root, author: me}, "created", called, &crowd)
		})
	})

	return id, err
}

// done tells who has to know, and records the change. Without a crowd only who is called hears of it.
func (s *Store) done(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, c comment, action string, called []string, crowd *sdk.Crowd) error {
	tenant := who.Principal.TenantID
	told := modules.Told{Actor: who.Principal.MembershipID}
	tell := func(kind sdk.NoticeKind, to []string) {
		if len(to) > 0 {
			told.Events = append(told.Events, modules.Event{
				Module: res.Module, Event: sdk.Event{Notice: kind, Kind: res.Kind, ID: c.record, To: to}, Comment: c.id,
			})
		}
	}
	tell(notices.Mention, slices.DeleteFunc(slices.Clone(called), func(one string) bool { return one == sdk.EveryoneID }))
	if crowd != nil {
		if slices.Contains(called, sdk.EveryoneID) {
			tell(notices.Everyone, crowd.All)
		}
		if action != "edited" {
			if c.root != "" {
				rows, err := tx.QueryContext(ctx, `
					SELECT DISTINCT author_id::text FROM core.comments WHERE tenant_id = $1 AND $2::uuid IN (id, root_id) AND id <> $3 AND deleted_at IS NULL`, tenant, c.root, c.id)
				talkers, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *string) error { return row.Scan(one) })
				if err != nil {
					return err
				}
				tell(notices.Reply, talkers)
			}
			tell(notices.Comment, crowd.Near)
		}
	}
	if err := modules.Leave(ctx, tx, tenant, res.Module, told); err != nil || action == "" {
		return err
	}

	return auth.AuditChange(ctx, tx, who.Principal, "core.comment."+action, "comment", c.id, who.IP, map[string]any{"key": c.key, "record": c.record})
}

// change locks a comment of a record that the person sees, and runs fn as the system.
func (s *Store) change(ctx context.Context, who modules.Who, id string, fn func(ctx context.Context, tx *sql.Tx, res *modules.Resource, c comment, crowd *sdk.Crowd) error) error {
	return s.as(ctx, who, false, func(ctx context.Context, tx *sql.Tx) error {
		var c comment
		if err := rls.AsSystem(ctx, tx, func() error {
			return tx.QueryRowContext(ctx, `
				SELECT id::text, record_key, record_id::text, COALESCE(root_id::text, ''), author_id::text, body, deleted_at, COALESCE(deleted_by::text, ''), COALESCE(number, 0)
				FROM core.comments WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, who.Principal.TenantID, id).
				Scan(&c.id, &c.key, &c.record, &c.root, &c.author, &c.body, &c.deletedAt, &c.deletedBy, &c.number)
		}); errors.Is(err, sql.ErrNoRows) {
			return sdk.ErrNotFound
		} else if err != nil {
			return err
		}
		res, err := s.resource(c.key)
		if err != nil {
			return err
		}
		if _, err := notices.Seen(ctx, tx, s.Reg, who, c.key, c.record); err != nil {
			return err
		}
		crowd, err := s.Reg.Crowd(ctx, tx, who, res, c.record)
		if err != nil {
			return err
		}
		if res.Review != nil {
			of, err := modules.Reviewing(ctx, s.Reg.Inside(tx, who, res), res, c.record)
			if err != nil {
				return err
			}
			c.resolves = resolves(of, who) || c.author == who.Principal.MembershipID
		}

		return rls.AsSystem(ctx, tx, func() error { return fn(ctx, tx, res, c, &crowd) })
	})
}

// Edit changes the text of a comment of the person. Only who it calls now, and did not before, hears of it.
func (s *Store) Edit(ctx context.Context, who modules.Who, id, text string) error {
	return s.change(ctx, who, id, func(ctx context.Context, tx *sql.Tx, res *modules.Resource, c comment, crowd *sdk.Crowd) error {
		if c.author != who.Principal.MembershipID || c.deletedAt.Valid {
			return sdk.ErrNotFound
		}
		body, called, err := s.clean(ctx, tx, who, c.key, c.record, text, sdk.RichMentions(c.body))
		if err != nil || body == c.body {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.comments SET body = $3, edited_at = NOW() WHERE tenant_id = $1 AND id = $2`, who.Principal.TenantID, id, body); err != nil {
			return err
		}

		return s.done(ctx, tx, who, res, c, "edited", called, crowd)
	})
}

// Delete takes away a comment of the person, or of anyone for who runs the agency. It reports whether its
// answers stay. The person may still bring it back with Restore.
func (s *Store) Delete(ctx context.Context, who modules.Who, id string) (answered bool, err error) {
	err = s.change(ctx, who, id, func(ctx context.Context, tx *sql.Tx, res *modules.Resource, c comment, _ *sdk.Crowd) error {
		p := who.Principal
		if c.author != p.MembershipID && !p.CanManageAgency() || c.deletedAt.Valid {
			return sdk.ErrNotFound
		}
		if err := tx.QueryRowContext(ctx, `
			UPDATE core.comments SET deleted_at = NOW(), deleted_by = $3 WHERE tenant_id = $1 AND id = $2
			RETURNING EXISTS (SELECT 1 FROM core.comments r WHERE r.tenant_id = $1 AND r.root_id = $2 AND r.deleted_at IS NULL)`,
			p.TenantID, id, p.MembershipID).Scan(&answered); err != nil {
			return err
		}
		if err := notices.ForgetComment(ctx, tx, p.TenantID, c.key, c.record, id); err != nil {
			return err
		}

		return s.done(ctx, tx, who, res, c, "deleted", nil, nil)
	})

	return answered, err
}

// Restore brings back a comment that the person has just deleted. Who had a notice of it has it again.
func (s *Store) Restore(ctx context.Context, who modules.Who, id string) error {
	return s.change(ctx, who, id, func(ctx context.Context, tx *sql.Tx, res *modules.Resource, c comment, crowd *sdk.Crowd) error {
		p := who.Principal
		if c.deletedBy != p.MembershipID || !c.deletedAt.Valid || time.Since(c.deletedAt.Time) > regret {
			return sdk.ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.comments SET deleted_at = NULL, deleted_by = NULL WHERE tenant_id = $1 AND id = $2`, p.TenantID, id); err != nil {
			return err
		}
		if c.author != p.MembershipID { // It is not news of the owner who took it back.
			return s.done(ctx, tx, who, res, c, "restored", nil, nil)
		}

		return s.done(ctx, tx, who, res, c, "restored", sdk.RichMentions(c.body), crowd)
	})
}

// Mark says whether the person has seen a comment of someone else. It tells nobody.
func (s *Store) Mark(ctx context.Context, who modules.Who, id string, aware bool) error {
	return s.change(ctx, who, id, func(ctx context.Context, tx *sql.Tx, res *modules.Resource, c comment, _ *sdk.Crowd) error {
		me := who.Principal.MembershipID
		if c.author == me || c.deletedAt.Valid {
			return sdk.ErrNotFound
		}
		query := `DELETE FROM core.comment_marks WHERE tenant_id = $1 AND comment_id = $2 AND membership_id = $3`
		if aware {
			query = `INSERT INTO core.comment_marks (tenant_id, comment_id, membership_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`
		}
		if _, err := tx.ExecContext(ctx, query, who.Principal.TenantID, id, me); err != nil {
			return err
		}

		return s.done(ctx, tx, who, res, c, "", nil, nil)
	})
}
