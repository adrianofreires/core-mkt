package papers

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file keeps what people sign (EM-108): the PDF as it was on the day, and what happened to it. The database refuses to
// change any of it, so everything here only adds.

// Person is somebody who signs a version, as they were when it was made.
type Person struct {
	Side string `json:"side"`
	Name string `json:"name"`
	Job  string `json:"job,omitempty"`
	// For is the company or the client that they sign for.
	For string `json:"for,omitempty"`
	// Email and Document are never on a page: they are for who checks a signature later.
	Email    string `json:"email,omitempty"`
	Document string `json:"document,omitempty"`
	// Member is the account of someone of the agency, who then signs in the system itself.
	Member string `json:"member,omitempty"`
}

// The kinds of [Event].
const (
	Signed   = "signed"
	Refused  = "refused"
	Voided   = "voided"
	Waiting  = "waiting"
	Reopened = "reopened"
	// Sent and Moved are of the links: somebody sent them, or gave one person another e-mail. Asked is a person who wants
	// another text, and Answered keeps the one that there is (EM-111).
	Sent     = "sent"
	Moved    = "moved"
	Asked    = "asked"
	Answered = "answered"
)

// Where a person signs in the system itself: by their own link, or signed in.
const (
	ByLink   = "link"
	BySystem = "system"
)

// Proof is how the system knows a signature that happened in it. It stays with the signature.
type Proof struct {
	Name     string `json:"name"`
	Document string `json:"document,omitempty"`
	Email    string `json:"email"`
	// Code says that the person typed the code that went to Email, and SecondFactor that they proved it in the system.
	Code         bool `json:"code"`
	SecondFactor bool `json:"secondFactor,omitempty"`
	// Portal says that the person was signed in to the portal, with Email (EM-113).
	Portal bool `json:"portal,omitempty"`
	// Copied says that a member of the agency copied the link that they used, instead of it going to Email (EM-114).
	Copied bool `json:"copied,omitempty"`
	// Phrase is what they accepted, and Sum the fingerprint of the file that they signed.
	Phrase  string `json:"phrase"`
	Sum     string `json:"sum"`
	IP      string `json:"ip,omitempty"`
	Browser string `json:"browser,omitempty"`
	// At is the time of the server, with the zone of the agency.
	At string `json:"at"`
}

// Event is what happened to a version.
type Event struct {
	ID, Kind string
	// Person is the place in the people of the version, for one who signed or refused, or whom a link is about.
	Person int
	// On and Place are of a signature.
	On, Place string
	// Voids is the signature that was a mistake.
	Voids string
	Why   string
	// Author is a membership, or empty for who acted by the link of Recipient.
	Author, Recipient string
	Proof             *Proof
	At                time.Time
}

// Signing is a version of a record that is ready to sign. The file itself comes only from [Of.File].
type Signing struct {
	ID      string
	Version int
	Sum     string
	People  []Person
	// MadeOn is the day in the time zone of the agency.
	Until, MadeOn string
	Author        string
	At            time.Time
	Events        []Event
	Reopened      bool
}

// Standing returns the signature that counts of a person, or nil.
func (s *Signing) Standing(person int) *Event {
	for i := range slices.Backward(s.Events) {
		one := &s.Events[i]
		if one.Kind == Signed && one.Person == person && !s.voids(one.ID) {
			return one
		}
	}

	return nil
}

// Asks returns the change that a person asked for and nobody answered, or nil. Nobody signs meanwhile (EM-111).
func (s *Signing) Asks() (open *Event) {
	for i := range s.Events {
		switch one := &s.Events[i]; one.Kind {
		case Asked:
			open = one
		case Answered, Sent:
			open = nil
		}
	}

	return open
}

func (s *Signing) voids(id string) bool {
	return slices.ContainsFunc(s.Events, func(e Event) bool { return e.Voids == id })
}

// Count is how many people signed.
func (s *Signing) Count() (count int) {
	for i := range s.People {
		if s.Standing(i) != nil {
			count++
		}
	}

	return count
}

// Complete reports that nobody is missing.
func (s *Signing) Complete() bool { return s.Count() == len(s.People) }

