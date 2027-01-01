package gates_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/modules/example"
	"github.com/adrianofreires/core-mkt/sdk"
)

// broken is the example with a mistake.
type broken struct {
	manifest   sdk.Manifest
	migrations func() []sdk.Migration
	texts      fs.FS
	resource   sdk.Resource
	enable     func() error
}

func (b *broken) Manifest() sdk.Manifest                       { return b.manifest }
func (b *broken) Migrations() []sdk.Migration                  { return b.migrations() }
func (b *broken) Translations() fs.FS                          { return b.texts }
func (b *broken) OnTenantEnable(context.Context, string) error { return b.enable() }
func (b *broken) Resources() []sdk.Resource                    { return []sdk.Resource{b.resource} }

// migrate adds a migration after those of the example.
func (b *broken) migrate(statements string) {
	b.migrations = func() []sdk.Migration {
		return append(example.New().Migrations(), sdk.Migration{ModuleID: "example", Version: "0002", Name: "wrong", UpSQL: statements})
	}
}

// paper gives the ideas a text, with one more field.
func (b *broken) paper(field sdk.PaperField) {
	b.resource.Briefs = func(context.Context, sdk.Tx, []string) (map[string]sdk.Brief, error) {
		return map[string]sdk.Brief{}, nil
	}
	b.resource.Paper = &sdk.Paper{
		Tab: "text", Sees: func(sdk.Tx) bool { return true },
		About: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.PaperAbout, error) {
			if id != "" {
				if _, err := b.resource.Show(ctx, tx, id, ""); err != nil {
					return nil, err
				}
			}

			return &sdk.PaperAbout{Title: "Idea", Fields: []sdk.PaperField{field}}, nil
		},
		Changed: func(context.Context, sdk.Tx, string, string) error { return nil },
	}
	b.texts = withTexts(b.texts, (&modules.Resource{Resource: b.resource}).TextKeys("example"))
}

// ask gives the ideas a question, whose form is this one when somebody finds the idea.
func (b *broken) ask(finds bool, form sdk.AskForm) {
	b.resource.Asks = []sdk.Ask{{
		Name: "end", Permission: b.resource.Write,
		Form: func(ctx context.Context, tx sdk.Tx, id string) (*sdk.AskForm, error) {
			if finds {
				if _, err := b.resource.Show(ctx, tx, id, ""); err != nil {
					return nil, err
				}
			}

			return &form, nil
		},
		Run: func(ctx context.Context, tx sdk.Tx, id string, _ sdk.Values) (*sdk.Goes, error) {
			_, err := b.resource.Show(ctx, tx, id, "")

			return nil, err
		},
	}}
	b.texts = withTexts(b.texts, (&modules.Resource{Resource: b.resource}).TextKeys("example"))
}

// opening replaces who reads the ideas.
func (b *broken) opening(condition string) {
	b.migrate(`DROP POLICY ideas_select ON ideas; CREATE POLICY ideas_select ON ideas FOR SELECT TO erp_app USING (` + condition + `);`)
}

