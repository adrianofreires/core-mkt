package guest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/messages"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the links of a contact who answers without an account (EM-91). The link alone opens nothing: a code goes to
// the e-mail that the agency has of the contact, so whoever received the link by mistake sees only the name of the agency.

const (
	// ContactLinkTTL is how long such a link works, and ContactSessionTTL how long the browser stays in after the code.
	ContactLinkTTL    = 7 * 24 * time.Hour
	ContactSessionTTL = 12 * time.Hour
	// CodeTTL is how long a code works.
	CodeTTL = messages.CodeMinutes * time.Minute
	// hourlyCodes is how many a link sends in one hour. Each one takes five attempts.
	hourlyCodes = 5
)

// asksCode says whether an agency wants the code of a contact before a piece, which it does until it says otherwise (EM-111).
const asksCode = `COALESCE((SELECT s.code_piece FROM core.sign_settings s WHERE s.tenant_id = $1), TRUE)`

// ErrTooManyCodes asks for some time before another code.
var ErrTooManyCodes = errors.New("guest: too many codes for this link")

// ContactLink is what a link opens first, and for whom.
type ContactLink struct {
	Client, Contact, Email, Module, Kind, Record, IP string
}

// IssueForContact creates a link and returns its token, which the database does not have. tx is of the system: the caller has
// checked that actor may send the record, and that the contact may answer about it.
func IssueForContact(ctx context.Context, tx *sql.Tx, actor *auth.Principal, l ContactLink) (string, error) {
	if actor.IsPreview || actor.ActorType != sdk.ActorAgencyMember {
		return "", auth.ErrForbidden
	}

	return IssueFrom(ctx, tx, actor.TenantID, actor.UserID, l)
}

// IssueFrom is [IssueForContact] for an e-mail, where user is who sent the record.
func IssueFrom(ctx context.Context, tx *sql.Tx, tenantID, user string, l ContactLink) (string, error) {
	raw, hash, err := auth.GenerateOpaqueToken(32)
	if err != nil {
		return "", err
	}
	id := sdk.NewID()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.guest_links (id, tenant_id, party_id, contact_id, module_id, resource_type, resource_id, token_hash, allowed_actions, require_otp, otp_channel,
			otp_recipient_hint, otp_max_attempts, expires_at, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, '{view,approve}', TRUE, 'email', $9, $10, NOW() + make_interval(secs => $11), $12)`,
		id, tenantID, l.Client, l.Contact, l.Module, l.Kind, l.Record, hash, Masked(l.Email), defaultMaxOTPAtt, ContactLinkTTL.Seconds(), user); err != nil {
		return "", fmt.Errorf("guest: create the link of a contact: %w", err)
	}

	return raw, auth.Audit(ctx, tx, tenantID, user, "guest_link.created", l.Kind, l.Record, l.IP)
}

// Masked shows enough of an e-mail for its owner to know it.
func Masked(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 1 {
		return ""
	}

	return string([]rune(email)[:1]) + "•••••" + email[at:]
}

// openLinks finds a link of a contact that works now, or ErrGuestLinkNotFound. tx is of the system.
const openTo = `
	FROM core.guest_links l
	JOIN core.parties k ON k.tenant_id = l.tenant_id AND k.id = l.contact_id AND k.deleted_at IS NULL
	JOIN core.parties c ON c.tenant_id = l.tenant_id AND c.id = l.party_id AND c.deleted_at IS NULL AND c.status = 'active' AND c.visibility = 'client_visible'
	JOIN core.review_approvers v ON v.tenant_id = l.tenant_id AND v.party_id = l.party_id AND v.contact_id = l.contact_id
	WHERE l.tenant_id = $1 AND l.revoked_at IS NULL AND l.expires_at > NOW() AND `

var openLinks = openTo + NotSuspended("l")

// NotSuspended is the condition that keeps out a contact whose access somebody suspended, also where a link would do. of is a
// row with tenant_id, party_id, and contact_id.
func NotSuspended(of string) string {
	return `NOT EXISTS (SELECT 1 FROM core.portal_accesses held JOIN core.memberships m ON m.tenant_id = held.tenant_id AND m.id = held.membership_id
		WHERE held.tenant_id = ` + of + `.tenant_id AND held.party_id = ` + of + `.party_id AND held.contact_id = ` + of + `.contact_id AND m.status = 'suspended' AND m.deleted_at IS NULL)`
}

func opens(ctx context.Context, tx *sql.Tx, tenantID, client string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGuestLinkNotFound
	}
	if err != nil {
		return fmt.Errorf("guest: find the link of a contact: %w", err)
	}
	allowed, err := PolicyEnabledTx(ctx, tx, tenantID, client)
	if err == nil && !allowed {
		return ErrGuestLinkNotFound
	}

	return err
}

// Asked is a link that somebody opened.
type Asked struct {
	ID string
	// Hint is the masked e-mail that receives the code, and Email the whole one, which is not for the page.
	Hint, Email string
	// Contact is whom it is for, and Kind and Record what it opens first.
	Contact, Client, Module, Kind, Record string
	// Code says that the agency asks for the code.
	Code bool
}

// Find returns the link of a token. It changes nothing.
func (s *Service) Find(ctx context.Context, tenantID, token string) (asked Asked, err error) {
	err = rls.WithSystemTx(ctx, s.db, tenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT l.id::text, l.party_id::text, COALESCE(k.primary_email, ''), l.contact_id::text, l.module_id, l.resource_type, l.resource_id::text, `+asksCode+openLinks+` AND l.token_hash = $2`,
			tenantID, auth.HashToken(token)).Scan(&asked.ID, &asked.Client, &asked.Email, &asked.Contact, &asked.Module, &asked.Kind, &asked.Record, &asked.Code)
		asked.Hint = Masked(asked.Email)

		return opens(ctx, tx, tenantID, asked.Client, err)
	})
	if err == nil && asked.Email == "" {
		err = ErrGuestLinkNotFound
	}

	return asked, err
}

