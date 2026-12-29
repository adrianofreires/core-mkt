// Package announcements has what the agency announces to its team and to the contacts of its clients (EM-95).
//
// The policies show the tables to nobody. Whoever reads gets only what is for them: every query for a person has the
// rule of [forThem], with who they are now and never with what the browser sent. Whoever takes care of the
// announcements goes through [Desk]. A contact never learns who wrote one, nor whom else it is for.
package announcements

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The pages.
const (
	Path       = "/app/announcements"
	PortalPath = portal.Path + "/announcements"
)

const (
	// Kind is the kind of record, for its custom fields.
	Kind = "announcement"
	// MaxTitle is how many characters a title may have.
	MaxTitle = 120
	// UsualDays is how long one lasts when nobody chose.
	UsualDays = 7
	// most is how many a person reads at once, and mostOver how many of those that ended the page of the agency has.
	most     = 100
	mostOver = 100
	// undoFor is how long somebody may bring back what they ended.
	undoFor = time.Hour
)

// Resource gives the announcements their custom fields, which only those who take care of them see.
func Resource() *modules.Resource {
	return &modules.Resource{
		Module: modules.CoreID, Registers: true, Unlisted: true,
		Allow: (*auth.Principal).CanManageAnnouncements,
		Resource: sdk.Resource{
			Kind: Kind, Path: "announcements", Icon: sdk.IconShare, Read: auth.PermissionAnnouncements, Write: auth.PermissionAnnouncements,
			// Only so that no custom field takes the name of one of these.
			Form: func(context.Context, sdk.Tx, sdk.Target) (fields []sdk.Field, err error) {
				for _, name := range []string{"title", "text"} {
					fields = append(fields, sdk.Field{Name: name, Label: "core.announcements." + name})
				}

				return fields, nil
			},
		},
	}
}

// Store reads and writes the announcements.
type Store struct {
	DB   *sql.DB
	Reg  *modules.Registry
	Door portal.Door
}

// Item is an announcement as whoever reads it sees it.
type Item struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	HTML  string `json:"html"`
	// By is who wrote it, or empty for a contact, and for somebody who left.
	By string `json:"by"`
	// At is when it started, and Until its last day, on the clock of the agency, or empty.
	At    string `json:"at"`
	Until string `json:"until"`
	// Loud goes above every page until the person reads it.
	Loud     bool `json:"loud"`
	Confirms bool `json:"confirms"`
	// Read is when the person closed or confirmed it, or empty.
	Read string `json:"read"`
}

// isLive are those that somebody may read now.
const isLive = `NOT a.draft AND a.ended_at IS NULL AND a.starts_at <= NOW() AND (a.ends_at IS NULL OR a.ends_at > NOW())`

// opened reports that the agency shows announcements to its clients.
const opened = `EXISTS (SELECT 1 FROM core.portal_policy_values v
	WHERE v.tenant_id = a.tenant_id AND v.policy_key = '` + portal.PolicyAnnouncements + `' AND v.party_id IS NULL AND v.enabled)`

// forTeam is the rule about somebody of the team, whose membership is m, and forClient that about the contacts of the
// client %s.
const (
	forTeam   = `(a.for_team = 'all' OR a.for_team = 'roles' AND m.role_id = ANY(a.team_roles) OR a.for_team = 'people' AND m.id = ANY(a.team_people))`
	forClient = `(a.for_clients = 'all' OR a.for_clients = 'clients' AND c.id = ANY(a.client_ids)
		OR a.for_clients = 'groups' AND EXISTS (SELECT 1 FROM core.client_group_links g WHERE g.tenant_id = c.tenant_id AND g.party_id = c.id AND g.group_id = ANY(a.client_groups)))
		AND ` + opened
)

// forThem is whom the announcement a is for, now, as a condition about p. Its arguments are $1, the agency, and $2.
func (s *Store) forThem(p *auth.Principal) (rule, id string) {
	switch {
	case p.ActorType == sdk.ActorAgencyMember && !p.IsPreview && sdk.IsID(p.MembershipID):
		return `EXISTS (SELECT 1 FROM core.memberships m WHERE m.tenant_id = $1 AND m.id = $2::uuid AND ` + forTeam + `)`, p.MembershipID
	case p.ActorType == sdk.ActorClientUser && s.Door.Exists() && sdk.IsID(p.PartyID):
		return `EXISTS (SELECT 1 FROM core.parties c WHERE c.tenant_id = $1 AND c.id = $2::uuid AND ` + forClient + `)`, p.PartyID
	}

	return "", ""
}

