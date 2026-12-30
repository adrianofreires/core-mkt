// Package companies has the companies with which the agency signs contracts, and who answers for each one (EM-102).
//
// The policies show both tables to nobody, because a signer is mostly personal data: every method first checks that the
// person manages the agency, and only then reads or writes as the system. The audit trail gets the names of what
// changed, and never a value, because nobody can erase it.
package companies

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// MaxName is how long a name may be, and MaxText another short text.
	MaxName     = 160
	MaxText     = 160
	MaxDocument = 40
	MaxEmail    = 254
	MaxPhone    = 40
	// MaxHome is how long the address of a person may be, which is one text.
	MaxHome = 300
	// MaxRecords is how many other registrations a company has.
	MaxRecords = 10

	maxCompanies = 50
	maxSigners   = 20
)

// Record is a registration that a company has besides its document, such as one in its city.
type Record struct {
	Name   string `json:"name"`
	Number string `json:"number"`
}

// Details is what the agency writes about one of its companies. The caller checks the numbers with the Country Pack.
type Details struct {
	// Name is the trade name, by which the team knows the company. Empty means the legal one.
	Name      string   `json:"name"`
	LegalName string   `json:"legalName"`
	Country   string   `json:"country"` // ISO 3166-1 alpha-2, or empty.
	Document  string   `json:"document"`
	Records   []Record `json:"records"`
	Email     string   `json:"email"`
	Phone     string   `json:"phone"`
	clients.Address
}

// SignerDetails is what the agency writes about whoever answers for a company. How a person appears in a contract is a
// free text, because each country and each lawyer writes it in their own way.
type SignerDetails struct {
	// Member is the membership of who has an account in the team, or empty: only an account signs in the system.
	Member   string `json:"member"`
	Name     string `json:"name"`
	Position string `json:"position"`
	Email    string `json:"email"`
	// Signs says that a new contract already comes with this person.
	Signs bool `json:"signs"`
	// Until is the last civil date on which they may sign, or empty.
	Until    string `json:"until"`
	Document string `json:"document"`
	// IdentityCard and IdentityIssuer are of the countries that have [sdk.Country.IdentityCard].
	IdentityCard   string `json:"identityCard"`
	IdentityIssuer string `json:"identityIssuer"`
	Nationality    string `json:"nationality"`
	MaritalStatus  string `json:"maritalStatus"`
	Profession     string `json:"profession"`
	Address        string `json:"address"`
}

// Signer answers for a company.
type Signer struct {
	ID string `json:"id"`
	SignerDetails
	// Expired says that Until is over, and Gone that the account of Member is not active now.
	Expired bool `json:"expired"`
	Gone    bool `json:"gone"`
}

// Company is one of the agency.
type Company struct {
	ID string `json:"id"`
	Details
	// Default is the one that a new contract comes with. An agency with companies always has one, which is in use.
	Default  bool     `json:"default"`
	Archived bool     `json:"archived"`
	Signers  []Signer `json:"signers"`
}

// Colleague is someone of the team who may be a signer.
type Colleague struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Store reads and writes the companies of an agency. Its methods answer auth.ErrForbidden to whoever does not manage it.
type Store struct{ db *sql.DB }

// NewStore returns a store that logs in as erp_app.
func NewStore(db *sql.DB) *Store { return &Store{db} }

// within runs fn as the system, after checking that p manages the agency.
func (s *Store) within(ctx context.Context, p *auth.Principal, opts *sql.TxOptions, fn func(context.Context, *sql.Tx) error) error {
	if !p.CanManageAgency() {
		return auth.ErrForbidden
	}

	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, opts, func(ctx context.Context, tx *sql.Tx) error {
		if opts == nil { // A change waits for the others, and then checks the permission again.
			if err := auth.LockSettings(ctx, tx, p); err != nil {
				return err
			}
		}

		return rls.AsSystem(ctx, tx, func() error { return fn(ctx, tx) })
	})
}

