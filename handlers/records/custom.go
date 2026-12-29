package records

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// FieldsPath has the records that a custom field of another record may point to.
const FieldsPath = "/app/fields"

// Offered answers with the records that a person may choose in a custom field.
func Offered(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	text := []rune(clean(r.URL.Query().Get("q")))
	registry := services.From(r.Context()).Modules
	var options []sdk.Option
	if err := registry.Within(r.Context(), db.From(r).Pool(), who, func(ctx context.Context, tx sdk.Tx) (err error) {
		options, err = registry.OfferedFor(ctx, tx, r.PathValue("field"), string(text[:min(len(text), maxQuery)]))

		return err
	}); err != nil {
		return failure(r, err)
	}

	return web.JSON(map[string]any{"options": options}).WithHeader("Cache-Control", "no-store")
}

// CustomOf reads the custom fields that came with the form of a record whose pages are of the Core.
func CustomOf(r *web.Request) (sdk.Values, error) {
	var sent struct {
		// The framework turns an empty text into null.
		Custom map[string][]*string `json:"custom"`
	}
	err := r.BindInto(&sent)

	return cleanValues(sent.Custom), err
}

// SaveWithCustom saves a record of the Core together with its custom fields. save returns its ID. also has what
// is wrong with the other fields, so that the person sees everything at once.
func SaveWithCustom(ctx context.Context, tx sdk.Tx, res *modules.Resource, target sdk.Target, sent sdk.Values, also []modules.Invalid, save func() (string, error)) (string, error) {
	fields, err := modules.CustomForm(ctx, tx, res, target)
	if err != nil {
		return "", err
	}
	values, invalid := modules.CheckForm(fields, sent)
	invalid = append(invalid, also...)
	if len(invalid) > 0 {
		return "", refusal(invalid)
	}
	id, err := save()
	if err != nil {
		return "", err
	}

	return id, modules.SaveCustom(ctx, tx, res, target, id, values)
}

// Refused is what [Failure] answers with everything that is wrong with a form.
func Refused(invalid []modules.Invalid) error { return refusal(invalid) }

// Failure answers what a form, or a record that the person does not see, went wrong with.
func Failure(r *web.Request, err error) *web.Response { return failure(r, err) }
