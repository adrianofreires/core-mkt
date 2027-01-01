// Package clients keeps the clients of an agency, their contacts, and who works with each client.
//
// Reading and changing run with the isolation of the person, so the database hides the clients that
// are not theirs, and the contacts of those clients (EM-41 / EM-52). To whoever may not see it, a
// client does not exist: every method answers auth.ErrNotFound. The caller checks the permissions.
package clients

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/tags"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Kind tells companies from people. Both can be clients.
type Kind string

const (
	Organization Kind = "organization"
	Person       Kind = "person"
)

// ClientTags and ContactTags name these records for the tags of the agency.
const (
	ClientTags  = "core.client"
	ContactTags = "core.contact"
)

// BrandKey names the brand of a client, whose ID is that of the client, for its files and its custom fields (EM-87).
const BrandKey = "core.brand"

// unknownCountry marks a document whose country nobody informed (EM-43).
const unknownCountry = "ZZ"

// Params is what the agency writes about a client. Only the name and the kind are required.
type Params struct {
	Kind      Kind
	Name      string
	LegalName string
	Country   string // ISO 3166-1 alpha-2
	// Document is the main tax document in Country. The Core does not check its format, which is up
	// to the Country Packs. DocumentKind is the name that one of them gives it, or empty.
	Document     string
	DocumentKind string
	Email        string
	Phone        string
	// Website is an address such as https://example.com.
	Website string
	// Address is in Country.
	Address Address
	// Locale, Currency, and TimeZone are for what the client receives. Empty means those of the agency.
	Locale   string
	Currency string
	TimeZone string
	// Groups are IDs.
	Groups []string
	Tags   []string
}

// Address is a place in any country, and each part may be empty.
type Address struct {
	Street     string `json:"street"`
	Number     string `json:"number"`
	Extra      string `json:"extra"`
	District   string `json:"district"`
	City       string `json:"city"`
	Region     string `json:"region"`
	PostalCode string `json:"postalCode"`
}

// parts are the texts of the address, by the names that the history knows.
func (a *Address) parts() []addressPart {
	return []addressPart{
		{"postal_code", &a.PostalCode}, {"street", &a.Street}, {"number", &a.Number}, {"extra", &a.Extra},
		{"district", &a.District}, {"city", &a.City}, {"region", &a.Region},
	}
}

// Line is the address in one line, from the street to the postal code, without the country.
func (a Address) Line() string {
	parts := []string{strings.TrimSpace(a.Street + " " + a.Number), a.Extra, a.District, a.City, a.Region, a.PostalCode}

	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), ", ")
}

type addressPart struct {
	name string
	text *string
}

// Client is a client account.
type Client struct {
	ID string
	Params
	Archived bool
	// Logo is the address of its image, or empty.
	Logo string
	// GroupNames are those of Groups.
	GroupNames []string
	// Since is when the agency added it.
	Since time.Time
}

// Store reads and writes clients.
type Store struct{ db *sql.DB }

// NewStore returns a store that uses the application's pool.
func NewStore(db *sql.DB) *Store { return &Store{db} }

const selectClients = `
	SELECT p.id::text, p.kind, p.display_name, COALESCE(p.legal_name, ''), COALESCE(p.country_code, ''),
		COALESCE(d.value, ''), COALESCE(p.primary_email, ''), COALESCE(p.primary_phone, ''), p.status = 'inactive',
		COALESCE(g.checksum, ''), COALESCE(p.website, ''), COALESCE(p.locale, ''), COALESCE(p.default_currency, ''), COALESCE(p.timezone, ''),
		COALESCE(a.postal_code, ''), COALESCE(a.street, ''), COALESCE(a.number, ''), COALESCE(a.extra, ''), COALESCE(a.district, ''),
		COALESCE(a.city, ''), COALESCE(a.region, ''), pr.created_at
	FROM core.parties p
	JOIN core.party_roles pr ON pr.tenant_id = p.tenant_id AND pr.party_id = p.id AND pr.role_type = 'client'
	LEFT JOIN core.legal_identifiers d ON d.tenant_id = p.tenant_id AND d.party_id = p.id AND d.is_primary
		AND d.country_code = COALESCE(p.country_code, '` + unknownCountry + `')
	LEFT JOIN core.party_logos g ON g.tenant_id = p.tenant_id AND g.party_id = p.id
	LEFT JOIN core.party_addresses a ON a.tenant_id = p.tenant_id AND a.party_id = p.id AND a.label = 'main'
	WHERE p.tenant_id = $1 AND p.deleted_at IS NULL`