// List returns every company, the default one first, then by name, and the archived ones at the end.
func (s *Store) List(ctx context.Context, p *auth.Principal) (all []Company, err error) {
	err = s.within(ctx, p, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) (err error) {
		all, err = read(ctx, tx, p.TenantID)

		return err
	})

	return all, err
}

// Team returns the people with an active account, by name.
func (s *Store) Team(ctx context.Context, p *auth.Principal) (team []Colleague, err error) {
	err = s.within(ctx, p, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT m.id::text, u.full_name, u.email FROM core.memberships m JOIN core.users u ON u.id = m.user_id
			WHERE m.tenant_id = $1 AND `+active+` ORDER BY LOWER(u.full_name), m.id`, p.TenantID)
		team, err = sdk.Collect(rows, err, func(row sdk.Scanner, c *Colleague) error { return row.Scan(&c.ID, &c.Name, &c.Email) })

		return err
	})

	return team, err
}

const active = `m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL`

// OfPaper returns the company with which a document is, or the default one, for whoever writes it: the caller has checked
// that the person sees the document. It returns nil for an agency without any.
func OfPaper(ctx context.Context, tx *sql.Tx, tenant, id string) (one *Company, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		all, err := read(ctx, tx, tenant)
		if err != nil || len(all) == 0 {
			return err
		}
		at := slices.IndexFunc(all, func(c Company) bool { return c.ID == id })
		if one = &all[max(at, 0)]; at < 0 && one.Archived {
			one = nil
		}

		return nil
	})

	return one, err
}

func read(ctx context.Context, tx *sql.Tx, tenant string) ([]Company, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, name, legal_name, country_code, document, records::text, email, phone,
			postal_code, street, number, extra, district, city, region, is_default, archived_at IS NOT NULL
		FROM core.companies WHERE tenant_id = $1 ORDER BY archived_at IS NOT NULL, NOT is_default, LOWER(name), id`, tenant)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *Company) error {
		var records string
		at := &c.Address
		if err := row.Scan(&c.ID, &c.Name, &c.LegalName, &c.Country, &c.Document, &records, &c.Email, &c.Phone,
			&at.PostalCode, &at.Street, &at.Number, &at.Extra, &at.District, &at.City, &at.Region, &c.Default, &c.Archived); err != nil {
			return err
		}
		c.Signers = []Signer{}

		return json.Unmarshal([]byte(records), &c.Records)
	})
	if err != nil {
		return nil, fmt.Errorf("companies: read: %w", err)
	}

	type line struct {
		company string
		Signer
	}
	rows, err = tx.QueryContext(ctx, `
		SELECT s.company_id::text, s.id::text, COALESCE(s.membership_id::text, ''), s.name, s.position, s.email, s.signs,
			COALESCE(s.signs_until::text, ''), COALESCE(s.signs_until < (NOW() AT TIME ZONE t.default_timezone)::date, FALSE),
			s.membership_id IS NOT NULL AND m.id IS NULL,
			s.document, s.identity_card, s.identity_issuer, s.nationality, s.marital_status, s.profession, s.address
		FROM core.company_signers s
		JOIN core.tenants t ON t.id = s.tenant_id
		LEFT JOIN core.memberships m ON m.tenant_id = s.tenant_id AND m.id = s.membership_id AND `+active+`
		WHERE s.tenant_id = $1 ORDER BY s.id`, tenant)
	signers, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *line) error {
		return row.Scan(&l.company, &l.ID, &l.Member, &l.Name, &l.Position, &l.Email, &l.Signs, &l.Until, &l.Expired, &l.Gone,
			&l.Document, &l.IdentityCard, &l.IdentityIssuer, &l.Nationality, &l.MaritalStatus, &l.Profession, &l.Address)
	})
	if err != nil {
		return nil, fmt.Errorf("companies: read the signers: %w", err)
	}
	for _, one := range signers {
		at := slices.IndexFunc(all, func(c Company) bool { return c.ID == one.company })
		all[at].Signers = append(all[at].Signers, one.Signer)
	}

	return all, nil
}