// Refusal is who does not want to sign, or nil while the record waits.
func (s *Signing) Refusal() *Event {
	for i := range slices.Backward(s.Events) {
		switch one := &s.Events[i]; one.Kind {
		case Refused:
			return one
		case Waiting:
			return nil
		}
	}

	return nil
}

// Signings returns the versions of a record, the oldest first.
func (o Of) Signings(ctx context.Context, tx *sql.Tx) (all []Signing, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		rows, err := tx.QueryContext(ctx, `
			SELECT s.id::text, s.version, s.sha256, s.people, COALESCE(s.wait_until::text, ''), (s.created_at AT TIME ZONE t.default_timezone)::date::text, s.author_id::text, s.created_at
			FROM core.signings s JOIN core.tenants t ON t.id = s.tenant_id
			WHERE s.tenant_id = $1 AND s.record_key = $2 AND s.record_id = $3 ORDER BY s.version`, o.Tenant, o.Key, o.ID)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, s *Signing) error {
			var people []byte
			if err := row.Scan(&s.ID, &s.Version, &s.Sum, &people, &s.Until, &s.MadeOn, &s.Author, &s.At); err != nil {
				return err
			}

			return json.Unmarshal(people, &s.People)
		})
		if err != nil || len(all) == 0 {
			return err
		}
		type happened struct {
			of string
			Event
		}
		rows, err = tx.QueryContext(ctx, `
			SELECT e.signing_id::text, e.id::text, e.kind, COALESCE(e.person, -1), COALESCE(e.signed_on::text, ''), e.place, COALESCE(e.voids::text, ''), e.why, COALESCE(e.author_id::text, ''), COALESCE(e.recipient_id::text, ''), e.proof, e.created_at
			FROM core.signing_events e JOIN core.signings s ON s.tenant_id = e.tenant_id AND s.id = e.signing_id
			WHERE s.tenant_id = $1 AND s.record_key = $2 AND s.record_id = $3 ORDER BY e.id`, o.Tenant, o.Key, o.ID)
		events, err := sdk.Collect(rows, err, func(row sdk.Scanner, e *happened) error {
			var proof []byte
			if err := row.Scan(&e.of, &e.ID, &e.Kind, &e.Person, &e.On, &e.Place, &e.Voids, &e.Why, &e.Author, &e.Recipient, &proof, &e.At); err != nil || proof == nil {
				return err
			}

			return json.Unmarshal(proof, &e.Proof)
		})
		for _, one := range events {
			at := slices.IndexFunc(all, func(s Signing) bool { return s.ID == one.of })
			all[at].Events = append(all[at].Events, one.Event)
			all[at].Reopened = all[at].Reopened || one.Kind == Reopened
		}

		return err
	})

	return all, err
}

// Close keeps the PDF of a record as its next version, with the page that it was drawn from.
func (o Of) Close(ctx context.Context, tx *sql.Tx, p *auth.Principal, file, page []byte, people []Person, until string) (version int, err error) {
	who, err := json.Marshal(people)
	if err != nil {
		return 0, err
	}
	sum := sha256.Sum256(file)
	err = rls.AsSystem(ctx, tx, func() error {
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO core.signings (id, tenant_id, record_key, record_id, version, file, sha256, people, page, wait_until, author_id)
			VALUES ($1, $2, $3, $4, 1 + COALESCE((SELECT MAX(version) FROM core.signings WHERE tenant_id = $2 AND record_key = $3 AND record_id = $4), 0),
				$5, $6, $7, $8, NULLIF($9, '')::date, $10) RETURNING version`,
			sdk.NewID(), o.Tenant, o.Key, o.ID, file, hex.EncodeToString(sum[:]), string(who), string(page), until, p.MembershipID).Scan(&version); err != nil {
			return fmt.Errorf("papers: close a version: %w", err)
		}

		return nil
	})

	return version, err
}

// Happen adds what happened to a version. The caller has checked that it may.
func (o Of) Happen(ctx context.Context, tx *sql.Tx, p *auth.Principal, signing string, events ...Event) error {
	return rls.AsSystem(ctx, tx, func() error {
		for _, one := range events {
			var person, proof any
			if slices.Contains([]string{Signed, Refused, Moved, Asked, Answered}, one.Kind) {
				person = one.Person
			}
			if one.Proof != nil {
				kept, err := json.Marshal(one.Proof)
				if err != nil {
					return err
				}
				proof = string(kept)
			}
			author := p.MembershipID
			if one.Recipient != "" { // The person themselves, and nobody of the agency.
				author = ""
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.signing_events (id, tenant_id, signing_id, kind, person, signed_on, place, voids, why, author_id, recipient_id, proof)
				VALUES ($1, $2, $3, $4, $5, NULLIF($6, '')::date, $7, NULLIF($8, '')::uuid, $9, NULLIF($10, '')::uuid, NULLIF($11, '')::uuid, $12)`,
				sdk.NewID(), o.Tenant, signing, one.Kind, person, one.On, one.Place, one.Voids, one.Why, author, one.Recipient, proof); err != nil {
				return fmt.Errorf("papers: keep what happened to a version: %w", err)
			}
		}

		return nil
	})
}

