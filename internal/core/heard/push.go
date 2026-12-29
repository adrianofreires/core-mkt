package heard

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Unseen returns which of these notices a contact has not read, and still have something to say to them, with what they
// may see now (EM-98).
func (s *Store) Unseen(ctx context.Context, tenant, member string, ids []string) (left []string, err error) {
	var found []notice
	var client string
	var l *portal.Listener
	if err := s.system(ctx, tenant, func(ctx context.Context, tx *sql.Tx) error {
		var contact string
		err := tx.QueryRowContext(ctx, `SELECT party_id::text, contact_id::text FROM core.portal_accesses WHERE tenant_id = $1 AND membership_id = $2`, tenant, member).Scan(&client, &contact)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT `+columns+` FROM core.contact_notices
			WHERE tenant_id = $1 AND contact_id = $2 AND party_id = $3 AND id = ANY($4::uuid[]) AND read_at IS NULL ORDER BY happened_at, id`, tenant, contact, client, ids)
		if found, err = sdk.Collect(rows, err, scan); err != nil {
			return err
		}
		all, err := portal.Listeners(ctx, tx, tenant, client, contact)
		if len(all) == 1 {
			l = all[0]
		}

		return err
	}); err != nil {
		return nil, err
	}
	if l == nil || l.Membership != member || !s.Door.Lets(l.Email) {
		return nil, nil
	}
	found = slices.DeleteFunc(found, func(n notice) bool { return !slices.Contains(l.Kinds(), portal.Kind(n.Kind)) })
	if len(found) == 0 {
		return nil, nil
	}
	who := modules.Who{Principal: principalOf(tenant, client, l, l.Email), Locale: l.Locale}
	err = s.Reg.AsContact(ctx, s.DB, who, true, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := s.resolve(ctx, tx, who, found)
		for _, row := range rows {
			if row.Says != saysAnswered && row.Says != saysGiven {
				left = append(left, row.ID)
			}
		}

		return err
	})

	return left, err
}

// ClientOf returns the client of a notice that is of p, but of another client whose portal they also enter, or empty.
func (s *Store) ClientOf(ctx context.Context, p *auth.Principal, id string) (client string, err error) {
	if p.IsPreview || p.ActorType != sdk.ActorClientUser || !sdk.IsID(id) {
		return "", nil
	}
	err = s.system(ctx, p.TenantID, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT n.party_id::text FROM core.contact_notices n
			JOIN core.portal_accesses a ON a.tenant_id = n.tenant_id AND a.party_id = n.party_id AND a.contact_id = n.contact_id
			JOIN core.memberships m ON m.tenant_id = a.tenant_id AND m.id = a.membership_id
			WHERE n.tenant_id = $1 AND n.id = $2 AND m.user_id = $3 AND n.party_id <> $4`, p.TenantID, id, p.UserID, p.PartyID).Scan(&client)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return err
	})

	return client, err
}
