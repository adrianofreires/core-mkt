package clients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/entity"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// ContactParams is what the agency writes about a contact. Only the name is required.
type ContactParams struct {
	Name     string
	JobTitle string
	Email    string
	Phone    string
	// Locale is the language of this person, or empty for that of the client.
	Locale string
	Tags   []string
	// Main makes them the one who speaks for the client. The one who already is stays until there is another.
	Main bool
	// Photo is a file with a new image, or nil to keep the one that is there. RemovePhoto takes it away.
	Photo       []byte
	RemovePhoto bool
}

// Contact is a person who speaks for a client. Being one gives no access to the Client Portal: somebody invites them
// (EM-89).
type Contact struct {
	ID string
	ContactParams
	// Face is the address of the photo, or empty.
	Face string
}

const selectContacts = `
	SELECT c.id::text, c.display_name, COALESCE(r.job_title, ''), COALESCE(c.primary_email, ''), COALESCE(c.primary_phone, ''),
		COALESCE(c.locale, ''), r.is_primary, COALESCE(g.checksum, '')
	FROM core.party_relationships r
	JOIN core.parties c ON c.tenant_id = r.tenant_id AND c.id = r.source_party_id
	LEFT JOIN core.party_logos g ON g.tenant_id = c.tenant_id AND g.party_id = c.id
	WHERE r.tenant_id = $1 AND r.target_party_id = $2 AND r.relation_type = 'contact_of' AND c.deleted_at IS NULL`

func (c *Contact) scan(row interface{ Scan(...any) error }) error {
	var checksum string
	err := row.Scan(&c.ID, &c.Name, &c.JobTitle, &c.Email, &c.Phone, &c.Locale, &c.Main, &checksum)
	c.Face = LogoPath(c.ID, checksum)

	return err
}

// Contacts lists the contacts of a client: the main one, and then the others in the order of their names.
func (s *Store) Contacts(ctx context.Context, p *auth.Principal, clientID string) ([]Contact, error) {
	var contacts []Contact
	err := s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := new(Client).find(ctx, tx, p, clientID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, selectContacts+` ORDER BY r.is_primary DESC, LOWER(c.display_name), c.id`, p.TenantID, clientID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Contact
			if err := c.scan(rows); err != nil {
				return err
			}
			contacts = append(contacts, c)
		}

		return rows.Err()
	})

	return contacts, err
}

