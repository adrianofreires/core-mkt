package settings

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has how people sign the documents of the agency, and where somebody without an account types a code (EM-111).

func signSettings(r *web.Request) (papers.SignSettings, error) {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return papers.SignSettings{}, err
	}

	return papers.Store{DB: db.From(r).Pool()}.SignSettings(r.Context(), principal)
}

// Signing has whether people sign by a link, and how.
func Signing(r *web.Request) *web.Response {
	now, err := signSettings(r)
	if err != nil {
		return web.Fail(err)
	}
	signs := records.Signings(r)

	return page.Settings(r, "SettingsSigning", "core.settings.signing", inertia.Props{
		"signing": now, "mails": signs.Door.Mails, "portal": signs.Door.Exists(), "mode": signs.Door.Mode, "files": services.From(r.Context()).Disk.Files != nil,
		"maxPhrase": papers.MaxPhrase, "reminds": papers.RemindEvery, "days": papers.SignDays,
	})
}

// SaveSigning changes them.
func SaveSigning(r *web.Request) *web.Response {
	var fields struct {
		Enabled bool    `json:"enabled"`
		Agency  bool    `json:"agency"`
		Witness bool    `json:"witness"`
		Phrase  *string `json:"phrase"` // The framework turns an empty text into null.
		Remind  int     `json:"remind"`
		Days    int     `json:"days"`
		Visits  bool    `json:"visits"`
		Opens   bool    `json:"opens"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	open := records.Signings(r).Open()

	return change(r, page.SigningPath, "core.sign.settings_saved", nil, func(p *auth.Principal) error {
		var refused error
		err := papers.Store{DB: db.From(r).Pool()}.SaveSignSettings(r.Context(), p, r.IP(), func(now *papers.SignSettings) {
			if fields.Enabled && !now.Enabled && !open {
				refused = &sdk.FieldError{Field: "enabled", Key: "core.sign.server_lacks"}

				return
			}
			codes := now.Codes
			*now = papers.SignSettings{Enabled: fields.Enabled, Agency: fields.Agency, Witness: fields.Witness, Remind: fields.Remind, Days: fields.Days, Visits: fields.Visits, Opens: fields.Opens, Codes: codes}
			if fields.Phrase != nil {
				now.Phrase = *fields.Phrase
			}
		})
		if err == nil {
			err = refused
		}

		return err
	})
}

// Codes has where somebody without an account types a code from their e-mail.
func Codes(r *web.Request) *web.Response {
	now, err := signSettings(r)
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsCodes", "core.settings.codes", inertia.Props{"codes": now.Codes, "enabled": now.Enabled})
}

// SaveCodes changes them.
func SaveCodes(r *web.Request) *web.Response {
	var fields papers.Codes
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}

	return change(r, page.CodesPath, "core.sign.settings_saved", nil, func(p *auth.Principal) error {
		return papers.Store{DB: db.From(r).Pool()}.SaveSignSettings(r.Context(), p, r.IP(), func(now *papers.SignSettings) { now.Codes = fields })
	})
}
