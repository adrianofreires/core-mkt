package accesses

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Deed is what someone did with an access.
type Deed string

// What the record tells.
const (
	Stored          Deed = "stored"
	Changed         Deed = "changed"
	PasswordChanged Deed = "password_changed"
	AudienceChanged Deed = "audience_changed"
	Seen            Deed = "seen"
	Copied          Deed = "copied"
	Deleted         Deed = "deleted"

	// Those of the portal (EM-94). The client also stores an access, and changes its password.
	Asked       Deed = "asked"
	AskCanceled Deed = "ask_canceled"
	PutOut      Deed = "shown"
	TakenBack   Deed = "hidden"
	Invited     Deed = "invited"
	Erased      Deed = "erased"
	Uninvited   Deed = "uninvited"
)

// Shown is how many lines of the record a page has.
const Shown = 50

// Line is something that someone did. The record never says what a password was.
type Line struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	Person     string    `json:"person"`
	Deed       Deed      `json:"deed"`
	Access     string    `json:"access"`
	Client     string    `json:"client"`
	ClientName string    `json:"clientName"`
	// Gone says that the person is no longer on the team.
	Gone bool `json:"gone"`
	// OfClient says that a contact of the client did it, in the portal.
	OfClient bool `json:"ofClient"`
}

// Filter narrows the record. What is empty narrows nothing.
type Filter struct {
	Client string
	Access string
	User   string
	// After is the last line of the page before.
	After string
	Deeds []Deed
	// Limit is how many lines come, at most.
	Limit int
}

// Choice is a person or a client that the record has.
type Choice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Store) record(ctx context.Context, client, id, name string, onlySome bool, deed Deed) error {
	return write(ctx, s.raw, s.p().TenantID, entry{client, id, name, onlySome, deed, "agency_member", s.p().UserID, s.who.IP})
}

type entry struct {
	client, id, name string
	onlySome         bool
	deed             Deed
	// actor and user are who did it. The system deletes what nobody answered, without one.
	actor, user, ip string
}

