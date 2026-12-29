package comments

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file is for the comments about a version, of a kind of record with an sdk.Review (EM-88).

const (
	maxMarks = 40
	// maxPoints is of all the lines of a comment. The browser leaves out the points that change nothing.
	maxPoints = 2000
)

// Place is where a comment points: at the caption, at a file of the version, or at a part of an image. Every position is
// a percentage of the image.
type Place struct {
	Caption bool `json:"caption,omitzero"`
	// Slide is the position of the file in the version, from 0.
	Slide *int `json:"slide,omitempty"`
	// X and Y are a point, or the corner of an area with W and H.
	X *float64 `json:"x,omitempty"`
	Y *float64 `json:"y,omitempty"`
	W float64  `json:"w,omitzero"`
	H float64  `json:"h,omitzero"`
	// Marks are the lines that somebody drew.
	Marks []Mark `json:"marks,omitempty"`
}

// Mark is a line: an arrow, from its start to its tip, or one that follows the hand.
type Mark struct {
	Is string       `json:"is"`
	At [][2]float64 `json:"at"`
}

// At is a place in a version.
type At struct {
	Version int    `json:"version"`
	Place   *Place `json:"place"`
}

func (p *Place) valid() bool {
	in := func(all ...float64) bool {
		return !slices.ContainsFunc(all, func(one float64) bool { return !(one >= 0 && one <= 100) })
	}
	if p.Caption {
		return p.Slide == nil && p.X == nil && p.Y == nil && p.W == 0 && p.H == 0 && len(p.Marks) == 0
	}
	if p.Slide == nil || *p.Slide < 0 {
		return false
	}
	if p.X == nil || p.Y == nil {
		return p.X == nil && p.Y == nil && p.W == 0 && p.H == 0 && len(p.Marks) == 0
	}
	if !in(*p.X, *p.Y, p.W, p.H) || (p.W == 0) != (p.H == 0) || *p.X+p.W > 100.01 || *p.Y+p.H > 100.01 || len(p.Marks) > maxMarks {
		return false
	}
	points := 0
	for _, mark := range p.Marks {
		if points += len(mark.At); points > maxPoints || mark.Is != "pen" && mark.Is != "arrow" || mark.Is == "arrow" && len(mark.At) != 2 || len(mark.At) == 0 {
			return false
		}
		for _, at := range mark.At {
			if !in(at[0], at[1]) {
				return false
			}
		}
	}

	return true
}

// resolves reports whether a person may say that a conversation of anyone is done.
func resolves(of sdk.Reviewing, who modules.Who) bool {
	return of.Sends || slices.Contains(of.Reviewers, who.Principal.MembershipID)
}

// Lock makes the changes to the versions and to the comments of a record wait for each other, until the transaction ends.
func Lock(ctx context.Context, tx *sql.Tx, key, record string) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.reviews:' || $1::text || ':' || $2::text, 0))`, key, record)

	return err
}

// PlaceIn checks a place of a version that somebody sent, and returns it as the database keeps it, or nil for the whole
// version. tx is of the system.
func PlaceIn(ctx context.Context, tx *sql.Tx, tenant, key, record string, at *At) (any, error) {
	var id string
	var captioned bool
	if err := tx.QueryRowContext(ctx, `
		SELECT id::text, caption <> '' FROM core.review_versions WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND number = $4 AND sent_at IS NOT NULL`,
		tenant, key, record, at.Version).Scan(&id, &captioned); errors.Is(err, sql.ErrNoRows) {
		return nil, &Refused{Key: "core.reviews.no_version"}
	} else if err != nil {
		return nil, err
	}
	if p := at.Place; p != nil {
		if !p.valid() || p.Caption && !captioned {
			return nil, &Refused{Key: "core.reviews.bad_place"}
		}
		if p.Slide != nil {
			var there bool
			if err := tx.QueryRowContext(ctx, `
				SELECT EXISTS (SELECT 1 FROM core.review_items WHERE tenant_id = $1 AND version_id = $2 AND position = $3 AND (NOT $4 OR attachment_id IS NOT NULL))`,
				tenant, id, *p.Slide, p.X != nil).Scan(&there); err != nil {
				return nil, err
			}
			if !there {
				return nil, &Refused{Key: "core.reviews.bad_place"}
			}
		}
		written, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		if len(written) > 50000 {
			return nil, &Refused{Key: "core.reviews.bad_place"}
		}

		return string(written), nil
	}

	return nil, nil
}

// put gives a new conversation its number, and checks the place, which has to be in a version that was sent.
func (s *Store) put(ctx context.Context, tx *sql.Tx, who modules.Who, key, record string, at *At) (number, version, place any, err error) {
	tenant := who.Principal.TenantID
	if at == nil {
		return nil, nil, nil, &Refused{Key: "core.reviews.no_version"}
	}
	if err := Lock(ctx, tx, key, record); err != nil {
		return nil, nil, nil, err
	}
	if place, err = PlaceIn(ctx, tx, tenant, key, record, at); err != nil {
		return nil, nil, nil, err
	}
	var next int
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(number), 0) + 1 FROM core.comments WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3`, tenant, key, record).Scan(&next)

	return next, at.Version, place, err
}

// Resolve says that a conversation about a version is done, or opens it again.
func (s *Store) Resolve(ctx context.Context, who modules.Who, id string, done bool) error {
	return s.change(ctx, who, id, func(ctx context.Context, tx *sql.Tx, res *modules.Resource, c comment, _ *sdk.Crowd) error {
		if c.number == 0 || !c.resolves || c.deletedAt.Valid {
			return sdk.ErrNotFound
		}
		if err := resolve(ctx, tx, who, c.key, c.record, []string{id}, done); err != nil {
			return err
		}
		action := "resolved"
		if !done {
			action = "reopened"
		}

		return s.done(ctx, tx, who, res, c, action, nil, nil)
	})
}

// ResolveIn says that conversations of a record are done, together with a new version. tx is of the system, and the caller
// has checked the person.
func ResolveIn(ctx context.Context, tx *sql.Tx, who modules.Who, key, record string, ids []string) error {
	return resolve(ctx, tx, who, key, record, ids, true)
}

func resolve(ctx context.Context, tx *sql.Tx, who modules.Who, key, record string, ids []string, done bool) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE core.comments SET resolved_at = CASE WHEN $6 THEN NOW() END, resolved_by = CASE WHEN $6 THEN $5::uuid END
		WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND id = ANY($4::uuid[]) AND number IS NOT NULL AND (resolved_at IS NULL) = $6`,
		who.Principal.TenantID, key, record, ids, who.Principal.MembershipID, done)

	return err
}
