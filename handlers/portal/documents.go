package portal

import (
	"bytes"
	"context"
	"database/sql"

	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/records"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the documents that people sign, such as contracts, which the agency showed to a client (EM-113). They are
// records of the portal as the others: the module decides what a contact sees, and nothing here reads around it.

// SignedPath has the files of the documents, below the kind and the record.
const SignedPath = Path + "/signed"

// awaited is a document in a list, with who still has to sign.
type awaited struct {
	*sdk.PortalItem
	Awaits []signings.Awaits `json:"awaits"`
}

// waiting is what stands on its own on the first page: a document, with where its record is.
type waiting struct {
	signings.Awaits
	Path  string `json:"path"`
	Texts string `json:"texts"`
}

// awaiting reads the documents of a kind that the contact sees, in tx.
func awaiting(ctx context.Context, tx *sql.Tx, r *web.Request, who modules.Who, res *modules.Resource) ([]awaited, error) {
	list, err := registry(r).ListOut(ctx, tx, who, res, sdk.PortalQuery{Every: true, Limit: inside})
	if err != nil {
		return nil, err
	}
	all := make([]awaited, len(list.Items))
	for i := range list.Items {
		all[i].PortalItem = &list.Items[i]
		if all[i].Awaits, err = records.Signings(r).Awaiting(ctx, tx, who, res, all[i].PortalItem, false); err != nil {
			return nil, err
		}
	}

	return all, nil
}

func documents(r *web.Request, res *modules.Resource) *web.Response {
	var all []awaited
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) (err error) {
		all, err = awaiting(ctx, tx, r, who, res)

		return err
	}); err != nil {
		return failed(r, err)
	}

	return page.Render(r, "PortalDocuments", res.Key(res.Module, "portal_title"), inertia.Props{"kind": worksOf(res), "items": all})
}

// documentsAtHome has what waits for the signature of the person, on the first page.
func documentsAtHome(r *web.Request, p *auth.Principal) (all []waiting, err error) {
	all = []waiting{}
	if !p.SeesArea(auth.AreaContracts) {
		return all, nil
	}

	return all, read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		kinds, err := registry(r).InPortal(ctx, tx, who)
		if err != nil {
			return err
		}
		for _, res := range kinds {
			if !res.Portal.Papers {
				continue
			}
			found, err := awaiting(ctx, tx, r, who, res)
			if err != nil {
				return err
			}
			for _, one := range found {
				for _, it := range one.Awaits {
					if it.State == signings.StateSign {
						all = append(all, waiting{it, worksOf(res).Path + "/" + one.ID, worksOf(res).Texts})
					}
				}
			}
		}

		return nil
	})
}

func document(r *web.Request, res *modules.Resource, id string) *web.Response {
	props := inertia.Props{"kind": worksOf(res)}
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		item, err := registry(r).OpenOut(ctx, tx, who, res, id)
		if err != nil {
			return err
		}
		store := records.Signings(r)
		if err := store.Finished(ctx, tx, who, res, item); err != nil {
			return err
		}
		one := awaited{PortalItem: item}
		if one.Awaits, err = store.Awaiting(ctx, tx, who, res, item, true); err != nil {
			return err
		}
		for i := range one.Awaits {
			if paper := one.Awaits[i].Paper; paper != nil && paper.Look.Logo != "" {
				paper.Look.Logo = SignedPath + "/" + res.Portal.Path + "/" + id + "/logo"
			}
		}
		props["item"] = one
		if props["custom"], err = registry(r).CustomOut(ctx, tx, who, res, id); err != nil {
			return err
		}
		rules, err := portal.RulesOf(ctx, tx, who.Principal.TenantID)
		if err != nil {
			return err
		}
		props["talk"], err = talks(r).Out(ctx, tx, who, res.ListKey(), id, rules, records.Asked(r, "messages"))

		return err
	}); err != nil {
		return failed(r, err)
	}
	opened(r, res.ListKey(), id)

	return page.Render(r, "PortalDocument", res.Key(res.Module, "portal_title"), props)
}

// DocumentLogo is that of the text of a document, for who sees it.
func DocumentLogo(r *web.Request) *web.Response {
	res := registry(r).PortalAt(r.PathValue("kind"))
	if res == nil || !res.Portal.Papers || !sdk.IsID(r.PathValue("record")) {
		return Missing(r)
	}
	var drawn []byte
	if err := read(r, func(ctx context.Context, tx *sql.Tx, who modules.Who) error {
		if _, err := registry(r).OpenOut(ctx, tx, who, res, r.PathValue("record")); err != nil {
			return err
		}

		return rls.AsSystem(ctx, tx, func() (err error) {
			if drawn, _, err = papers.Images(ctx, tx, who.Principal.TenantID); err == nil && drawn == nil {
				err = sdk.ErrNotFound
			}

			return err
		})
	}); err != nil {
		return failed(r, err)
	}

	return form.Image(drawn).WithHeader("Cache-Control", "private, no-store")
}

// SignedDocument downloads what everyone signed: the document of the page, or one that changed it.
func SignedDocument(r *web.Request) *web.Response {
	who, err := whoOf(r)
	if err != nil {
		return web.Fail(err)
	}
	res := registry(r).PortalAt(r.PathValue("kind"))
	if res == nil || !res.Portal.Papers || !sdk.IsID(r.PathValue("record")) || !sdk.IsID(r.PathValue("paper")) {
		return Missing(r)
	}
	name, file, address, err := records.Signings(r).SignedOf(r.Context(), who, res, r.PathValue("record"), r.PathValue("paper"))
	if err != nil {
		return failed(r, err)
	}
	if address != "" {
		return web.Redirect(address).WithHeader("Cache-Control", "no-store").WithHeader("Referrer-Policy", "no-referrer")
	}

	return web.Attachment(name, bytes.NewReader(file)).WithHeader("Cache-Control", "no-store")
}