// File returns the PDF of a version, always the same bytes, or [sdk.ErrNotFound].
func (o Of) File(ctx context.Context, tx *sql.Tx, version int) (file []byte, err error) {
	return file, o.of(ctx, tx, `file`, version, &file)
}

// Page returns what a version was drawn from.
func (o Of) Page(ctx context.Context, tx *sql.Tx, version int) (page []byte, err error) {
	return page, o.of(ctx, tx, `page`, version, &page)
}

func (o Of) of(ctx context.Context, tx *sql.Tx, column string, version int, into *[]byte) error {
	return rls.AsSystem(ctx, tx, func() error {
		err := tx.QueryRowContext(ctx, `SELECT `+column+` FROM core.signings WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 AND version = $4`, o.Tenant, o.Key, o.ID, version).Scan(into)
		if errors.Is(err, sql.ErrNoRows) {
			return sdk.ErrNotFound
		}

		return err
	})
}

// KeepFile makes a file of the record its signed PDF. tx is of the system.
func (o Of) KeepFile(ctx context.Context, tx *sql.Tx, p *auth.Principal, attachment string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO core.signed_files (id, tenant_id, record_key, record_id, attachment_id, author_id) VALUES ($1, $2, $3, $4, $5, $6)`,
		sdk.NewID(), o.Tenant, o.Key, o.ID, attachment, p.MembershipID)

	return err
}

// SignedFiles returns the IDs of the signed PDFs of a record, the newest first. tx is of the system.
func (o Of) SignedFiles(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT attachment_id::text FROM core.signed_files WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3 ORDER BY id DESC`, o.Tenant, o.Key, o.ID)

	return sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
}

// MayGo reports whether a signed record that ended on a day is no longer kept.
func MayGo(ctx context.Context, tx *sql.Tx, tenant, ended string) (may bool, err error) {
	if ended == "" {
		return false, nil
	}
	err = rls.AsSystem(ctx, tx, func() error {
		err := tx.QueryRowContext(ctx, `SELECT COALESCE($2::date + MAKE_INTERVAL(years => keep_years) < CURRENT_DATE, FALSE) FROM core.paper_looks WHERE tenant_id = $1`, tenant, ended).Scan(&may)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		return err
	})

	return may, err
}

// Release deletes everything of a signed record, after the time that the agency keeps it. The database checks the time too.
func (o Of) Release(ctx context.Context, tx *sql.Tx, p *auth.Principal, ended string) error {
	return rls.AsSystem(ctx, tx, func() error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO core.signed_gone (tenant_id, record_key, record_id, ended_on, author_id) VALUES ($1, $2, $3, $4, $5)`,
			o.Tenant, o.Key, o.ID, ended, p.MembershipID); err != nil {
			return fmt.Errorf("papers: release a signed record: %w", err)
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM core.signed_files WHERE tenant_id = $1 AND record_key = $2 AND record_id = $3`, o.Tenant, o.Key, o.ID)

		return err
	})
}
