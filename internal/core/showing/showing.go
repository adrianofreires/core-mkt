// Package showing keeps the conversation of the agency with a client about a record, such as a task (EM-90). It is not that
// of the team, which core.comments has and which never leaves the agency.
//
// Row-Level Security shows core.client_messages to nobody. For the team, each function first asks the module, as the person,
// whether they see the record; for a contact, it opens the record through [modules.Registry.OpenOut]. Only then it reads or
// writes as the system, and always for one client: a record that goes to another one starts a new conversation.
package showing

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// MaxText is the length of a message, in characters. The database has the same.
	MaxText = 5000
	// Shown is how many messages a page starts with, the latest ones, and most is how many it may ask for.
	Shown = 50
	most  = 1000
	// hourly is how many messages a contact may send in one hour.
	hourly = 60
)

// Store keeps the conversations.
type Store struct {
	DB   *sql.DB
	Reg  *modules.Registry
	Door portal.Door
	// Links are who writes without an account, or nil.
	Links Links
}

// Links has who signs a document by a link of their own, and writes about it there (EM-113). Package signings does it.
type Links interface {
	// Writers returns those whose links work now, for a record that the caller has checked. tx is of the system.
	Writers(ctx context.Context, tx *sql.Tx, tenant string, res *modules.Resource, view sdk.PortalView) ([]Writer, error)
	// Answered tells them by e-mail that the agency wrote. tx is of the system.
	Answered(ctx context.Context, tx *sql.Tx, tenant string, res *modules.Resource, view sdk.PortalView, to []Writer) error
}

// Writer is somebody who writes by a link.
type Writer struct {
	Name string `json:"name"`
	// Asks says that they want another text, so that nobody signs until the team answers.
	Asks bool `json:"asks"`
	// Path is the page of the document in the system, Person their place in it, and Seen what the step sends back.
	Path   string `json:"path"`
	Person int    `json:"person"`
	Seen   int    `json:"seen"`
	// Email and Recipient are only for the server.
	Email     string `json:"-"`
	Recipient string `json:"-"`
}

// Refused says why something was not done, with the key of a text.
type Refused struct {
	Key    string
	Values map[string]any
}

func (r *Refused) Error() string { return "showing: refused: " + r.Key }

// Message is one line of a conversation: what somebody wrote, or the file that the client sent.
type Message struct {
	ID string `json:"id"`
	// Name is empty for the team, where the agency does not say who works on what.
	Name string `json:"name"`
	// Client says that a contact wrote it, and Mine that whoever looks did.
	Client bool   `json:"client"`
	Mine   bool   `json:"mine"`
	Text   string `json:"text"`
	At     string `json:"at"`
	// Gone is one that its author erased. Its text is nowhere.
	Gone bool `json:"gone,omitzero"`
	// File is the name of what the client sent, in place of a text.
	File string `json:"file,omitempty"`
	// Mark says what the message did to the signatures of a document: MarkAsks, MarkKeeps, or nothing.
	Mark string `json:"mark,omitempty"`
}

// The marks of a message. One that has a mark belongs to what happened to the document, and nobody erases it.
const (
	// MarkAsks stopped the signatures until the agency answers, and MarkKeeps went on with the same text.
	MarkAsks  = "asks"
	MarkKeeps = "keeps"
)

// Line is a message to keep, of somebody whom the caller has checked.
type Line struct {
	Tenant, Client, Key, Record string
	// Author is a membership, and Recipient who writes by a link. Someone who signs in the portal is both.
	Author, Recipient string
	FromClient        bool
	Mark, Text        string
}

// Talk is the conversation for a page.
type Talk struct {
	Messages []Message `json:"messages"`
	// Earlier reports that there are others before these.
	Earlier bool `json:"earlier"`
	// Writes reports that whoever looks may write now, and Max how much.
	Writes bool `json:"writes"`
	Max    int  `json:"max"`
}

