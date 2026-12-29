package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/db"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
	"github.com/adrianofreires/core-mkt/internal/core/twofactor"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/services"
)

// ResetTwoFactor removes the second factor of someone who lost the app and the recovery codes.
type ResetTwoFactor struct {
	domain, email string
}

func (*ResetTwoFactor) Name() string { return "user:reset-two-factor" }

func (*ResetTwoFactor) Description() string {
	return "Remove the second factor of a team member who lost it and end their sessions"
}

func (c *ResetTwoFactor) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.domain, "domain", "", "Domain of the agency (required)")
	flags.StringVar(&c.email, "email", "", "E-mail of the team member (required)")
}

func (c *ResetTwoFactor) Run(ctx context.Context, out *console.Console) error {
	pool := db.From(ctx).Pool()
	tenant, err := tenancy.NewPostgresResolver(pool).ResolveHost(ctx, c.domain)
	if errors.Is(err, tenancy.ErrTenantNotFound) || errors.Is(err, tenancy.ErrInvalidHost) {
		return fmt.Errorf("no active agency on the domain %q", c.domain)
	}
	if err != nil {
		return err
	}

	err = twofactor.NewStore(pool, services.From(ctx).VaultKeys).Reset(ctx, tenant.TenantID, c.email)
	switch {
	case errors.Is(err, auth.ErrNotFound):
		return fmt.Errorf("no active team member with the e-mail %q in this agency", c.email)
	case errors.Is(err, twofactor.ErrNotSet):
		return fmt.Errorf("%q has no second factor in this agency", c.email)
	case err != nil:
		return err
	}
	jobs.Warn(ctx, jobs.SendAccountWarning{TenantID: tenant.TenantID, Email: c.email, What: mails.SecondFactorOff})
	out.Success("The second factor is gone. Whoever needs one sets it up at the next sign-in.")

	return nil
}
