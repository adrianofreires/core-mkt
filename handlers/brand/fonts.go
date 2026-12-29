package brand

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/rate"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/fonts"
	"github.com/adrianofreires/core-mkt/services"
)

// FontsPath has the fonts of Google, which this server brings, so that no browser asks Google for one.
const FontsPath = "/app/fonts"

// downloads stops one person from using all of the connection of the server.
var downloads = rate.PerMinute(20)

// SearchFonts answers with the families that have a text in their name.
func SearchFonts(r *web.Request) *web.Response {
	text := []rune(r.URL.Query().Get("q"))

	return web.JSON(map[string]any{"fonts": fonts.Search(string(text[:min(len(text), 100)]))})
}

// SampleFont is a file with only the letters of a sample, in the weight closest to the one of the address.
func SampleFont(r *web.Request) *web.Response {
	family, found := fonts.Find(r.PathValue("family"))
	weight, err := strconv.Atoi(r.PathValue("weight"))
	if !found || err != nil {
		return web.Abort(http.StatusNotFound)
	}
	file, err := services.From(r.Context()).Fonts.Sample(r.Context(), family.Name, family.Near(weight))
	if err != nil {
		return absent(r, err)
	}

	return web.Attachment("sample.ttf", bytes.NewReader(file)).WithHeader("Content-Disposition", "inline").
		WithHeader("Content-Type", "font/ttf").WithHeader("Cache-Control", "private, max-age=2592000")
}

// absent is for when Google does not answer: the page then shows the name without a sample.
func absent(r *web.Request, err error) *web.Response {
	if errors.Is(err, fonts.ErrUnknown) {
		return web.Abort(http.StatusNotFound)
	}
	slog.WarnContext(r.Context(), "fonts", "error", err)

	return web.Abort(http.StatusBadGateway)
}

// DownloadFont is a ZIP with the files of a family, whose licence allows it, in the weights of the address.
func DownloadFont(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	if refusal := form.Throttle(r, form.Limit{Key: form.Key("fonts", p.TenantID, p.MembershipID), Per: downloads}); refusal != nil {
		return refusal
	}
	weights := []int{}
	for _, one := range strings.Split(r.URL.Query().Get("weights"), ",") {
		if weight, err := strconv.Atoi(one); err == nil {
			weights = append(weights, weight)
		}
	}
	family := r.PathValue("family")
	archive, err := services.From(r.Context()).Fonts.Archive(r.Context(), family, weights)
	if err != nil {
		return absent(r, err)
	}

	return web.Attachment(strings.ReplaceAll(family, " ", "-")+".zip", bytes.NewReader(archive)).WithHeader("Content-Type", "application/zip")
}