// read runs as the system. The caller has checked that whoever asks may read it.
// It takes the reader and the place of the conversation from a [Line].
func (s *Store) read(ctx context.Context, tx *sql.Tx, at Line, count int) (*Talk, error) {
	talk := &Talk{Messages: []Message{}, Max: MaxText}
	count = min(max(count, Shown), most)
	rows, err := tx.QueryContext(ctx, `
		SELECT id, author, recipient, signer, from_client, text, at, gone, file, mark FROM (
			SELECT m.id::text, COALESCE(m.author_id::text, '') AS author, COALESCE(m.recipient_id::text, '') AS recipient, COALESCE(s.people -> r.person ->> 'name', '') AS signer,
				m.from_client, m.body AS text, m.created_at AS at, m.erased_at IS NOT NULL AS gone, '' AS file, COALESCE(m.mark, '') AS mark
			FROM core.client_messages m
			LEFT JOIN core.sign_recipients r ON r.tenant_id = m.tenant_id AND r.id = m.recipient_id
			LEFT JOIN core.sign_sendings d ON d.tenant_id = r.tenant_id AND d.id = r.sending_id
			LEFT JOIN core.signings s ON s.tenant_id = d.tenant_id AND s.id = d.signing_id
			WHERE m.tenant_id = $1 AND m.party_id = $2 AND m.record_key = $3 AND m.record_id = $4
			UNION ALL
			SELECT a.id::text, COALESCE(a.author_id::text, ''), '', '', TRUE, '', a.created_at, FALSE, a.name, ''
			FROM core.attachments a WHERE a.tenant_id = $1 AND a.shown_to = $2 AND a.record_key = $3 AND a.record_id = $4 AND a.from_client
				AND a.state = 'ready' AND a.deleted_at IS NULL
		) l ORDER BY at DESC, id DESC LIMIT $5`, at.Tenant, at.Client, at.Key, at.Record, count+1)
	authors := []string{}
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, m *Message) error {
		var when time.Time
		var author, recipient string
		if err := row.Scan(&m.ID, &author, &recipient, &m.Name, &m.Client, &m.Text, &when, &m.Gone, &m.File, &m.Mark); err != nil {
			return err
		}
		m.At = when.UTC().Format(time.RFC3339)
		m.Mine = author != "" && author == at.Author || recipient != "" && recipient == at.Recipient
		authors = append(authors, author)

		return nil
	})
	if err != nil {
		return nil, err
	}
	names, err := notices.NamesOf(ctx, tx, at.Tenant, slices.DeleteFunc(slices.Clone(authors), func(id string) bool { return id == "" }))
	if err != nil {
		return nil, err
	}
	for i := range found {
		if name := names[authors[i]]; name != "" { // Otherwise it is who signs by a link, as the document calls them.
			found[i].Name = name
		}
	}
	if talk.Earlier = len(found) > count; talk.Earlier {
		found = found[:count]
	}
	slices.Reverse(found)
	talk.Messages = append(talk.Messages, found...)

	return talk, nil
}

func clean(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\x00", ""))
	switch {
	case text == "":
		return "", &Refused{Key: "core.showing.empty"}
	case utf8.RuneCountInString(text) > MaxText:
		return "", &Refused{Key: "core.showing.too_long", Values: map[string]any{"max": MaxText}}
	}

	return text, nil
}

// Add keeps a message, after it checks the text. tx is of the system.
func Add(ctx context.Context, tx *sql.Tx, one Line) error {
	text, err := clean(one.Text)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO core.client_messages (id, tenant_id, party_id, record_key, record_id, author_id, recipient_id, from_client, mark, body)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::uuid, NULLIF($7, '')::uuid, $8, NULLIF($9, ''), $10)`,
		sdk.NewID(), one.Tenant, one.Client, one.Key, one.Record, one.Author, one.Recipient, one.FromClient, one.Mark, text)

	return err
}

// AddFromLink is [Add] for who writes by a link, with the same limit that a contact has.
func AddFromLink(ctx context.Context, tx *sql.Tx, one Line) error {
	if err := counted(ctx, tx, one.Tenant, `recipient_id`, one.Recipient); err != nil {
		return err
	}

	return Add(ctx, tx, one)
}

// counted refuses who wrote too many messages in the last hour. column is of the code, never of a request.
func counted(ctx context.Context, tx *sql.Tx, tenant, column, id string) error {
	var count int
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM core.client_messages WHERE tenant_id = $1 AND `+column+` = $2 AND created_at > NOW() - INTERVAL '1 hour'`, tenant, id).Scan(&count); err != nil {
		return err
	}
	if count >= hourly {
		return &Refused{Key: "core.showing.too_many"}
	}

	return nil
}

