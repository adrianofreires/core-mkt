package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/storage"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// lease is how long a worker has for one file. If it dies, another one starts again after that.
	lease = 30 * time.Minute
	// attempts is after how many failures a file that no worker manages to check is refused: about one day of them.
	attempts = 150
)

// job is a file that waits for a worker.
type job struct {
	tenant, id, key, record, name, state string
	size                                 int64
	tries                                int
	thumbnail                            string
}

// Work takes the next step of every file that waits: it checks those that arrived, copies them to the second storage, and
// takes away those whose time ended. More than one worker may do it at the same time.
func Work(ctx context.Context, db *sql.DB, reg *modules.Registry, disk *Disk) error {
	if disk.Files == nil {
		return nil
	}
	var waiting []string
	if err := rls.WithSchedulerTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT a.tenant_id::text FROM core.attachments a JOIN core.tenants t ON t.id = a.tenant_id
			WHERE a.next_at <= NOW() OR a.purge_at <= NOW()`)
		waiting, err = sdk.Collect(rows, err, scanText)

		return err
	}); err != nil {
		return fmt.Errorf("files: find the work: %w", err)
	}
	var failed error
	// One file of each agency at a time, so that a hundred videos of one do not hold back the others.
	for len(waiting) > 0 && ctx.Err() == nil {
		var still []string
		for _, tenant := range waiting {
			more, err := one(ctx, db, reg, disk, tenant)
			failed = errors.Join(failed, err)
			if more {
				still = append(still, tenant)
			}
		}
		waiting = still
	}

	return failed
}

// one does the next piece of work of an agency, and says whether there may be more.
func one(ctx context.Context, db *sql.DB, reg *modules.Registry, disk *Disk, tenant string) (more bool, err error) {
	if more, err = purge(ctx, db, disk, tenant); more || err != nil {
		return more, err
	}
	var j job
	err = rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		j = job{tenant: tenant}
		if err := tx.QueryRowContext(ctx, `
			SELECT id::text, record_key, record_id::text, name, state, size_bytes, tries, COALESCE(thumbnail_type, '') FROM core.attachments
			WHERE tenant_id = $1 AND next_at <= NOW()
			-- People wait for a check, and not for a copy. The small ones do not wait for a large one.
			ORDER BY state <> 'checking', size_bytes, id LIMIT 1 FOR UPDATE SKIP LOCKED`, tenant).
			Scan(&j.id, &j.key, &j.record, &j.name, &j.state, &j.size, &j.tries, &j.thumbnail); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			UPDATE core.attachments SET tries = tries + 1, next_at = NOW() + make_interval(secs => $3) WHERE tenant_id = $1 AND id = $2`, tenant, j.id, lease.Seconds())

		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("files: take one: %w", err)
	}
	work, stop := context.WithTimeout(ctx, lease-time.Minute)
	defer stop()
	if j.state == "checking" {
		err = check(work, db, reg, disk, j)
	} else {
		err = copyAway(work, db, disk, j)
	}
	if err == nil {
		return true, nil
	}
	// It waits longer each time, up to 10 minutes. The name stays out of the log.
	err = fmt.Errorf("files: %s of %s: %w", j.state, j.id, err)

	return true, errors.Join(err, rls.WithSystemTx(context.WithoutCancel(ctx), db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.attachments SET next_at = NOW() + LEAST(tries, 10) * INTERVAL '1 minute' WHERE tenant_id = $1 AND id = $2 AND next_at IS NOT NULL`, tenant, j.id)

		return err
	}))
}

func (j job) at(place string) string { return place + "/" + j.tenant + "/" + j.id }

// verdict is what a check finds.
type verdict struct {
	refused, mime, thumbnail, sum string
}

// check decides whether people may open a file.
func check(ctx context.Context, db *sql.DB, reg *modules.Registry, disk *Disk, j job) error {
	v, err := inspect(ctx, disk, j)
	if err != nil {
		if j.tries < attempts {
			return err
		}
		v = verdict{refused: "unsure"}
	}
	if v.refused != "" {
		for _, place := range []string{kept, small} {
			if err := disk.Files.Delete(ctx, j.at(place)); err != nil {
				return err
			}
		}
	}
	err = rls.WithSystemTx(ctx, db, j.tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		// Meanwhile somebody may have put it in a record: see Take.
		if v.refused != "" {
			// The person who sent it reads why, and nobody else has to know.
			if err := tx.QueryRowContext(ctx, `
				UPDATE core.attachments SET state = 'refused', refused_for = $3, next_at = NULL,
					-- What somebody sent as the signed PDF of a record stays there, to say that another one is missing.
					purge_at = CASE WHEN NOT EXISTS (SELECT 1 FROM core.signed_files k WHERE k.tenant_id = $1 AND k.attachment_id = $2) THEN COALESCE(purge_at, NOW() + INTERVAL '7 days') END
				WHERE tenant_id = $1 AND id = $2 AND state = 'checking' RETURNING record_key`, j.tenant, j.id, v.refused).Scan(&j.key); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		} else if err := tx.QueryRowContext(ctx, `
			UPDATE core.attachments SET state = 'ready', mime_type = $3, thumbnail_type = NULLIF($4, ''), sha256 = $6, tries = 0, next_at = CASE WHEN $5 THEN NOW() END
			WHERE tenant_id = $1 AND id = $2 AND state = 'checking' RETURNING record_key`, j.tenant, j.id, v.mime, v.thumbnail, disk.Copies != nil, v.sum).
			Scan(&j.key); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		res := reg.Find(j.key)
		if v.refused == "" && res != nil && res.Portal != nil && res.Portal.Crowd != nil {
			if err := tellTeam(ctx, tx, reg, res, j); err != nil {
				return err
			}
		}
		if res != nil {
			return live.Tell(ctx, tx, j.tenant, res.Module)
		}

		return nil
	})
	if err != nil {
		return err
	}

	// If this fails, it goes when the file does.
	return disk.Files.Delete(ctx, j.at(incoming))
}

func inspect(ctx context.Context, disk *Disk, j job) (v verdict, err error) {
	// The address that the browser has still writes in incoming, and never here.
	if err := disk.Files.Copy(ctx, j.at(incoming), j.at(kept)); errors.Is(err, storage.ErrMissing) {
		return verdict{refused: "missing"}, nil
	} else if err != nil {
		return v, err
	}
	file, size, err := disk.Files.Open(ctx, j.at(kept))
	if err != nil {
		return v, err
	}
	defer func() { _ = file.Close() }()
	if size != j.size {
		return verdict{refused: "missing"}, nil
	}
	start := make([]byte, 512)
	n, err := io.ReadFull(file, start)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return v, err
	}
	start = start[:n]
	if isProgram(start) {
		return verdict{refused: "type"}, nil
	}
	sum := sha256.New()
	whole := io.TeeReader(io.MultiReader(bytes.NewReader(start), file), sum)
	if disk.Antivirus != nil {
		switch found, err := disk.Antivirus.Scan(ctx, whole); {
		case err != nil:
			return v, err
		case found == storage.Infected:
			return verdict{refused: "virus"}, nil
		case found != storage.Clean:
			return verdict{refused: "unsure"}, nil
		}
	}
	if _, err := io.Copy(io.Discard, whole); err != nil {
		return v, err
	}
	v.sum, v.mime = hex.EncodeToString(sum.Sum(nil)), typeOf(j.name, start)
	if inline[v.mime] != "image" {
		if disk.Antivirus == nil {
			return verdict{refused: "image"}, nil
		}

		return v, nil
	}

	return v, draw(ctx, disk, j, &v)
}

// draw makes the thumbnail of an image. One that does not open has none, and without an antivirus nobody takes it.
func draw(ctx context.Context, disk *Disk, j job, v *verdict) error {
	if j.size > picture.MaxThumbnailBytes {
		if disk.Antivirus == nil {
			v.refused = "image"
		}

		return nil
	}
	file, _, err := disk.Files.Open(ctx, j.at(kept))
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	thumbnail, kind, err := picture.Thumbnail(file)
	switch {
	case errors.Is(err, picture.ErrInvalid), errors.Is(err, picture.ErrTooLarge):
		if disk.Antivirus == nil {
			v.refused = "image"
		}

		return nil
	case err != nil:
		return err
	}
	v.thumbnail = kind

	return disk.Files.Put(ctx, j.at(small), bytes.NewReader(thumbnail), int64(len(thumbnail)))
}

// copyAway writes a file and its thumbnail in the second storage.
func copyAway(ctx context.Context, db *sql.DB, disk *Disk, j job) error {
	if disk.Copies != nil {
		places := []string{kept}
		if j.thumbnail != "" {
			places = append(places, small)
		}
		for _, place := range places {
			if err := transfer(ctx, disk.Files, disk.Copies, j.at(place)); err != nil {
				return err
			}
		}
	}

	return rls.WithSystemTx(ctx, db, j.tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.attachments SET copied_at = CASE WHEN $3 THEN NOW() END, next_at = NULL, tries = 0 WHERE tenant_id = $1 AND id = $2`, j.tenant, j.id, disk.Copies != nil)

		return err
	})
}

