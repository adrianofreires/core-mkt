// Package portal lets the contacts of the clients into the Client Portal, and keeps what the agency shows there (EM-89).
//
// The policies show core.portal_accesses to nobody. Every function about a contact first reads the client and the contact
// as the person who asks, so that the database hides what is not theirs, and only then works as the system. The caller
// checks the permission and that the door is not closed.
package portal

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/rls"
)

// Path is the first page of the portal. Everything of it is below, or below /auth/portal.
const Path = "/portal"

// Mode is whether the server has a portal.
type Mode string

// The portal stays closed until someone outside reviews the security of the system, so there is no button for it: only
// whoever runs the server opens it. While it is a test, only some e-mails enter.
const (
	Closed Mode = "off"
	Test   Mode = "test"
	Open   Mode = "on"
)

// Door is who the server lets in.
type Door struct {
	Mode Mode
	// Mails says that the server sends e-mails, so that no page promises one that it does not send.
	Mails   bool
	testers []string
}

// NewDoor reads the choice of whoever runs the server. testers are e-mails, with commas between them.
func NewDoor(mode, testers string) (Door, error) {
	d := Door{Mode: Mode(strings.ToLower(strings.TrimSpace(mode)))}
	if d.Mode == "" {
		d.Mode = Closed
	}
	for one := range strings.SplitSeq(testers, ",") {
		if one = strings.ToLower(strings.TrimSpace(one)); one != "" {
			d.testers = append(d.testers, one)
		}
	}
	if !slices.Contains([]Mode{Closed, Test, Open}, d.Mode) {
		return Door{Mode: Closed}, errors.New("CLIENT_PORTAL must be off, test, or on")
	}

	return d, nil
}

// Exists reports whether there is a portal at all.
func (d Door) Exists() bool { return d.Mode == Test || d.Mode == Open }

// Lets reports whether someone with this e-mail may enter. The server asks it again on every request.
func (d Door) Lets(email string) bool {
	return d.Mode == Open || d.Mode == Test && slices.Contains(d.testers, strings.ToLower(strings.TrimSpace(email)))
}

// Address returns where the portal of an agency is, such as https://clients.example.com, from another address of it: on
// its own domain when it has one, or on that of the agency.
func Address(ctx context.Context, db *sql.DB, tenantID, root string) (string, error) {
	return address(ctx, db, tenantID, root, "COALESCE(t.primary_portal_domain_id, t.primary_agency_domain_id)")
}

// AgencyAddress returns where the team works, from an address of the portal.
func AgencyAddress(ctx context.Context, db *sql.DB, tenantID, root string) (string, error) {
	return address(ctx, db, tenantID, root, "t.primary_agency_domain_id")
}

func address(ctx context.Context, db *sql.DB, tenantID, root, domain string) (string, error) {
	at, err := url.Parse(root)
	if err != nil {
		return "", err
	}
	var host string
	err = rls.WithSystemTx(ctx, db, tenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			SELECT d.hostname FROM core.tenants t JOIN core.tenant_domains d ON d.tenant_id = t.id AND d.verification_status = 'verified'
				AND d.id = `+domain+`
			WHERE t.id = $1`, tenantID).Scan(&host)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return root, nil
	}
	if err != nil {
		return "", fmt.Errorf("portal: find its address: %w", err)
	}
	if port := at.Port(); port != "" {
		host += ":" + port
	}

	return (&url.URL{Scheme: at.Scheme, Host: host}).String(), nil
}
