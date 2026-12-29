package files

import (
	"context"
	"database/sql"
	"errors"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the files that the agency and its clients exchange in the portal (EM-90). A file starts internal, and
// shown_to has the client that somebody showed it to: a record that goes to another client takes no file along.

// hourly is how many files a contact may send in one hour.
const hourly = 30

func (s *Store) views(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, ids []string) (map[string]sdk.PortalView, error) {
	if res == nil || res.Portal == nil || res.Portal.Crowd == nil {
		return nil, nil
	}

	return s.Reg.PortalViewsIn(ctx, tx, who, res, ids...)
}

func (f *File) shownBy(view sdk.PortalView) bool {
	return view.Shown && f.shownTo != "" && f.shownTo == view.Client
}

// Reveal shows a file to the client of its record, or takes it back, and returns its name. What a client sent stays theirs.
func (s *Store) Reveal(ctx context.Context, who modules.Who, id string, shown bool) (name string, err error) {
	err = s.as(ctx, who, false, func(ctx context.Context, tx *sql.Tx) error {
		f, err := s.find(ctx, tx, who, id, false, " FOR UPDATE")
		if err != nil {
			return err
		}
		res := s.Reg.Find(f.key)
		if res == nil || res.Portal == nil || res.Portal.Crowd == nil || !who.Principal.HasPermission(res.Portal.Permission) || f.Client || f.Kind == "link" && shown {
			return sdk.ErrNotFound
		}
		if _, err := notices.Seen(ctx, tx, s.Reg, who, f.key, f.record); err != nil {
			return err
		}
		views, err := s.views(ctx, tx, who, res, []string{f.record})
		if err != nil {
			return err
		}
		view := views[f.record]
		if shown && !view.Shown {
			return &Refused{Key: "core.showing.internal_now"}
		}
		name = f.Name
		deed, client := "hidden", ""
		if shown {
			deed, client = "shown", view.Client
		}
		if err := rls.AsSystem(ctx, tx, func() error {
			_, err := tx.ExecContext(ctx, `UPDATE core.attachments SET shown_to = NULLIF($3, '')::uuid WHERE tenant_id = $1 AND id = $2`, who.Principal.TenantID, id, client)

			return err
		}); err != nil {
			return err
		}
		if err := audit(ctx, tx, who, deed, id, f.key, f.record); err != nil {
			return err
		}
		if shown && f.shownTo != client {
			if err := portal.Tell(ctx, tx, who.Principal.TenantID, portal.Heard{
				Client: client, Kind: portal.News, Event: portal.EventFiles, Key: f.key, Record: f.record, Area: res.Portal.Area, Files: []string{id},
			}); err != nil {
				return err
			}
		}

		return live.Tell(ctx, tx, who.Principal.TenantID, res.Module)
	})

	return name, err
}

// Out returns the files of a record that its client sees, the newest first. The caller has opened the record as the contact,
// in tx.
func (s *Store) Out(ctx context.Context, tx *sql.Tx, who modules.Who, key, record string) (found []File, err error) {
	p := who.Principal
	found = []File{}
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT `+columns+` FROM core.attachments a
			WHERE a.tenant_id = $1 AND a.record_key = $2 AND a.record_id = $3 AND a.shown_to = $4 AND a.deleted_at IS NULL AND a.kind = 'file'
				-- Only who sent a file sees it before the check ends.
				AND (a.state = 'ready' OR a.author_id = $5 AND a.state IN ('checking', 'refused'))
			ORDER BY a.id DESC LIMIT $6`, p.TenantID, key, record, p.PartyID, p.MembershipID, shown)
		all, err := sdk.Collect(rows, err, scan)
		if err != nil {
			return err
		}
		found = append(found, all...)

		return s.finish(ctx, tx, who, found)
	})

	return found, err
}

// LimitsOut says what a contact may send now, or nothing when the server does not take it.
func (s *Store) LimitsOut(ctx context.Context, tx *sql.Tx, who modules.Who) (limit int64, accepts []string, err error) {
	if s.Disk.Files == nil {
		return 0, nil, nil
	}

	return s.Limits(ctx, tx, who)
}

// asContact runs a change of a contact to the files of a record that they see, as the system.
func (s *Store) asContact(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, record string, fn func() error) error {
	if who.Principal.IsPreview || res == nil || res.Portal == nil || res.Portal.Crowd == nil {
		return sdk.ErrNotFound
	}
	if _, err := s.Reg.OpenOut(ctx, tx, who, res, record); err != nil {
		return err
	}
	rules, err := portal.RulesOf(ctx, tx, who.Principal.TenantID)
	if err != nil {
		return err
	}
	if !rules.Uploads {
		return sdk.ErrNotFound
	}

	return rls.AsSystem(ctx, tx, fn)
}

// StartOut is [Store.Start] for a contact, in a record of the portal.
func (s *Store) StartOut(ctx context.Context, who modules.Who, res *modules.Resource, record, name string, size int64) (*Sending, error) {
	name = clean(name)
	p := who.Principal
	sending := &Sending{ID: sdk.NewID()}
	if err := s.Reg.AsContact(ctx, s.DB, who, false, func(ctx context.Context, tx *sql.Tx) error {
		return s.asContact(ctx, tx, who, res, record, func() error {
			if err := s.reserve(ctx, tx, who, sending.ID, res.ListKey(), record, name, size, p.PartyID); err != nil {
				return err
			}
			var count int
			if err := tx.QueryRowContext(ctx, `
				SELECT count(*) FROM core.attachments WHERE tenant_id = $1 AND author_id = $2 AND from_client AND created_at > NOW() - INTERVAL '1 hour'`,
				p.TenantID, p.MembershipID).Scan(&count); err != nil {
				return err
			}
			if count > hourly {
				return &Refused{Key: "core.showing.too_many_files"}
			}

			return nil
		})
	}); err != nil {
		return nil, err
	}
	sending.Upload = s.Disk.Files.Upload(s.address(incoming, p.TenantID, sending.ID), size, uploads)

	return sending, nil
}

// SentOut is [Store.Sent] for a contact.
func (s *Store) SentOut(ctx context.Context, who modules.Who, id string) error {
	return s.arrived(ctx, who, id, func(ctx context.Context, fn func(context.Context, *sql.Tx, *File) error) error {
		return s.Reg.AsContact(ctx, s.DB, who, false, func(ctx context.Context, tx *sql.Tx) error {
			f, err := s.find(ctx, tx, who, id, false, " FOR UPDATE")
			if err != nil {
				return err
			}
			if !f.Client || f.shownTo != who.Principal.PartyID {
				return sdk.ErrNotFound
			}

			return s.asContact(ctx, tx, who, s.Reg.Find(f.key), f.record, func() error { return fn(ctx, tx, f) })
		})
	})
}

// OpenOut returns an address of the storage that saves a file that the client sees. Nothing opens in the page there.
func (s *Store) OpenOut(ctx context.Context, who modules.Who, id string) (address string, err error) {
	if who.Principal.ActorType != sdk.ActorClientUser {
		return "", sdk.ErrNotFound
	}

	return s.open(ctx, who, id, true, func(ctx context.Context, tx *sql.Tx, f *File) error {
		if f.shownTo == "" || f.shownTo != who.Principal.PartyID {
			return sdk.ErrNotFound
		}
		_, err := s.Reg.OpenOut(ctx, tx, who, s.Reg.Find(f.key), f.record)

		return err
	})
}

// tellTeam tells who works on a record that a file of its client is ready. tx is of the system.
func tellTeam(ctx context.Context, tx *sql.Tx, reg *modules.Registry, res *modules.Resource, j job) error {
	var author string
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(author_id::text, '') FROM core.attachments WHERE tenant_id = $1 AND id = $2 AND from_client AND state = 'ready' AND deleted_at IS NULL`, j.tenant, j.id).Scan(&author)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	who := modules.Who{Principal: &auth.Principal{TenantID: j.tenant, MembershipID: author, ActorType: sdk.ActorClientUser}}

	return reg.TellTeam(ctx, tx, who, res, j.record, notices.ClientSent)
}
