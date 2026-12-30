package feature_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/sdk"
)

const fieldsPath = settingsPath + "/fields"

type usedField struct {
	custom.Field
	Used int            `json:"used"`
	Uses map[string]int `json:"uses"`
}

func (a *agencyTeam) fields(key string) (fields []usedField) {
	a.t.Helper()

	return a.open(a.owner, fieldsPath+"?of="+key).AssertInertia("SettingsFields").AssertProp("of", key).Prop[[]usedField]("fields")
}

// newField creates a custom field at the end and returns it.
func (a *agencyTeam) newField(key, name string, kind custom.Kind, change func(*custom.Field)) usedField {
	a.t.Helper()
	field := custom.Field{Key: key, Name: name, Kind: kind, Options: []custom.Option{}, Default: []string{}, Width: 6}
	if change != nil {
		change(&field)
	}
	a.saveField(http.MethodPost, fieldsPath, field).AssertProp("status", "The field was created.")
	for _, one := range a.fields(key) {
		if one.Name == name {
			return one
		}
	}
	a.t.Fatalf("there is no field %q", name)

	return usedField{}
}

func (a *agencyTeam) saveField(method, address string, field custom.Field) *webtest.Response {
	a.t.Helper()
	raw, err := json.Marshal(struct {
		custom.Field
		After string `json:"after"`
	}{field, "last"})
	if err != nil {
		a.t.Fatal(err)
	}

	return a.sendField(method, address, string(raw))
}

