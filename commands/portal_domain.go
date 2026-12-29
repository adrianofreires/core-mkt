package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"

	"github.com/adrianofreires/core-mkt/internal/core/provisioning"
	"github.com/adrianofreires/core-mkt/services"
)

// PortalDomain gives the Client Portal of an agency its own domain. Without it, the portal is on that of the agency.
type PortalDomain struct{ agency, portal string }

func (*PortalDomain) Name() string { return "agency:portal-domain" }

func (*PortalDomain) Description() string {
	return "Give the client portal of an agency a domain of its own"
}

func (d *PortalDomain) Flags(flags *flag.FlagSet) {
	flags.StringVar(&d.agency, "domain", "", "Domain where the team of the agency works (required)")
	flags.StringVar(&d.portal, "portal", "", "Domain of the portal, which already points to this server (required)")
}

func (d *PortalDomain) Run(ctx context.Context, c *console.Console) error {
	if services.From(ctx).ControlURL == "" {
		return errors.New("DATABASE_CONTROL_URL is not set: only the erp_control role changes the domains of agencies")
	}
	control, err := db.Open(db.Config{URL: services.From(ctx).ControlURL, MaxConnections: 1}, postgres.Driver)
	if err != nil {
		return fmt.Errorf("DATABASE_CONTROL_URL: %w", err)
	}
	defer control.Close()

	if err := provisioning.SetPortalDomain(ctx, control.Pool(), d.agency, d.portal); err != nil {
		return err
	}
	c.Successf("The portal of %s is now on %s.", d.agency, d.portal)

	return nil
}