func TestTheGatesRefuseWhatIsWrong(t *testing.T) {
	const table = `CREATE TABLE more (tenant_id UUID NOT NULL REFERENCES core.tenants(id) ON DELETE CASCADE%s);
		ALTER TABLE more ENABLE ROW LEVEL SECURITY; ALTER TABLE more FORCE ROW LEVEL SECURITY;`
	for _, test := range []struct {
		name string
		gate gate
		says string // A part of the problem, or empty for the example without a mistake.
		make func(*broken)
		// file and code are one more file of the source.
		file, code string
	}{
		{name: "nothing"},

		{name: "a module that nobody has", gate: contract, says: "unknown module", make: func(b *broken) { b.manifest.Requires = []string{"finance"} }},
		{name: "a license that opens the code of the Core", gate: contract, says: "AGPL-3.0-only", make: func(b *broken) { b.manifest.License = "AGPL-3.0-only" }},
		{name: "another module.json", gate: contract, says: "not what module.json says", make: func(b *broken) { b.manifest.Emits = []string{"example.created"} }},
		{name: "a permission of the Core", gate: contract, says: "core.roles.manage", make: func(b *broken) { b.manifest.Permissions.Agency = []string{"core.roles.manage"} }},
		{name: "a list that loses records", gate: contract, says: "no list shows a new record", make: func(b *broken) {
			b.resource.List = func(context.Context, sdk.Tx, sdk.ListQuery) (*sdk.List, error) {
				return &sdk.List{Rows: []sdk.Row{}}, nil
			}
		}},
		{name: "a form that refuses itself", gate: contract, says: "does not work with its own values", make: func(b *broken) {
			b.resource.Save = func(context.Context, sdk.Tx, sdk.Target, sdk.Values) (string, error) { return "", errors.New("no") }
		}},

		{name: "a search that finds nothing", gate: contract, says: "does not find a new record", make: func(b *broken) {
			b.resource.Search = func(context.Context, sdk.Tx, sdk.SearchQuery) (*sdk.SearchResult, error) {
				return &sdk.SearchResult{Hits: []sdk.Hit{}}, nil
			}
		}},

		{name: "a search in the wrong texts", gate: contract, says: "the search inside texts does not find a new record", make: func(b *broken) {
			b.resource.SearchTexts = func(context.Context, sdk.Tx, sdk.SearchQuery) (*sdk.SearchResult, error) {
				return &sdk.SearchResult{Hits: []sdk.Hit{}}, nil
			}
		}},

		{name: "a text with a field that it loses", gate: contract, says: "a text cannot keep the field", make: func(b *broken) { b.paper(sdk.PaperField{Name: "Idea", Text: "Idea"}) }},
		{name: "a field of a text without a name", gate: texts, says: "example.nowhere", make: func(b *broken) { b.paper(sdk.PaperField{Name: "idea.name", Text: "Idea", Group: "example.nowhere"}) }},

		{name: "a question that does not look for the record", gate: isolation, says: "the question end works on a record that is not theirs", make: func(b *broken) { b.ask(false, sdk.AskForm{}) }},
		{name: "a question that says what is in no catalog", gate: texts, says: "example.nowhere", make: func(b *broken) {
			b.ask(true, sdk.AskForm{About: []sdk.Notice{{Key: "example.nowhere"}}})
		}},
		{name: "a kind inside another one that does not exist", gate: contract, says: "is not another kind of the module", make: func(b *broken) {
			b.resource.Inside, b.resource.List, b.resource.Search, b.resource.Copy, b.resource.Matching = "plan", nil, nil, nil, nil
		}},

		{name: "a form for what only adds up others", gate: contract, says: "nobody writes its records", make: func(b *broken) {
			b.resource.Gathers = func(context.Context, sdk.Tx) (bool, error) { return true, nil }
		}},

		{name: "a list without the filters of the custom fields", gate: contract, says: "List ignores the filter of a custom field", make: func(b *broken) {
			list := b.resource.List
			b.resource.List = func(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (*sdk.List, error) {
				q.Narrow = nil

				return list(ctx, tx, q)
			}
		}},
		{name: "a tab with the records of every client", gate: contract, says: "the list of a client shows the records of another one", make: func(b *broken) {
			b.resource.OfClient = true
		}},
		{name: "a tab with the records of every person", gate: contract, says: "the list of a person shows the records of another one", make: func(b *broken) {
			b.resource.OfPerson = true
		}},
		{name: "a file without the custom fields", gate: contract, says: "ExportMany as a file leaves out the custom fields", make: func(b *broken) {
			b.resource.Matching = func(ctx context.Context, tx sdk.Tx, q sdk.ListQuery, _ int) (ids []string, err error) {
				page, err := b.resource.List(ctx, tx, q)
				if err != nil {
					return nil, err
				}
				for _, row := range page.Rows {
					ids = append(ids, row.ID)
				}

				return ids, nil
			}
			b.resource.ExportMany = func(_ context.Context, _ sdk.Tx, ids []string, _ bool) (*sdk.Exported, error) {
				return &sdk.Exported{Tables: []sdk.Table{{Name: "ideas", Columns: []string{"id"}, Rows: [][]string{ids}}}}, nil
			}
			b.texts = withTexts(b.texts, (&modules.Resource{Resource: b.resource}).TextKeys("example"))
		}},

		{name: "turning on only once", gate: again, says: "OnTenantEnable", make: func(b *broken) {
			b.enable = func() error { b.enable = func() error { return errors.New("already on") }; return nil }
		}},
		{name: "migrations that change", gate: again, says: "Migrations() is not the same", make: func(b *broken) {
			calls := 0
			b.migrations = func() []sdk.Migration {
				calls++
				all := example.New().Migrations()
				all[0].Name = strings.Repeat("x", calls)

				return all
			}
		}},

		{name: "a column in the Core", gate: database, says: "core.tags", make: func(b *broken) {
			b.migrate(`DO $$ BEGIN EXECUTE 'ALTER TABLE ' || 'core' || '.tags ADD COLUMN example TEXT'; END $$`)
		}},
		{name: "a schema of its own", gate: database, says: "the schema mine", make: func(b *broken) { b.migrate(`CREATE SCHEMA mine`) }},
		{name: "rows in the Core", gate: database, says: "the rows of core.search_words", make: func(b *broken) {
			b.migrate(`CREATE TABLE core.search_words (word TEXT); INSERT INTO core.search_words VALUES ('x')`)
		}},
		{name: "a table without FORCE", gate: database, says: "FORCE ROW LEVEL SECURITY", make: func(b *broken) {
			b.migrate(`CREATE TABLE more (tenant_id UUID NOT NULL); ALTER TABLE more ENABLE ROW LEVEL SECURITY;`)
		}},
		{name: "money that is not exact", gate: database, says: "more.price is not exact", make: func(b *broken) { b.migrate(strings.Replace(table, "%s", ", price DOUBLE PRECISION", 1)) }},
		{name: "rows that outlive the agency", gate: database, says: "ON DELETE CASCADE", make: func(b *broken) {
			b.migrate(strings.NewReplacer("%s", "", " REFERENCES core.tenants(id) ON DELETE CASCADE", "").Replace(table))
		}},
		{name: "a policy for everyone", gate: database, says: "everyone must be TO erp_app", make: func(b *broken) { b.migrate(`CREATE POLICY everyone ON ideas USING (false)`) }},
		{name: "a view that reads as the owner", gate: database, says: "security_invoker", make: func(b *broken) { b.migrate(`CREATE VIEW every_idea AS SELECT * FROM ideas`) }},
		{name: "a function that reads as the owner", gate: database, says: "SECURITY DEFINER", make: func(b *broken) {
			b.migrate(`CREATE FUNCTION every_idea() RETURNS BIGINT LANGUAGE sql SECURITY DEFINER AS $$ SELECT count(*) FROM mod_example.ideas $$`)
		}},
		{name: "the tables of another module", gate: database, says: "uses the schema mod_projects", file: "more.go", code: "package example\n\nconst more = `SELECT id FROM mod_projects.tasks`"},
		{name: "a change to the Core", gate: database, says: "changes the Core", file: "more.go", code: "package example\n\nconst more = `UPDATE core.parties SET display_name = ''`"},
		{name: "the passwords of people", gate: database, says: "uses core.user_credentials", file: "more.go", code: "package example\n\nconst more = `SELECT password_hash FROM core.user_credentials`"},
		{name: "the secrets of the agency", gate: database, says: "uses core.tenant_secrets", file: "more.go", code: "package example\n\nconst more = `SELECT i.id FROM mod_example.ideas i, core.tenant_secrets s`"},
		{name: "the tables of another module, after a comma", gate: database, says: "uses the schema mod_projects", file: "more.go", code: "package example\n\nconst more = `SELECT 1 FROM mod_example.ideas i, mod_projects.tasks t`"},
		{name: "a function that only the Core calls", gate: database, says: "uses core.count_after_import", file: "more.go", code: "package example\n\nconst more = `SELECT core.count_after_import('mod_example')`"},
		{name: "a trigger in the Core", gate: database, says: "changes the Core (TRIGGER", make: func(b *broken) {
			b.migrate(`CREATE TRIGGER example BEFORE UPDATE ON core.parties FOR EACH ROW EXECUTE FUNCTION suppress_redundant_updates_trigger()`)
		}},
		{name: "an index in the Core", gate: database, says: "changes the Core (INDEX", make: func(b *broken) { b.migrate(`CREATE INDEX example ON core.parties (display_name)`) }},
		{name: "a permission in the Core", gate: database, says: "changes the Core (GRANT", make: func(b *broken) { b.migrate(`GRANT UPDATE ON core.parties TO erp_app`) }},
		{name: "a permission for another module", gate: database, says: "not only TO erp_app", make: func(b *broken) { b.migrate(`GRANT SELECT ON ideas TO erp_mod_projects`) }},
		{name: "a role of its own", gate: database, says: "changes the roles of the database", make: func(b *broken) { b.migrate(`ALTER ROLE erp_mod_example INHERIT`) }},
		{name: "the inside of the Core", gate: database, says: "nothing of Core MKT but the SDK", file: "more.go", code: "package example\n\nimport _ \"github.com/adrianofreires/core-mkt/internal/core/rls\""},
		{name: "the network", gate: database, says: "imports net/http", file: "more.go", code: "package example\n\nimport _ \"net/http\""},

		{name: "a policy that forgets the scope", gate: isolation, says: "own_only finds the record in the list", make: func(b *broken) { b.opening(`core.rls_actor() IN ('agency_member', 'system')`) }},
		{name: "a policy that knows only one scope", gate: isolation, says: "the scope assigned_accounts reads mod_example.ideas", make: func(b *broken) {
			b.opening(`core.rls_in_scope(client_id, created_by, ARRAY[lead_id]) OR core.rls_data_scope() = 'assigned_accounts'`)
		}},
		{name: "a page that says that the record exists", gate: isolation, says: "Show answers", make: func(b *broken) {
			show := b.resource.Show
			b.resource.Show = func(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
				record, err := show(ctx, tx, id, tab)
				if errors.Is(err, sdk.ErrNotFound) {
					err = errors.New("forbidden")
				}

				return record, err
			}
		}},
		{name: "a list of the whole agency", gate: isolation, says: "finds the record in the list", make: func(b *broken) {
			list := b.resource.List
			b.resource.List = func(ctx context.Context, tx sdk.Tx, q sdk.ListQuery) (page *sdk.List, err error) {
				return page, errors.Join(tx.WholeAgency(ctx, func() error { page, err = list(ctx, tx, q); return err }), err)
			}
			b.opening(`core.rls_in_scope(client_id, created_by, ARRAY[lead_id]) OR core.rls_actor() = 'system'`)
		}},
		{name: "a search of the whole agency", gate: isolation, says: "finds the record in the search of every page", make: func(b *broken) {
			search := b.resource.Search
			b.resource.Search = func(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (result *sdk.SearchResult, err error) {
				return result, errors.Join(tx.WholeAgency(ctx, func() error { result, err = search(ctx, tx, q); return err }), err)
			}
			b.opening(`core.rls_in_scope(client_id, created_by, ARRAY[lead_id]) OR core.rls_actor() = 'system'`)
		}},
		{name: "a search inside the texts of the whole agency", gate: isolation, says: "finds the record in the search inside texts", make: func(b *broken) {
			search := b.resource.SearchTexts
			b.resource.SearchTexts = func(ctx context.Context, tx sdk.Tx, q sdk.SearchQuery) (result *sdk.SearchResult, err error) {
				return result, errors.Join(tx.WholeAgency(ctx, func() error { result, err = search(ctx, tx, q); return err }), err)
			}
			b.opening(`core.rls_in_scope(client_id, created_by, ARRAY[lead_id]) OR core.rls_actor() = 'system'`)
		}},
		{name: "files that everyone changes", gate: isolation, says: "who only reads a record of someone else changes its files", make: withFiles},
		{name: "files of every client", gate: contract, says: "Files.OfClient shows the records of another one", make: withFiles},
		{name: "a review of what the person does not see", gate: isolation, says: "finds the record in Review.Of", make: withReview},
		{name: "a decision about what the person does not see", gate: isolation, says: "Review.Moved", make: withReview},
		{name: "a piece that nobody sent to the client", gate: portal, says: "someone of the client finds the record in Review.Client.Read", make: withClientReview},
		{name: "a piece that nobody sent, by a link", gate: portal, says: "a guest finds the record in Review.Client.Read", make: withClientReview},
		{name: "someone else in the database", gate: isolation, says: "who the database thinks is asking", file: "more.go", code: "package example\n\nconst more = `SELECT set_config('app.current_tenant_id', $1, true)`"},

		{name: "a client who sees what is internal", gate: portal, says: "someone of the client reads mod_example.ideas", make: func(b *broken) {
			b.opening(`core.rls_in_scope(client_id, created_by, ARRAY[lead_id]) OR client_id = core.rls_party_id()`)
		}},
		{name: "clients without a policy", gate: portal, says: "no portal_policies", make: func(b *broken) { b.manifest.Permissions.Portal = []string{"example.portal.read"} }},
		{name: "links that nobody answers for", gate: portal, says: "GuestResourceResolver", make: func(b *broken) {
			b.manifest.SupportsGuestLinks, b.manifest.GuestAllowedActions = true, []string{"approve"}
		}},

		{name: "only one language", gate: texts, says: "no lang/pt-BR.json", make: func(b *broken) { b.texts = without(b.texts, "pt-BR.json", "") }},
		{name: "a text that is missing", gate: texts, says: "example.idea.created", make: func(b *broken) { b.texts = without(b.texts, "", `"example.idea.created"`) }},
		{name: "a label that is not a key", gate: texts, says: `"Budget" as the key`, make: func(b *broken) {
			form := b.resource.Form
			b.resource.Form = func(ctx context.Context, tx sdk.Tx, target sdk.Target) ([]sdk.Field, error) {
				fields, err := form(ctx, tx, target)

				return append(fields, sdk.Field{Name: "budget", Kind: sdk.FieldText, Label: "Budget"}), err
			}
		}},
		{name: "a fixed text", gate: texts, says: `the fixed text "Our budget"`, file: "more.go", code: "package example\n\nvar more = struct{ Label string }{Label: \"Our budget\"}"},
		{name: "a key that does not exist", gate: texts, says: "example.idea.budget", file: "more.go", code: "package example\n\nconst more = \"example.idea.budget\""},

		{name: "widgets", gate: design, says: "ui_mode", make: func(b *broken) { b.manifest.UIMode = sdk.UIModeHybrid }},
		{name: "a screen of its own", gate: design, says: "Budget.tsx", file: "Budget.tsx", code: "export default () => null"},
		{name: "a tone of its own", gate: design, says: `the tone "purple"`, make: func(b *broken) {
			show := b.resource.Show
			b.resource.Show = func(ctx context.Context, tx sdk.Tx, id, tab string) (*sdk.Record, error) {
				record, err := show(ctx, tx, id, tab)
				if err == nil {
					record.Panels = append(record.Panels, sdk.Panel{Kind: sdk.PanelNumbers, Label: "example.idea.about", Numbers: []sdk.Number{{Label: "example.idea.about", Tone: "purple"}}})
				}

				return record, err
			}
		}},
		{name: "HTML", gate: design, says: "<script", file: "more.go", code: "package example\n\nconst more = `<script>`"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			module := example.New()
			b := &broken{
				manifest: module.Manifest(), migrations: module.Migrations, texts: module.Translations(),
				resource: module.(sdk.ResourceProvider).Resources()[0], enable: func() error { return nil },
			}
			if test.make != nil {
				test.make(b)
			}
			source := sourceOf(t, module)
			if test.file != "" {
				copied := t.TempDir()
				if err := os.CopyFS(copied, os.DirFS(source)); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(copied, test.file), []byte(test.code), 0o600); err != nil {
					t.Fatal(err)
				}
				source = copied
			}

			found := certify(t, modules.Entry{ID: "example", Version: b.manifest.Version, Module: b}, nil, source)
			if test.says == "" {
				if len(found) > 0 {
					t.Errorf("the example without a mistake is refused:\n%s", found)
				}

				return
			}
			if !strings.Contains(strings.Join(found[test.gate], "\n"), test.says) {
				t.Errorf("gate %d (%s) does not say %q. It found:\n%s", test.gate, gateNames[test.gate], test.says, found)
			}
		})
	}
}