// write adds a line to the record, which nobody changes. tx is of anyone in the agency.
func write(ctx context.Context, tx *sql.Tx, tenant string, e entry) error {
	err := rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.client_access_log (id, tenant_id, party_id, access_id, access_name, deed, only_some, actor_type, user_id, ip_address)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, '')::uuid, NULLIF($10, '')::inet)`,
			sdk.NewID(), tenant, e.client, e.id, e.name, e.deed, e.onlySome, e.actor, e.user, e.ip)

		return err
	})
	if err != nil {
		return fmt.Errorf("accesses: record: %w", err)
	}

	return nil
}

// readable is the rule about a line l: of an access that the person sees, or that nobody sees any more, unless it was
// only for some people when it went away.
const readable = `l.tenant_id = $1 AND l.party_id = ANY($4::uuid[]) AND ($3
	OR EXISTS (SELECT 1 FROM core.client_accesses a WHERE a.tenant_id = l.tenant_id AND a.id = l.access_id AND ` + mayReach + `)
	OR EXISTS (SELECT 1 FROM core.client_access_log d WHERE d.tenant_id = l.tenant_id AND d.access_id = l.access_id AND d.deed = 'deleted' AND NOT d.only_some))`

// Record returns the newest lines, and says whether there are others after them. The caller checks CanKeepAccesses,
// except for the deeds that the history of a client tells.
func (s *Store) Record(ctx context.Context, f Filter) (lines []Line, more bool, err error) {
	for _, id := range []string{f.Access, f.User, f.After} {
		if id != "" && !sdk.IsID(id) {
			return nil, false, sdk.ErrNotFound
		}
	}
	clients, owner, err := s.inSight(ctx, f.Client)
	if err != nil {
		return nil, false, err
	}
	deeds := []string{}
	for _, deed := range f.Deeds {
		deeds = append(deeds, string(deed))
	}
	err = s.asSystem(ctx, func() error {
		rows, err := s.raw.QueryContext(ctx, `
			SELECT l.id::text, l.created_at, COALESCE(u.full_name, ''), l.deed, l.access_name, l.party_id::text, c.display_name,
				l.actor_type = 'agency_member' AND NOT EXISTS (SELECT 1 FROM core.memberships m
					WHERE m.tenant_id = l.tenant_id AND m.user_id = l.user_id AND m.status = 'active' AND m.deleted_at IS NULL),
				l.actor_type = 'client_user'
			FROM core.client_access_log l JOIN core.parties c ON c.tenant_id = l.tenant_id AND c.id = l.party_id
			LEFT JOIN core.users u ON u.id = l.user_id
			WHERE `+readable+` AND ($5 = '' OR l.access_id::text = $5) AND ($6 = '' OR l.user_id::text = $6) AND ($7 = '' OR l.id < NULLIF($7, '')::uuid)
				AND (CARDINALITY($8::text[]) = 0 OR l.deed = ANY($8::text[]))
			ORDER BY l.id DESC LIMIT $9`, s.p().TenantID, s.p().MembershipID, owner, clients, f.Access, f.User, f.After, deeds, f.Limit+1)
		lines, err = sdk.Collect(rows, err, func(row sdk.Scanner, l *Line) error {
			return row.Scan(&l.ID, &l.At, &l.Person, &l.Deed, &l.Access, &l.Client, &l.ClientName, &l.Gone, &l.OfClient)
		})

		return err
	})
	if err != nil {
		return nil, false, fmt.Errorf("accesses: read the record: %w", err)
	}
	if more = len(lines) > f.Limit; more {
		lines = lines[:f.Limit]
	}

	return append([]Line{}, lines...), more, nil
}

// Choices are the people and the clients that the record has.
func (s *Store) Choices(ctx context.Context) (people, of []Choice, err error) {
	clients, owner, err := s.inSight(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	collect := func(query string) (all []Choice, err error) {
		rows, err := s.raw.QueryContext(ctx, query, s.p().TenantID, s.p().MembershipID, owner, clients)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, c *Choice) error { return row.Scan(&c.ID, &c.Name) })

		return append([]Choice{}, all...), err
	}
	err = s.asSystem(ctx, func() (err error) {
		if people, err = collect(`SELECT u.id::text, u.full_name FROM core.users u
			WHERE u.id IN (SELECT l.user_id FROM core.client_access_log l WHERE ` + readable + `) ORDER BY LOWER(u.full_name), u.id`); err != nil {
			return err
		}
		of, err = collect(`SELECT c.id::text, c.display_name FROM core.parties c
			WHERE c.tenant_id = $1 AND c.id IN (SELECT l.party_id FROM core.client_access_log l WHERE ` + readable + `) ORDER BY LOWER(c.display_name), c.id`)

		return err
	})

	return people, of, err
}

// Known is a password of a client that someone knows.
type Known struct {
	Access     string    `json:"access"`
	Name       string    `json:"name"`
	Client     string    `json:"client"`
	ClientName string    `json:"clientName"`
	Since      time.Time `json:"since"`
	// People are the names of who knows it and may no longer see it.
	People []string `json:"people"`
}

// Exposed lists the passwords, of every client that the person sees, that someone who may no longer see them knows. The
// caller checks CanKeepAccesses.
func (s *Store) Exposed(ctx context.Context) ([]Known, error) { return s.known(ctx, "", true) }

// KnownBy lists the passwords of now that a membership knows, of those that the person sees, and counts all of them.
// With lost, only those that the membership may no longer see count. The caller checks CanManageTeam: the count tells
// whoever takes someone off the team that there is something to change, also when they may not see what.
func (s *Store) KnownBy(ctx context.Context, membership string, gone bool) (seen []Known, count int, err error) {
	var user string
	filter := ""
	if gone {
		filter = " AND " + lost
	}
	err = s.asSystem(ctx, func() error {
		if err := s.raw.QueryRowContext(ctx, `SELECT user_id::text FROM core.memberships WHERE tenant_id = $1 AND id::text = $2`, s.p().TenantID, membership).Scan(&user); err != nil {
			return err
		}

		return s.raw.QueryRowContext(ctx, `
			SELECT count(*) FROM (`+knows+`) k JOIN core.client_accesses a ON a.tenant_id = $1 AND a.id = k.access_id WHERE k.user_id::text = $2`+filter,
			s.p().TenantID, user).Scan(&count)
	})
	if err != nil || count == 0 || !s.p().CanSeeAccesses() {
		return []Known{}, count, err
	}
	seen, err = s.known(ctx, user, gone)

	return seen, count, err
}

func (s *Store) known(ctx context.Context, user string, gone bool) (all []Known, err error) {
	clients, owner, err := s.inSight(ctx, "")
	if err != nil {
		return nil, err
	}
	filter := ""
	if gone {
		filter = " AND " + lost
	}
	type line struct {
		Known
		person string
	}
	var lines []line
	err = s.asSystem(ctx, func() error {
		rows, err := s.raw.QueryContext(ctx, `
			SELECT a.id::text, a.name, a.party_id::text, c.display_name, a.password_since, COALESCE(u.full_name, '')
			FROM (`+knows+`) k JOIN core.client_accesses a ON a.tenant_id = $1 AND a.id = k.access_id
			JOIN core.parties c ON c.tenant_id = a.tenant_id AND c.id = a.party_id LEFT JOIN core.users u ON u.id = k.user_id
			WHERE a.party_id = ANY($4::uuid[]) AND ($5 = '' OR k.user_id::text = $5) AND `+mayReach+filter+`
			ORDER BY LOWER(c.display_name), LOWER(a.name), a.id, LOWER(u.full_name)`, s.p().TenantID, s.p().MembershipID, owner, clients, user)
		lines, err = sdk.Collect(rows, err, func(row sdk.Scanner, l *line) error {
			return row.Scan(&l.Access, &l.Name, &l.Client, &l.ClientName, &l.Since, &l.person)
		})

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("accesses: who knows a password: %w", err)
	}
	all = []Known{}
	for _, l := range lines {
		if last := len(all) - 1; last < 0 || all[last].Access != l.Access {
			all = append(all, l.Known)
		}
		last := &all[len(all)-1]
		last.People = append(last.People, l.person)
	}

	return all, nil
}