func (c *Client) scan(row interface{ Scan(...any) error }) error {
	var checksum string
	at := &c.Address
	err := row.Scan(&c.ID, &c.Kind, &c.Name, &c.LegalName, &c.Country, &c.Document, &c.Email, &c.Phone, &c.Archived, &checksum,
		&c.Website, &c.Locale, &c.Currency, &c.TimeZone,
		&at.PostalCode, &at.Street, &at.Number, &at.Extra, &at.District, &at.City, &at.Region, &c.Since)
	c.Logo = LogoPath(c.ID, checksum)

	return err
}

// Details returns these clients, without their tags and groups. Those that p does not see are missing.
func Details(ctx context.Context, tx *sql.Tx, p *auth.Principal, ids ...string) (map[string]*Client, error) {
	rows, err := tx.QueryContext(ctx, selectClients+` AND p.id = ANY($2::uuid[])`, p.TenantID, ids)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, c *Client) error { return c.scan(row) })
	byID := map[string]*Client{}
	for i := range found {
		byID[found[i].ID] = &found[i]
	}

	return byID, err
}

// Find returns a client, archived or not.
func (s *Store) Find(ctx context.Context, p *auth.Principal, id string) (*Client, error) {
	var c Client
	err := s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error { return c.find(ctx, tx, p, id) })
	if err != nil {
		return nil, err
	}

	return &c, nil
}

// Get returns a client inside a transaction, or auth.ErrNotFound when the person does not see it.
func Get(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) (*Client, error) {
	found := &Client{}

	return found, found.find(ctx, tx, p, id)
}

// Tags lists the tags of the agency.
func (s *Store) Tags(ctx context.Context, p *auth.Principal) (all []sdk.Tag, err error) {
	err = s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		all, err = tags.All(ctx, tx, p.TenantID)

		return err
	})

	return all, err
}

func (c *Client) find(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) error {
	if !isUUID(id) {
		return auth.ErrNotFound
	}
	err := c.scan(tx.QueryRowContext(ctx, selectClients+` AND p.id = $2`, p.TenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	if c.Tags, err = tagsOf(ctx, tx, p, ClientTags, id); err != nil {
		return err
	}
	groups, err := groupsOf(ctx, tx, p, id)
	c.Groups, c.GroupNames = []string{}, []string{}
	for _, group := range groups {
		c.Groups, c.GroupNames = append(c.Groups, group.ID), append(c.GroupNames, group.Name)
	}

	return err
}

func tagged(p *auth.Principal, entity string) tags.Of {
	return tags.Of{Tenant: p.TenantID, Entity: entity}
}

func tagsOf(ctx context.Context, tx *sql.Tx, p *auth.Principal, entity, id string) ([]string, error) {
	found, err := tagged(p, entity).Find(ctx, tx, id)
	names := []string{}
	for _, tag := range found[id] {
		names = append(names, tag.Name)
	}

	return names, err
}

// Create adds a client and returns its ID.
func (s *Store) Create(ctx context.Context, p *auth.Principal, params Params, ip string) (id string, err error) {
	err = s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		id, err = Create(ctx, tx, p, params, ip)

		return err
	})

	return id, err
}

