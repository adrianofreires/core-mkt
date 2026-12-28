package clients

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Colleague is someone of the team who may work with a client.
type Colleague struct {
	MembershipID string
	Name         string
	Email        string
	// DataScope says what the assignment changes: whoever sees every client already sees this one,
	// and whoever sees only their own does not start to see it.
	DataScope auth.DataScope
	Assigned  bool
}

// Colleagues lists the active team and who works with a client. The caller checks CanAssignClients.
func (s *Store) Colleagues(ctx context.Context, p *auth.Principal, clientID string) ([]Colleague, error) {
	var team []Colleague
	err := s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) (err error) {
		team, err = colleagues(ctx, tx, p, clientID, "")

		return err
	})

	return team, err
}

// Assign makes exactly these people of the active team work with a client. Whoever is suspended keeps
// their clients. It ignores IDs that are not of the active team. The caller checks CanAssignClients.
func (s *Store) Assign(ctx context.Context, p *auth.Principal, clientID string, membershipIDs []string, ip string) error {
	err := s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		return Assign(ctx, tx, p, clientID, func(id string, _ bool) bool { return slices.Contains(membershipIDs, id) }, ip)
	})
	if errors.Is(err, sdk.ErrUnchanged) {
		return nil
	}

	return err
}

// Assign asks wanted, for each person of the active team, whether they work with a client from now on,
// given whether they do now. It answers sdk.ErrUnchanged when nobody changes.
func Assign(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID string, wanted func(membershipID string, assigned bool) bool, ip string) error {
	if _, err := lock(ctx, tx, p, clientID); err != nil {
		return err
	}
	// Whoever is being removed from the team at this moment must not get the client back.
	team, err := colleagues(ctx, tx, p, clientID, " FOR SHARE OF m")
	if err != nil {
		return err
	}
	added, removed := []string{}, []string{}
	for _, colleague := range team {
		switch wants := wanted(colleague.MembershipID, colleague.Assigned); {
		case wants && !colleague.Assigned:
			added = append(added, colleague.MembershipID)
		case !wants && colleague.Assigned:
			removed = append(removed, colleague.MembershipID)
		}
	}
	if len(added)+len(removed) == 0 {
		return sdk.ErrUnchanged
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.party_assignments (tenant_id, party_id, membership_id, created_by)
		SELECT $1, $2, UNNEST($3::uuid[]), $4`, p.TenantID, clientID, added, p.UserID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM core.party_assignments WHERE tenant_id = $1 AND party_id = $2 AND membership_id = ANY($3::uuid[])`,
		p.TenantID, clientID, removed); err != nil {
		return err
	}

	return auth.AuditChange(ctx, tx, p, "core.clients.assigned", "party", clientID, ip, map[string]any{
		"added_membership_ids": added, "removed_membership_ids": removed,
	})
}

func colleagues(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID, lock string) ([]Colleague, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT m.id::text, u.full_name, u.email, m.data_scope, EXISTS (
			SELECT 1 FROM core.party_assignments pa
			WHERE pa.tenant_id = m.tenant_id AND pa.membership_id = m.id AND pa.party_id = $2)
		FROM core.memberships m JOIN core.users u ON u.id = m.user_id
		WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL
		ORDER BY LOWER(u.full_name), m.id`+lock, p.TenantID, clientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var team []Colleague
	for rows.Next() {
		var c Colleague
		if err := rows.Scan(&c.MembershipID, &c.Name, &c.Email, &c.DataScope, &c.Assigned); err != nil {
			return nil, err
		}
		team = append(team, c)
	}

	return team, rows.Err()
}

// Workers returns the names of who works with a client, for anyone who sees it. The policies show whoever does not see
// every client only their own assignment.
func (s *Store) Workers(ctx context.Context, p *auth.Principal, clientID string) (names []string, err error) {
	err = s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := new(Client).find(ctx, tx, p, clientID); err != nil {
			return err
		}

		return rls.AsSystem(ctx, tx, func() error {
			rows, err := tx.QueryContext(ctx, `
				SELECT u.full_name FROM core.party_assignments a
				JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.id = a.membership_id
				JOIN core.users u ON u.id = m.user_id
				WHERE a.tenant_id = $1 AND a.party_id = $2 AND m.status = 'active' AND m.deleted_at IS NULL
				ORDER BY LOWER(u.full_name), m.id`, p.TenantID, clientID)
			names, err = sdk.Collect(rows, err, func(row sdk.Scanner, name *string) error { return row.Scan(name) })

			return err
		})
	})

	return names, err
}
