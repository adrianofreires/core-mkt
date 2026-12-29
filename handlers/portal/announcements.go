package portal

import (
	"context"
	"database/sql"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/announcements"
	"github.com/adrianofreires/core-mkt/handlers/page"
	core "github.com/adrianofreires/core-mkt/internal/core/announcements"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
)

// AnnouncementsPath has what the agency announces to its clients (EM-95).
const AnnouncementsPath = core.PortalPath

// Announcements is the page with all of them. It does not exist while the agency shows none to its clients.
func Announcements(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var on bool
	if err := rls.WithSystemTx(r.Context(), db.From(r).Pool(), p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		on, err = portal.ShowsAnnouncements(ctx, tx, p.TenantID)

		return err
	}); err != nil {
		return web.Fail(err)
	}
	if !on {
		return Missing(r)
	}
	mine, err := announcements.Mine(r)
	if err != nil {
		return web.Fail(err)
	}

	return page.Render(r, "PortalAnnouncements", "core.announcements.title", inertia.Props{"mine": mine})
}

// ReadAnnouncement says that the contact read one, or confirmed it.
func ReadAnnouncement(r *web.Request) *web.Response { return announcements.Marked(r, true) }

// UnreadAnnouncement takes that back.
func UnreadAnnouncement(r *web.Request) *web.Response { return announcements.Marked(r, false) }