func transfer(ctx context.Context, from, to *storage.Bucket, key string) error {
	file, size, err := from.Open(ctx, key)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()

	return to.Put(ctx, key, file, size)
}

// purge takes a file whose time ended from both storages, and then from the database: the other way around, a failure
// would leave a file that nobody knows about.
func purge(ctx context.Context, db *sql.DB, disk *Disk, tenant string) (more bool, err error) {
	err = rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error {
		j := job{tenant: tenant}
		var kind string
		if err := tx.QueryRowContext(ctx, `
			SELECT id::text, kind FROM core.attachments WHERE tenant_id = $1 AND purge_at <= NOW() ORDER BY purge_at, id LIMIT 1 FOR UPDATE SKIP LOCKED`, tenant).Scan(&j.id, &kind); err != nil {
			return err
		}
		if kind == "file" {
			for _, place := range []string{incoming, small, kept} {
				if err := disk.Files.Delete(ctx, j.at(place)); err != nil {
					return err
				}
				if disk.Copies != nil && place != incoming {
					if err := disk.Copies.Delete(ctx, j.at(place)); err != nil {
						return err
					}
				}
			}
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM core.attachments WHERE tenant_id = $1 AND id = $2`, tenant, j.id)

		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("files: take one away: %w", err)
	}

	return true, nil
}

// CatchUp asks for a copy of the files that have none, such as those from before the server had a second storage.
func CatchUp(ctx context.Context, db *sql.DB, disk *Disk) error {
	if disk.Files == nil || disk.Copies == nil {
		return nil
	}

	return each(ctx, db, func(ctx context.Context, tx *sql.Tx, tenant string) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.attachments SET next_at = NOW() WHERE tenant_id = $1 AND kind = 'file' AND state = 'ready' AND copied_at IS NULL AND next_at IS NULL`, tenant)

		return err
	})
}

