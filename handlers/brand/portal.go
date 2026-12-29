package brand

import (
	"net/http"
	"slices"

	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/files"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	corefiles "github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file is the brand as the client reads it in the portal (EM-89).

// PortalPath is its page there. The addresses of its files are below it.
const PortalPath = portal.Path + "/" + Tab

// PortalFontsPath is [FontsPath] for the portal.
const PortalFontsPath = portal.Path + "/fonts"

// Theirs returns the brand of the client whose portal the person is in, or sdk.ErrNotFound when they do not see it. Only
// what the client may know is there: no name of the team, no restricted field, and no file that the page does not show.
func Theirs(r *web.Request) (*View, error) {
	who, err := whoOf(r)
	if err != nil {
		return nil, err
	}
	p := who.Principal
	if !p.SeesArea(auth.AreaBrand) {
		return nil, sdk.ErrNotFound
	}
	view := &View{Path: PortalPath}
	if err := view.fill(r, who, p.PartyID, false); err != nil {
		return nil, err
	}
	view.Client, view.Last = p.ClientName, nil
	view.Custom = slices.DeleteFunc(view.Custom, func(one sdk.CustomValue) bool { return !public(one.Cell) })

	all, shown := view.Files, view.Brand.Files()
	view.Files = &corefiles.Folder{Key: all.Key, ID: all.ID, Files: []corefiles.File{}, Stored: all.Stored, Accepts: []string{}, Label: all.Label}
	for _, file := range all.Files {
		if file.State == "ready" && slices.Contains(shown, file.ID) {
			file.By, file.Why, file.Keeps = "", "", false
			view.Files.Files = append(view.Files.Files, file)
		}
	}

	return view, nil
}

// public reports whether the client may read a custom field. One that points to the team, or to another record, stays in
// the agency.
func public(cell sdk.Cell) bool {
	switch cell.Kind {
	case "person", "people", "client":
		return false
	}

	return len(cell.People) == 0 && cell.Label != "core.fields.hidden_record" && (cell.Href == "" || cell.Href[0] != '/')
}

// PortalFile goes to a file that the page of the portal shows.
func PortalFile(r *web.Request) *web.Response { return portalFile(r, sendFile) }

// PortalPicture is [Picture] for the portal.
func PortalPicture(r *web.Request) *web.Response { return portalFile(r, sendPicture) }

func portalFile(r *web.Request, send func(r *web.Request, client, id string) *web.Response) *web.Response {
	view, err := Theirs(r)
	if err != nil {
		return records.Failure(r, err)
	}
	id := r.PathValue("file")
	if !slices.ContainsFunc(view.Files.Files, func(one corefiles.File) bool { return one.ID == id }) {
		return web.Abort(http.StatusNotFound)
	}

	return send(r, view.Files.ID, id)
}

func sendFile(r *web.Request, client, id string) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	address, err := files.StoreOf(r).OpenShared(r.Context(), who, clients.BrandKey, client, id, r.URL.Query().Has("save"))
	if err != nil {
		return records.Failure(r, err)
	}

	return web.Redirect(address).WithHeader("Cache-Control", "no-store")
}