// MainContacts returns who speaks for each of these clients. One that p does not see is missing.
func MainContacts(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientIDs ...string) (map[string]Contact, error) {
	type pair struct {
		client string
		Contact
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT r.target_party_id::text, c.id::text, c.display_name, COALESCE(c.primary_email, ''), COALESCE(c.primary_phone, ''), COALESCE(g.checksum, '')
		FROM core.party_relationships r
		JOIN core.parties c ON c.tenant_id = r.tenant_id AND c.id = r.source_party_id AND c.deleted_at IS NULL
		LEFT JOIN core.party_logos g ON g.tenant_id = c.tenant_id AND g.party_id = c.id
		WHERE r.tenant_id = $1 AND r.is_primary AND r.target_party_id = ANY($2::uuid[])`, p.TenantID, clientIDs)
	pairs, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *pair) error {
		var checksum string
		err := row.Scan(&one.client, &one.ID, &one.Name, &one.Email, &one.Phone, &checksum)
		one.Face = LogoPath(one.ID, checksum)

		return err
	})
	found := map[string]Contact{}
	for _, one := range pairs {
		found[one.client] = one.Contact
	}

	return found, err
}

// Contact returns a contact of a client.
func (s *Store) Contact(ctx context.Context, p *auth.Principal, clientID, id string) (*Contact, error) {
	var c Contact
	err := s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error { return c.find(ctx, tx, p, clientID, id) })
	if err != nil {
		return nil, err
	}

	return &c, nil
}

// FindContact returns a contact of a client that p sees, both locked until the end of the transaction of the person.
func FindContact(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID, id string) (*Contact, error) {
	if err := lockParty(ctx, tx, p, clientID); err != nil {
		return nil, err
	}
	if err := lockParty(ctx, tx, p, id); err != nil {
		return nil, err
	}
	c := &Contact{}

	return c, c.find(ctx, tx, p, clientID, id)
}

func (c *Contact) find(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID, id string) error {
	if !isUUID(id) {
		return auth.ErrNotFound
	}
	// Someone may see a contact that they added to a client that is no longer theirs.
	if err := new(Client).find(ctx, tx, p, clientID); err != nil {
		return err
	}
	err := c.scan(tx.QueryRowContext(ctx, selectContacts+` AND c.id = $3`, p.TenantID, clientID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return auth.ErrNotFound
	}
	if err != nil {
		return err
	}
	c.Tags, err = tagsOf(ctx, tx, p, ContactTags, id)

	return err
}

// AddContact adds a person to a client.
func (s *Store) AddContact(ctx context.Context, p *auth.Principal, clientID string, params ContactParams, ip string) error {
	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		_, err := AddContact(ctx, tx, p, clientID, params, ip)

		return err
	})
}

// AddContact is [Store.AddContact] in a transaction of the person, and returns the ID of the contact. The
// caller checks CanEditClients.
func AddContact(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID string, params ContactParams, ip string) (string, error) {
	params = params.clean()
	if err := params.check(); err != nil {
		return "", err
	}
	id := sdk.NewID()
	// Nobody else becomes the first contact meanwhile.
	if err := lockParty(ctx, tx, p, clientID); err != nil {
		return "", err
	}
	if err := new(Client).find(ctx, tx, p, clientID); err != nil {
		return "", err
	}
	// The person sees the client, but not yet a contact without one, so the system creates it.
	if err := rls.AsSystem(ctx, tx, func() error {
		if err := insertParty(ctx, tx, p, id, params.party()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.party_relationships (tenant_id, source_party_id, target_party_id, relation_type, job_title, is_primary, created_by, updated_by)
			SELECT $1, $2, $3, 'contact_of', NULLIF($4, ''),
				NOT EXISTS (SELECT 1 FROM core.party_relationships WHERE tenant_id = $1 AND target_party_id = $3 AND is_primary), $5, $5`,
			p.TenantID, id, clientID, params.JobTitle, p.UserID)
		if err != nil || !params.Main {
			return err
		}

		return makeMain(ctx, tx, p, clientID, id)
	}); err != nil {
		return "", fmt.Errorf("clients: add a contact: %w", err)
	}
	if err := tagged(p, ContactTags).Set(ctx, tx, p.UserID, id, params.Tags); err != nil {
		return "", err
	}
	if len(params.Photo) > 0 {
		if err := saveImage(ctx, tx, p, id, params.Photo, picture.DrawFace); err != nil {
			return "", err
		}
	}

	return id, auth.AuditChange(ctx, tx, p, "core.contacts.created", "party", id, ip, map[string]any{"client_id": clientID})
}

// UpdateContact changes a contact.
func (s *Store) UpdateContact(ctx context.Context, p *auth.Principal, clientID, id string, params ContactParams, ip string) error {
	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		return UpdateContact(ctx, tx, p, clientID, id, params, ip)
	})
}