func refuse(field, key string) error { return &sdk.FieldError{Field: field, Key: key} }

func (d Details) clean() Details {
	for _, text := range []*string{
		&d.Name, &d.LegalName, &d.Country, &d.Document, &d.Email, &d.Phone,
		&d.Street, &d.Number, &d.Extra, &d.District, &d.City, &d.Region, &d.PostalCode,
	} {
		*text = strings.TrimSpace(*text)
	}
	if d.Name == "" {
		d.Name = d.LegalName
	}
	if sdk.NumberKey(d.Document) == "" {
		d.Document = ""
	}
	records := []Record{}
	for _, one := range d.Records {
		one = Record{strings.TrimSpace(one.Name), strings.TrimSpace(one.Number)}
		if one != (Record{}) {
			records = append(records, one)
		}
	}
	d.Records = records

	return d
}

func (d Details) check(id string, all []Company) error {
	if d.LegalName == "" {
		return refuse("legalName", "core.companies.legal_name_missing")
	}
	if len(d.Records) > MaxRecords {
		return refuse("records", "core.companies.too_many_records")
	}
	for i, one := range d.Records {
		if one.Name == "" || one.Number == "" {
			return refuse(fmt.Sprintf("records.%d", i), "core.companies.record_half")
		}
	}
	if key := sdk.NumberKey(d.Document); key != "" && slices.ContainsFunc(all, func(c Company) bool {
		return c.ID != id && c.Country == d.Country && sdk.NumberKey(c.Document) == key
	}) {
		return refuse("document", "core.companies.document_taken")
	}

	return nil
}

// fields has the values of d by the names that the audit trail knows.
func (d Details) fields() map[string]string {
	records, _ := json.Marshal(d.Records) // Texts always encode.

	return map[string]string{
		"name": d.Name, "legal_name": d.LegalName, "country": d.Country, "document": d.Document, "records": string(records),
		"email": d.Email, "phone": d.Phone, "address": fmt.Sprintf("%q", d.Address),
	}
}

func (d SignerDetails) fields() map[string]string {
	return map[string]string{
		"member": d.Member, "name": d.Name, "position": d.Position, "email": d.Email, "signs": fmt.Sprint(d.Signs), "until": d.Until,
		"document": d.Document, "identity_card": d.IdentityCard, "identity_issuer": d.IdentityIssuer, "nationality": d.Nationality,
		"marital_status": d.MaritalStatus, "profession": d.Profession, "address": d.Address,
	}
}