// withFiles lets everyone keep files with the ideas, which it shows on the page of every client.
func withFiles(b *broken) {
	b.resource.Files = &sdk.Files{
		Keeps: func(_ context.Context, _ sdk.Tx, ids []string) ([]string, error) { return ids, nil },
		OfClient: func(ctx context.Context, tx sdk.Tx, _ string) ([]string, error) {
			rows, err := tx.Query(ctx, `SELECT id::text FROM mod_example.ideas`)

			return sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
		},
		Clients: func(context.Context, sdk.Tx, []string) (map[string]string, error) { return nil, nil },
	}
	b.resource.Briefs = func(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
		rows, err := tx.Query(ctx, `SELECT id::text, name FROM mod_example.ideas WHERE id = ANY($1::uuid[])`, ids)
		briefs := map[string]sdk.Brief{}
		_, err = sdk.Collect(rows, err, func(row sdk.Scanner, one *sdk.Brief) error {
			var id string
			err := row.Scan(&id, &one.Title)
			briefs[id] = *one

			return err
		})

		return briefs, err
	}
	b.texts = withTexts(b.texts, (&modules.Resource{Resource: b.resource}).TextKeys("example"))
}

// withReview asks nobody whether the person sees an idea before it says who reviews it.
func withReview(b *broken) {
	withFiles(b)
	b.resource.Inline, b.resource.Copy = true, nil
	b.resource.Notices = []sdk.NoticeKind{sdk.NoticeAssigned, sdk.NoticeStatus}
	b.resource.Talk = &sdk.Talk{Crowd: func(context.Context, sdk.Tx, string) (sdk.Crowd, error) { return sdk.Crowd{}, nil }}
	b.resource.Review = &sdk.Review{
		Of: func(_ context.Context, _ sdk.Tx, ids []string) (map[string]sdk.Reviewing, error) {
			all := map[string]sdk.Reviewing{}
			for _, id := range ids {
				all[id] = sdk.Reviewing{}
			}

			return all, nil
		},
		Moved:   func(context.Context, sdk.Tx, string, sdk.ReviewState) error { return nil },
		Reasons: func(context.Context, sdk.Tx) ([]sdk.Option, error) { return nil, nil },
		Waiting: func(context.Context, sdk.Tx) ([]string, error) { return nil, nil },
	}
	b.texts = withTexts(b.texts, (&modules.Resource{Resource: b.resource}).TextKeys("example"))
}