// Ask counts one more code for a link, or returns ErrTooManyCodes. The worker makes the code, so no queue ever has it.
func (s *Service) Ask(ctx context.Context, tenantID, link string) error {
	return rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		counted, err := tx.ExecContext(ctx, `
			UPDATE core.guest_links SET otp_sent = CASE WHEN otp_since > NOW() - INTERVAL '1 hour' THEN otp_sent + 1 ELSE 1 END,
				otp_since = CASE WHEN otp_since > NOW() - INTERVAL '1 hour' THEN otp_since ELSE NOW() END, updated_at = NOW()
			WHERE tenant_id = $1 AND id = $2 AND NOT (otp_since IS NOT NULL AND otp_since > NOW() - INTERVAL '1 hour' AND otp_sent >= $3)`, tenantID, link, hourlyCodes)
		if err != nil {
			return err
		}
		if count, err := counted.RowsAffected(); err != nil || count > 0 {
			return err
		}

		return ErrTooManyCodes
	})
}

// Code is one that goes to the e-mail of a contact.
type Code struct {
	Code, Email, Name, Agency, Locale string
}

// NewCode makes the code of a link, in place of the one before. It returns ErrGuestLinkNotFound for a link that stopped.
func (s *Service) NewCode(ctx context.Context, tenantID, link string) (c Code, err error) {
	if c.Code, err = generateNumericOTP(6); err != nil {
		return c, err
	}

	err = rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		var client string
		err := tx.QueryRowContext(ctx, `
			SELECT l.party_id::text, COALESCE(k.primary_email, ''), k.display_name, COALESCE(k.locale, ''),
				(SELECT t.display_name FROM core.tenants t WHERE t.id = l.tenant_id)`+openLinks+` AND l.id = $2 FOR UPDATE OF l`, tenantID, link).
			Scan(&client, &c.Email, &c.Name, &c.Locale, &c.Agency)
		if err := opens(ctx, tx, tenantID, client, err); err != nil {
			return err
		}
		if c.Email == "" {
			return ErrGuestLinkNotFound
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE core.guest_links SET otp_code_hash = $3, otp_expires_at = $4, otp_attempts = 0, updated_at = NOW() WHERE tenant_id = $1 AND id = $2`,
			tenantID, link, hashOTP(link, c.Code), s.now().Add(CodeTTL))

		return err
	})

	return c, err
}

// Inside is a contact whose browser proved the code.
type Inside struct {
	*auth.Principal
	// Module, Kind, and Record are what their link was for.
	Module, Kind, Record string
	// Until is when the link ends.
	Until time.Time
}

// Enter answers who a session of a link is, or ErrGuestSessionInvalid. It checks everything again on each request, so that
// turning the links off, or the contact who leaves, works at once. The caller asks the door of the portal about the e-mail.
func (s *Service) Enter(ctx context.Context, tenantID, hostname, token string) (*Inside, error) {
	g, err := s.AuthenticateGuestSession(ctx, tenantID, hostname, token)
	if err != nil {
		return nil, err
	}
	in := &Inside{Module: g.ModuleID, Kind: g.ResourceType, Record: g.ResourceID, Principal: &auth.Principal{
		SessionID: g.SessionID, TenantID: tenantID, ActorType: sdk.ActorGuestToken, ActorScope: auth.ActorScopePortal, PartyID: g.PartyID, Hostname: g.Hostname, ExpiresAt: g.ExpiresAt, Theme: auth.Themes[0],
	}}
	p := in.Principal
	err = rls.WithSystemTx(ctx, s.db, tenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		var open bool
		if err := tx.QueryRowContext(ctx, `
			SELECT l.contact_id::text, k.display_name, COALESCE(k.primary_email, ''), COALESCE(k.locale, ''), c.display_name, l.expires_at,
				COALESCE((SELECT v.enabled FROM core.portal_policy_values v
					WHERE v.tenant_id = l.tenant_id AND v.policy_key = $3 AND (v.party_id = l.party_id OR v.party_id IS NULL) ORDER BY v.party_id IS NULL LIMIT 1), FALSE)`+
			openLinks+` AND l.id = $2`, tenantID, g.GuestLinkID, auth.PortalPolicy(auth.AreaApprovals)).
			Scan(&p.ContactID, &p.FullName, &p.Email, &p.Locale, &p.ClientName, &in.Until, &open); err != nil {
			return err
		}
		if !open || p.Email == "" {
			return sql.ErrNoRows
		}
		p.Areas = []string{auth.AreaApprovals}

		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrGuestSessionInvalid
	}

	return in, err
}

// Leave ends the session of a browser, which a copy of its cookie would otherwise go on using.
func (s *Service) Leave(ctx context.Context, tenantID, token string) error {
	return rls.WithSystemTx(ctx, s.db, tenantID, nil, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			UPDATE core.guest_sessions SET revoked_at = NOW() WHERE tenant_id = $1 AND token_hash = $2 AND revoked_at IS NULL`, tenantID, auth.HashToken(token))

		return err
	})
}

// EndSessions takes out whoever is in by a link of a contact, and stops the codes on their way. The links go on, and the
// next code goes to the e-mail that the contact has then. tx is of the system.
func EndSessions(ctx context.Context, tx *sql.Tx, tenantID, contact string) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE core.guest_sessions SET revoked_at = NOW() WHERE tenant_id = $1 AND revoked_at IS NULL
			AND guest_link_id IN (SELECT id FROM core.guest_links WHERE tenant_id = $1 AND contact_id = $2)`, tenantID, contact); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE core.guest_links SET otp_code_hash = NULL, updated_at = NOW() WHERE tenant_id = $1 AND contact_id = $2 AND otp_code_hash IS NOT NULL`, tenantID, contact)

	return err
}

type insideKey struct{}

// WithInside keeps who came by a link in the context of a request to /g. They are never the auth.Principal of it.
func WithInside(ctx context.Context, in *Inside) context.Context {
	return context.WithValue(ctx, insideKey{}, in)
}

// InsideOf returns who came by a link.
func InsideOf(ctx context.Context) (*Inside, bool) {
	in, ok := ctx.Value(insideKey{}).(*Inside)

	return in, ok && in != nil
}