// UpdateContact is [Store.UpdateContact] in a transaction of the caller, who checks CanEditClients.
func UpdateContact(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID, id string, params ContactParams, ip string) error {
	params = params.clean()
	if err := params.check(); err != nil {
		return err
	}
	if err := lockParty(ctx, tx, p, clientID); err != nil {
		return err
	}
	if err := lockParty(ctx, tx, p, id); err != nil {
		return err
	}
	var before Contact
	if err := before.find(ctx, tx, p, clientID, id); err != nil {
		return err
	}
	if err := before.changePhoto(ctx, tx, p, clientID, params, ip); err != nil {
		return err
	}
	if params.Main {
		if err := before.lead(ctx, tx, p, clientID, ip); err != nil {
			return err
		}
	}
	changed := before.party().changes(params.party())
	if before.JobTitle != params.JobTitle {
		changed["job_title"] = auth.Change{From: before.JobTitle, To: params.JobTitle}
	}
	if len(changed) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.parties SET display_name = $3, primary_email = NULLIF($4, ''), primary_phone = NULLIF($5, ''),
			locale = NULLIF($6, ''), updated_at = NOW(), updated_by = $7
		WHERE tenant_id = $1 AND id = $2`, p.TenantID, id, params.Name, params.Email, params.Phone, params.Locale, p.UserID); err != nil {
		return err
	}
	if !strings.EqualFold(before.Email, params.Email) { // Whoever proved the address before may not have this one.
		if err := rls.AsSystem(ctx, tx, func() error { return guest.EndSessions(ctx, tx, p.TenantID, id) }); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.party_relationships SET job_title = NULLIF($4, ''), updated_at = NOW(), updated_by = $5
		WHERE tenant_id = $1 AND source_party_id = $2 AND target_party_id = $3 AND relation_type = 'contact_of'`,
		p.TenantID, id, clientID, params.JobTitle, p.UserID); err != nil {
		return err
	}
	if err := tagged(p, ContactTags).Set(ctx, tx, p.UserID, id, params.Tags); err != nil {
		return err
	}

	return changed.record(ctx, tx, p, "core.contacts.changed", id, clientID, ip)
}

// SetContactTags gives a contact these tags. The caller checks CanEditClients.
func SetContactTags(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID, id string, names []string, ip string) error {
	if err := lockParty(ctx, tx, p, id); err != nil {
		return err
	}
	var before Contact
	if err := before.find(ctx, tx, p, clientID, id); err != nil {
		return err
	}
	if err := tagged(p, ContactTags).Set(ctx, tx, p.UserID, id, names); err != nil {
		return err
	}

	return changes{"tags": {From: before.Tags, To: cleanTags(names)}}.record(ctx, tx, p, "core.contacts.changed", id, clientID, ip)
}

// RemoveContact deletes a contact for good. A person who is still something else to the agency, such
// as a contact of another client, only leaves this one.
//
// next becomes the main contact in the place of the one who leaves, or the first of the others when it is empty.
func (s *Store) RemoveContact(ctx context.Context, p *auth.Principal, clientID, id, next, ip string) error {
	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if next != "" && next != id {
			if err := lockParty(ctx, tx, p, clientID); err != nil {
				return err
			}
			var leaving, heir Contact
			if err := errors.Join(leaving.find(ctx, tx, p, clientID, id), heir.find(ctx, tx, p, clientID, next)); err != nil {
				return err
			}
			if leaving.Main {
				if err := heir.lead(ctx, tx, p, clientID, ip); err != nil {
					return err
				}
			}
		}

		return RemoveContact(ctx, tx, p, id, []string{clientID}, ip)
	})
}

// RemoveContact is [Store.RemoveContact] for several clients of the same contact. The caller checks
// CanEditClients.
func RemoveContact(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, clientIDs []string, ip string) error {
	for _, clientID := range clientIDs {
		if err := lockParty(ctx, tx, p, clientID); err != nil {
			return err
		}
		if err := new(Contact).find(ctx, tx, p, clientID, id); err != nil {
			return err
		}
	}
	var gone int64
	// The rest of what the person is may be out of p's sight.
	if err := rls.AsSystem(ctx, tx, func() error {
		if err := auth.EndPortalAccess(ctx, tx, p.TenantID, id, clientIDs); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM core.party_relationships
			WHERE tenant_id = $1 AND source_party_id = $2 AND target_party_id = ANY($3::uuid[]) AND relation_type = 'contact_of'`,
			p.TenantID, id, clientIDs); err != nil {
			return err
		}
		if err := keepMain(ctx, tx, p, clientIDs); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			DELETE FROM core.parties p
			WHERE p.tenant_id = $1 AND p.id = $2
			  AND NOT EXISTS (SELECT 1 FROM core.party_roles r WHERE r.tenant_id = p.tenant_id AND r.party_id = p.id)
			  AND NOT EXISTS (SELECT 1 FROM core.party_relationships r WHERE r.tenant_id = p.tenant_id AND p.id IN (r.source_party_id, r.target_party_id))`,
			p.TenantID, id)
		if err != nil {
			return err
		}
		gone, err = res.RowsAffected()

		return err
	}); err != nil {
		return fmt.Errorf("clients: remove a contact: %w", err)
	}
	if gone > 0 {
		if err := entity.Forget(ctx, tx, p.TenantID, ContactTags, id); err != nil {
			return err
		}
	}
	for _, clientID := range clientIDs {
		if err := auth.AuditChange(ctx, tx, p, "core.contacts.removed", "party", id, ip, map[string]any{"client_id": clientID}); err != nil {
			return err
		}
	}

	return nil
}

