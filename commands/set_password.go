package commands

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/db"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/tenancy"
)

// SetPassword gives a team member a new password. It is how the owner of a new
// agency gets in, and the way back when the e-mail does not work.
type SetPassword struct {
	domain, email string
}

func (*SetPassword) Name() string { return "user:password" }

func (*SetPassword) Description() string {
	return "Generate a new password for a team member and end their sessions"
}

func (s *SetPassword) Flags(flags *flag.FlagSet) {
	flags.StringVar(&s.domain, "domain", "", "Domain of the agency (required)")
	flags.StringVar(&s.email, "email", "", "E-mail of the team member (required)")
}

func (s *SetPassword) Run(ctx context.Context, c *console.Console) error {
	pool := db.From(ctx).Pool()
	tenant, err := tenancy.NewPostgresResolver(pool).ResolveHost(ctx, s.domain)
	if errors.Is(err, tenancy.ErrTenantNotFound) || errors.Is(err, tenancy.ErrInvalidHost) {
		return fmt.Errorf("no active agency on the domain %q", s.domain)
	}
	if err != nil {
		return err
	}

	// Generated here, because a password typed as an option stays in the shell's history.
	password := rand.Text()
	err = auth.NewSessionStore(pool).SetPassword(ctx, tenant.TenantID, s.email, password)
	if errors.Is(err, auth.ErrNotFound) {
		return fmt.Errorf("no active team member with the e-mail %q in this agency", s.email)
	}
	if err != nil {
		return err
	}

	c.Success("New password, shown only this once:")
	c.Line(password)

	return nil
}
