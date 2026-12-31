package signings

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/showing"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the conversation of the agency with who signs for a client (EM-113). It is the one that the record has with its
// client, so the team answers in one place, whether they write by a link or in the portal. Whoever only is a witness signs or
// refuses, and does not take part.

// held is the record that keeps the conversation about a document: the document itself, or the one that it changes.
type held struct {
	res  *modules.Resource
	id   string
	view sdk.PortalView
}

// holder finds it, as a member of the agency who sees everything of the module. tx is of the system.
func (s *Store) holder(ctx context.Context, tx *sql.Tx, tenant, member, key, record string) (h held, err error) {
	res := s.Reg.Find(key)
	if res == nil || res.Paper == nil || res.Paper.Signing == nil {
		return h, sdk.ErrNotFound
	}
	err = s.Reg.AfterSigner(ctx, tx, tenant, member, "", res, func(as sdk.Tx) error {
		h = held{res: res, id: record}
		if of := res.Paper.Signing.Files; of != nil {
			kind, id, err := of(ctx, as, record)
			if err != nil {
				return err
			}
			h.res, h.id = s.Reg.Sibling(res, kind), id
		}
		if h.res == nil || h.res.Portal == nil || h.res.Portal.Crowd == nil {
			return sdk.ErrNotFound
		}
		views, err := h.res.Portal.Views(ctx, as, h.id)
		if h.view = views[h.id]; err == nil && h.view.Client == "" {
			err = sdk.ErrNotFound
		}

		return err
	})

	return h, err
}

func (h held) line(tenant string) showing.Line {
	return showing.Line{Tenant: tenant, Client: h.view.Client, Key: h.res.ListKey(), Record: h.id}
}

func (s *Store) talks() *showing.Store {
	return &showing.Store{DB: s.DB, Reg: s.Reg, Door: s.Door, Links: s}
}

// converses reports whether a person writes to the agency: only who signs for the client.
func (l *link) converses() bool { return l.person().Side == papers.Client }

// withTalk adds the conversation to the page of somebody. tx is of the system.
func (s *Store) withTalk(ctx context.Context, tx *sql.Tx, l *link, came Came, g *Guest) error {
	if !l.converses() {
		return nil
	}
	h, err := s.holder(ctx, tx, l.tenant, l.sending.author, l.key, l.record)
	if err != nil {
		return ignore(err)
	}
	rules, err := portal.RulesOf(ctx, tx, l.tenant)
	if err != nil {
		return err
	}
	at := h.line(l.tenant)
	at.Author, at.Recipient = came.Member, l.id
	g.Talk, err = s.talks().OfLink(ctx, tx, at, rules)

	return err
}

// Talk keeps what somebody writes to the agency without stopping the signatures.
func (s *Store) Talk(ctx context.Context, came Came, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return refuse("why", "core.form.required", nil)
	}
	if utf8.RuneCountInString(text) > MaxWhy {
		return refuse("why", "core.form.too_long", map[string]any{"max": MaxWhy})
	}

	return s.system(ctx, came.Tenant, func(ctx context.Context, tx *sql.Tx) error {
		l, _, err := s.reading(ctx, tx, came)
		if err != nil {
			return err
		}
		if !l.converses() {
			return sdk.ErrNotFound
		}
		if err := s.keep(ctx, tx, l, came.Member, "", text); err != nil {
			return err
		}

		return s.hear(ctx, tx, l, "wrote")
	})
}

// keep adds a message of who signs. tx is of the system.
func (s *Store) keep(ctx context.Context, tx *sql.Tx, l *link, member, mark, text string) error {
	h, err := s.holder(ctx, tx, l.tenant, l.sending.author, l.key, l.record)
	if err != nil {
		return err
	}
	one := h.line(l.tenant)
	one.Author, one.Recipient, one.FromClient, one.Mark, one.Text = member, l.id, true, mark, text
	if err := showing.AddFromLink(ctx, tx, one); err != nil {
		if refused, ok := errors.AsType[*showing.Refused](err); ok {
			return refuse("why", refused.Key, refused.Values)
		}

		return err
	}

	return live.Tell(ctx, tx, l.tenant, h.res.Module)
}

