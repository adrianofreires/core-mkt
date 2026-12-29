package portal

import (
	"context"
	"database/sql"
	"net/mail"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The most characters of what the agency writes for the portal.
const (
	MaxMessage = 1000
	MaxPhone   = 40
	MaxInvite  = 200
	maxEmail   = 254
)

// Settings are the choices of the agency for all of its clients.
type Settings struct {
	// Areas are those that clients may see. Then somebody chooses among them for each contact.
	Areas []string `json:"areas"`
	// SecondFactor asks it of every contact.
	SecondFactor bool `json:"secondFactor"`
	// Links lets contacts without an account answer by a link and a code, where somebody also allows it for the client (EM-91).
	Links bool `json:"links"`
	// Announcements shows to the clients what the agency announces to them (EM-95).
	Announcements bool `json:"announcements"`
	Rules
	Welcome
	// Invite is the account that a client invites when a service gives access without a password (EM-94).
	Invite string `json:"invite"`
}

// Rules are what the contacts may do with the projects and the tasks that they see (EM-90).
type Rules struct {
	// Replies lets them write in the conversation of a task, and Uploads send files there.
	Replies bool `json:"replies"`
	Uploads bool `json:"uploads"`
	// Names shows them who of the team wrote or sent something. Without it, it is the team of the agency.
	Names bool `json:"names"`
}

// RulesOf returns the choices of an agency, in any transaction of it.
func RulesOf(ctx context.Context, tx *sql.Tx, tenantID string) (rules Rules, err error) {
	err = rls.AsSystem(ctx, tx, func() error {
		return tx.QueryRowContext(ctx, `SELECT portal_replies, portal_uploads, portal_names FROM core.tenants WHERE id = $1`, tenantID).
			Scan(&rules.Replies, &rules.Uploads, &rules.Names)
	})

	return rules, err
}

// Welcome is what every contact reads on the first page.
type Welcome struct {
	Message string `json:"message"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
}

// read runs in a transaction of the system.
func (c *Settings) read(ctx context.Context, tx *sql.Tx, tenantID string) error {
	var areas string
	err := tx.QueryRowContext(ctx, `
		SELECT portal_second_factor, portal_message, portal_email, portal_phone, portal_replies, portal_uploads, portal_names, portal_invite,
			ARRAY_TO_STRING(ARRAY(SELECT policy_key FROM core.portal_policy_values WHERE tenant_id = $1 AND party_id IS NULL AND enabled), ' '),
			COALESCE((SELECT enabled FROM core.portal_policy_values WHERE tenant_id = $1 AND party_id IS NULL AND policy_key = $2), FALSE),
			COALESCE((SELECT enabled FROM core.portal_policy_values WHERE tenant_id = $1 AND party_id IS NULL AND policy_key = $3), FALSE)
		FROM core.tenants WHERE id = $1`, tenantID, guest.PolicyGuestLinksEnabled, PolicyAnnouncements).
		Scan(&c.SecondFactor, &c.Message, &c.Email, &c.Phone, &c.Replies, &c.Uploads, &c.Names, &c.Invite, &areas, &c.Links, &c.Announcements)
	c.Areas = []string{}
	for _, area := range auth.PortalAreas {
		if slices.Contains(strings.Fields(areas), auth.PortalPolicy(area)) {
			c.Areas = append(c.Areas, area)
		}
	}

	return err
}

// Settings returns the choices of an agency.
func (s *Store) Settings(ctx context.Context, tenantID string) (c Settings, err error) {
	err = rls.WithSystemTx(ctx, s.DB, tenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error { return c.read(ctx, tx, tenantID) })

	return c, err
}

// SetArea shows an area to the clients of the agency, or hides it from all of them at once. What each contact sees comes
// back with it. The caller checks CanManagePortal, here and in the other methods.
func (s *Store) SetArea(ctx context.Context, p *auth.Principal, area string, on bool, ip string) error {
	if !slices.Contains(auth.PortalAreas, area) {
		return auth.ErrNotFound
	}

	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockPortal(ctx, tx, p); err != nil {
			return err
		}
		if err := setPolicy(ctx, tx, p, auth.PortalPolicy(area), on); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.portal.area_turned", "tenant", p.TenantID, ip, map[string]any{"area": area, "on": on})
	})
}

// PolicyAnnouncements is the choice of showing announcements to the clients. It starts closed.
const PolicyAnnouncements = "core.announcements.portal"

// ShowsAnnouncements returns that choice. tx is of the system.
func ShowsAnnouncements(ctx context.Context, tx *sql.Tx, tenantID string) (on bool, err error) {
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM core.portal_policy_values WHERE tenant_id = $1 AND party_id IS NULL AND policy_key = $2 AND enabled)`,
		tenantID, PolicyAnnouncements).Scan(&on)

	return on, err
}