// Create is [Store.Create] in a transaction of the person. Someone who does not see every client starts
// to work with the one that they create, or they could not open it. The caller checks CanEditClients.
func Create(ctx context.Context, tx *sql.Tx, p *auth.Principal, params Params, ip string) (string, error) {
	params = params.clean()
	if err := params.check(ctx, tx, p); err != nil {
		return "", err
	}
	id := sdk.NewID()
	// The client is out of their scope until it is assigned, so the system creates it.
	if err := rls.AsSystem(ctx, tx, func() error {
		if err := insertParty(ctx, tx, p, id, params); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.party_roles (tenant_id, party_id, role_type, created_by) VALUES ($1, $2, 'client', $3)`,
			p.TenantID, id, p.UserID); err != nil {
			return err
		}
		if p.DataScope != auth.DataScopeAll {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO core.party_assignments (tenant_id, party_id, membership_id, created_by) VALUES ($1, $2, $3, $4)`,
				p.TenantID, id, p.MembershipID, p.UserID); err != nil {
				return err
			}
		}

		if err := saveDocument(ctx, tx, p, id, "", params); err != nil {
			return err
		}
		if err := saveAddress(ctx, tx, p, id, params.Address); err != nil {
			return err
		}

		return setGroups(ctx, tx, p, id, params.Groups)
	}); err != nil {
		return "", fmt.Errorf("clients: create: %w", err)
	}
	if err := tagged(p, ClientTags).Set(ctx, tx, p.UserID, id, params.Tags); err != nil {
		return "", err
	}

	if err := publish(ctx, tx, p, id, sdk.TopicCreated, nil); err != nil {
		return "", err
	}

	return id, auth.Audit(ctx, tx, p.TenantID, p.UserID, "core.clients.created", "party", id, ip)
}

// Update changes a client.
func (s *Store) Update(ctx context.Context, p *auth.Principal, id string, params Params, ip string) error {
	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error { return Update(ctx, tx, p, id, params, ip) })
}

// Update is [Store.Update] in a transaction of the caller, who checks CanEditClients.
func Update(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, params Params, ip string) error {
	params = params.clean()
	before, err := lock(ctx, tx, p, id)
	if err != nil {
		return err
	}
	if err := params.check(ctx, tx, p, before.Currency); err != nil {
		return err
	}
	changed := before.changes(params)
	if !sameSet(before.Groups, params.Groups) {
		names, err := namesOfGroups(ctx, tx, p, params.Groups)
		if err != nil {
			return err
		}
		changed["groups"] = auth.Change{From: before.GroupNames, To: names}
		if err := setGroups(ctx, tx, p, id, params.Groups); err != nil {
			return err
		}
	}
	if len(changed) == 0 {
		return nil
	}
	if before.Address != params.Address {
		if err := saveAddress(ctx, tx, p, id, params.Address); err != nil {
			return err
		}
	}
	if err := updateParty(ctx, tx, p, id, params); err != nil {
		return err
	}
	if err := saveDocument(ctx, tx, p, id, before.Country, params); err != nil {
		return err
	}
	if err := tagged(p, ClientTags).Set(ctx, tx, p.UserID, id, params.Tags); err != nil {
		return err
	}

	return changed.record(ctx, tx, p, changedClient, id, "", ip)
}

