package clients

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
)

// MaxHistory is how many changes the history of a client has, the newest ones.
const MaxHistory = 100

// Deed is what someone did, which the page turns into a sentence.
type Deed string

// What the history of a client tells.
const (
	Changed        Deed = "changed"
	Archived       Deed = "archived"
	Restored       Deed = "restored"
	LogoChanged    Deed = "logo_changed"
	LogoRemoved    Deed = "logo_removed"
	Assigned       Deed = "assigned"
	Unassigned     Deed = "unassigned"
	ContactCreated Deed = "contact_created"
	ContactChanged Deed = "contact_changed"
	ContactRemoved Deed = "contact_removed"
	MainChanged    Deed = "main_changed"
	PhotoChanged   Deed = "photo_changed"
	PhotoRemoved   Deed = "photo_removed"
	Created        Deed = "created"
	FileAdded      Deed = "file_added"
	FileDeleted    Deed = "file_deleted"
	FileRestored   Deed = "file_restored"
	BrandLogos     Deed = "brand_logos"
	BrandRules     Deed = "brand_rules"
	BrandColors    Deed = "brand_colors"
	BrandFonts     Deed = "brand_fonts"
	BrandStyle     Deed = "brand_style"
	BrandVoice     Deed = "brand_voice"
	BrandMore      Deed = "brand_more"

	PortalInvited     Deed = "portal_invited"
	PortalRenewed     Deed = "portal_renewed"
	PortalCanceled    Deed = "portal_canceled"
	PortalUncanceled  Deed = "portal_uncanceled"
	PortalAreas       Deed = "portal_areas"
	PortalMails       Deed = "portal_mails"
	PortalSuspended   Deed = "portal_suspended"
	PortalRestored    Deed = "portal_restored"
	PortalFactorReset Deed = "portal_factor_reset"

	CompanyAsked     Deed = "company_asked"
	CompanyCanceled  Deed = "company_canceled"
	CompanyAnswered  Deed = "company_answered"
	CompanyConfirmed Deed = "company_confirmed"

	ChannelShown   Deed = "channel_shown"
	ChannelHidden  Deed = "channel_hidden"
	ChannelsOpened Deed = "channels_opened"
	ChannelsClosed Deed = "channels_closed"
)

// deeds are the entries of the audit trail that the history tells. Changes to fields are not here, because
// core.party_changes has them with their values.
var deeds = map[string]Deed{
	"core.clients.created":      Created,
	"core.clients.archived":     Archived,
	"core.clients.restored":     Restored,
	"core.clients.logo_changed": LogoChanged,
	"core.clients.logo_removed": LogoRemoved,
	"core.clients.assigned":     Assigned,
	"core.contacts.created":     ContactCreated,
	"core.contacts.removed":     ContactRemoved,

	"core.files.added":    FileAdded,
	"core.files.deleted":  FileDeleted,
	"core.files.restored": FileRestored,

	"core.brand.logos_changed":  BrandLogos,
	"core.brand.rules_changed":  BrandRules,
	"core.brand.colors_changed": BrandColors,
	"core.brand.fonts_changed":  BrandFonts,
	"core.brand.style_changed":  BrandStyle,
	"core.brand.voice_changed":  BrandVoice,
	"core.brand.more_changed":   BrandMore,

	"core.portal.contact_invited":     PortalInvited,
	"core.portal.invitation_renewed":  PortalRenewed,
	"core.portal.invitation_canceled": PortalCanceled,
	"core.portal.invitation_restored": PortalUncanceled,
	"core.portal.areas_changed":       PortalAreas,
	"core.portal.mail_chosen":         PortalMails,
	"core.portal.contact_suspended":   PortalSuspended,
	"core.portal.contact_restored":    PortalRestored,
	"core.portal.second_factor_reset": PortalFactorReset,

	"core.company.asked":     CompanyAsked,
	"core.company.canceled":  CompanyCanceled,
	"core.company.answered":  CompanyAnswered,
	"core.company.confirmed": CompanyConfirmed,

	"core.channels.shown":  ChannelShown,
	"core.channels.hidden": ChannelHidden,
	"core.channels.opened": ChannelsOpened,
	"core.channels.closed": ChannelsClosed,

	"core.contacts.main_changed":  MainChanged,
	"core.contacts.photo_changed": PhotoChanged,
	"core.contacts.photo_removed": PhotoRemoved,
}

