package settings

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	filing "github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/services"
)

// Files has what the team may send, how much space it uses, and what it deleted.
func Files(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	store, who := filing.StoreOf(r), modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}
	limits, usage, err := store.Settings(r.Context(), who)
	if err != nil {
		return web.Fail(err)
	}
	deleted, err := store.Deleted(r.Context(), who)
	if err != nil {
		return web.Fail(err)
	}
	disk := services.From(r.Context()).Disk

	return page.Settings(r, "SettingsFiles", "core.settings.files", inertia.Props{
		"limits": limits, "sizes": files.Sizes, "groups": files.Groups, "usage": usage, "deleted": deleted,
		"server": map[string]any{"stored": disk.Files != nil, "copied": disk.Copies != nil, "antivirus": antivirus(r, disk)},
	})
}

// antivirus says whether it answers now, because the files that arrive wait for it.
func antivirus(r *web.Request, disk *files.Disk) string {
	if disk.Antivirus == nil {
		return "off"
	}
	ctx, stop := context.WithTimeout(r.Context(), 2*time.Second)
	defer stop()
	if _, err := disk.Antivirus.Version(ctx); err != nil {
		return "down"
	}

	return "on"
}

// SaveFiles changes what the team may send.
func SaveFiles(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields files.Limits
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	err = filing.StoreOf(r).SaveSettings(r.Context(), modules.Who{Principal: principal, IP: r.IP()}, fields)
	if refused, ok := errors.AsType[*files.Refused](err); ok {
		return form.RefuseField(r, "off", refused.Key, refused.Values)
	}
	if errors.Is(err, auth.ErrForbidden) {
		return web.Abort(http.StatusForbidden)
	}
	if err != nil {
		return web.Fail(err)
	}

	return form.Done(r, page.FilesPath, "core.files.settings_saved", nil)
}