// changed are the names of the fields that differ, in order.
func changed(from, to map[string]string) (names []string) {
	for name, value := range to {
		if from[name] != value {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	return names
}

// Create adds a company and returns its ID. The first one is the default. It returns a [sdk.FieldError] for what it does
// not take.
func (s *Store) Create(ctx context.Context, p *auth.Principal, d Details, ip string) (id string, err error) {
	d = d.clean()
	id = sdk.NewID()
	err = s.within(ctx, p, nil, func(ctx context.Context, tx *sql.Tx) error {
		all, err := read(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		if err := d.check(id, all); err != nil {
			return err
		}
		if len(all) >= maxCompanies {
			return refuse("form", "core.companies.too_many")
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.companies (id, tenant_id, is_default, created_by, name, legal_name) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, p.TenantID, len(all) == 0, p.UserID, d.Name, d.LegalName); err != nil {
			return fmt.Errorf("companies: create: %w", err)
		}
		if err := save(ctx, tx, p, id, d); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.companies.created", "company", id, ip, map[string]any{})
	})

	return id, err
}

func save(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, d Details) error {
	records, err := json.Marshal(d.Records)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.companies SET name = $3, legal_name = $4, country_code = $5, document = $6, records = $7, email = $8,
			phone = $9, postal_code = $10, street = $11, number = $12, extra = $13, district = $14, city = $15, region = $16,
			updated_at = NOW(), updated_by = $17
		WHERE tenant_id = $1 AND id = $2`,
		p.TenantID, id, d.Name, d.LegalName, d.Country, d.Document, string(records), d.Email, d.Phone,
		d.PostalCode, d.Street, d.Number, d.Extra, d.District, d.City, d.Region, p.UserID); err != nil {
		return fmt.Errorf("companies: save: %w", err)
	}

	return nil
}

// change runs fn with a company, one change at a time in each agency.
func (s *Store) change(ctx context.Context, p *auth.Principal, id string, fn func(ctx context.Context, tx *sql.Tx, all []Company, one *Company) error) error {
	return s.within(ctx, p, nil, func(ctx context.Context, tx *sql.Tx) error {
		all, err := read(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(all, func(c Company) bool { return c.ID == id })
		if at < 0 {
			return auth.ErrNotFound
		}

		return fn(ctx, tx, all, &all[at])
	})
}

// Update changes what the agency wrote about a company.
func (s *Store) Update(ctx context.Context, p *auth.Principal, id string, d Details, ip string) error {
	d = d.clean()

	return s.change(ctx, p, id, func(ctx context.Context, tx *sql.Tx, all []Company, one *Company) error {
		if err := d.check(id, all); err != nil {
			return err
		}
		names := changed(one.fields(), d.fields())
		if len(names) == 0 {
			return nil
		}
		if err := save(ctx, tx, p, id, d); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.companies.changed", "company", id, ip, map[string]any{"fields": names})
	})
}

// SetDefault makes a company the one that a new contract comes with. It refuses one that is archived.
func (s *Store) SetDefault(ctx context.Context, p *auth.Principal, id, ip string) error {
	return s.change(ctx, p, id, func(ctx context.Context, tx *sql.Tx, _ []Company, one *Company) error {
		if one.Archived {
			return refuse("form", "core.companies.default_archived")
		}
		if one.Default {
			return nil
		}
		// One at a time, because the index never sees two.
		for _, step := range []string{`FALSE WHERE tenant_id = $1 AND is_default AND id <> $2`, `TRUE WHERE tenant_id = $1 AND id = $2`} {
			if _, err := tx.ExecContext(ctx, `UPDATE core.companies SET is_default = `+step, p.TenantID, id); err != nil {
				return fmt.Errorf("companies: choose the default: %w", err)
			}
		}

		return auth.AuditChange(ctx, tx, p, "core.companies.default", "company", id, ip, map[string]any{})
	})
}

// SetArchived takes a company out of the choices, or brings it back. The default one stays until another takes its place.
func (s *Store) SetArchived(ctx context.Context, p *auth.Principal, id string, archived bool, ip string) error {
	return s.change(ctx, p, id, func(ctx context.Context, tx *sql.Tx, _ []Company, one *Company) error {
		if one.Archived == archived {
			return nil
		}
		if one.Default {
			return refuse("form", "core.companies.archive_default")
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.companies SET archived_at = CASE WHEN $3 THEN NOW() END, updated_at = NOW(), updated_by = $4
			WHERE tenant_id = $1 AND id = $2`, p.TenantID, id, archived, p.UserID); err != nil {
			return fmt.Errorf("companies: archive: %w", err)
		}
		action := "core.companies.restored"
		if archived {
			action = "core.companies.archived"
		}

		return auth.AuditChange(ctx, tx, p, action, "company", id, ip, map[string]any{})
	})
}

func (d SignerDetails) clean() SignerDetails {
	for _, text := range []*string{
		&d.Name, &d.Position, &d.Email, &d.Document, &d.IdentityCard, &d.IdentityIssuer, &d.Nationality, &d.MaritalStatus, &d.Profession, &d.Address,
	} {
		*text = strings.TrimSpace(*text)
	}

	return d
}