// SetArchived takes a client out of the list of active ones, or brings it back. It answers
// sdk.ErrUnchanged for one that already is as it should be. The caller checks CanEditClients.
func SetArchived(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, archived bool, ip string) error {
	status, action, topic := "active", "core.clients.restored", TopicRestored
	if archived {
		status, action, topic = "inactive", "core.clients.archived", TopicArchived
	}
	before, err := lock(ctx, tx, p, id)
	if err != nil {
		return err
	}
	if before.Archived == archived {
		return sdk.ErrUnchanged
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.parties SET status = $3, updated_at = NOW(), updated_by = $4 WHERE tenant_id = $1 AND id = $2`,
		p.TenantID, id, status, p.UserID); err != nil {
		return err
	}
	if err := publish(ctx, tx, p, id, topic, nil); err != nil {
		return err
	}

	return auth.Audit(ctx, tx, p.TenantID, p.UserID, action, "party", id, ip)
}

// SetTags gives a client these tags. The caller checks CanEditClients.
func SetTags(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, names []string, ip string) error {
	before, err := lock(ctx, tx, p, id)
	if err != nil {
		return err
	}
	if err := tagged(p, ClientTags).Set(ctx, tx, p.UserID, id, names); err != nil {
		return err
	}

	return changes{"tags": {From: before.Tags, To: cleanTags(names)}}.record(ctx, tx, p, changedClient, id, "", ip)
}

// change runs fn on a client that nobody else changes meanwhile.
func (s *Store) change(ctx context.Context, p *auth.Principal, id string, fn func(context.Context, *sql.Tx, *Client) error) error {
	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		c, err := lock(ctx, tx, p, id)
		if err != nil {
			return err
		}

		return fn(ctx, tx, c)
	})
}

func lock(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) (*Client, error) {
	if err := lockParty(ctx, tx, p, id); err != nil {
		return nil, err
	}
	var c Client

	return &c, c.find(ctx, tx, p, id)
}

func (s *Store) read(ctx context.Context, p *auth.Principal, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, &sql.TxOptions{ReadOnly: true}, fn)
}

func (s *Store) write(ctx context.Context, p *auth.Principal, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, nil, fn)
}

func (params Params) clean() Params {
	for _, field := range []*string{
		&params.Name, &params.LegalName, &params.Country, &params.Document, &params.Email, &params.Phone, &params.Website,
		&params.Locale, &params.Currency, &params.TimeZone,
	} {
		*field = strings.TrimSpace(*field)
	}
	for _, part := range params.Address.parts() {
		*part.text = strings.TrimSpace(*part.text)
	}
	params.Website = CleanWebsite(params.Website)
	params.Groups = slices.Compact(slices.Sorted(slices.Values(params.Groups)))
	if params.Kind == Person {
		params.LegalName = ""
	}
	params.Tags = cleanTags(params.Tags)
	if DocumentKey(params.Document) == "" {
		params.Document = ""
	}

	return params
}

// cleanTags drops repeated names, whatever their case.
func cleanTags(names []string) []string {
	clean := []string{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" && !slices.ContainsFunc(clean, func(other string) bool { return strings.EqualFold(other, name) }) {
			clean = append(clean, name)
		}
	}

	return clean
}

func sameTags(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(name string) bool {
		return !slices.ContainsFunc(b, func(other string) bool { return strings.EqualFold(other, name) })
	})
}

// changes are the fields that differ, by their names.
type changes map[string]auth.Change

// record keeps what a client or a contact had before. The audit trail gets only the names of the fields,
// because it outlives them and nobody can erase it: the values leave with whom they are about. clientID is
// the client of a contact, or empty.
func (c changes) record(ctx context.Context, tx *sql.Tx, p *auth.Principal, action, id, clientID, ip string) error {
	values, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.party_changes (id, tenant_id, party_id, client_id, changes, created_by)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6)`, sdk.NewID(), p.TenantID, id, clientID, string(values), p.UserID); err != nil {
		return err
	}
	details := map[string]any{"fields": slices.Sorted(maps.Keys(c))}
	if clientID != "" {
		details["client_id"] = clientID
	} else if action == changedClient {
		if err := publish(ctx, tx, p, id, sdk.TopicChanged, map[string]any{"fields": details["fields"]}); err != nil {
			return err
		}
	}

	return auth.AuditChange(ctx, tx, p, action, "party", id, ip, details)
}

// RecordChannel keeps what a channel of a client was and is now, as texts, in its history. An empty one was not there, or is not
// any more. tx is of the system, because a contact may have changed it in the portal.
func RecordChannel(ctx context.Context, tx *sql.Tx, p *auth.Principal, client, from, to, ip string) error {
	return changes{"channels": {From: from, To: to}}.record(ctx, tx, p, changedClient, client, "", ip)
}

func (params Params) changes(to Params) changes {
	changed := changes{}
	for _, field := range []struct {
		name     string
		from, to string
	}{
		{"kind", string(params.Kind), string(to.Kind)},
		{"name", params.Name, to.Name},
		{"legal_name", params.LegalName, to.LegalName},
		{"country", params.Country, to.Country},
		{"document", params.Document, to.Document},
		{"email", params.Email, to.Email},
		{"phone", params.Phone, to.Phone},
		{"website", params.Website, to.Website},
		{"locale", params.Locale, to.Locale},
		{"currency", params.Currency, to.Currency},
		{"time_zone", params.TimeZone, to.TimeZone},
	} {
		if field.from != field.to {
			changed[field.name] = auth.Change{From: field.from, To: field.to}
		}
	}
	theirs := to.Address.parts()
	for i, part := range params.Address.parts() {
		if *part.text != *theirs[i].text {
			changed[part.name] = auth.Change{From: *part.text, To: *theirs[i].text}
		}
	}
	if !sameTags(params.Tags, to.Tags) {
		changed["tags"] = auth.Change{From: params.Tags, To: to.Tags}
	}

	return changed
}

