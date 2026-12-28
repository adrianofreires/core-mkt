package form

import (
	"encoding/base64"
	"strings"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/staff"
)

// RefusePhoto says why the image of a person was refused.
func RefusePhoto(r *web.Request) *web.Response {
	return RefuseField(r, "photo", "core.clients.logo_invalid", map[string]any{"max": picture.MaxBytes >> 20})
}

// PhotoOf reads an image that came inside the form, such as data:image/png;base64,iVBOR.
func PhotoOf(text string) ([]byte, error) {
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

// Profile is what a form sends about someone of the team. They change it in their account, and whoever manages the team
// in the page of the person.
type Profile struct {
	JobTitle  string `json:"jobTitle"`
	Phone     string `json:"phone"`
	Signature string `json:"signature"`
	// The framework turns an empty text into null.
	Links       []*string `json:"links"`
	Photo       string    `json:"photo"`
	RemovePhoto bool      `json:"removePhoto"`
}

// Params returns [picture.ErrInvalid] for a photo that is not an image.
func (p Profile) Params() (staff.Params, error) {
	photo, err := PhotoOf(p.Photo)
	params := staff.Params{JobTitle: p.JobTitle, Phone: p.Phone, Signature: p.Signature, Photo: photo, RemovePhoto: p.RemovePhoto}
	for _, link := range p.Links {
		if link != nil {
			params.Links = append(params.Links, *link)
		}
	}

	return params, err
}

// ProfileLimits tells the browser how long each field may be.
func ProfileLimits() map[string]int {
	return map[string]int{"jobTitle": staff.MaxJobTitle, "phone": staff.MaxPhone, "links": staff.MaxLinks, "signature": staff.MaxSignature}
}