// answers adds what the team wrote when it kept the text. tx is of the system.
func (s *Store) answers(ctx context.Context, tx *sql.Tx, of papers.Of, member, text string) error {
	h, err := s.holder(ctx, tx, of.Tenant, member, of.Key, of.ID)
	if err != nil {
		return ignore(err)
	}
	one := h.line(of.Tenant)
	one.Author, one.Mark, one.Text = member, showing.MarkKeeps, text
	if err := showing.Add(ctx, tx, one); err != nil || !h.view.Shown {
		return err
	}

	return portal.Tell(ctx, tx, of.Tenant, portal.Heard{Client: h.view.Client, Kind: portal.Talk, Event: portal.EventReplied, Key: one.Key, Record: h.id, Area: h.res.Portal.Area, Quiet: true})
}

// Writers returns who signs for the client by a link that works now, and whom the agency has already sent it to.
func (s *Store) Writers(ctx context.Context, tx *sql.Tx, tenant string, res *modules.Resource, view sdk.PortalView) ([]showing.Writer, error) {
	all := []showing.Writer{}
	settings, err := papers.SignSettingsOf(ctx, tx, tenant)
	if err != nil || !settings.Enabled || !s.Open() {
		return all, err
	}
	day, err := today(ctx, tx, tenant)
	if err != nil {
		return nil, err
	}
	for _, one := range view.Waits {
		paper := s.Reg.Sibling(res, one.Kind)
		if paper == nil {
			continue
		}
		versions, err := papers.Of{Tenant: tenant, Key: paper.ListKey(), ID: one.ID}.Signings(ctx, tx)
		if err != nil {
			return nil, err
		}
		now := current(versions)
		if now == nil {
			continue
		}
		d, err := sent(ctx, tx, tenant, now.ID)
		if err != nil {
			return nil, err
		}
		if d == nil || d.closed || d.until < day {
			continue
		}
		ask := now.Asks()
		for _, to := range d.people {
			if now.People[to.person].Side != papers.Client || now.Standing(to.person) == nil && !d.turn(now, to.person) {
				continue
			}
			all = append(all, showing.Writer{
				Name: now.People[to.person].Name, Asks: ask != nil && ask.Person == to.person && now.Refusal() == nil,
				Path: "/app/" + paper.Path + "/" + one.ID, Person: to.person, Seen: seen(now), Email: to.email, Recipient: to.id,
			})
		}
	}

	return all, nil
}

// Answered leaves an e-mail for each one, unless another still waits to go, or they hear of it in the portal.
func (s *Store) Answered(ctx context.Context, tx *sql.Tx, tenant string, res *modules.Resource, view sdk.PortalView, to []showing.Writer) error {
	readers := []string{}
	if view.Shown {
		all, err := portal.Listeners(ctx, tx, tenant, view.Client)
		if err != nil {
			return err
		}
		for _, one := range all {
			if one.Sees(res.Portal.Area) && one.Mails(portal.Talk) {
				readers = append(readers, strings.ToLower(one.Email))
			}
		}
	}
	for _, one := range to {
		if slices.Contains(readers, strings.ToLower(one.Email)) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.sign_mails (id, tenant_id, recipient_id, kind) SELECT $1, $2, $3, 'talk'
			WHERE NOT EXISTS (SELECT 1 FROM core.sign_mails m WHERE m.tenant_id = $2 AND m.recipient_id = $3 AND m.kind = 'talk' AND m.mail_at IS NOT NULL)`,
			sdk.NewID(), tenant, one.Recipient); err != nil {
			return err
		}
	}

	return nil
}

// invite leaves the e-mail with the link of somebody, and a notice in the bell of the portal for who also enters there and sees
// the document. tx is of the system.
func (s *Store) invite(ctx context.Context, tx *sql.Tx, tenant, recipient, message string) error {
	if err := queue(ctx, tx, tenant, recipient, mailInvite, message, "", ""); err != nil {
		return err
	}
	l, err := s.find(ctx, tx, tenant, `r.id = $2::uuid`, recipient)
	if err != nil || !l.converses() {
		return err
	}
	h, err := s.holder(ctx, tx, tenant, l.sending.author, l.key, l.record)
	if err != nil || !h.view.Shown {
		return ignore(err)
	}
	all, err := portal.Listeners(ctx, tx, tenant, h.view.Client)
	if err != nil {
		return err
	}
	to := []string{}
	for _, one := range all {
		if one.Sees(h.res.Portal.Area) && strings.EqualFold(one.Email, l.email) {
			to = append(to, one.ID)
		}
	}
	if len(to) == 0 {
		return nil
	}

	return rls.AsSystem(ctx, tx, func() error {
		return portal.Tell(ctx, tx, tenant, portal.Heard{
			Client: h.view.Client, Kind: portal.Document, Event: portal.EventSigns, Key: h.res.ListKey(), Record: h.id, To: to, Area: h.res.Portal.Area, Quiet: true,
		})
	})
}
