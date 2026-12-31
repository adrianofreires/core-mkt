package signing

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/portal"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/middleware"
)

// This file has who signs in the portal, with the link that the agency sent them and without its token (EM-113).

// asContact returns what the contact of the request may use, and the page of the record.
func asContact(r *web.Request) (signings.Came, string, error) {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return signings.Came{}, "", err
	}

	return records.Signings(r).AsContact(r.Context(), modules.Who{Principal: p, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()}, r.PathValue("recipient"), r.IP(), r.UserAgent())
}

func homeOf(r *web.Request) string { return signings.PortalPath + "/" + r.PathValue("recipient") }

var inPortal = side{
	came: func(r *web.Request) (signings.Came, error) {
		who, _, err := asContact(r)

		return who, err
	},
	home: homeOf, missing: portal.Missing,
}

// The routes of who signs in the portal.
var (
	PortalCode  = inPortal.sendCode
	PortalWords = inPortal.words()
	PortalVisit = inPortal.visit
	PortalFile  = inPortal.file
	PortalLogo  = inPortal.logo
)

// Portal is the page of a document that waits for the contact.
func Portal(r *web.Request) *web.Response {
	who, back, err := asContact(r)
	if err != nil {
		return inPortal.failed(r, err)
	}
	sees, err := records.Signings(r).Read(r.Context(), who)
	if err != nil {
		return inPortal.failed(r, err)
	}
	if sees.Paper != nil && sees.Paper.Look.Logo != "" {
		sees.Paper.Look.Logo = homeOf(r) + "/logo"
	}

	return quiet(page.Render(r, "PortalSign", "core.sign.page", inertia.Props{
		"link": sees, "path": homeOf(r), "back": back, "minutes": int(signings.CodeTTL.Minutes()), "max": signings.MaxWhy,
	}))
}
