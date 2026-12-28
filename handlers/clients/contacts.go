package clients

import (
	"context"
	"database/sql"

	"go.laravel.com/inertia"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/directory"
	"github.com/adrianofreires/core-mkt/sdk"
)

// CreateContact has the form for a new contact of a client.
func CreateContact(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response { return editContact(r, p, nil) })
}

// EditContact has the form of a contact.
func EditContact(r *web.Request) *web.Response {
	return with(r, func(p *auth.Principal) *web.Response {
		found, err := store(r).Contact(r, p, r.PathValue("client"), r.PathValue("contact"))
		if err != nil {
			return failure(err)
		}
		shown := presentContact(found)

		return editContact(r, p, &shown)
	})
}

func editContact(r *web.Request, p *auth.Principal, c *contact) *web.Response {
	owner, err := store(r).Find(r, p, r.PathValue("client"))
	if err != nil {
		return failure(err)
	}

	tags, err := tagChoices(r)
	if err != nil {
		return web.Fail(err)
	}

	target := sdk.Target{Operation: sdk.Create}
	if c != nil {
		target = sdk.Target{Operation: sdk.Edit, ID: c.ID}
	}
	custom, err := customForm(r, directory.Contact, target)
	if err != nil {
		return records.Failure(r, err)
	}

	return page.Render(r, "ContactForm", "core.clients.contacts", inertia.Props{
		"client": map[string]string{"id": owner.ID, "name": owner.Name}, "contact": c, "tags": tags, "custom": custom,
	})
}

// StoreContact adds a contact to a client.
func StoreContact(r *web.Request) *web.Response {
	params, err := contactInput(r)
	if err != nil {
		return web.Fail(err)
	}

	id := r.PathValue("client")
	return save(r, directory.Contact, sdk.Target{Operation: sdk.Create}, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) (string, error) {
		return clients.AddContact(ctx, tx, p, id, params, r.IP())
	}, func() *web.Response { return form.Done(r, Path+"/"+id, "core.contacts.saved", nil) })
}

// UpdateContact changes a contact.
func UpdateContact(r *web.Request) *web.Response {
	params, err := contactInput(r)
	if err != nil {
		return web.Fail(err)
	}

	id, contact := r.PathValue("client"), r.PathValue("contact")
	return save(r, directory.Contact, sdk.Target{Operation: sdk.Edit, ID: contact}, func(ctx context.Context, tx *sql.Tx, p *auth.Principal) (string, error) {
		return contact, clients.UpdateContact(ctx, tx, p, id, contact, params, r.IP())
	}, func() *web.Response { return form.Done(r, Path+"/"+id, "core.contacts.saved", nil) })
}

// DestroyContact deletes a contact.
func DestroyContact(r *web.Request) *web.Response {
	return change(r, "core.contacts.deleted", func(p *auth.Principal, id string) error {
		return store(r).RemoveContact(r, p, id, r.PathValue("contact"), r.IP())
	})
}

func contactInput(r *web.Request) (clients.ContactParams, error) {
	var fields struct {
		Name     string   `json:"name"`
		JobTitle string   `json:"jobTitle"`
		Email    string   `json:"email"`
		Phone    string   `json:"phone"`
		Tags     []string `json:"tags"`
	}
	err := r.ValidateInto(&fields,
		rule.Field(&fields.Name, rule.Required, rule.Max(maxName)),
		rule.Field(&fields.JobTitle, rule.Max(maxName)),
		rule.Field(&fields.Email, rule.Email, rule.Max(maxEmail)),
		rule.Field(&fields.Phone, rule.Max(maxPhone)),
		rule.Field(&fields.Tags, rule.Max(sdk.MaxTags), rule.Each(rule.Required, rule.Max(sdk.MaxTagName))),
	)

	return clients.ContactParams{Name: fields.Name, JobTitle: fields.JobTitle, Email: fields.Email, Phone: fields.Phone, Tags: fields.Tags}, err
}
