package clients

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/internal/core/i18n"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/sdk"
)

// CreateContact has the contacts of a client, with the form for a new one.
func CreateContact(r *web.Request) *web.Response { return editContact(r, "") }

// EditContact has the contacts of a client, with the form of one of them.
func EditContact(r *web.Request) *web.Response { return editContact(r, r.PathValue("contact")) }

func editContact(r *web.Request, id string) *web.Response {
	return show(r, tabContacts, func(s *sheet) error {
		var shown *contact
		for i := range s.contacts {
			if s.contacts[i].ID == id {
				shown = &s.contacts[i]
			}
		}
		target := sdk.Target{Operation: sdk.Create}
		if id != "" {
			if shown == nil {
				return auth.ErrNotFound
			}
			target = sdk.Target{Operation: sdk.Edit, ID: id}
		}
		custom, err := customForm(r, directory.Contact, target)
		if err != nil {
			return err
		}
		s.props["editing"] = map[string]any{"contact": shown, "custom": custom, "locales": i18n.Core().Locales()}

		return s.listContacts(r)
	})
}

// StoreContact adds a contact to a client.
func StoreContact(r *web.Request) *web.Response {
	params, err := contactInput(r)
	if errors.Is(err, picture.ErrInvalid) {
		return photoInvalid(r)
	}
	if err != nil {
		return web.Fail(err)
	}

	id := r.PathValue("client")
	return save(r, directory.Contact, sdk.Target{Operation: sdk.Create}, nil, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) (string, error) {
		return clients.AddContact(ctx, tx, p, id, params, r.IP())
	}, func() *web.Response { return form.Done(r, Path+"/"+id+"/"+tabContacts, "core.contacts.saved", nil) })
}

// UpdateContact changes a contact.
func UpdateContact(r *web.Request) *web.Response {
	params, err := contactInput(r)
	if errors.Is(err, picture.ErrInvalid) {
		return photoInvalid(r)
	}
	if err != nil {
		return web.Fail(err)
	}

	id, contact := r.PathValue("client"), r.PathValue("contact")
	return save(r, directory.Contact, sdk.Target{Operation: sdk.Edit, ID: contact}, nil, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) (string, error) {
		return contact, clients.UpdateContact(ctx, tx, p, id, contact, params, r.IP())
	}, func() *web.Response { return form.Done(r, Path+"/"+id+"/"+tabContacts, "core.contacts.saved", nil) })
}

// MainContact makes a contact the one who speaks for the client.
func MainContact(r *web.Request) *web.Response {
	return changeContacts(r, "core.contacts.main_saved", func(p *auth.Principal, id string) error {
		return store(r).SetMain(r, p, id, r.PathValue("contact"), r.IP())
	})
}

// DestroyContact deletes a contact. "next" may say who becomes the main one in its place.
func DestroyContact(r *web.Request) *web.Response {
	next := r.URL.Query().Get("next")
	if next != "" && !sdk.IsID(next) {
		return web.Abort(http.StatusNotFound)
	}

	return changeContacts(r, "core.contacts.deleted", func(p *auth.Principal, id string) error {
		return store(r).RemoveContact(r, p, id, r.PathValue("contact"), next, r.IP())
	})
}

func changeContacts(r *web.Request, done string, fn func(p *auth.Principal, id string) error) *web.Response {
	return changeTab(r, "/"+tabContacts, done, fn)
}

func photoInvalid(r *web.Request) *web.Response {
	return form.RefuseField(r, "photo", "core.clients.logo_invalid", map[string]any{"max": picture.MaxBytes >> 20})
}

// photoOf reads an image that came inside the form, such as data:image/png;base64,iVBOR.
func photoOf(text string) ([]byte, error) {
	if text == "" {
		return nil, nil
	}
	_, encoded, ok := strings.Cut(text, ";base64,")
	if !ok || base64.StdEncoding.DecodedLen(len(encoded)) > picture.MaxBytes+3 {
		return nil, picture.ErrInvalid
	}
	file, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(file) == 0 {
		return nil, picture.ErrInvalid
	}

	return file, nil
}

func contactInput(r *web.Request) (clients.ContactParams, error) {
	var fields struct {
		Name     string   `json:"name"`
		JobTitle string   `json:"jobTitle"`
		Email    string   `json:"email"`
		Phone    string   `json:"phone"`
		Locale   string   `json:"locale"`
		Tags     []string `json:"tags"`
		Main     bool     `json:"main"`
		// Photo is a new image, as a data URL. With the custom fields beside it, the form cannot be multipart.
		Photo       string `json:"photo"`
		RemovePhoto bool   `json:"removePhoto"`
	}
	err := r.ValidateInto(&fields,
		rule.Field(&fields.Name, rule.Required, rule.Max(maxName)),
		rule.Field(&fields.JobTitle, rule.Max(maxName)),
		rule.Field(&fields.Email, rule.Email, rule.Max(maxEmail)),
		rule.Field(&fields.Phone, rule.Max(maxPhone)),
		rule.Field(&fields.Tags, rule.Max(sdk.MaxTags), rule.Each(rule.Required, rule.Max(sdk.MaxTagName))),
	)

	params := clients.ContactParams{
		Name: fields.Name, JobTitle: fields.JobTitle, Email: fields.Email, Phone: fields.Phone, Locale: fields.Locale, Tags: fields.Tags,
		Main: fields.Main, RemovePhoto: fields.RemovePhoto,
	}
	if err != nil {
		return params, err
	}
	params.Photo, err = photoOf(fields.Photo)

	return params, err
}