func (a *agencyTeam) sendField(method, address, body string) *webtest.Response {
	request := httptest.NewRequest(method, a.url(address), strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")

	return a.owner.From(a.url(fieldsPath + "?of=core.client")).Do(request)
}

func options(names ...string) func(*custom.Field) {
	return func(f *custom.Field) {
		for _, name := range names {
			f.Options = append(f.Options, custom.Option{ID: sdk.NewID(), Name: name})
		}
	}
}

// customer creates a client with custom fields and returns its page.
func (a *agencyTeam) customer(browser *laraveltest.Client, name string, values map[string][]string) *webtest.Response {
	sent := url.Values{"kind": {"organization"}, "name": {name}}
	for field, value := range values {
		sent["custom["+field+"][]"] = value
	}

	return a.post(browser, clientsPath, sent)
}

func exported(a *agencyTeam, browser *laraveltest.Client, list string, ids ...string) string {
	a.t.Helper()

	return browser.Post(a.url(list+"/bulk-export"), url.Values{"ids": {strings.Join(ids, ",")}, "format": {"csv"}, "custom": {"1"}}).AssertOK().Body
}

// TestTheSameFieldEverywhere is what the milestone asks for: one field, in every kind of register, works in the form,
// in the list, in the filter, in the import, and in the export.
func TestTheSameFieldEverywhere(t *testing.T) {
	a := newProjectTeam(t)
	client := a.newClient(a.owner, "Padaria Aurora")
	for _, register := range []struct {
		key, list, form, title string
		create                 func(name string, field usedField, value string)
		row                    importRow
	}{
		{"core.client", clientsPath, clientsPath + "/new", "name", func(name string, field usedField, value string) {
			a.customer(a.owner, name, map[string][]string{field.Input(): {value}}).AssertInertia("Client")
		}, importRow{}},
		{"core.contact", contactsPath, client + "/contacts/new", "name", func(name string, field usedField, value string) {
			a.post(a.owner, client+"/contacts", url.Values{"name": {name}, "custom[" + field.Input() + "][]": {value}}).AssertInertia("Client")
		}, importRow{Client: "Padaria Aurora"}},
		{"projects.project", projectsPath, projectsPath + "/new", "name", func(name string, field usedField, value string) {
			a.newProject(a.owner, name, url.Values{field.Input(): {value}})
		}, importRow{}},
		{"projects.task", tasksPath, tasksPath + "?tab=all&new=1", "title", func(name string, field usedField, value string) {
			a.newTask(a.owner, name, url.Values{field.Input(): {value}})
		}, importRow{}},
	} {
		t.Run(register.key, func(t *testing.T) {
			field := a.newField(register.key, "Segmento", custom.Choice, func(f *custom.Field) {
				options("Varejo", "Moda")(f)
				f.InList = true
			})
			retail, fashion := field.Options[0].ID, field.Options[1].ID

			// The form.
			if body := a.open(a.owner, register.form).AssertOK().Body; !strings.Contains(body, field.Input()) {
				t.Error("the form lacks the field")
			}
			register.create("Pelo formulário", field, retail)

			// The import.
			register.row.Values = sdk.Values{register.title: {"Pela importação"}, field.Input(): {fashion}}
			if got, _ := a.bring(a.owner, register.list, nil, register.row); len(got.Errors) > 0 || len(got.Counts) == 0 {
				t.Fatalf("the import answered %+v", got)
			}

			// The filter, and the column of the list.
			titles := func(chosen string) (names, ids []string) {
				page := a.open(a.owner, register.list+"?tab=all&status=&"+field.Input()+"="+chosen)
				for _, row := range page.Prop[[]taskRow]("list.rows") {
					names, ids = append(names, row.Title), append(ids, row.ID)
				}

				return names, ids
			}
			form, first := titles(retail)
			file, second := titles(fashion)
			if !slices.Equal(form, []string{"Pelo formulário"}) || !slices.Equal(file, []string{"Pela importação"}) {
				t.Fatalf("the filter finds %q and %q", form, file)
			}
			page := a.open(a.owner, register.list+"?tab=all&status=").Body
			for _, want := range []string{`"text":"Segmento"`, `"text":"Varejo"`, `"text":"Moda"`} {
				if !strings.Contains(page, want) {
					t.Errorf("the list lacks %s", want)
				}
			}
			if ids := a.ids(a.owner, register.list+"/ids?tab=all&status=&"+field.Input()+"="+retail); !slices.Equal(ids, first) {
				t.Errorf("choosing all of them finds %v, want %v", ids, first)
			}

			// The export.
			sheet := exported(a, a.owner, register.list, first[0], second[0])
			for _, want := range []string{"Segmento", "Varejo", "Moda"} {
				if !strings.Contains(sheet, want) {
					t.Errorf("the export lacks %q:\n%s", want, sheet)
				}
			}
			a.open(a.owner, fieldsPath+"?of="+register.key).AssertProp("fields.0.used", 2)
		})
	}
}

// TestEveryKindOfField saves one of each through the form and reads it in the export and through its filter.
func TestEveryKindOfField(t *testing.T) {
	a := newProjectTeam(t)
	other := path.Base(a.newClient(a.owner, "Quem indicou"))
	member := a.member("owner")
	want, sent, filters := []string{}, map[string][]string{}, url.Values{}
	fields := map[custom.Kind]usedField{}
	for _, one := range []struct {
		kind          custom.Kind
		value         []string
		text          string // What the file says.
		passes, fails string
		wrong         string // A value that the form refuses.
	}{
		{custom.Text, []string{"CT-19"}, "CT-19", "~ct-1", "~zz", strings.Repeat("x", 201)},
		{custom.Long, []string{"Um\nDois"}, "Dois", "~dois", "~zz", strings.Repeat("x", 5001)},
		{custom.Rich, []string{"<p>Tom <strong>leve</strong></p>"}, "Tom leve", "~tom leve", "~strong", ""},
		{custom.Email, []string{"fin@example.com"}, "fin@example.com", "~fin@", "~zz", "fin"},
		{custom.Phone, []string{"+55 (11) 99999-0000"}, "99999-0000", "~11999990000", "~123", "abc"},
		{custom.Link, []string{"https://example.com/p"}, "https://example.com/p", "~example", "~zz", "javascript:alert(1)"},
		{custom.Number, []string{"12500.5"}, "12500.5", "100..20000", "..5", "12,5"},
		{custom.Money, []string{"2500.10 USD"}, "2500.1", "2500.10..", "2500.10.. EUR", "1.234 USD"},
		{custom.Percent, []string{"12.5"}, "12.5", "12.5..12.5", "13..", "x"},
		{custom.Duration, []string{"10.5"}, "10.5", "10..11", "11..", "-1"},
		{custom.Rating, []string{"4"}, "4", "4", "5", "6"},
		{custom.Date, []string{"2027-03-10"}, "2027-03-10", "2027-03-01..2027-03-31", "2027-04-01..", "2027-02-30"},
		{custom.Time, []string{"09:30"}, "09:30", "09:00..10:00", "10:00..", "25:00"},
		{custom.Moment, []string{"2027-01-05T14:00"}, "2027-01-05T14:00", "2027-01-05..2027-01-05", "2027-01-06..", "2027-01-05"},
		{custom.Period, []string{"2026-01-01..2026-12-31"}, "2026-01-01/2026-12-31", "2026-06-01..2026-06-02", "2027-01-01..", "2026-02-01..2026-01-01"},
		{custom.Check, []string{"0"}, "No", "0", "1", "yes"},
		{custom.Choice, []string{"0"}, "Option B", "0", "1", sdk.NewID()},
		{custom.Choices, []string{"0", "1"}, "Option A, Option B", "1", "none", ""},
		{custom.Color, []string{"#0f6b5c"}, "#0F6B5C", "~0F6B", "~123", "green"},
		{custom.Country, []string{"PT"}, "PT", "PT", "BR", "ZZ"},
		{custom.Person, []string{member}, "Ana", member, "none", sdk.NewID()},
		{custom.People, []string{member}, "Ana", member, "none", ""},
		{custom.Record, []string{other}, "Quem indicou", other, "none", sdk.NewID()},
	} {
		field := a.newField("core.client", "The "+string(one.kind), one.kind, func(f *custom.Field) {
			if one.kind.Chosen() {
				options("Option A", "Option B")(f)
			}
			if one.kind == custom.Record {
				f.Target = "core.client"
			}
		})
		fields[one.kind] = field
		if one.kind.Chosen() {
			// The first value that is sent is the second option, and the file has the order of the field.
			ids := []string{field.Options[1].ID, field.Options[0].ID}
			for i := range one.value {
				one.value[i] = ids[i]
			}
			one.passes = ids[0]
			if one.fails == "1" {
				one.fails = ids[1]
			}
		}
		if one.kind == custom.Color {
			one.passes, one.fails = "", ""
		}
		if one.wrong != "" {
			a.customer(a.owner, "Errado", map[string][]string{field.Input(): {one.wrong}}).AssertInertia("RecordList")
			if t.Failed() {
				t.Fatalf("%s accepts %q", one.kind, one.wrong)
			}
		}
		sent[field.Input()] = one.value
		want = append(want, one.text)
		if one.passes != "" {
			filters.Set("+"+field.Input(), one.passes)
			filters.Set("-"+field.Input(), one.fails)
		}
	}
	if len(fields) != len(custom.Kinds) {
		t.Fatalf("this test has %d kinds of %d", len(fields), len(custom.Kinds))
	}
	id := a.customer(a.owner, "Completo", sent).AssertInertia("Client").Prop[string]("client.id")
	a.open(a.owner, clientsPath+"/"+id).AssertPropCount("custom", len(custom.Kinds))
	if n := len(a.list(a.owner, "?search=Errado")); n > 0 {
		t.Errorf("%d wrong values were saved", n)
	}
	sheet := exported(a, a.owner, clientsPath, id)
	for _, text := range want {
		if !strings.Contains(sheet, text) {
			t.Errorf("the export lacks %q:\n%s", text, sheet)
		}
	}
	for name := range filters {
		found := slices.Contains(a.list(a.owner, "?"+url.Values{name[1:]: {filters.Get(name)}}.Encode()), "Completo")
		if found != (name[0] == '+') {
			kind := ""
			for one, field := range fields {
				if field.Input() == name[1:] {
					kind = string(one)
				}
			}
			t.Errorf("the filter %q of %s finds the client: %v", filters.Get(name), kind, found)
		}
	}
	// The form gives back what it accepts.
	again := url.Values{"kind": {"organization"}, "name": {"Completo"}}
	for _, input := range a.open(a.owner, clientsPath+"/"+id+"/edit").AssertInertia("ClientForm").Prop[[]named]("custom") {
		again["custom["+input.Name+"][]"] = input.Value
	}
	a.put(a.owner, clientsPath+"/"+id, again).AssertInertia("Client")
	if after := exported(a, a.owner, clientsPath, id); after != sheet {
		t.Errorf("saving the form again changed the record:\n%s\n%s", sheet, after)
	}
}

func TestARequiredFieldStopsNothingThatExists(t *testing.T) {
	a := newProjectTeam(t)
	old := a.newClient(a.owner, "Antigo")
	field := a.newField("core.client", "Segmento", custom.Text, func(f *custom.Field) { f.Required = true })
	a.customer(a.owner, "Novo", nil).AssertInertia("RecordList")
	a.open(a.owner, old).AssertProp("missing", []any{"Segmento"})
	a.put(a.owner, old, url.Values{"kind": {"organization"}, "name": {"Antigo e corrigido"}}).AssertInertia("Client")
	a.customer(a.owner, "Completo", map[string][]string{field.Input(): {"Moda"}}).AssertInertia("Client").AssertPropCount("missing", 0)
	a.assertList(a.owner, "?incomplete=yes", "Antigo e corrigido")
	if got, _ := a.bring(a.owner, clientsPath, nil, importRow{Values: sdk.Values{"name": {"Importado"}}}); len(got.Errors) > 0 {
		t.Errorf("the import stopped: %+v", got.Errors)
	}
	a.assertList(a.owner, "?incomplete=yes", "Antigo e corrigido", "Importado")

	// A subtask is never asked for it.
	a.newField("projects.task", "Formato", custom.Text, func(f *custom.Field) { f.Required = true })
	a.form(a.owner, http.MethodPost, tasksPath, url.Values{"title": {"Sem formato"}, "status": {"todo"}, "priority": {"normal"}})
	if ids := a.ids(a.owner, tasksPath+"/ids?tab=all&status="); len(ids) != 0 {
		t.Errorf("a task without the required field was created")
	}
}

func TestARestrictedField(t *testing.T) {
	a := newProjectTeam(t)
	a.allowMembers("core.parties.read", "core.parties.write", "projects.read", "projects.write")
	field := a.newField("core.client", "Margem", custom.Text, func(f *custom.Field) { f.Restricted, f.InList = true, true })
	page := clientsPath + "/" + a.customer(a.owner, "Loja", map[string][]string{field.Input(): {"Segredo Z"}}).Prop[string]("client.id")
	bia, admin := a.limited("bia", "all"), a.joinAndSignIn("caio", "Administrator")
	a.put(a.owner, page, url.Values{"kind": {"organization"}, "name": {"Loja"}, "custom[" + field.Input() + "][]": {"Segredo Y"}}).AssertInertia("Client")

	for name, body := range map[string]string{
		"the page":   a.open(bia, page).AssertInertia("Client").Body,
		"the form":   a.open(bia, page+"/edit").AssertInertia("ClientForm").Body,
		"the list":   a.open(bia, clientsPath).Body,
		"the import": a.open(bia, clientsPath+"/import").Body,
		"the export": exported(a, bia, clientsPath, path.Base(page)),
	} {
		for _, secret := range []string{"Margem", "Segredo", field.ID} {
			if strings.Contains(body, secret) {
				t.Errorf("%s shows %q to who may not see it", name, secret)
			}
		}
	}
	// The filter says nothing, and what they save leaves the value as it was.
	a.assertList(bia, "?"+field.Input()+"=~nada", "Loja")
	a.put(bia, page, url.Values{"kind": {"organization"}, "name": {"Loja"}, "custom[" + field.Input() + "][]": {"Trocado"}})
	if body := a.open(admin, page).AssertInertia("Client").Body; !strings.Contains(body, "Segredo Y") || strings.Contains(body, "Trocado") {
		t.Error("an administrator does not see the value, or someone else changed it")
	}
	a.open(bia, fieldsPath).AssertForbidden()
	a.open(admin, fieldsPath).AssertForbidden()
}

func TestAFieldKeepsItsValues(t *testing.T) {
	a := newProjectTeam(t)
	field := a.newField("core.client", "Segmento", custom.Choice, options("Varejo", "Moda"))
	retail := field.Options[0].ID
	page := clientsPath + "/" + a.customer(a.owner, "Loja", map[string][]string{field.Input(): {retail}}).Prop[string]("client.id")
	address := fieldsPath + "/" + field.ID

	// The type stays, and an option that someone has only goes out of use.
	text := field.Field
	text.Kind, text.Options = custom.Text, nil
	a.saveField(http.MethodPut, address, text).AssertProp("errors.kind", "The type cannot change, because some records have a value.")
	less := field.Field
	less.Options = less.Options[1:]
	a.saveField(http.MethodPut, address, less).AssertProp("status", "The field was saved.")
	if now := a.fields("core.client")[0]; len(now.Options) != 2 || !now.Options[1].Off || now.Uses[retail] != 1 {
		t.Errorf("the options are %+v", now.Options)
	}
	a.customer(a.owner, "Outra", map[string][]string{field.Input(): {retail}}).AssertInertia("RecordList")
	a.put(a.owner, page, url.Values{"kind": {"organization"}, "name": {"Loja"}, "custom[" + field.Input() + "][]": {retail}}).AssertInertia("Client")

	// Two with the same name would confuse everyone, also one that the system has.
	for _, name := range []string{"segmentô", "Name"} {
		a.saveField(http.MethodPost, fieldsPath, custom.Field{Key: "core.client", Name: name, Kind: custom.Text, Width: 6}).
			AssertProp("errors.name", "There is a field with this name already.")
	}

	// In use it cannot be deleted. Off, it leaves everything and keeps the values.
	a.remove(a.owner, address).AssertProp("errors.form", "Someone has filled this field in. Turn it off before you delete it.")
	turn := func(body string) { a.sendField(http.MethodPut, address+"/enabled", body).AssertOK() }
	turn(`{"enabled":false}`)
	if body := a.open(a.owner, page).Body; strings.Contains(body, "Segmento") {
		t.Error("the page shows a field that is off")
	}
	turn(`{"enabled":true}`)
	if body := a.open(a.owner, page).Body; !strings.Contains(body, "Varejo") {
		t.Error("the value did not come back")
	}
	turn(`{"enabled":false}`)
	a.remove(a.owner, address).AssertProp("status", "The field was deleted.")
	if left := a.fields("core.client"); len(left) != 0 {
		t.Errorf("there are still fields: %+v", left)
	}
	for _, action := range []string{"created", "changed", "disabled", "enabled", "deleted"} {
		assertAudited(t, a.domain, "core.fields."+action)
	}
}

func TestAFieldThatLinksToAnotherRecord(t *testing.T) {
	a := newProjectTeam(t)
	hidden := path.Base(a.newClient(a.owner, "Cliente reservado"))
	field := a.newField("projects.task", "Indicado por", custom.Record, func(f *custom.Field) { f.Target, f.InList = "core.client", true })
	bia := a.limited("bia", "assigned_records")
	task := a.newTask(a.owner, "Post", url.Values{"people": {a.member("bia")}, field.Input(): {hidden}})
	for name, body := range map[string]string{
		"the task":   a.open(bia, task).AssertInertia("Record").Body,
		"the list":   a.open(bia, tasksPath).Body,
		"the search": a.open(bia, "/app/fields/"+field.ID+"/records?q=reservado").AssertOK().Body,
		"the export": exported(a, bia, tasksPath, path.Base(task)),
	} {
		if strings.Contains(body, "Cliente reservado") {
			t.Errorf("%s says the name of a client that the person does not see", name)
		}
	}
	if body := a.open(a.owner, task).Body; !strings.Contains(body, "Cliente reservado") {
		t.Error("the owner does not see the client")
	}
	// Nobody points to what they cannot see.
	a.form(bia, http.MethodPost, tasksPath, url.Values{"title": {"Minha"}, "status": {"todo"}, "priority": {"normal"}, field.Input(): {hidden}})
	if ids := a.ids(bia, tasksPath+"/ids?tab=all&status="); len(ids) != 1 {
		t.Errorf("bia has %d tasks, want only the first", len(ids))
	}
}

func TestACopyKeepsTheCustomFields(t *testing.T) {
	a := newProjectTeam(t)
	field := a.newField("projects.project", "Verba", custom.Text, nil)
	project := a.newProject(a.owner, "Site", url.Values{field.Input(): {"Verba de mídia"}})
	for _, input := range a.open(a.owner, project+"/copy").AssertOK().Prop[[]named]("fields") {
		if input.Name == field.Input() && slices.Equal(input.Value, []string{"Verba de mídia"}) {
			return
		}
	}
	t.Error("the form of a copy lacks the value")
}