// fieldOrder is that of the forms.
var fieldOrder = []string{
	"kind", "name", "legal_name", "document", "job_title", "phone", "email", "website", "groups", "tags",
	"country", "postal_code", "street", "number", "extra", "district", "city", "region", "locale", "currency", "time_zone", "channels",
}

// Past is a change to a client, or to one of its contacts.
type Past struct {
	ID string
	At time.Time
	// Person is who did it, or empty when their user no longer exists.
	Person string
	Deed   Deed
	// Names are those of the contact, or of who started or stopped working with the client. A contact that
	// is no longer of the client has none.
	Names  []string
	Fields []FieldChange
}

// FieldChange is a field before and after. Only tags and groups have more than one value, and an empty field has none.
type FieldChange struct {
	Field    string
	From, To []string
}

// History lists the changes to a client and to its contacts, the newest first, and says whether there are
// older ones. Who works with the client appears only for whoever may choose it.
func (s *Store) History(ctx context.Context, p *auth.Principal, clientID string) (history []Past, older bool, err error) {
	err = s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := new(Client).find(ctx, tx, p, clientID); err != nil {
			return err
		}
		// Someone who only sees what they created may see a client without some of its contacts.
		contacts, err := contactsInSight(ctx, tx, p, clientID)
		if err != nil {
			return err
		}

		// The policies hide the audit trail from whoever does not see every client.
		return rls.WithWholeScope(ctx, tx, func() error {
			fields, err := fieldHistory(ctx, tx, p, clientID, contacts)
			if err != nil {
				return err
			}
			others, err := deedHistory(ctx, tx, p, clientID, contacts)
			history = append(fields, others...)

			return err
		})
	})
	if err != nil {
		return nil, false, fmt.Errorf("clients: history: %w", err)
	}
	slices.SortStableFunc(history, func(a, b Past) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID)) })
	if len(history) > MaxHistory {
		return history[:MaxHistory], true, nil
	}

	return history, false, nil
}

func contactsInSight(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID string) (ids []string, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT c.id FROM (`+selectContacts+`) c`, p.TenantID, clientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids = []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// fieldHistory has the changes to the fields of a client and of these contacts, which it has now. A contact of
// two clients has one phone but two job titles, and that of the other client stays out.
func fieldHistory(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID string, contacts []string) ([]Past, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT h.id::text, h.created_at, COALESCE(u.full_name, ''), h.party_id = $2, c.display_name, h.kept
		FROM (
			SELECT id, created_at, created_by, party_id, tenant_id,
				CASE WHEN party_id = $2 OR client_id = $2 THEN changes ELSE changes - 'job_title' END AS kept
			FROM core.party_changes
			WHERE tenant_id = $1 AND (party_id = $2 OR party_id = ANY($4::uuid[]))
		) h
		JOIN core.parties c ON c.tenant_id = h.tenant_id AND c.id = h.party_id AND c.deleted_at IS NULL
		LEFT JOIN core.users u ON u.id = h.created_by
		WHERE h.kept <> '{}'
		ORDER BY h.created_at DESC, h.id DESC LIMIT $3`, p.TenantID, clientID, MaxHistory+1, contacts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var history []Past
	for rows.Next() {
		var (
			past    = Past{Deed: ContactChanged}
			client  bool
			name    string
			changes []byte
		)
		if err := rows.Scan(&past.ID, &past.At, &past.Person, &client, &name, &changes); err != nil {
			return nil, err
		}
		if past.Fields, err = fieldChanges(changes); err != nil {
			return nil, err
		}
		if client {
			past.Deed = Changed
		} else {
			past.Names = []string{name}
		}
		history = append(history, past)
	}

	return history, rows.Err()
}