// Desk is what the page of a record says about the portal, for the team.
type Desk struct {
	sdk.PortalView
	// Reveals reports that the person may show the record, hide it, and write to the client.
	Reveals bool `json:"reveals"`
	// Readers are who sees it, or nil for whoever does not see the client.
	Readers []portal.Reader `json:"readers"`
	Rules   portal.Rules    `json:"rules"`
	// Fields are the names of the custom fields that the client sees.
	Fields []string `json:"fields"`
	// Talk is nil for a kind without a conversation, and for a record that is internal and never had one.
	Talk *Talk `json:"talk"`
	// Client is the ID of the client, for whoever sees them.
	Client     string `json:"client,omitempty"`
	ClientName string `json:"clientName,omitempty"`
	// Path is the address of the record in the portal.
	Path string `json:"path"`
	// InsidePath is that of what keeps it internal, for the team.
	InsidePath string `json:"insidePath,omitempty"`
	// Files says that people exchange files about it.
	Files bool `json:"files"`
	// Previews reports that the person may see the portal as one of the readers.
	Previews bool `json:"previews"`
	// Papers says that the record is a document, and Links who reads and writes about it by a link, without the portal.
	Papers bool     `json:"papers"`
	Links  []Writer `json:"links"`
}

// writers are those of a record by a link. tx is of the system.
func (s *Store) writers(ctx context.Context, tx *sql.Tx, tenant string, res *modules.Resource, view sdk.PortalView) ([]Writer, error) {
	if s.Links == nil || len(view.Waits) == 0 {
		return []Writer{}, nil
	}

	return s.Links.Writers(ctx, tx, tenant, res, view)
}

func (s *Store) as(ctx context.Context, who modules.Who, readOnly bool, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, who.Principal.ToTenantContext()), s.DB, &sql.TxOptions{ReadOnly: readOnly}, fn)
}

func (s *Store) resource(key string) (*modules.Resource, error) {
	res := s.Reg.Find(key)
	if res == nil || res.Portal == nil {
		return nil, sdk.ErrNotFound
	}

	return res, nil
}

// view asks the module, as the person, whether they see the record, and what the client sees of it.
func (s *Store) view(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, id string) (sdk.PortalView, bool, error) {
	if _, err := notices.Seen(ctx, tx, s.Reg, who, res.ListKey(), id); err != nil {
		return sdk.PortalView{}, false, err
	}
	views, err := s.Reg.PortalViewsIn(ctx, tx, who, res, id)
	view, could := views[id]

	return view, could, err
}

