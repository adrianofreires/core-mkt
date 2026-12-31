// Package papers keeps the text of the records that become a document, such as a contract, its versions, who signs it, and
// the letterhead of the agency (EM-104).
//
// The policies show its tables to nobody. Every function here runs in a transaction whose caller has asked the module, as
// the person, whether they see the record and its values, and only then reads or writes as the system.
package papers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// LogosPath serves the logo of the documents.
const LogosPath = "/app/paper-logo"

// What a letterhead accepts.
const (
	MaxFooter = 160
	// LogoWidth and LogoHeight are the size of the image that the server draws. It prints up to 60 by 20 millimeters.
	LogoWidth  = 1200
	LogoHeight = 400
)

// The places of the logo, and the ways to number the clauses.
var (
	Places  = []string{"start", "center", "none"}
	Numbers = []string{"words", "plain", "none"}
)

// Of names a record.
type Of struct {
	Tenant string
	// Key is the module and the kind, such as contracts.contract.
	Key, ID string
}

// Text is what a record says now.
type Text struct {
	Body     string `json:"body"`
	Revision int    `json:"revision"`
}

// Read returns the text of a record, which is empty with the revision 0 when nobody wrote one.
func (o Of) Read(ctx context.Context, tx *sql.Tx) (t Text, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		err := tx.QueryRowContext(ctx, `SELECT body, revision FROM core.papers WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3`, o.Tenant, o.Key, o.ID).Scan(&t.Body, &t.Revision)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return err
	})
	t.Body = sdk.PaperText(t.Body)

	return t, err
}

// ErrChanged refuses a text that is about an older one than the record has.
var ErrChanged = errors.New("papers: somebody else saved the text meanwhile")

// Save gives a record a text, and keeps it among the versions. seen is the revision that the person read, or below zero to
// write whatever is there. It reports whether something changed.
func (o Of) Save(ctx context.Context, tx *sql.Tx, p *auth.Principal, body string, seen int) (changed bool, err error) {
	body = sdk.PaperText(body)
	if len(body) > sdk.MaxPaper {
		return false, &sdk.FieldError{Field: "text", Key: "core.paper.too_long"}
	}
	err = rls.AsSystem(ctx, tx, func() error {
		// The first text has no row to lock.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.papers:' || $1 || $2 || $3, 0))`, o.Tenant, o.Key, o.ID); err != nil {
			return err
		}
		now, err := o.Read(ctx, tx)
		if err != nil {
			return err
		}
		if seen >= 0 && seen != now.Revision {
			return ErrChanged
		}
		if body == now.Body {
			return nil
		}
		changed = true
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.papers (tenant_id, record_key, record_id, body, revision, updated_by) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id, record_key, record_id) DO UPDATE SET body = $4, revision = $5, updated_by = $6, updated_at = NOW()`,
			o.Tenant, o.Key, o.ID, body, now.Revision+1, p.UserID); err != nil {
			return fmt.Errorf("papers: save: %w", err)
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO core.paper_versions (tenant_id, record_key, record_id, revision, body, author_id) VALUES ($1, $2, $3, $4, $5, $6)`,
			o.Tenant, o.Key, o.ID, now.Revision+1, body, p.MembershipID)

		return err
	})

	return changed, err
}

// Version is a text that somebody saved.
type Version struct {
	Revision int    `json:"revision"`
	At       string `json:"at"`
	Author   string `json:"author"`
	Body     string `json:"body"`
}

// maxVersions is how many of them the page shows, the latest ones.
const maxVersions = 30