// withClientReview shows an idea to its client before anyone sent it.
func withClientReview(b *broken) {
	withReview(b)
	b.resource.Review.Client = &sdk.ClientReview{
		Area: "approvals", Path: "approvals", Permission: "example.write",
		Read: func(_ context.Context, _ sdk.Tx, ids []string) (map[string]sdk.ClientBrief, error) {
			all := map[string]sdk.ClientBrief{}
			for _, id := range ids {
				all[id] = sdk.ClientBrief{Title: "An idea"}
			}

			return all, nil
		},
	}
	b.texts = withTexts(b.texts, (&modules.Resource{Resource: b.resource}).TextKeys("example"))
}

// without returns texts without a file, or without the lines of a key in every language.
func without(texts fs.FS, file, key string) fs.FS {
	left := fstest.MapFS{}
	names, _ := fs.Glob(texts, "lang/*.json")
	for _, name := range names {
		raw, _ := fs.ReadFile(texts, name)
		if file != "" && strings.HasSuffix(name, file) {
			continue
		}
		var lines []string
		for line := range strings.Lines(string(raw)) {
			if key == "" || !strings.Contains(line, key) {
				lines = append(lines, line)
			}
		}
		left[name] = &fstest.MapFile{Data: []byte(strings.Join(lines, ""))}
	}

	return left
}

// withTexts adds the texts that are not there, in every language.
func withTexts(texts fs.FS, keys []string) fs.FS {
	all := fstest.MapFS{}
	names, _ := fs.Glob(texts, "lang/*.json")
	for _, name := range names {
		raw, _ := fs.ReadFile(texts, name)
		catalog := map[string]string{}
		_ = json.Unmarshal(raw, &catalog) // The other tests read it.
		for _, key := range keys {
			catalog[key] = cmp.Or(catalog[key], "Text")
		}
		raw, _ = json.Marshal(catalog)
		all[name] = &fstest.MapFile{Data: raw}
	}

	return all
}