// Of returns what the page of a record shows to the team, or nil for one that no client could see.
func (s *Store) Of(ctx context.Context, who modules.Who, key, id string, count int) (desk *Desk, err error) {
	res, err := s.resource(key)
	if err != nil {
		return nil, err
	}
	p := who.Principal
	err = s.as(ctx, who, true, func(ctx context.Context, tx *sql.Tx) error {
		view, could, err := s.view(ctx, tx, who, res, id)
		if err != nil || !could || !s.Reg.ReadsClients(tx, who, res) {
			return err
		}
		desk = &Desk{PortalView: view, Reveals: p.HasPermission(res.Portal.Permission), Path: res.Portal.Path + "/" + id, Files: res.Portal.Exchanges(), Papers: res.Portal.Papers, Links: []Writer{}}
		store := portal.Store{DB: s.DB, Door: s.Door}
		readers, known, err := store.Readers(ctx, tx, p, view.Client, res.Portal.Area)
		if err != nil {
			return err
		}
		if known {
			desk.Readers, desk.Client, desk.Previews = readers, view.Client, view.Shown && p.CanPreviewPortal()
		}
		if view.Inside != nil && view.Inside.ID != "" {
			if holder := s.Reg.Outward(res); holder != nil {
				desk.InsidePath = "/app/" + holder.Path + "/" + view.Inside.ID
			}
		}
		if desk.Rules, err = portal.RulesOf(ctx, tx, p.TenantID); err != nil {
			return err
		}
		desk.Rules.Replies = desk.Rules.Replies || res.Portal.Papers
		if desk.Fields, err = s.Reg.FieldsOut(ctx, tx, who, res); err != nil {
			return err
		}
		if res.Portal.Crowd == nil || view.Client == "" {
			return nil
		}

		return rls.AsSystem(ctx, tx, func() error {
			if known {
				if err := tx.QueryRowContext(ctx, `SELECT display_name FROM core.parties WHERE tenant_id = $1 AND id = $2`, p.TenantID, view.Client).Scan(&desk.ClientName); err != nil {
					return err
				}
			}
			talk, err := s.read(ctx, tx, Line{Tenant: p.TenantID, Client: view.Client, Key: key, Record: id, Author: p.MembershipID}, count)
			if err != nil {
				return err
			}
			if desk.Links, err = s.writers(ctx, tx, p.TenantID, res, view); err != nil {
				return err
			}
			reads := view.Shown || len(desk.Links) > 0
			talk.Writes = reads && desk.Reveals
			if reads || len(talk.Messages) > 0 {
				desk.Talk = talk
			}

			return nil
		})
	})

	return desk, err
}

// Write sends a message to the client.
func (s *Store) Write(ctx context.Context, who modules.Who, key, id, text string) error {
	res, err := s.resource(key)
	if err != nil {
		return err
	}
	if res.Portal.Crowd == nil || !who.Principal.HasPermission(res.Portal.Permission) {
		return sdk.ErrNotFound
	}

	return s.as(ctx, who, false, func(ctx context.Context, tx *sql.Tx) error {
		view, _, err := s.view(ctx, tx, who, res, id)
		if err != nil {
			return err
		}
		if !s.Reg.ReadsClients(tx, who, res) {
			return sdk.ErrNotFound
		}
		if err := rls.AsSystem(ctx, tx, func() error {
			links, err := s.writers(ctx, tx, who.Principal.TenantID, res, view)
			if err != nil {
				return err
			}
			if !view.Shown && len(links) == 0 { // Somebody took it back while the person wrote.
				return &Refused{Key: "core.showing.internal_now"}
			}
			if err := Add(ctx, tx, Line{Tenant: who.Principal.TenantID, Client: view.Client, Key: key, Record: id, Author: who.Principal.MembershipID, Text: text}); err != nil {
				return err
			}
			if len(links) == 0 {
				return nil
			}

			return s.Links.Answered(ctx, tx, who.Principal.TenantID, res, view, links)
		}); err != nil || !view.Shown {
			return errors.Join(err, live.Tell(ctx, tx, who.Principal.TenantID, res.Module))
		}
		if err := portal.Tell(ctx, tx, who.Principal.TenantID, portal.Heard{
			Client: view.Client, Kind: portal.Talk, Event: portal.EventReplied, Key: key, Record: id, Area: res.Portal.Area,
		}); err != nil {
			return err
		}

		return live.Tell(ctx, tx, who.Principal.TenantID, res.Module)
	})
}

