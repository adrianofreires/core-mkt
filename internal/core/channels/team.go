package channels

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/entity"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the team does with the channels of a client.

// Store is the channels of the clients inside a transaction of somebody of the team.
type Store struct {
	tx  sdk.Tx
	raw *sql.Tx
	who modules.Who
	res *modules.Resource
}

// In returns the channels for a transaction of [modules.Registry].
func In(tx sdk.Tx, reg *modules.Registry) *Store {
	raw, who := modules.Core(tx)

	return &Store{tx, raw, who, reg.Core(Kind)}
}

// of returns sdk.ErrNotFound for a client that the person does not see.
func (s *Store) of(ctx context.Context, client string) (book, error) {
	b := book{tx: s.raw, who: s.who, client: client}
	if !sdk.IsID(client) {
		return b, sdk.ErrNotFound
	}
	var sees bool
	err := s.raw.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM core.parties p JOIN core.party_roles r ON r.tenant_id = p.tenant_id AND r.party_id = p.id AND r.role_type = 'client'
			WHERE p.tenant_id = $1 AND p.id = $2 AND p.deleted_at IS NULL)`, b.tenant(), client).Scan(&sees)
	if err == nil && !sees {
		err = sdk.ErrNotFound
	}

	return b, err
}

// List returns the channels of a client, and whether its contacts may write them.
func (s *Store) List(ctx context.Context, client string) (all []Channel, fills bool, err error) {
	b, err := s.of(ctx, client)
	if err != nil {
		return nil, false, err
	}
	if fills, err = b.fills(ctx); err != nil {
		return nil, false, err
	}
	if all, err = b.list(ctx); err != nil {
		return nil, false, err
	}
	for i := range all {
		values, _, err := modules.CustomValues(ctx, s.tx, s.res, all[i].ID)
		if err != nil {
			return nil, false, err
		}
		for _, one := range values {
			if one.Cell.Label != "core.fields.no_value" {
				all[i].Custom = append(all[i].Custom, one)
			}
		}
	}

	return all, fills, nil
}

// Count is how many a client has.
func (s *Store) Count(ctx context.Context, client string) (int, error) {
	b, err := s.of(ctx, client)
	if err != nil {
		return 0, err
	}
	all, err := b.list(ctx)

	return len(all), err
}

// Save creates a channel, without an ID, or changes one. It returns what is wrong with the form instead, if anything. The caller
// checks CanEditClients.
func (s *Store) Save(ctx context.Context, client, id string, params Params) (string, []modules.Invalid, error) {
	b, err := s.of(ctx, client)
	if err != nil {
		return "", nil, err
	}

	return b.save(ctx, id, params)
}

// Delete erases a channel. The caller checks CanEditClients.
func (s *Store) Delete(ctx context.Context, client, id string) error {
	b, err := s.of(ctx, client)
	if err != nil {
		return err
	}
	if !sdk.IsID(id) {
		return sdk.ErrNotFound
	}
	before, err := b.hold(ctx, id)
	if err != nil {
		return err
	}

	return b.remove(ctx, before)
}

// Show puts a channel in the portal, or takes it back. The caller checks CanEditClients.
func (s *Store) Show(ctx context.Context, client, id string, on bool) error {
	b, err := s.of(ctx, client)
	if err != nil {
		return err
	}
	if !sdk.IsID(id) {
		return sdk.ErrNotFound
	}
	before, err := b.hold(ctx, id)
	if err != nil || before.InPortal == on {
		return err
	}
	if err := b.system(ctx, func() error {
		_, err := b.tx.ExecContext(ctx, `UPDATE core.client_channels SET in_portal = $3, revision = revision + 1, updated_at = NOW() WHERE tenant_id = $1 AND id = $2`, b.tenant(), id, on)

		return err
	}); err != nil {
		return fmt.Errorf("channels: show: %w", err)
	}

	return b.crossed(ctx, before.InPortal, on)
}

// Let says whether the contacts of a client may write its channels. The caller checks CanEditClients.
func (s *Store) Let(ctx context.Context, client string, on bool) error {
	b, err := s.of(ctx, client)
	if err != nil {
		return err
	}
	if was, err := b.fills(ctx); err != nil || was == on {
		return err
	}
	// As the person, because the system never changes a client.
	if _, err := b.tx.ExecContext(ctx, `UPDATE core.parties SET fills_channels = $3 WHERE tenant_id = $1 AND id = $2`, b.tenant(), client, on); err != nil {
		return fmt.Errorf("channels: let the client write: %w", err)
	}
	action := "core.channels.closed"
	if on {
		action = "core.channels.opened"
	}

	return b.did(ctx, action)
}

// record keeps what a channel was and is now in the history of the client, unless it is the same.
func (b book) record(ctx context.Context, from, to string) error {
	if from != to {
		if err := b.system(ctx, func() error {
			return clients.RecordChannel(ctx, b.tx, b.who.Principal, b.client, from, to, b.who.IP)
		}); err != nil {
			return err
		}
	}

	return live.Tell(ctx, b.tx, b.tenant(), modules.CoreID)
}

// crossed tells the history that the team showed a channel to the client, or took it back.
func (b book) crossed(ctx context.Context, was, is bool) error {
	switch {
	case b.outward || was == is:
		return nil
	case is:
		return b.did(ctx, "core.channels.shown")
	}

	return b.did(ctx, "core.channels.hidden")
}

func (b book) did(ctx context.Context, action string) error {
	if err := auth.AuditBy(ctx, b.tx, b.who.Principal, action, "party", b.client, b.who.IP); err != nil {
		return err
	}

	return live.Tell(ctx, b.tx, b.tenant(), modules.CoreID)
}

func (b book) forget(ctx context.Context, id string) error {
	return entity.Forget(ctx, b.tx, b.tenant(), modules.CoreID+"."+Kind, id)
}