// Versions returns the texts that people saved, the latest one first.
func (o Of) Versions(ctx context.Context, tx *sql.Tx) (all []Version, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT v.revision, v.created_at, u.full_name, v.body FROM core.paper_versions v
			JOIN core.memberships m ON m.tenant_id = v.tenant_id AND m.id = v.author_id JOIN core.users u ON u.id = m.user_id
			WHERE v.tenant_id = $1 AND v.record_key = $2 AND v.record_id = $3 ORDER BY v.revision DESC LIMIT $4`, o.Tenant, o.Key, o.ID, maxVersions)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, v *Version) error {
			var at time.Time
			err := row.Scan(&v.Revision, &at, &v.Author, &v.Body)
			v.At, v.Body = at.UTC().Format(time.RFC3339), sdk.PaperText(v.Body)

			return err
		})

		return err
	})

	return all, err
}

// The sides of a signature.
const (
	Agency  = "agency"
	Client  = "client"
	Witness = "witness"
)

// Signer is somebody who signs a record.
type Signer struct {
	Side string `json:"side"`
	// Signer is one of the company of the agency, Party the client of the other side, and Contact one of its contacts.
	Signer  string `json:"signer"`
	Party   string `json:"-"`
	Contact string `json:"contact"`
	// The rest is empty for a signer of the agency, whose data is of its company.
	Name     string `json:"name"`
	Job      string `json:"job"`
	Email    string `json:"email"`
	Document string `json:"document"`
}

// MaxSigners is how many people sign on each side, and MaxWitnesses how many see it.
const (
	MaxSigners   = 6
	MaxWitnesses = 2
)

// Signers returns those that somebody chose, in order.
func (o Of) Signers(ctx context.Context, tx *sql.Tx) (all []Signer, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT side, COALESCE(signer_id::text, ''), COALESCE(party_id::text, ''), COALESCE(contact_id::text, ''), name, job, email, document
			FROM core.paper_signers WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 ORDER BY position`, o.Tenant, o.Key, o.ID)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, s *Signer) error {
			return row.Scan(&s.Side, &s.Signer, &s.Party, &s.Contact, &s.Name, &s.Job, &s.Email, &s.Document)
		})

		return err
	})

	return all, err
}

