package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"

	"github.com/adrianofreires/core-mkt/internal/core/provisioning"
	"github.com/adrianofreires/core-mkt/services"
)

// CreateAgency creates an agency and its owner. It is the operator's command:
// nothing in the application can create an agency.
type CreateAgency struct {
	agency provisioning.Agency
}

func (*CreateAgency) Name() string { return "agency:create" }

func (*CreateAgency) Description() string { return "Create an agency, its domain, and its owner" }

func (a *CreateAgency) Flags(flags *flag.FlagSet) {
	flags.StringVar(&a.agency.Name, "name", "", "Name of the agency (required)")
	flags.StringVar(&a.agency.Domain, "domain", "", "Domain that already points to this server (required)")
	flags.StringVar(&a.agency.OwnerName, "owner-name", "", "Name of the first administrator (required)")
	flags.StringVar(&a.agency.OwnerEmail, "owner-email", "", "E-mail of the first administrator (required)")
	flags.StringVar(&a.agency.Slug, "slug", "", "Short identifier (default: the domain, with hyphens)")
	flags.StringVar(&a.agency.Locale, "locale", "en", "Default language, such as pt-BR")
	flags.StringVar(&a.agency.Timezone, "timezone", "UTC", "Default time zone, such as America/Sao_Paulo")
	flags.StringVar(&a.agency.Currency, "currency", "USD", "Default currency, such as BRL")
	flags.StringVar(&a.agency.Country, "country", "", "Country, such as BR")
}

func (a *CreateAgency) Run(ctx context.Context, c *console.Console) error {
	if services.From(ctx).ControlURL == "" {
		return errors.New("DATABASE_CONTROL_URL is not set: only the erp_control role creates agencies")
	}
	agency := a.agency
	if agency.Slug == "" {
		agency.Slug = strings.ReplaceAll(strings.ToLower(agency.Domain), ".", "-")
	}

	control, err := db.Open(db.Config{URL: services.From(ctx).ControlURL, MaxConnections: 1}, postgres.Driver)
	if err != nil {
		return fmt.Errorf("DATABASE_CONTROL_URL: %w", err)
	}
	defer control.Close()

	created, err := provisioning.CreateAgency(ctx, control.Pool(), db.From(ctx).Pool(), agency)
	if err != nil {
		return err
	}

	c.Successf("Agency created on %s.", created.Domain)
	c.Infof("Now run user:password --domain %s --email %s to let the owner in.", created.Domain, agency.OwnerEmail)
	if created.OwnerExisted {
		c.Info("The owner already had an account on this installation, and keeps the same name.")
	}

	return nil
}
