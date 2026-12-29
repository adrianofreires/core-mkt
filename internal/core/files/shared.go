package files

import (
	"context"
	"database/sql"
	"errors"
	"io"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/storage"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file is for what the Core itself keeps with files, such as the brand of a client (EM-87).

// maxPicture is the size of the largest SVG that a page shows.
const maxPicture = 2 << 20

// Names returns the names of the files of a record that arrived, by ID. tx is of the system.
func Names(ctx context.Context, tx *sql.Tx, tenant, key, record string) (map[string]string, error) {
	type named struct{ id, name string }
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, name FROM core.attachments
		WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND kind = 'file' AND state IN ('checking', 'ready') AND deleted_at IS NULL`, tenant, key, record)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, n *named) error { return row.Scan(&n.id, &n.name) })
	found := map[string]string{}
	for _, one := range all {
		found[one.id] = one.name
	}

	return found, err
}

// Swap deletes the files of a record that nothing uses anymore, as [Store.Delete] does, and brings back those that
// something uses again. What nothing uses one day after somebody sent it goes too: they closed the form. tx is of the
// system.
func Swap(ctx context.Context, tx *sql.Tx, who modules.Who, key, record string, gone, used []string) error {
	gone, used = append([]string{}, gone...), append([]string{}, used...)
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.attachments SET deleted_at = NOW(), deleted_by = $5, purge_at = NOW() + make_interval(secs => $6)
		WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND deleted_at IS NULL
			AND (id = ANY($4::uuid[]) OR created_at < NOW() - INTERVAL '1 day' AND NOT id = ANY($7::uuid[]))`,
		who.Principal.TenantID, key, record, gone, who.Principal.MembershipID, Trash.Seconds(), used); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE core.attachments SET deleted_at = NULL, deleted_by = NULL, purge_at = NULL
		WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND id = ANY($4::uuid[]) AND deleted_at IS NOT NULL AND purge_at > NOW()`,
		who.Principal.TenantID, key, record, used)

	return err
}

// Shared is [Store.Of] for a record that the caller has already checked, in another way, that the person may see. They only
// read its files there.
func (s *Store) Shared(ctx context.Context, who modules.Who, key, id string) (*Folder, error) {
	return s.folder(ctx, who, key, id, func(context.Context, *sql.Tx, *modules.Resource) (sight, error) {
		return sight{key: {id: sdk.Brief{}}}, nil
	}, true)
}

// OpenShared is [Store.Open] for a file of such a record.
func (s *Store) OpenShared(ctx context.Context, who modules.Who, key, record, id string, save bool) (string, error) {
	return s.open(ctx, who, id, save, of(key, record))
}

type permit func(ctx context.Context, tx *sql.Tx, f *File) error

func of(key, record string) permit {
	return func(_ context.Context, _ *sql.Tx, f *File) error {
		if f.key != key || f.record != record {
			return sdk.ErrNotFound
		}

		return nil
	}
}

// Picture returns an SVG of a record that the caller has checked. An SVG may have scripts, so the answer needs a policy
// that stops them, and the storage never serves one as a page.
func (s *Store) Picture(ctx context.Context, who modules.Who, key, record, id string) (picture []byte, err error) {
	if err := s.as(ctx, who, true, func(ctx context.Context, tx *sql.Tx) error {
		f, err := s.find(ctx, tx, who, id, false, "")
		if err != nil {
			return err
		}
		if err := of(key, record)(ctx, tx, f); err != nil {
			return err
		}
		if f.State != "ready" || extension(f.Name) != "svg" || f.Size > maxPicture || s.Disk.Files == nil {
			return sdk.ErrNotFound
		}

		return nil
	}); err != nil {
		return nil, err
	}
	file, _, err := s.Disk.Files.Open(ctx, s.address(kept, who.Principal.TenantID, id))
	if errors.Is(err, storage.ErrMissing) {
		return nil, sdk.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	return io.ReadAll(io.LimitReader(file, maxPicture))
}