// SetAnnouncements shows them to every contact in the portal, or hides them from all of them at once.
func (s *Store) SetAnnouncements(ctx context.Context, p *auth.Principal, on bool, ip string) error {
	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockPortal(ctx, tx, p); err != nil {
			return err
		}
		if err := setPolicy(ctx, tx, p, PolicyAnnouncements, on); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.portal.announcements_turned", "tenant", p.TenantID, ip, map[string]any{"on": on})
	})
}

// setPolicy keeps a choice for every client.
func setPolicy(ctx context.Context, tx *sql.Tx, p *auth.Principal, policy string, on bool) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.portal_policy_values (id, tenant_id, policy_key, enabled, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $5)
		ON CONFLICT (tenant_id, policy_key, party_id) DO UPDATE SET enabled = EXCLUDED.enabled, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		sdk.NewID(), p.TenantID, policy, on, p.UserID)

	return err
}

// SetSecondFactor asks a second factor of every contact, or leaves it to each one. Whoever has none sets it up on their next page.
func (s *Store) SetSecondFactor(ctx context.Context, p *auth.Principal, on bool, ip string) error {
	return s.save(ctx, p, `portal_second_factor = $2`, ip, map[string]any{"second_factor": on}, on)
}

// SetRules changes what the contacts may do with what they see.
func (s *Store) SetRules(ctx context.Context, p *auth.Principal, rules Rules, ip string) error {
	return s.save(ctx, p, `portal_replies = $2, portal_uploads = $3, portal_names = $4`, ip,
		map[string]any{"replies": rules.Replies, "uploads": rules.Uploads, "names": rules.Names}, rules.Replies, rules.Uploads, rules.Names)
}

// SetWelcome changes what every contact reads on the first page. It returns a [sdk.FieldError] for what it does not take.
func (s *Store) SetWelcome(ctx context.Context, p *auth.Principal, w Welcome, ip string) error {
	w = Welcome{strings.TrimSpace(strings.ReplaceAll(w.Message, "\r\n", "\n")), strings.TrimSpace(w.Email), strings.TrimSpace(w.Phone)}
	for _, one := range []struct {
		field, text string
		most        int
	}{{"message", w.Message, MaxMessage}, {"email", w.Email, maxEmail}, {"phone", w.Phone, MaxPhone}} {
		if utf8.RuneCountInString(one.text) > one.most {
			return wrong(one.field, "core.portal_settings.long", map[string]any{"max": one.most})
		}
	}
	if w.Email != "" {
		if address, err := mail.ParseAddress(w.Email); err != nil || address.Address != w.Email {
			return wrong("email", "core.form.email", nil)
		}
	}

	return s.save(ctx, p, `portal_message = $2, portal_email = $3, portal_phone = $4`, ip, map[string]any{"welcome": true}, w.Message, w.Email, w.Phone)
}

// SetInvite changes the account that the clients invite.
func (s *Store) SetInvite(ctx context.Context, p *auth.Principal, account, ip string) error {
	account = strings.TrimSpace(account)
	if utf8.RuneCountInString(account) > MaxInvite {
		return wrong("invite", "core.portal_settings.long", map[string]any{"max": MaxInvite})
	}

	return s.save(ctx, p, `portal_invite = $2`, ip, map[string]any{"invite": account}, account)
}

func (s *Store) save(ctx context.Context, p *auth.Principal, change, ip string, details map[string]any, values ...any) error {
	return s.as(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockPortal(ctx, tx, p); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.tenants SET `+change+`, updated_at = NOW() WHERE id = $1`, append([]any{p.TenantID}, values...)...); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.portal.settings_changed", "tenant", p.TenantID, ip, details)
	})
}