// each runs fn in every active agency, as the system.
func each(ctx context.Context, db *sql.DB, fn func(ctx context.Context, tx *sql.Tx, tenant string) error) error {
	var tenants []string
	if err := rls.WithSchedulerTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM core.tenants ORDER BY id`)
		tenants, err = sdk.Collect(rows, err, scanText)

		return err
	}); err != nil {
		return err
	}
	var failed error
	for _, tenant := range tenants {
		failed = errors.Join(failed, rls.WithSystemTx(ctx, db, tenant, nil, func(ctx context.Context, tx *sql.Tx) error { return fn(ctx, tx, tenant) }))
	}

	return failed
}

// Recovered counts what [Recover] found.
type Recovered struct{ Files, Missing, Brought, Lost int }

// Recover looks for every file in the storage, after someone restored a backup of the database or lost the storage. With
// bring, those that are missing come from the second one.
func Recover(ctx context.Context, db *sql.DB, disk *Disk, bring bool) (r Recovered, err error) {
	if disk.Files == nil {
		return r, errors.New("files: the server has no storage")
	}
	var all []job
	if err := each(ctx, db, func(ctx context.Context, tx *sql.Tx, tenant string) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, COALESCE(thumbnail_type, ''), size_bytes FROM core.attachments WHERE tenant_id = $1 AND kind = 'file' AND state = 'ready' ORDER BY id`, tenant)
		found, err := sdk.Collect(rows, err, func(row sdk.Scanner, j *job) error {
			j.tenant = tenant

			return row.Scan(&j.id, &j.thumbnail, &j.size)
		})
		all = append(all, found...)

		return err
	}); err != nil {
		return r, err
	}
	for _, j := range all {
		r.Files++
		switch size, err := disk.Files.Size(ctx, j.at(kept)); {
		case err == nil && size == j.size:
			continue
		case err != nil && !errors.Is(err, storage.ErrMissing):
			return r, err
		}
		r.Missing++
		if !bring || disk.Copies == nil {
			continue
		}
		if err := transfer(ctx, disk.Copies, disk.Files, j.at(kept)); errors.Is(err, storage.ErrMissing) {
			r.Lost++

			continue
		} else if err != nil {
			return r, err
		}
		if j.thumbnail != "" {
			if err := transfer(ctx, disk.Copies, disk.Files, j.at(small)); err != nil && !errors.Is(err, storage.ErrMissing) {
				return r, err
			}
		}
		r.Brought++
	}

	return r, nil
}
