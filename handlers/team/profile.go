package team

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/hours"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/staff"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

func editing(id string) sdk.Target { return sdk.Target{Operation: sdk.Edit, ID: id} }

// New opens the form that invites someone: nobody makes the account of another person.
func New(*web.Request) *web.Response { return web.Redirect(staff.InvitationsPath + "?new=1") }

// Edit has the form of the profile of someone, for themselves and for whoever reaches them.
func Edit(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	person, err := find(r, who.Principal)
	if err == nil && !person.Self && !person.Manageable {
		err = auth.ErrNotFound
	}
	if err != nil {
		return failure(r, err)
	}
	profile, err := times(r).Profile(r.Context(), who, person.ID)
	if err != nil {
		return failure(r, err)
	}
	registry := services.From(r.Context()).Modules
	var fields []sdk.Field
	if err := registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) (err error) {
		fields, err = modules.CustomForm(ctx, tx, registry.Core(staff.Kind), editing(person.ID))

		return err
	}); err != nil {
		return failure(r, err)
	}

	return page.Render(r, "MemberForm", "core.member.edit", inertia.Props{
		"member": person, "profile": profile, "customFields": append([]sdk.Field{}, fields...), "limits": form.ProfileLimits(),
	})
}

// Update changes the profile of someone, their week, their rate, and their custom fields: everything or nothing.
func Update(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		form.Profile
		Week int64      `json:"week"`
		Rate *sdk.Money `json:"rate"`
		Past bool       `json:"past"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	params, err := fields.Params()
	if err != nil {
		return failure(r, err)
	}
	sent, err := records.CustomOf(r)
	if err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("member")
	if !sdk.IsID(id) {
		return web.Abort(http.StatusNotFound)
	}
	registry := services.From(r.Context()).Modules
	resource := registry.Core(staff.Kind)
	// The functions of staff and of hours write the audit trail.
	err = registry.Change(r.Context(), db.From(r).Pool(), who, resource, "", "", &modules.Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
		raw, who := modules.Core(tx)
		// Before anything about the person: this also locks the team, so nobody changes who reaches whom meanwhile.
		if err := rls.AsSystem(ctx, raw, func() error { return staff.Reach(ctx, raw, who.Principal, id) }); err != nil {
			return "", err
		}

		return records.SaveWithCustom(ctx, tx, resource, editing(id), sent, nil, func() (string, error) {
			if err := rls.AsSystem(ctx, raw, func() error { return staff.Save(ctx, raw, who.Principal, id, params, who.IP) }); err != nil {
				return "", err
			}

			return id, hours.SaveProfile(ctx, tx, id, fields.Week, fields.Rate, fields.Past)
		})
	})
	if err != nil {
		return failure(r, err)
	}
	done := "core.team.profile_saved"
	if fields.Past {
		done = "core.team.profile_saved_past"
	}

	return form.Done(r, Path+"/"+id, done, nil)
}

// Photo serves the image of someone, to themselves and to whoever manages the team.
func Photo(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	drawn, err := files(r).Photo(r, principal, r.PathValue("member"), r.PathValue("checksum"))
	if err != nil {
		return failure(r, err)
	}

	return form.Image(drawn)
}

// StoreNote keeps a note that only its author reads.
func StoreNote(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	var fields struct {
		Body string `json:"body"`
	}
	if err := r.BindInto(&fields); err != nil {
		return web.Fail(err)
	}
	person, err := store(r).TeamMember(r, principal, r.PathValue("member"))
	if err == nil {
		err = files(r).AddNote(r, principal, person.ID, fields.Body)
	}
	if err != nil {
		return failure(r, err)
	}

	return web.Back()
}

// DestroyNote takes away a note of whoever asks.
func DestroyNote(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if err := files(r).DeleteNote(r, principal, r.PathValue("member"), r.PathValue("note")); err != nil {
		return failure(r, err)
	}

	return web.Back()
}