func insertParty(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, params Params) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.parties (id, tenant_id, kind, display_name, legal_name, country_code, primary_email, primary_phone,
			website, locale, default_currency, timezone, created_by, updated_by)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), NULLIF($7, ''), NULLIF($8, ''),
			NULLIF($9, ''), NULLIF($10, ''), NULLIF($11, ''), NULLIF($12, ''), $13, $13)`,
		id, p.TenantID, params.Kind, params.Name, params.LegalName, params.Country, params.Email, params.Phone,
		params.Website, params.Locale, params.Currency, params.TimeZone, p.UserID)

	return err
}

func updateParty(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, params Params) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE core.parties SET kind = $3, display_name = $4, legal_name = NULLIF($5, ''), country_code = NULLIF($6, ''),
			primary_email = NULLIF($7, ''), primary_phone = NULLIF($8, ''), website = NULLIF($9, ''), locale = NULLIF($10, ''),
			default_currency = NULLIF($11, ''), timezone = NULLIF($12, ''), updated_at = NOW(), updated_by = $13
		WHERE tenant_id = $1 AND id = $2`,
		p.TenantID, id, params.Kind, params.Name, params.LegalName, params.Country, params.Email, params.Phone,
		params.Website, params.Locale, params.Currency, params.TimeZone, p.UserID)

	return err
}

// saveAddress keeps the main address of a client, or takes it away when every part is empty.
func saveAddress(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, at Address) error {
	if at == (Address{}) {
		_, err := tx.ExecContext(ctx, `
			DELETE FROM core.party_addresses WHERE tenant_id = $1 AND party_id = $2 AND label = 'main'`, p.TenantID, id)

		return err
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.party_addresses (tenant_id, party_id, postal_code, street, number, extra, district, city, region, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (tenant_id, party_id, label) DO UPDATE SET postal_code = $3, street = $4, number = $5, extra = $6, district = $7,
			city = $8, region = $9, updated_by = $10, updated_at = NOW()`,
		p.TenantID, id, at.PostalCode, at.Street, at.Number, at.Extra, at.District, at.City, at.Region, p.UserID)

	return err
}

func lockParty(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) error {
	if !isUUID(id) {
		return auth.ErrNotFound
	}
	_, err := tx.ExecContext(ctx, `SELECT 1 FROM core.parties WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, p.TenantID, id)

	return err
}

// saveDocument keeps the main document of a client in its country, which was oldCountry before. Other
// documents stay as they are.
func saveDocument(ctx context.Context, tx *sql.Tx, p *auth.Principal, id, oldCountry string, params Params) error {
	from, to := cmp.Or(oldCountry, unknownCountry), cmp.Or(params.Country, unknownCountry)
	if params.Document == "" {
		_, err := tx.ExecContext(ctx, `
			DELETE FROM core.legal_identifiers WHERE tenant_id = $1 AND party_id = $2 AND is_primary AND country_code = $3`,
			p.TenantID, id, from)

		return err
	}
	// The kind that a Country Pack gave is only right for its country, and for this number.
	res, err := tx.ExecContext(ctx, `
		UPDATE core.legal_identifiers SET value = $5, country_code = $4, kind = COALESCE(NULLIF($8, ''), CASE WHEN $7::boolean THEN kind ELSE 'tax_id' END),
			updated_at = NOW(), updated_by = $6
		WHERE tenant_id = $1 AND party_id = $2 AND is_primary AND country_code = $3`,
		p.TenantID, id, from, to, params.Document, p.UserID, from == to, params.DocumentKind)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	documentID, err := auth.NewUUIDv7()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO core.legal_identifiers (id, tenant_id, party_id, country_code, kind, value, is_primary, created_by, updated_by)
		VALUES ($1, $2, $3, $4, COALESCE(NULLIF($7, ''), 'tax_id'), $5, TRUE, $6, $6)`, documentID, p.TenantID, id, to, params.Document, p.UserID, params.DocumentKind)

	return err
}

// DocumentKey is a document as the database compares it: without punctuation.
func DocumentKey(text string) string { return sdk.NumberKey(text) }

func isUUID(id string) bool { return sdk.IsID(id) }
