package clients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/entity"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// ErrInUse is why a client stays when an import is taken back.
var ErrInUse = &sdk.Refusal{Key: "core.import.client_in_use"}

// Undo deletes clients that someone has just created, which nobody does otherwise: a client leaves by
// being archived. One that somebody changed since, or that anything belongs to, stays. The caller checks
// CanEditClients, and that p created them.
func Undo(ctx context.Context, tx *sql.Tx, p *auth.Principal, ids []string, ip string) ([]sdk.Left, error) {
	return undo(ctx, tx, p, ClientTags, "core.clients.undone", ids, ip)
}

// UndoContacts is [Undo] for contacts.
func UndoContacts(ctx context.Context, tx *sql.Tx, p *auth.Principal, ids []string, ip string) ([]sdk.Left, error) {
	return undo(ctx, tx, p, ContactTags, "core.contacts.undone", ids, ip)
}

func undo(ctx context.Context, tx *sql.Tx, p *auth.Principal, key, action string, ids []string, ip string) (left []sdk.Left, err error) {
	for _, id := range ids {
		var name string
		var changed, used bool
		// The person may no longer see the client that they created, and still learns that it stays.
		if err := rls.WithWholeScope(ctx, tx, func() error {
			return tx.QueryRowContext(ctx, `
				SELECT p.display_name,
					p.updated_at > p.created_at OR EXISTS (SELECT 1 FROM core.audit_logs a
						WHERE a.tenant_id = p.tenant_id AND a.occurred_at > p.created_at AND a.entity_id = p.id),
					EXISTS (SELECT 1 FROM core.party_relationships r WHERE r.tenant_id = p.tenant_id
						AND (r.target_party_id = p.id OR r.source_party_id = p.id AND r.created_at > p.created_at))
				FROM core.parties p WHERE p.tenant_id = $1 AND p.id = $2 AND p.deleted_at IS NULL FOR UPDATE`, p.TenantID, id).Scan(&name, &changed, &used)
		}); errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("clients: undo: %w", err)
		}
		talked, err := entity.Kept(ctx, tx, p.TenantID, key, id)
		if err != nil {
			return nil, err
		}
		noted, err := hasNotes(ctx, tx, p, id)
		if err != nil {
			return nil, err
		}
		if changed = changed || noted || len(talked) > 0; changed || used {
			why := sdk.ErrChangedSince
			if !changed {
				why = ErrInUse
			}
			left = append(left, sdk.Left{ID: id, Title: name, Why: why})
			continue
		}

		gone, err := drop(ctx, tx, p, id)
		if err != nil {
			return nil, err
		}
		if !gone {
			left = append(left, sdk.Left{ID: id, Title: name, Why: ErrInUse})
			continue
		}
		if key == ClientTags {
			if err := publish(ctx, tx, p, id, sdk.TopicDeleted, nil); err != nil {
				return nil, err
			}
		}
		if err := errors.Join(entity.Forget(ctx, tx, p.TenantID, key, id), entity.Forget(ctx, tx, p.TenantID, BrandKey, id)); err != nil {
			return nil, err
		}
		if err := auth.Audit(ctx, tx, p.TenantID, p.UserID, action, "party", id, ip); err != nil {
			return nil, err
		}
	}

	return left, nil
}

// drop deletes a party, unless a record of a module belongs to it, such as a project.
func drop(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) (gone bool, err error) {
	if _, err := tx.ExecContext(ctx, `SAVEPOINT undo_client`); err != nil {
		return false, err
	}
	err = rls.AsSystem(ctx, tx, func() error {
		_, err := tx.ExecContext(ctx, `DELETE FROM core.parties WHERE tenant_id = $1 AND id = $2`, p.TenantID, id)
		var state interface{ SQLState() string }
		if errors.As(err, &state) && state.SQLState() == "23503" { // foreign_key_violation
			_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT undo_client`)

			return err
		}
		gone = err == nil

		return err
	})
	if err != nil {
		return false, fmt.Errorf("clients: undo: %w", err)
	}
	_, err = tx.ExecContext(ctx, `RELEASE SAVEPOINT undo_client`)

	return gone, err
}