func (params ContactParams) clean() ContactParams {
	for _, field := range []*string{&params.Name, &params.JobTitle, &params.Email, &params.Phone, &params.Locale} {
		*field = strings.TrimSpace(*field)
	}
	params.Tags = cleanTags(params.Tags)

	return params
}

func (params ContactParams) check() error {
	if params.Locale != "" && !slices.Contains(i18n.Core().Locales(), params.Locale) {
		return &sdk.FieldError{Field: "locale", Key: "core.form.choose"}
	}

	return nil
}

func (params ContactParams) party() Params {
	return Params{Kind: Person, Name: params.Name, Email: params.Email, Phone: params.Phone, Locale: params.Locale, Tags: params.Tags}
}

// SetMain makes a contact the one who speaks for a client. The caller checks CanEditClients.
func (s *Store) SetMain(ctx context.Context, p *auth.Principal, clientID, id, ip string) error {
	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := lockParty(ctx, tx, p, clientID); err != nil {
			return err
		}
		var c Contact
		if err := c.find(ctx, tx, p, clientID, id); err != nil {
			return err
		}

		return c.lead(ctx, tx, p, clientID, ip)
	})
}

// lead makes c the main contact of a client that is locked.
func (c *Contact) lead(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID, ip string) error {
	if c.Main {
		return nil
	}
	// The one before may be out of the sight of the person.
	if err := rls.AsSystem(ctx, tx, func() error { return makeMain(ctx, tx, p, clientID, c.ID) }); err != nil {
		return fmt.Errorf("clients: change the main contact: %w", err)
	}

	return auth.AuditChange(ctx, tx, p, "core.contacts.main_changed", "party", c.ID, ip, map[string]any{"client_id": clientID})
}

// makeMain runs as the system. An index allows one main contact, so the one before leaves first.
func makeMain(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID, id string) error {
	for _, statement := range []string{
		`UPDATE core.party_relationships SET is_primary = FALSE
			WHERE tenant_id = $1 AND target_party_id = $2 AND is_primary AND source_party_id <> $3`,
		`UPDATE core.party_relationships SET is_primary = TRUE
			WHERE tenant_id = $1 AND target_party_id = $2 AND source_party_id = $3 AND relation_type = 'contact_of'`,
	} {
		if _, err := tx.ExecContext(ctx, statement, p.TenantID, clientID, id); err != nil {
			return err
		}
	}

	return nil
}

