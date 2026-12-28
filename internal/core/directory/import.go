package directory

import (
	"context"
	"database/sql"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxName  = 160
	maxEmail = 254
	maxPhone = 40
)

var (
	emailField = sdk.ImportField{
		Field: sdk.Field{Name: "email", Kind: sdk.FieldText, Label: "core.clients.email", Max: maxEmail}, Role: sdk.ImportEmail,
		Words: []string{"e-mail", "email", "email principal", "e-mail principal", "email address", "e-mail 1 - value"}, Example: "core.import.example_email",
	}
	phoneField = sdk.ImportField{
		Field: sdk.Field{Name: "phone", Kind: sdk.FieldText, Label: "core.clients.phone", Max: maxPhone},
		Words: []string{"telefone", "phone", "phone number", "celular", "whatsapp", "mobile", "phone 1 - value"}, Example: "core.import.example_phone",
	}
	tagsField = sdk.ImportField{
		Field: sdk.Field{Name: "tags", Kind: sdk.FieldTags, Label: "core.bulk.tags"},
		Words: []string{"tags", "tag", "labels", "label", "etiquetas", "etiqueta", "marcadores"}, Many: true,
	}
)

func fixed(fields ...sdk.ImportField) func(context.Context, sdk.Tx) ([]sdk.ImportField, error) {
	return func(context.Context, sdk.Tx) ([]sdk.ImportField, error) { return fields, nil }
}

func importClients() *sdk.Import {
	return &sdk.Import{
		Fields: clientColumns(
			sdk.ImportField{
				Field:   sdk.Field{Name: "name", Kind: sdk.FieldText, Label: "core.clients.name", Required: true, Max: maxName},
				Words:   []string{"nome", "name", "cliente", "client", "customer", "empresa", "company", "company name", "nome fantasia", "razao social"},
				Example: "core.import.example_client",
			},
			sdk.ImportField{
				Field: sdk.Field{Name: "document", Kind: sdk.FieldText, Label: "core.clients.document", Max: 40},
				Words: []string{"documento", "vat number", "tax id", "document"}, By: "country",
			},
			emailField, phoneField, tagsField),
		Known: func(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow) ([]int, error) {
			return known(ctx, tx, rows, fromClients, `n.name IN (SELECT name FROM there)`)
		},
		Save: func(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow) ([]string, error) {
			return each(rows, func(row sdk.ImportRow) (id string, err error) {
				err = change(tx, func(raw *sql.Tx, who modules.Who) error {
					params := clients.Params{
						Kind: clients.Organization, Name: row.Values.Get("name"), Document: row.Values.Get("document"),
						Email: row.Values.Get("email"), Phone: row.Values.Get("phone"), Website: row.Values.Get("website"),
						Country: row.Values.Get("country"), Groups: row.Values["groups"], Tags: row.Values["tags"],
						Address: clients.Address{
							PostalCode: row.Values.Get("postal_code"), Street: row.Values.Get("street"), Number: row.Values.Get("number"),
							Extra: row.Values.Get("extra"), District: row.Values.Get("district"), City: row.Values.Get("city"), Region: row.Values.Get("region"),
						},
					}
					if err := modules.FromFile(ctx, tx, &params); err != nil {
						return err
					}
					id, err = clients.Create(ctx, raw, who.Principal, params, who.IP)

					return err
				})

				return id, err
			})
		},
		Undo: undo(clients.Undo),
	}
}

// clientColumns adds the groups of the agency, the site, and the address, and marks what the agency asks of a client.
func clientColumns(fields ...sdk.ImportField) func(context.Context, sdk.Tx) ([]sdk.ImportField, error) {
	return func(ctx context.Context, tx sdk.Tx) ([]sdk.ImportField, error) {
		raw, who := modules.Core(tx)
		groups, err := clients.AllGroups(ctx, raw, who.Principal)
		if err != nil {
			return nil, err
		}
		rules, err := clients.ReadRules(ctx, raw, who.Principal)
		if err != nil {
			return nil, err
		}
		words, documents, postal, err := modules.PackColumns(ctx, tx)
		if err != nil {
			return nil, err
		}
		say := &texts{tx: tx}
		all := slices.Clone(fields)
		if len(groups) > 0 {
			// With a Text, the person says what each name that no group has is.
			all = append(all, sdk.ImportField{
				Field: sdk.Field{Name: "groups", Kind: sdk.FieldChoices, Label: "core.client.groups", Text: say.of("core.client.groups"), Options: groupOptions(groups)},
				Words: []string{"grupos", "grupo", "groups", "group", "customer groups", "segmento", "segment"},
			})
		}
		text := func(name, label string, words ...string) sdk.ImportField {
			return sdk.ImportField{Field: sdk.Field{Name: name, Kind: sdk.FieldText, Label: label, Max: clients.MaxAddress}, Words: words}
		}
		countries := []sdk.Option{}
		for _, code := range clients.Countries {
			countries = append(countries, sdk.Option{Value: code, Text: code, As: "country"})
		}
		all = append(all,
			sdk.ImportField{
				Field: sdk.Field{Name: "website", Kind: sdk.FieldLink, Label: "core.clients.website", Text: say.of("core.clients.website"), Max: clients.MaxWebsite},
				Words: []string{"site", "website", "web site", "url", "pagina", "homepage"},
			},
			sdk.ImportField{
				Field: sdk.Field{Name: "country", Kind: sdk.FieldSelect, Label: "core.clients.country", Text: say.of("core.clients.country"), Options: countries},
				Words: []string{"pais", "country", "country code"},
			},
			text("postal_code", "core.clients.postal_code", "cep", "codigo postal", "zip", "zip code", "postal code", "postcode"),
			text("street", "core.clients.street", "rua", "logradouro", "endereco", "street", "address", "street address", "address line 1"),
			text("number", "core.clients.number", "numero", "number", "street number"),
			text("extra", "core.clients.extra", "complemento", "address line 2", "suite", "unit"),
			text("district", "core.clients.district", "bairro", "district", "neighborhood"),
			text("city", "core.clients.city", "cidade", "city", "municipio", "town"),
			text("region", "core.clients.region", "estado", "uf", "state", "region", "province"))
		for i := range all {
			switch all[i].Name {
			case "document":
				all[i].Formats, all[i].Words = documents, append(words, all[i].Words...)
			case "postal_code":
				all[i].Formats, all[i].By = postal, "country"
			}
		}
		carried := map[string]bool{}
		for _, demand := range rules.Asks() {
			for _, field := range demand.Fields {
				carried[field] = true
			}
		}
		for i := range all {
			all[i].Wanted = carried[all[i].Name]
		}

		return all, say.err
	}
}

