package files

import (
	"context"
	"database/sql"
	"errors"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/storage"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Tray is where a file waits while the person fills a form whose record does not exist yet, or a version that they have not
// saved. It is theirs alone: the record is their membership. What stays there goes after one day.
const Tray = "core.tray"

func (s *Store) inTray(ctx context.Context, tx *sql.Tx, who modules.Who, id string, fn func() error) error {
	if id != who.Principal.MembershipID {
		return sdk.ErrNotFound
	}

	return rls.AsSystem(ctx, tx, fn)
}

// Take moves files from the tray of the person to a record, and returns the names of all of them. Those that are of the
// record already stay. tx is of the system.
func Take(ctx context.Context, tx *sql.Tx, who modules.Who, key, record string, ids []string) (map[string]string, error) {
	names := map[string]string{}
	if len(ids) == 0 {
		return names, nil
	}
	type named struct{ id, name string }
	rows, err := tx.QueryContext(ctx, `
		UPDATE core.attachments SET record_key = $2, record_id = $3, purge_at = NULL
		WHERE tenant_id = $1 AND id = ANY($4::uuid[]) AND deleted_at IS NULL AND kind = 'file' AND state IN ('checking', 'ready')
			AND (record_key = $2 AND record_id = $3 OR record_key = $5 AND record_id = $6)
		RETURNING id::text, name`, who.Principal.TenantID, key, record, ids, Tray, who.Principal.MembershipID)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, n *named) error { return row.Scan(&n.id, &n.name) })
	if err != nil {
		return nil, err
	}
	for _, one := range found {
		names[one.id] = one.name
	}
	for _, id := range ids {
		if _, ok := names[id]; !ok {
			return nil, &Refused{Key: "core.files.gone"}
		}
	}

	return names, nil
}

// Copy puts a file that the person sees in their tray, for another record. The antivirus reads the copy as any other file.
func (s *Store) Copy(ctx context.Context, who modules.Who, id string) (*File, error) {
	var f *File
	if err := s.as(ctx, who, true, func(ctx context.Context, tx *sql.Tx) (err error) {
		if f, err = s.find(ctx, tx, who, id, false, ""); err != nil {
			return err
		}
		if err := s.sees(who)(ctx, tx, f); err != nil {
			return err
		}
		if f.State != "ready" || f.Kind == "link" || s.Disk.Files == nil {
			return sdk.ErrNotFound
		}
		found := []File{*f}
		err = rls.AsSystem(ctx, tx, func() error { return s.finish(ctx, tx, who, found) })
		*f = found[0]

		return err
	}); err != nil {
		return nil, err
	}
	sending, err := s.Start(ctx, who, Tray, who.Principal.MembershipID, f.Name, f.Size)
	if err != nil {
		return nil, err
	}
	tenant := who.Principal.TenantID
	if err := s.Disk.Files.Copy(ctx, s.address(kept, tenant, id), s.address(incoming, tenant, sending.ID)); errors.Is(err, storage.ErrMissing) {
		return nil, sdk.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	f.ID, f.State, f.Shows = sending.ID, "checking", false

	return f, s.Sent(ctx, who, sending.ID)
}