// Mine returns what there is for a person now: first what stands out and they have not read, and then the newest.
// Whoever previews the portal sees what a contact of that client would, as somebody who has read nothing.
func (s *Store) Mine(ctx context.Context, p *auth.Principal) (all []Item, err error) {
	all = []Item{}
	rule, id := s.forThem(p)
	if rule == "" {
		return all, nil
	}
	reader := p.MembershipID
	if p.IsPreview {
		reader = ""
	}
	err = rls.WithSystemTx(ctx, s.DB, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		zone, err := zoneOf(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT a.id::text, a.title, a.html, COALESCE(u.full_name, ''), a.starts_at, a.ends_at, a.loud OR w.reminded_at IS NOT NULL, a.confirms, w.read_at
			FROM core.announcements a
			LEFT JOIN core.memberships b ON b.tenant_id = a.tenant_id AND b.id = a.author_id AND b.status = 'active' AND b.deleted_at IS NULL
			LEFT JOIN core.users u ON u.id = b.user_id
			LEFT JOIN core.announcement_people w ON w.tenant_id = a.tenant_id AND w.announcement_id = a.id AND w.membership_id = NULLIF($3, '')::uuid
			WHERE a.tenant_id = $1 AND `+isLive+` AND `+rule+`
			ORDER BY ((a.loud OR w.reminded_at IS NOT NULL) AND w.read_at IS NULL) DESC, a.starts_at DESC, a.id LIMIT $4`, p.TenantID, id, reader, most)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *Item) error {
			var from time.Time
			var until, read sql.NullTime
			if err := row.Scan(&one.ID, &one.Title, &one.HTML, &one.By, &from, &until, &one.Loud, &one.Confirms, &read); err != nil {
				return err
			}
			one.HTML, one.At = sdk.Rich(one.HTML), from.UTC().Format(time.RFC3339)
			if until.Valid {
				one.Until = lastDay(until.Time, zone)
			}
			if read.Valid {
				one.Read = read.Time.UTC().Format(time.RFC3339)
			}
			if p.ActorType != sdk.ActorAgencyMember {
				one.By = ""
			}

			return nil
		})
		all = append(all, found...)

		return err
	})

	return all, err
}

// Strip is what every page has above it, or nil: one announcement, and how many more wait.
type Strip struct {
	Item
	More int `json:"more"`
}

// StripOf chooses it among those of a person.
func StripOf(mine []Item) *Strip {
	loud := slices.DeleteFunc(slices.Clone(mine), func(one Item) bool { return !one.Loud || one.Read != "" })
	if len(loud) == 0 {
		return nil
	}

	return &Strip{loud[0], len(loud) - 1}
}

// Mark says that a person read an announcement, or, without read, that they did not. It is sdk.ErrNotFound for one that
// is not for them now. Nobody takes a confirmation back. Somebody who enters the portal for two clients reads it once.
func (s *Store) Mark(ctx context.Context, p *auth.Principal, id string, read bool) error {
	rule, of := s.forThem(p)
	if rule == "" || p.IsPreview || !sdk.IsID(id) || !sdk.IsID(p.MembershipID) {
		return sdk.ErrNotFound
	}

	return rls.WithSystemTx(ctx, s.DB, p.TenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		var confirms bool
		if err := tx.QueryRowContext(ctx, `SELECT a.confirms FROM core.announcements a WHERE a.tenant_id = $1 AND a.id = $3 AND `+isLive+` AND `+rule+` FOR SHARE OF a`,
			p.TenantID, of, id).Scan(&confirms); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return sdk.ErrNotFound
			}

			return err
		}
		if !read {
			if confirms {
				return sdk.ErrNotFound
			}
			_, err := tx.ExecContext(ctx, `
				UPDATE core.announcement_people SET read_at = NULL WHERE tenant_id = $1 AND announcement_id = $2
					AND membership_id IN (SELECT m.id FROM core.memberships m WHERE m.tenant_id = $1 AND m.user_id = $3)`, p.TenantID, id, p.UserID)

			return err
		}
		// An e-mail about it that still waits does not go.
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.announcement_people (tenant_id, announcement_id, membership_id, read_at)
			SELECT $1, $2, m.id, NOW() FROM core.memberships m
			WHERE m.tenant_id = $1 AND m.user_id = $3 AND m.actor_type = $4 AND m.deleted_at IS NULL ORDER BY m.id
			ON CONFLICT (tenant_id, announcement_id, membership_id) DO UPDATE SET read_at = COALESCE(announcement_people.read_at, NOW()), mail_at = NULL`,
			p.TenantID, id, p.UserID, string(p.ActorType))

		return err
	})
}

func zoneOf(ctx context.Context, tx *sql.Tx, tenant string) (*time.Location, error) {
	var name string
	if err := tx.QueryRowContext(ctx, `SELECT default_timezone FROM core.tenants WHERE id = $1`, tenant).Scan(&name); err != nil {
		return nil, err
	}

	return time.LoadLocation(name)
}

// lastDay is the last day that has an announcement. The end is the midnight after it.
func lastDay(end time.Time, zone *time.Location) string {
	return end.In(zone).Add(-time.Second).Format(time.DateOnly)
}