// SaveSigner changes who answers for a company, or adds someone when signer is empty.
func (s *Store) SaveSigner(ctx context.Context, p *auth.Principal, company, signer string, d SignerDetails, ip string) error {
	d = d.clean()

	return s.change(ctx, p, company, func(ctx context.Context, tx *sql.Tx, _ []Company, one *Company) error {
		at := slices.IndexFunc(one.Signers, func(other Signer) bool { return other.ID == signer })
		if signer != "" && at < 0 {
			return auth.ErrNotFound
		}
		if err := d.check(ctx, tx, p, signer, one.Signers); err != nil {
			return err
		}
		if signer == "" && len(one.Signers) >= maxSigners {
			return refuse("name", "core.companies.too_many_signers")
		}
		action, details := "core.companies.signer_added", map[string]any{"company_id": company}
		if signer == "" {
			signer = sdk.NewID()
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.company_signers (id, tenant_id, company_id, name, created_by) VALUES ($1, $2, $3, $4, $5)`,
				signer, p.TenantID, company, d.Name, p.UserID); err != nil {
				return fmt.Errorf("companies: add a signer: %w", err)
			}
		} else {
			names := changed(one.Signers[at].fields(), d.fields())
			if len(names) == 0 {
				return nil
			}
			action, details["fields"] = "core.companies.signer_changed", names
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.company_signers SET membership_id = NULLIF($3, '')::uuid, name = $4, position = $5, email = $6, signs = $7,
				signs_until = NULLIF($8, '')::date, document = $9, identity_card = $10, identity_issuer = $11, nationality = $12,
				marital_status = $13, profession = $14, address = $15, updated_at = NOW(), updated_by = $16
			WHERE tenant_id = $1 AND id = $2`,
			p.TenantID, signer, d.Member, d.Name, d.Position, d.Email, d.Signs, d.Until, d.Document, d.IdentityCard, d.IdentityIssuer,
			d.Nationality, d.MaritalStatus, d.Profession, d.Address, p.UserID); err != nil {
			return fmt.Errorf("companies: save a signer: %w", err)
		}

		return auth.AuditChange(ctx, tx, p, action, "company_signer", signer, ip, details)
	})
}

func (d SignerDetails) check(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, others []Signer) error {
	if d.Name == "" {
		return refuse("name", "core.form.required")
	}
	if d.Until != "" {
		if day, err := time.Parse(time.DateOnly, d.Until); err != nil || day.Year() < 1900 || day.Year() > 9000 {
			return refuse("until", "core.companies.until_wrong")
		}
	}
	if d.Member == "" || slices.ContainsFunc(others, func(one Signer) bool { return one.ID == id && one.Member == d.Member }) {
		return nil // Somebody who left the team stays until the agency says otherwise.
	}
	if slices.ContainsFunc(others, func(other Signer) bool { return other.ID != id && other.Member == d.Member }) {
		return refuse("member", "core.companies.signer_twice")
	}
	found := false
	if sdk.IsID(d.Member) {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.memberships m WHERE m.tenant_id = $1 AND m.id = $2 AND `+active+`)`,
			p.TenantID, d.Member).Scan(&found); err != nil {
			return fmt.Errorf("companies: find a colleague: %w", err)
		}
	}
	if !found {
		return refuse("member", "core.companies.member_gone")
	}

	return nil
}

// RemoveSigner deletes what the agency knows about whoever answers for a company.
func (s *Store) RemoveSigner(ctx context.Context, p *auth.Principal, company, signer, ip string) error {
	return s.change(ctx, p, company, func(ctx context.Context, tx *sql.Tx, _ []Company, one *Company) error {
		if !slices.ContainsFunc(one.Signers, func(other Signer) bool { return other.ID == signer }) {
			return auth.ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.company_signers WHERE tenant_id = $1 AND id = $2`, p.TenantID, signer); err != nil {
			return fmt.Errorf("companies: remove a signer: %w", err)
		}

		return auth.AuditChange(ctx, tx, p, "core.companies.signer_removed", "company_signer", signer, ip, map[string]any{"company_id": company})
	})
}