// Erase takes the text of a message away for everyone. Only its author does it, and only someone of the team: what a client
// wrote stays.
func (s *Store) Erase(ctx context.Context, who modules.Who, id string) error {
	p := who.Principal

	return s.as(ctx, who, false, func(ctx context.Context, tx *sql.Tx) error {
		var key, record string
		if err := rls.AsSystem(ctx, tx, func() error {
			return tx.QueryRowContext(ctx, `
				SELECT record_key, record_id::text FROM core.client_messages
				WHERE tenant_id = $1 AND id = $2 AND author_id = $3 AND NOT from_client AND mark IS NULL AND erased_at IS NULL FOR UPDATE`, p.TenantID, id, p.MembershipID).Scan(&key, &record)
		}); err != nil {
			return missing(err)
		}
		res, err := s.resource(key)
		if err != nil {
			return err
		}
		if _, _, err := s.view(ctx, tx, who, res, record); err != nil {
			return err
		}
		if !s.Reg.ReadsClients(tx, who, res) {
			return sdk.ErrNotFound
		}
		if err := rls.AsSystem(ctx, tx, func() error {
			_, err := tx.ExecContext(ctx, `UPDATE core.client_messages SET body = '', erased_at = NOW() WHERE tenant_id = $1 AND id = $2`, p.TenantID, id)

			return err
		}); err != nil {
			return err
		}
		if err := auth.AuditChange(ctx, tx, p, "core.showing.message_erased", "client_message", id, who.IP, map[string]any{"record_key": key, "record_id": record}); err != nil {
			return err
		}

		return live.Tell(ctx, tx, p.TenantID, res.Module)
	})
}

// Out is the conversation for a contact. The caller has opened the record as them, in tx.
func (s *Store) Out(ctx context.Context, tx *sql.Tx, who modules.Who, key, id string, rules portal.Rules, count int) (talk *Talk, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		p := who.Principal
		talk, err = s.read(ctx, tx, Line{Tenant: p.TenantID, Client: p.PartyID, Key: key, Record: id, Author: p.MembershipID}, count)

		return err
	})
	if err != nil {
		return nil, err
	}
	res := s.Reg.Find(key)
	talk.Writes = rules.Replies || res != nil && res.Portal != nil && res.Portal.Papers
	talk.hide(rules)

	return talk, nil
}

// OfLink is the conversation for who signs by a link, whom the caller has checked. tx is of the system.
func (s *Store) OfLink(ctx context.Context, tx *sql.Tx, at Line, rules portal.Rules) (*Talk, error) {
	talk, err := s.read(ctx, tx, at, most)
	if err != nil {
		return nil, err
	}
	talk.Writes = true
	talk.hide(rules)

	return talk, nil
}

// hide leaves a conversation as the client reads it.
func (talk *Talk) hide(rules portal.Rules) {
	for i := range talk.Messages {
		one := &talk.Messages[i]
		one.Mine = one.Mine && one.Client // Whoever previews is of the team.
		if !one.Client && !rules.Names {
			one.Name = ""
		}
	}
}

// Answer is what a contact writes about a record that they see. Who works on it hears of it.
func (s *Store) Answer(ctx context.Context, who modules.Who, res *modules.Resource, id, text string) error {
	p := who.Principal
	if p.IsPreview || res == nil || res.Portal == nil || res.Portal.Crowd == nil {
		return sdk.ErrNotFound
	}

	return s.Reg.AsContact(ctx, s.DB, who, false, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := s.Reg.OpenOut(ctx, tx, who, res, id); err != nil {
			return err
		}
		rules, err := portal.RulesOf(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		if !rules.Replies && !res.Portal.Papers {
			return sdk.ErrNotFound
		}

		return rls.AsSystem(ctx, tx, func() error {
			if err := counted(ctx, tx, p.TenantID, `author_id`, p.MembershipID); err != nil {
				return err
			}
			if err := Add(ctx, tx, Line{Tenant: p.TenantID, Client: p.PartyID, Key: res.ListKey(), Record: id, Author: p.MembershipID, FromClient: true, Text: text}); err != nil {
				return err
			}

			return s.Reg.TellTeam(ctx, tx, who, res, id, notices.ClientWrote)
		})
	})
}

func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return sdk.ErrNotFound
	}

	return err
}