// SaveSigners chooses who signs a record, also when nobody of the agency does. The caller has checked them.
func (o Of) SaveSigners(ctx context.Context, tx *sql.Tx, p *auth.Principal, all []Signer) error {
	return rls.AsSystem(ctx, tx, func() error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.paper_signers WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3`, o.Tenant, o.Key, o.ID); err != nil {
			return err
		}
		for i, one := range all {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.paper_signers (tenant_id, record_key, record_id, position, side, signer_id, party_id, contact_id, name, job, email, document, updated_by)
				VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::uuid, NULLIF($7, '')::uuid, NULLIF($8, '')::uuid, $9, $10, $11, $12, $13)`,
				o.Tenant, o.Key, o.ID, i, one.Side, one.Signer, one.Party, one.Contact, one.Name, one.Job, one.Email, one.Document, p.UserID); err != nil {
				return fmt.Errorf("papers: save a signer: %w", err)
			}
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.paper_sides (tenant_id, record_key, record_id, agency) VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, record_key, record_id) DO UPDATE SET agency = $4`, o.Tenant, o.Key, o.ID, slices.ContainsFunc(all, func(one Signer) bool { return one.Side == Agency }))

		return err
	})
}

// Look is the letterhead of an agency.
type Look struct {
	// Logo is the address of the image, or empty: the documents then have the symbol and the name of the agency.
	Logo string `json:"logo"`
	// Place is where the logo goes, or none.
	Place     string `json:"place"`
	EveryPage bool   `json:"everyPage"`
	// Numbers says how the clauses are numbered: in words, such as "Clause 1", plain, or not at all.
	Numbers   string `json:"numbers"`
	Justified bool   `json:"justified"`
	Footer    string `json:"footer"`
	// Keep is for how many years after its end a signed record stays, or zero for always (EM-108).
	Keep int `json:"keep,omitzero"`
}

// Keeps are the choices of [Look.Keep].
var Keeps = []int{0, 5, 10, 20}

func usualLook() Look { return Look{Place: "start", Numbers: "words", Justified: true} }

// LookOf returns the letterhead of an agency.
func LookOf(ctx context.Context, tx *sql.Tx, tenant string) (l Look, err error) {
	l = usualLook()
	var checksum string
	err = rls.AsSystem(ctx, tx, func() error {
		err := tx.QueryRowContext(ctx, `SELECT checksum, place, every_page, numbers, justified, footer, COALESCE(keep_years, 0) FROM core.paper_looks WHERE tenant_id = $1`, tenant).
			Scan(&checksum, &l.Place, &l.EveryPage, &l.Numbers, &l.Justified, &l.Footer, &l.Keep)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return err
	})
	if checksum != "" {
		l.Logo = LogosPath + "/" + checksum
	}

	return l, err
}

// Images returns the logo of the documents and the symbol of the agency, as PNG. Each one may be missing.
func Images(ctx context.Context, tx *sql.Tx, tenant string) (logo, symbol []byte, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		return tx.QueryRowContext(ctx, `
			SELECT (SELECT logo FROM core.paper_looks WHERE tenant_id = $1), (SELECT image FROM core.tenant_logos WHERE tenant_id = $1)`, tenant).Scan(&logo, &symbol)
	})

	return logo, symbol, err
}

// Store changes the letterhead, for whoever manages the agency.
type Store struct{ DB *sql.DB }

// Change is a new letterhead. Logo is the file of another image, or nil to keep the one that is there.
type Change struct {
	Look
	File   io.Reader
	Remove bool
}

// Look returns the letterhead.
func (s Store) Look(ctx context.Context, p *auth.Principal) (l Look, err error) {
	err = rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.DB, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		l, err = LookOf(ctx, tx, p.TenantID)

		return err
	})

	return l, err
}

// SaveLook changes the letterhead. It returns picture.ErrInvalid for a file that is not an image, and auth.ErrForbidden.
func (s Store) SaveLook(ctx context.Context, p *auth.Principal, change Change, ip string) error {
	change.Footer = strings.TrimSpace(change.Footer)
	if utf8.RuneCountInString(change.Footer) > MaxFooter {
		return &sdk.FieldError{Field: "footer", Key: "core.paper.footer_long"}
	}
	var drawn []byte
	var checksum string
	if change.File != nil {
		raw, err := io.ReadAll(io.LimitReader(change.File, picture.MaxBytes+1))
		if err != nil {
			return err
		}
		if drawn, checksum, err = picture.DrawWide(bytes.NewReader(raw), LogoWidth, LogoHeight); err != nil {
			return err
		}
	}

	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.DB, nil, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}
		before, err := LookOf(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		after := change.Look
		after.Logo = before.Logo
		if drawn != nil {
			after.Logo = LogosPath + "/" + checksum
		} else if change.Remove {
			after.Logo = ""
		}
		if after == before {
			return nil
		}
		if err := rls.AsSystem(ctx, tx, func() error {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO core.paper_looks AS l (tenant_id, logo, checksum, place, every_page, numbers, justified, footer, updated_by, keep_years)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($11, 0))
				ON CONFLICT (tenant_id) DO UPDATE SET logo = CASE WHEN $10 THEN l.logo ELSE $2 END, checksum = CASE WHEN $10 THEN l.checksum ELSE $3 END,
					place = $4, every_page = $5, numbers = $6, justified = $7, footer = $8, updated_by = $9, keep_years = NULLIF($11, 0), updated_at = NOW()`,
				p.TenantID, drawn, checksum, after.Place, after.EveryPage, after.Numbers, after.Justified, after.Footer, p.UserID, drawn == nil && !change.Remove, after.Keep)

			return err
		}); err != nil {
			return fmt.Errorf("papers: save the letterhead: %w", err)
		}
		from, err := json.Marshal(before)
		if err != nil {
			return err
		}
		to, err := json.Marshal(after)
		if err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.paper.look_changed", "tenant", p.TenantID, ip, map[string]any{"look": auth.Change{From: string(from), To: string(to)}})
	})
}

// Logo returns the image at an address of [LogosPath], or auth.ErrNotFound.
func (s Store) Logo(ctx context.Context, p *auth.Principal, checksum string) (drawn []byte, err error) {
	err = rls.WithSystemTx(ctx, s.DB, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT logo FROM core.paper_looks WHERE tenant_id = $1 AND checksum = $2 AND logo IS NOT NULL`, p.TenantID, checksum).Scan(&drawn)
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrNotFound
		}

		return err
	})

	return drawn, err
}