func importContacts() *sdk.Import {
	return &sdk.Import{
		Fields: fixed(
			sdk.ImportField{
				Field: sdk.Field{Name: "name", Kind: sdk.FieldText, Label: "core.clients.name", Required: true, Max: maxName},
				Words: []string{"nome", "name", "nome completo", "full name", "contato", "contact"}, Example: "core.import.example_contact",
			},
			sdk.ImportField{
				Field: sdk.Field{Name: "client", Kind: sdk.FieldText, Label: "core.contact.client", Required: true, Max: maxName}, Role: sdk.ImportClient,
				Words:   []string{"cliente", "client", "customer", "empresa", "company", "organization", "organizacao", "conta", "account"},
				Example: "core.import.example_client",
			},
			sdk.ImportField{
				Field: sdk.Field{Name: "job", Kind: sdk.FieldText, Label: "core.contacts.job_title", Max: maxName},
				Words: []string{"cargo", "funcao", "job title", "job", "position", "title"}, Example: "core.import.example_job",
			},
			emailField, phoneField, tagsField),
		Known: func(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow) ([]int, error) {
			// Two people may have the same name, so an e-mail decides when both sides have one.
			return known(ctx, tx, rows, fromContacts, `CASE WHEN n.email = '' THEN n.name IN (SELECT name FROM there)
				ELSE n.email IN (SELECT email FROM there) OR n.name IN (SELECT name FROM there WHERE email = '') END`)
		},
		Save: func(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow) ([]string, error) {
			return each(rows, func(row sdk.ImportRow) (id string, err error) {
				err = change(tx, func(raw *sql.Tx, who modules.Who) error {
					id, err = clients.AddContact(ctx, raw, who.Principal, row.Client, clients.ContactParams{
						Name: row.Values.Get("name"), JobTitle: row.Values.Get("job"), Email: row.Values.Get("email"),
						Phone: row.Values.Get("phone"), Tags: row.Values["tags"],
					}, who.IP)

					return err
				})

				return id, err
			})
		},
		Undo: undo(clients.UndoContacts),
	}
}

// known returns the positions of the rows for which a condition is true. It compares n.name and n.email with
// those of "there", which has the records that the person sees.
func known(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow, from, condition string) ([]int, error) {
	names, emails := make([]string, len(rows)), make([]string, len(rows))
	for i, row := range rows {
		names[i], emails[i] = row.Values.Get("name"), row.Values.Get("email")
	}
	found, err := tx.Query(ctx, `
		WITH there AS MATERIALIZED (
			SELECT core.search_text(p.display_name) AS name, LOWER(COALESCE(p.primary_email, '')) AS email`+from+`
		), n AS MATERIALIZED (
			SELECT core.search_text(TRIM(f.name)) AS name, LOWER(TRIM(f.email)) AS email, f.at
			FROM UNNEST($1::text[], $2::text[]) WITH ORDINALITY f (name, email, at)
		)
		SELECT n.at - 1 FROM n WHERE `+condition+` ORDER BY n.at`, names, emails)

	return sdk.Collect(found, err, func(row sdk.Scanner, at *int) error { return row.Scan(at) })
}

func each(rows []sdk.ImportRow, save func(sdk.ImportRow) (string, error)) ([]string, error) {
	ids := make([]string, len(rows))
	for i, row := range rows {
		var err error
		if ids[i], err = save(row); err != nil {
			return nil, err
		}
	}

	return ids, nil
}

func undo(run func(context.Context, *sql.Tx, *auth.Principal, []string, string) ([]sdk.Left, error)) func(context.Context, sdk.Tx, []string) ([]sdk.Left, error) {
	return func(ctx context.Context, tx sdk.Tx, ids []string) (left []sdk.Left, err error) {
		raw, who := modules.Core(tx)

		return run(ctx, raw, who.Principal, ids, who.IP)
	}
}