// keepMain gives a main contact, the first by name, to those of the clients that lost theirs. It runs as the system.
func keepMain(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientIDs []string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE core.party_relationships r SET is_primary = TRUE
		FROM (
			SELECT DISTINCT ON (o.target_party_id) o.target_party_id, o.source_party_id
			FROM core.party_relationships o JOIN core.parties c ON c.tenant_id = o.tenant_id AND c.id = o.source_party_id AND c.deleted_at IS NULL
			WHERE o.tenant_id = $1 AND o.target_party_id = ANY($2::uuid[]) AND o.relation_type = 'contact_of'
			  AND NOT EXISTS (SELECT 1 FROM core.party_relationships m WHERE m.tenant_id = $1 AND m.target_party_id = o.target_party_id AND m.is_primary)
			ORDER BY o.target_party_id, LOWER(c.display_name), c.id
		) next
		WHERE r.tenant_id = $1 AND r.relation_type = 'contact_of' AND r.target_party_id = next.target_party_id AND r.source_party_id = next.source_party_id`,
		p.TenantID, clientIDs)

	return err
}

// OwnPhoto returns the address of the photo of the contact who is in the portal, below path, or nothing.
func (s *Store) OwnPhoto(ctx context.Context, p *auth.Principal, path string) (address string, err error) {
	if p.ContactID == "" || p.IsPreview {
		return "", nil
	}

	return s.addressOf(ctx, p, p.ContactID, path)
}

// OwnImage returns the photo at an address of [Store.OwnPhoto], only to the person in it.
func (s *Store) OwnImage(ctx context.Context, p *auth.Principal, checksum string) (drawn []byte, err error) {
	if p.ContactID == "" || p.IsPreview {
		return nil, auth.ErrNotFound
	}

	return s.imageOf(ctx, p, p.ContactID, checksum)
}

// OwnLogo returns the address of the logo of the client whose portal this is, below path, or nothing. Whoever
// previews sees it too, because it is of the company, and not of a person.
func (s *Store) OwnLogo(ctx context.Context, p *auth.Principal, path string) (address string, err error) {
	return s.addressOf(ctx, p, p.PartyID, path)
}

// OwnLogoImage returns the logo at an address of [Store.OwnLogo], only in the portal of that client.
func (s *Store) OwnLogoImage(ctx context.Context, p *auth.Principal, checksum string) (drawn []byte, err error) {
	return s.imageOf(ctx, p, p.PartyID, checksum)
}

// addressOf reads as the system: id comes from the session, never from the request.
func (s *Store) addressOf(ctx context.Context, p *auth.Principal, id, path string) (address string, err error) {
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		var checksum string
		err := tx.QueryRowContext(ctx, `SELECT checksum FROM core.party_logos WHERE tenant_id = $1 AND party_id = $2`, p.TenantID, id).Scan(&checksum)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		address = path + "/" + checksum

		return err
	})

	return address, err
}

// imageOf reads as the system: id comes from the session, never from the request.
func (s *Store) imageOf(ctx context.Context, p *auth.Principal, id, checksum string) (drawn []byte, err error) {
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT image FROM core.party_logos WHERE tenant_id = $1 AND party_id = $2 AND checksum = $3`, p.TenantID, id, checksum).Scan(&drawn)
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrNotFound
		}

		return err
	})

	return drawn, err
}

// SaveOwnPhoto changes the photo that a contact has in the record of the agency. tx is of the system, and p is the contact.
func SaveOwnPhoto(ctx context.Context, tx *sql.Tx, p *auth.Principal, photo []byte, remove bool, ip string) error {
	if p.ContactID == "" || p.IsPreview {
		return auth.ErrForbidden
	}

	return (&Contact{ID: p.ContactID, Face: "?"}).changePhoto(ctx, tx, p, p.PartyID, ContactParams{Photo: photo, RemovePhoto: remove}, ip)
}

// changePhoto saves the new photo of c, or takes away the one that it has.
func (c *Contact) changePhoto(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID string, params ContactParams, ip string) error {
	action := "core.contacts.photo_changed"
	switch {
	case len(params.Photo) > 0:
		if err := saveImage(ctx, tx, p, c.ID, params.Photo, picture.DrawFace); err != nil {
			return err
		}
	case params.RemovePhoto && c.Face != "":
		if err := dropImage(ctx, tx, p, c.ID); err != nil {
			return err
		}
		action = "core.contacts.photo_removed"
	default:
		return nil
	}

	return auth.AuditChange(ctx, tx, p, action, "party", c.ID, ip, map[string]any{"client_id": clientID})
}