func fieldChanges(raw []byte) ([]FieldChange, error) {
	var changed map[string]auth.Change
	if err := json.Unmarshal(raw, &changed); err != nil {
		return nil, err
	}
	fields := make([]FieldChange, 0, len(changed))
	for _, name := range fieldOrder {
		if change, found := changed[name]; found {
			fields = append(fields, FieldChange{name, valuesOf(change.From), valuesOf(change.To)})
		}
	}

	return fields, nil
}

// valuesOf reads a value of core.party_changes, which is a text or, for tags, a list.
func valuesOf(value any) []string {
	values := []string{}
	switch value := value.(type) {
	case string:
		if value != "" {
			values = append(values, value)
		}
	case []any:
		for _, one := range value {
			if text, ok := one.(string); ok {
				values = append(values, text)
			}
		}
	}

	return values
}

// deedHistory has what the audit trail tells about a client and its contacts. One who is no longer a contact
// has no name, and only whoever sees every contact of the client, or did it, learns that there was one.
func deedHistory(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientID string, contacts []string) ([]Past, error) {
	actions := []string{}
	for action, deed := range deeds {
		if deed != Assigned || p.CanAssignClients() {
			actions = append(actions, action)
		}
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT a.id::text, a.occurred_at, COALESCE(u.full_name, ''), a.action,
			JSONB_BUILD_OBJECT(
				'contact', ARRAY(SELECT c.display_name FROM core.parties c WHERE c.tenant_id = a.tenant_id AND c.id = a.entity_id AND c.id = ANY($5::uuid[])),
				'added', `+namesIn("added_membership_ids")+`,
				'removed', `+namesIn("removed_membership_ids")+`)
		FROM core.audit_logs a LEFT JOIN core.users u ON u.id = a.actor_user_id
		WHERE a.tenant_id = $1 AND a.entity_type = 'party' AND a.action = ANY($3)
			AND (a.entity_id = $2 OR (a.diff_redacted ? 'client_id' AND a.diff_redacted->>'client_id' = $2::text
				AND (a.entity_id = ANY($5::uuid[]) OR $6 OR a.actor_user_id = $7)))
		ORDER BY a.occurred_at DESC, a.id DESC LIMIT $4`, p.TenantID, clientID, actions, MaxHistory+1, contacts,
		slices.Contains([]auth.DataScope{auth.DataScopeAll, auth.DataScopeAssignedAccounts}, p.DataScope), p.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var history []Past
	for rows.Next() {
		var (
			past   Past
			action string
			raw    []byte
			names  struct{ Contact, Added, Removed []string }
		)
		if err := rows.Scan(&past.ID, &past.At, &past.Person, &action, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &names); err != nil {
			return nil, err
		}
		past.Deed = deeds[action]
		if past.Deed != Assigned {
			past.Names = names.Contact
			history = append(history, past)

			continue
		}
		// One change to the team tells who came and who went.
		for _, side := range []struct {
			deed  Deed
			names []string
		}{{Assigned, names.Added}, {Unassigned, names.Removed}} {
			if len(side.names) > 0 {
				history = append(history, Past{past.ID + ":" + string(side.deed), past.At, past.Person, side.deed, side.names, nil})
			}
		}
	}

	return history, rows.Err()
}

// namesIn is a query for the names of the memberships that a detail of the audit trail lists.
func namesIn(detail string) string {
	return `ARRAY(SELECT who.full_name FROM core.memberships m JOIN core.users who ON who.id = m.user_id
		WHERE m.tenant_id = a.tenant_id AND a.diff_redacted->'` + detail + `' ? m.id::text ORDER BY LOWER(who.full_name), m.id)`
}
