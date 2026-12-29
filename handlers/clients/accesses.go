package clients

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/accesses"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/jobs"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// This file has how the agency enters the accounts of a client (EM-85). No page ever has a password: only [RevealAccess]
// answers with one, to whoever has just confirmed who they are.

// reveals stops someone from collecting every password of the agency at once.
var reveals = rate.PerMinute(20)

// warnings is how often the owners hear that the same person opens many passwords.
var warnings = rate.PerHour(1)

// RequireAccesses answers 404 unless the server uses the vault and the person may see passwords, or also Keeps them.
type RequireAccesses struct{ Keeps bool }

func (m RequireAccesses) Handle(r *web.Request, next web.Next) *web.Response {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok || !seesAccesses(r, p) || m.Keeps && !p.CanKeepAccesses() {
		return web.Abort(http.StatusNotFound)
	}

	return next(r)
}

func seesAccesses(r *web.Request, p *auth.Principal) bool {
	return services.From(r.Context()).Modules.Core(accesses.Kind).Allows(p)
}

// read runs fn with the accesses, in a transaction that changes nothing.
func read(r *web.Request, who modules.Who, fn func(context.Context, sdk.Tx, *accesses.Store) error) error {
	all := services.From(r.Context())

	return all.Modules.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) error {
		return fn(ctx, tx, accesses.In(tx, all.Modules, nil))
	})
}

// keep runs fn with the accesses, in a transaction that may change them.
func keep(r *web.Request, fn func(context.Context, sdk.Tx, *accesses.Store) error) error {
	who, err := whoOf(r)
	if err != nil {
		return err
	}
	all := services.From(r.Context())

	return all.Modules.Change(r.Context(), db.From(r).Pool(), who, all.Modules.Core(accesses.Kind), "", "", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
		return "", fn(ctx, tx, accesses.In(tx, all.Modules, all.VaultKeys))
	})
}

func (s *sheet) accesses(r *web.Request) error {
	s.props["keepsAccesses"] = s.who.Principal.CanKeepAccesses()

	return read(r, s.who, func(ctx context.Context, _ sdk.Tx, store *accesses.Store) (err error) {
		if s.props["accesses"], err = store.List(ctx, s.client.ID, ""); err != nil {
			return err
		}
		s.props["asking"], err = s.asking(r, ctx, store)

		return err
	})
}

// CreateAccess has the accesses of a client, with the form for a new one.
func CreateAccess(r *web.Request) *web.Response { return editAccess(r, "") }

// EditAccess has the accesses of a client, with the form of one of them.
func EditAccess(r *web.Request) *web.Response { return editAccess(r, r.PathValue("access")) }

func editAccess(r *web.Request, id string) *web.Response {
	return show(r, tabAccesses, func(s *sheet) error {
		if err := s.accesses(r); err != nil {
			return err
		}
		target := sdk.Target{Operation: sdk.Create}
		if id != "" {
			target = sdk.Target{Operation: sdk.Edit, ID: id}
		}

		return read(r, s.who, func(ctx context.Context, tx sdk.Tx, store *accesses.Store) error {
			var shown *accesses.Access
			if id != "" {
				var err error
				if shown, err = store.Find(ctx, s.client.ID, id); err != nil {
					return err
				}
			}
			custom, err := modules.CustomForm(ctx, tx, services.From(r.Context()).Modules.Core(accesses.Kind), target)
			if err != nil {
				return err
			}
			secrets, err := store.SecretFields(ctx)
			if err != nil {
				return err
			}
			viewers, err := store.Viewers(ctx)
			s.props["editing"] = map[string]any{
				"access": shown, "custom": custom, "secrets": secrets, "viewers": viewers, "kinds": accesses.Kinds, "me": s.who.Principal.MembershipID,
			}

			return err
		})
	})
}

// StoreAccess keeps a new access.
func StoreAccess(r *web.Request) *web.Response { return saveAccess(r, "") }

// UpdateAccess changes an access.
func UpdateAccess(r *web.Request) *web.Response { return saveAccess(r, r.PathValue("access")) }

func saveAccess(r *web.Request, id string) *web.Response {
	if id != "" && !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	var fields struct {
		Name         string   `json:"name"`
		Kind         string   `json:"kind"`
		Way          string   `json:"way"`
		URL          string   `json:"url"`
		Host         string   `json:"host"`
		Port         string   `json:"port"`
		Username     string   `json:"username"`
		Holder       string   `json:"holder"`
		SecondFactor string   `json:"secondFactor"`
		OnlySome     bool     `json:"onlySome"`
		People       []string `json:"people"`
		// Secrets has the new ones, and Erase the slots of those to take away. The session never keeps them: see
		// DontFlash in bootstrap.
		Secrets map[string]*string `json:"secrets"`
		Erase   []string           `json:"erase"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	custom, err := records.CustomOf(r)
	if err != nil {
		return web.Fail(err)
	}
	params := accesses.Params{
		Name: fields.Name, Kind: fields.Kind, Way: fields.Way, URL: fields.URL, Host: fields.Host, Port: fields.Port, Username: fields.Username,
		Holder: fields.Holder, SecondFactor: fields.SecondFactor, OnlySome: fields.OnlySome, People: fields.People, Secrets: map[string]string{}, Erase: fields.Erase,
	}
	for slot, value := range fields.Secrets {
		if value != nil {
			params.Secrets[slot] = *value
		}
	}
	client, target := r.PathValue("client"), sdk.Target{Operation: sdk.Create}
	if id != "" {
		target = sdk.Target{Operation: sdk.Edit, ID: id}
	}
	if err := keep(r, func(ctx context.Context, tx sdk.Tx, store *accesses.Store) error {
		invalid, err := store.Check(ctx, client, id, params)
		if err != nil {
			return err
		}
		_, err = records.SaveWithCustom(ctx, tx, services.From(r.Context()).Modules.Core(accesses.Kind), target, custom, invalid, func() (string, error) {
			return store.Save(ctx, client, id, params)
		})

		return err
	}); err != nil {
		return records.Failure(r, err)
	}

	return form.Done(r, Path+"/"+client+"/"+tabAccesses, "core.access.saved", nil)
}

// DestroyAccess erases an access, with its password.
func DestroyAccess(r *web.Request) *web.Response {
	client := r.PathValue("client")
	if err := keep(r, func(ctx context.Context, _ sdk.Tx, store *accesses.Store) error {
		return store.Delete(ctx, client, r.PathValue("access"))
	}); err != nil {
		return records.Failure(r, err)
	}

	return form.Done(r, Path+"/"+client+"/"+tabAccesses, "core.access.deleted_done", nil)
}

// RevealAccess answers with the password of an access and what else is secret in it, or only with the password when
// the person copies it. The record says so before the answer leaves.
func RevealAccess(r *web.Request) *web.Response {
	var fields struct {
		Copy bool `json:"copy"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if refusal := form.Throttle(r, form.Limit{Key: form.Key("reveal", p.TenantID, p.MembershipID), Per: reveals}); refusal != nil {
		return refusal
	}
	var shown *accesses.Revealed
	if err := keep(r, func(ctx context.Context, _ sdk.Tx, store *accesses.Store) (err error) {
		shown, err = store.Reveal(ctx, r.PathValue("client"), r.PathValue("access"), fields.Copy)

		return err
	}); errors.Is(err, accesses.ErrTooManyReveals) {
		return form.Refuse(r, "core.vault.too_many_today", nil)
	} else if err != nil {
		return records.Failure(r, err)
	}
	// One warning an hour for each person, however many passwords come after it.
	if shown.OpenedInTheHour >= accesses.RevealsWorthAWarning {
		if _, err := rate.Attempt(r, form.Key("reveal-warning", p.TenantID, p.MembershipID), warnings); err == nil {
			jobs.Warn(r, jobs.SendVaultWarning{TenantID: p.TenantID, Person: p.MembershipID, Opened: shown.OpenedInTheHour})
		}
	}

	return web.JSON(shown).WithHeader("Cache-Control", "no-store")
}

// AccessLog answers with who did what with an access.
func AccessLog(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	client, access := r.PathValue("client"), r.PathValue("access")
	var lines []accesses.Line
	var more bool
	if err := read(r, who, func(ctx context.Context, _ sdk.Tx, store *accesses.Store) error {
		if _, err := store.Find(ctx, client, access); err != nil {
			return err
		}
		lines, more, err = store.Record(ctx, accesses.Filter{Client: client, Access: access, Limit: accesses.Shown})

		return err
	}); err != nil {
		return records.Failure(r, err)
	}

	return web.JSON(map[string]any{"lines": lines, "more": more}).WithHeader("Cache-Control", "no-store")
}

// told are what the history of a client says about its accesses. Who saw a password is only in the record.
var told = map[accesses.Deed]clients.Deed{
	accesses.Stored:          "access_stored",
	accesses.Changed:         "access_changed",
	accesses.PasswordChanged: "access_password_changed",
	accesses.AudienceChanged: "access_audience_changed",
	accesses.Deleted:         "access_deleted",
	accesses.Asked:           "access_asked",
	accesses.AskCanceled:     "access_ask_canceled",
	accesses.PutOut:          "access_shown",
	accesses.TakenBack:       "access_hidden",
	accesses.Invited:         "access_invited",
	accesses.Erased:          "access_erased",
	accesses.Uninvited:       "access_uninvited",
}

// addAccesses puts what changed in the accesses in the history, for whoever sees them.
func addAccesses(r *web.Request, who modules.Who, id string, shown *history) error {
	if !seesAccesses(r, who.Principal) {
		return nil
	}

	return read(r, who, func(ctx context.Context, _ sdk.Tx, store *accesses.Store) error {
		deeds := []accesses.Deed{}
		for deed := range told {
			deeds = append(deeds, deed)
		}
		lines, more, err := store.Record(ctx, accesses.Filter{Client: id, Deeds: deeds, Limit: clients.MaxHistory})
		if err != nil {
			return err
		}
		for _, line := range lines {
			shown.Changes = append(shown.Changes, past{ID: line.ID, At: line.At, Person: line.Person, Deed: told[line.Deed], Names: []string{line.Access}})
		}
		shown.Older = shown.Older || more
		shown.trim()

		return nil
	})
}

// trim puts the newest first, and leaves out those that are too many.
func (h *history) trim() {
	slices.SortStableFunc(h.Changes, func(a, b past) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID)) })
	if len(h.Changes) > clients.MaxHistory {
		h.Changes, h.Older = h.Changes[:clients.MaxHistory], true
	}
}
