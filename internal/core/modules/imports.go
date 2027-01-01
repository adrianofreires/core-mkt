package modules

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// MaxImport is how many records one file brings.
	MaxImport = 5000
	// ImportDays is for how long the person may take an import back.
	ImportDays = 7

	// manyRows is from how many the database counts its tables again.
	manyRows = 200

	maxImportInto   = 1000
	maxImportErrors = 100
	maxFileName     = 200
)

// ImportBatch is what a person brings from a file, after they said what each column is.
type ImportBatch struct {
	// ID comes from the browser, so that the same request sent twice imports once.
	ID   string `json:"id"`
	File string `json:"file"`
	// Into are the records that take the rows, such as projects.
	Into []ImportInto `json:"into"`
	Rows []ImportSent `json:"rows"`
}

// ImportInto is a record that exists, by its ID, or one to create.
type ImportInto struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Client string `json:"client"` // Its name.
}

// ImportSent is a row before the check. Into and Part are positions, and Client is a name.
type ImportSent struct {
	Values sdk.Values `json:"values"`
	Into   *int       `json:"into"`
	Client string     `json:"client"`
	Part   *int       `json:"part"`
}

// ImportRefusal is a value of a row that does not enter. Row is -1 when it is about the whole file.
type ImportRefusal struct {
	Row int
	Invalid
}

// ImportRefused is the error of a file that did not enter, with each reason.
type ImportRefused []ImportRefusal

func (ImportRefused) Error() string { return "modules: the file has rows that do not enter" }

// ImportCount is how many records of a kind an import brought.
type ImportCount struct {
	*Resource
	Count int
}

// PastImport is one that the person may still take back.
type PastImport struct {
	*Resource
	ID, File, At string
	Undone       bool
	Counts       []ImportCount
}

// Imports reports whether a person may bring records of this kind from a file.
func (r *Resource) Imports(p *auth.Principal) bool {
	return r.Import != nil && r.Allows(p) && p.HasPermission(r.Write) && (r.May == nil || r.May(p, "import"))
}

func (r *Registry) byKey(key string) *Resource {
	return r.which(func(res *Resource) bool { return res.ListKey() == key })
}

// as is the same transaction for another kind of record, whose module may be another one too.
func (r *request) as(res *Resource) *request {
	return &request{tx: r.tx, reg: r.reg, module: res.Module, who: r.who, told: r.told, chore: r.chore, Outcome: &Outcome{}}
}

// KnownRows returns the positions of the rows that are already in the system, as far as the person sees.
func (r *Registry) KnownRows(ctx context.Context, db *sql.DB, who Who, res *Resource, batch ImportBatch) (known []int, err error) {
	if !res.Imports(who.Principal) || tooLarge(batch) {
		return nil, sdk.ErrNotFound
	}
	err = r.Read(ctx, db, who, res, func(ctx context.Context, tx sdk.Tx) error {
		into, err := tx.(*request).takers(ctx, res, batch.Into)
		if err != nil {
			return err
		}
		rows, at := []sdk.ImportRow{}, []int{}
		for i, sent := range batch.Rows {
			row := sdk.ImportRow{Values: sent.Values}
			if sent.Into != nil {
				if *sent.Into < 0 || *sent.Into >= len(into) {
					return sdk.ErrNotFound
				}
				if row.Into = into[*sent.Into]; row.Into == "" { // Nothing is in what does not exist.
					continue
				}
			}
			rows, at = append(rows, row), append(at, i)
		}
		found, err := res.Import.Known(ctx, tx, rows)
		for _, i := range found {
			known = append(known, at[i])
		}

		return err
	})

	return known, err
}

func tooLarge(batch ImportBatch) bool {
	return len(batch.Rows) == 0 || len(batch.Rows) > MaxImport || len(batch.Into) > maxImportInto
}

// takers finds the records that take rows, among those that the person may choose. One that does not
// exist is empty.
func (r *request) takers(ctx context.Context, res *Resource, sent []ImportInto) ([]string, error) {
	ids := make([]string, len(sent))
	if len(sent) == 0 {
		return ids, nil
	}
	taker := r.reg.Sibling(res, res.Import.Into)
	if taker == nil {
		return nil, sdk.ErrNotFound
	}
	options, err := taker.Import.Takers(ctx, r)
	if err != nil {
		return nil, err
	}
	for i, one := range sent {
		at := slices.IndexFunc(options, func(option sdk.Option) bool {
			return option.Value == one.ID || one.ID == "" && custom.Fold(option.Text) == custom.Fold(one.Name)
		})
		if at >= 0 {
			ids[i] = options[at].Value
		} else if one.ID != "" {
			return nil, sdk.ErrNotFound
		}
	}

	return ids, nil
}

// Import creates every record of a file, or none. An ImportRefused says why it did not.
func (r *Registry) Import(ctx context.Context, db *sql.DB, who Who, res *Resource, batch ImportBatch) (counts []ImportCount, err error) {
	if !res.Imports(who.Principal) || tooLarge(batch) || !sdk.IsID(batch.ID) {
		return nil, sdk.ErrNotFound
	}
	outcome := &Outcome{Details: map[string]any{}}
	err = r.Change(ctx, db, who, res, res.Write, "imported", outcome, func(ctx context.Context, tx sdk.Tx) (string, error) {
		run := &importing{request: tx.(*request), res: res, batch: batch}
		if err := run.all(ctx); err != nil {
			return "", err
		}
		for _, count := range run.counts {
			outcome.Details[count.ListKey()] = count.Count
		}
		counts = run.counts

		return batch.ID, nil
	})
	switch {
	case errors.Is(err, errImported):
		err = r.Read(ctx, db, who, res, func(ctx context.Context, tx sdk.Tx) error {
			counts, err = tx.(*request).importCounts(ctx, batch.ID)

			return err
		})
	case errors.Is(err, sdk.ErrOutOfScope):
		err = ImportRefused{{Row: -1, Invalid: Invalid{Key: "core.import.out_of_reach"}}}
	}
	if row, ok := errors.AsType[*sdk.RowError](err); ok {
		err = ImportRefused{{Row: row.Row, Invalid: Invalid{Field: row.Field, Key: row.Key}}}
	}

	return counts, err
}

var errImported = errors.New("modules: this import already happened")

// importing is one import while it runs.
type importing struct {
	*request
	res     *Resource
	batch   ImportBatch
	fields  []sdk.ImportField
	refused ImportRefused
	counts  []ImportCount
	clients map[string]string // By name.
}

func (r *importing) refuse(row int, invalid Invalid) {
	if len(r.refused) < maxImportErrors {
		r.refused = append(r.refused, ImportRefusal{row, invalid})
	}
}

func (r *importing) all(ctx context.Context) (err error) {
	if err := r.begin(ctx); err != nil {
		return err
	}
	if r.fields, err = r.res.Import.Fields(ctx, r.request); err != nil {
		return err
	}
	rows := r.check()
	into, err := r.takers(ctx, r.res, r.batch.Into)
	if err != nil {
		return err
	}
	if err := r.findClients(ctx, into); err != nil {
		return err
	}
	if len(r.refused) > 0 {
		return r.refused
	}
	if err := r.createInto(ctx, into); err != nil {
		return err
	}
	for i, sent := range r.batch.Rows {
		if sent.Into != nil {
			rows[i].Into = into[*sent.Into]
		} else {
			rows[i].Client = r.clients[custom.Fold(sent.Client)]
		}
	}

	_, err = r.save(ctx, r.res, rows)

	return err
}

// begin forgets the imports that nobody can take back any more, and records this one.
func (r *importing) begin(ctx context.Context) error {
	p := r.who.Principal
	if _, err := r.tx.ExecContext(ctx, `
		DELETE FROM core.imports WHERE tenant_id = $1 AND membership_id = $2 AND created_at < NOW() - make_interval(days => $3)`,
		p.TenantID, p.MembershipID, ImportDays); err != nil {
		return err
	}
	name := []rune(strings.TrimSpace(strings.ReplaceAll(r.batch.File, "\x00", "")))
	if len(name) == 0 {
		return sdk.ErrNotFound
	}
	res, err := r.tx.ExecContext(ctx, `
		INSERT INTO core.imports (id, tenant_id, membership_id, list_key, file_name) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (id) DO NOTHING`,
		r.batch.ID, p.TenantID, p.MembershipID, r.res.ListKey(), string(name[:min(len(name), maxFileName)]))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, errImported)
	}

	return nil
}

// check reads each row as a form.
func (r *importing) check() []sdk.ImportRow {
	rows, parts := make([]sdk.ImportRow, len(r.batch.Rows)), map[int]int{}
	for i, sent := range r.batch.Rows {
		values := sdk.Values{}
		for _, field := range r.fields {
			switch field.Role {
			case sdk.ImportInto, sdk.ImportPart, sdk.ImportArchived:
				continue
			case sdk.ImportClient:
				if field.Required && strings.TrimSpace(sent.Client) == "" {
					r.refuse(i, Invalid{Field: field.Name, Key: "core.form.required"})
				}
				continue
			}
			if _, ok := sent.Values[field.Name]; !ok && !field.Required {
				continue
			}
			checked, key, details := checkField(field.Field, sent.Values)
			if key == "" && field.Role == sdk.ImportEmail && len(checked) > 0 && !isEmail(checked[0]) {
				key = "core.import.email"
			}
			if key != "" {
				r.refuse(i, Invalid{field.Name, key, details})
			}
			values[field.Name] = checked
		}
		for _, field := range r.fields {
			r.checkFormats(i, field, values)
		}
		rows[i].Values = values
		if sent.Into != nil && (*sent.Into < 0 || *sent.Into >= len(r.batch.Into)) {
			r.refuse(i, Invalid{Key: "core.import.damaged"})
		}
		if sent.Part == nil {
			continue
		}
		whole := *sent.Part
		if whole < 0 || whole >= i || r.batch.Rows[whole].Part != nil {
			r.refuse(i, Invalid{Key: "core.import.damaged"})
			continue
		}
		if parts[whole]++; parts[whole] == r.res.Import.Parts+1 {
			r.refuse(i, Invalid{Key: "core.import.too_many_parts", Values: map[string]any{"max": r.res.Import.Parts}})
		}
		rows[i].Part = whole + 1
	}

	return rows
}

// checkFormats checks a number with those of the country of the row, and writes it as that country does.
func (r *importing) checkFormats(row int, field sdk.ImportField, values sdk.Values) {
	formats, text := field.Formats[values.Get(field.By)], values.Get(field.Name)
	if len(formats) == 0 || text == "" {
		return
	}
	for _, format := range formats {
		if written, ok := format.Restore(text); ok {
			values[field.Name] = []string{written}

			return
		}
	}
	r.refuse(row, Invalid{Field: field.Name, Key: "core.import.wrong_number"})
}

func isEmail(text string) bool {
	address, err := mail.ParseAddress(text)

	return err == nil && address.Address == text && address.Name == ""
}

// findClients finds the clients that the file names, and creates the others for whoever may. For whoever
// may not, the record has no client.
func (r *importing) findClients(ctx context.Context, into []string) error {
	r.clients = map[string]string{}
	known, err := r.Clients(ctx)
	if err != nil {
		return err
	}
	for _, client := range slices.Backward(known) { // The first of two with the same name stays.
		r.clients[custom.Fold(client.Name)] = client.ID
	}
	resource := r.reg.Core("client")
	may := resource != nil && resource.Imports(r.who.Principal)
	created := []sdk.ImportRow{}
	need := func(name string, row int) {
		key := custom.Fold(name)
		if _, ok := r.clients[key]; ok || key == "" || !may {
			return
		}
		if utf8.RuneCountInString(name) > maxClientName {
			r.refuse(row, Invalid{Field: "client", Key: "core.form.too_long", Values: map[string]any{"max": maxClientName}})
		}
		r.clients[key] = ""
		created = append(created, sdk.ImportRow{Values: sdk.Values{"name": {strings.TrimSpace(name)}}})
	}
	for i, sent := range r.batch.Rows {
		if sent.Into == nil {
			need(sent.Client, i)
		} else if at := *sent.Into; at >= 0 && at < len(into) && into[at] == "" {
			need(r.batch.Into[at].Client, i)
		}
	}
	if len(r.refused) > 0 || len(created) == 0 {
		return nil
	}
	ids, err := r.save(ctx, resource, created)
	for i, id := range ids {
		r.clients[custom.Fold(created[i].Values.Get("name"))] = id
	}

	return err
}

const maxClientName = 160

// createInto creates the records that take the rows and do not exist yet.
func (r *importing) createInto(ctx context.Context, into []string) error {
	created, at := []sdk.ImportRow{}, []int{}
	for i, id := range into {
		if id != "" {
			continue
		}
		created = append(created, sdk.ImportRow{
			Values: sdk.Values{"name": {strings.TrimSpace(r.batch.Into[i].Name)}}, Client: r.clients[custom.Fold(r.batch.Into[i].Client)],
		})
		at = append(at, i)
	}
	if len(created) == 0 {
		return nil
	}
	taker := r.reg.Sibling(r.res, r.res.Import.Into)
	if !taker.Imports(r.who.Principal) {
		return sdk.ErrNotFound
	}
	fields, err := taker.Import.Fields(ctx, r.as(taker))
	if err != nil {
		return err
	}
	for i, row := range created {
		if _, key, details := checkField(fields[0].Field, map[string][]string{fields[0].Name: row.Values["name"]}); key != "" {
			row := slices.IndexFunc(r.batch.Rows, func(sent ImportSent) bool { return sent.Into != nil && *sent.Into == at[i] })

			return ImportRefused{{row, Invalid{"into", key, details}}}
		}
	}
	ids, err := r.save(ctx, taker, created)
	for i, id := range ids {
		into[at[i]] = id
	}

	return err
}

// save creates records of a kind and keeps their IDs, to take them back.
func (r *importing) save(ctx context.Context, res *Resource, rows []sdk.ImportRow) ([]string, error) {
	ids, err := res.Import.Save(ctx, r.as(res), rows)
	if err != nil {
		return nil, err
	}
	if len(ids) != len(rows) {
		return nil, fmt.Errorf("modules: the import of %s returned %d records for %d rows", res.ListKey(), len(ids), len(rows))
	}
	r.counts = append(r.counts, ImportCount{res, len(ids)})
	_, err = r.tx.ExecContext(ctx, `
		INSERT INTO core.import_records (tenant_id, import_id, membership_id, list_key, record_id) SELECT $1, $2, $3, $4, UNNEST($5::uuid[])`,
		r.tenant(), r.batch.ID, r.who.Principal.MembershipID, res.ListKey(), ids)
	if err != nil {
		return ids, err
	}

	return ids, r.count(ctx, res.Module, len(rows))
}

// count makes the database count the tables of a module again after a change that added many rows. Without it, PostgreSQL
// believes for a minute or more that they are almost empty, and may compare each row with every other.
func (r *request) count(ctx context.Context, module string, rows int) error {
	if rows < manyRows {
		return nil
	}
	schema := ""
	if m, ok := r.reg.find(module); ok {
		schema = m.manifest.Schema()
	}
	_, err := r.tx.ExecContext(ctx, `SELECT core.count_after_import($1)`, schema)

	return err
}

func (r *request) importCounts(ctx context.Context, ids ...string) (counts []ImportCount, err error) {
	past, err := r.imports(ctx, ids)
	if len(past) > 0 {
		counts = past[0].Counts
	}

	return counts, err
}

// PastImports lists what the person may still take back, or took back in the same days. The most recent is
// the first.
func PastImports(ctx context.Context, tx sdk.Tx) ([]PastImport, error) {
	return tx.(*request).imports(ctx, nil)
}

func (r *request) imports(ctx context.Context, ids []string) ([]PastImport, error) {
	type line struct {
		id, key, file, at, of string
		undone                bool
		count                 int
	}
	p := r.who.Principal
	rows, err := r.tx.QueryContext(ctx, `
		SELECT i.id::text, i.list_key, i.file_name, to_char(i.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), i.undone_at IS NOT NULL, n.list_key, n.count
		FROM core.imports i JOIN LATERAL (
			SELECT list_key, count(*) FROM core.import_records WHERE tenant_id = i.tenant_id AND import_id = i.id GROUP BY list_key) n ON true
		WHERE i.tenant_id = $1 AND i.membership_id = $2 AND i.created_at >= NOW() - make_interval(days => $3) AND ($4::uuid[] IS NULL OR i.id = ANY($4))
		ORDER BY i.created_at DESC, i.id, n.list_key = i.list_key, n.list_key`, p.TenantID, p.MembershipID, ImportDays, ids)
	lines, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *line) error {
		return row.Scan(&l.id, &l.key, &l.file, &l.at, &l.undone, &l.of, &l.count)
	})
	past := []PastImport{}
	for _, l := range lines {
		res, of := r.reg.byKey(l.key), r.reg.byKey(l.of)
		if res == nil || of == nil || !res.Imports(p) { // The agency may have turned the module off.
			continue
		}
		if len(past) == 0 || past[len(past)-1].ID != l.id {
			past = append(past, PastImport{Resource: res, ID: l.id, File: l.file, At: l.at, Undone: l.undone})
		}
		last := &past[len(past)-1]
		last.Counts = append(last.Counts, ImportCount{of, l.count})
	}

	return past, err
}

// UndoImport takes back what an import of the person brought. What somebody changed since stays, and comes
// in the answer.
func (r *Registry) UndoImport(ctx context.Context, db *sql.DB, who Who, res *Resource, id string) (left []sdk.Left, err error) {
	if !res.Imports(who.Principal) || !sdk.IsID(id) {
		return nil, sdk.ErrNotFound
	}
	err = r.Change(ctx, db, who, res, res.Write, "import_undone", &Outcome{}, func(ctx context.Context, tx sdk.Tx) (string, error) {
		run := tx.(*request)
		p := who.Principal
		var key string
		if err := run.tx.QueryRowContext(ctx, `
			UPDATE core.imports SET undone_at = NOW(), updated_at = NOW()
			WHERE tenant_id = $1 AND membership_id = $2 AND id = $3 AND list_key = $4 AND undone_at IS NULL AND created_at >= NOW() - make_interval(days => $5)
			RETURNING list_key`, p.TenantID, p.MembershipID, id, res.ListKey(), ImportDays).Scan(&key); err != nil {
			return "", explain(err)
		}
		// First what is inside, and then what it was in.
		kinds := []*Resource{res}
		if res.Import.Into != "" {
			kinds = append(kinds, r.Sibling(res, res.Import.Into))
		}
		if client := r.Core("client"); client != nil && client != res {
			kinds = append(kinds, client)
		}
		for _, kind := range kinds {
			rows, err := run.tx.QueryContext(ctx, `
				SELECT record_id::text FROM core.import_records WHERE tenant_id = $1 AND import_id = $2 AND list_key = $3 ORDER BY record_id`,
				p.TenantID, id, kind.ListKey())
			ids, err := sdk.Collect(rows, err, scanID)
			if err != nil {
				return "", err
			}
			if len(ids) == 0 {
				continue
			}
			stay, err := kind.Import.Undo(ctx, run.as(kind), ids)
			if err != nil {
				return "", err
			}
			left = append(left, stay...)
		}

		return id, nil
	})

	return left, err
}

// PeopleByEmail returns who of the active team has each of these addresses. A module does not learn them.
func PeopleByEmail(ctx context.Context, tx sdk.Tx, emails []string) (map[string]string, error) {
	r := tx.(*request)
	type match struct{ email, id string }
	rows, err := r.tx.QueryContext(ctx, `
		SELECT LOWER(u.email), m.id::text FROM core.memberships m JOIN core.users u ON u.id = m.user_id
		WHERE m.tenant_id = $1 AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL AND LOWER(u.email) = ANY($2::text[])`,
		r.tenant(), emails)
	matches, err := sdk.Collect(rows, err, func(row sdk.Scanner, m *match) error { return row.Scan(&m.email, &m.id) })
	found := map[string]string{}
	for _, m := range matches {
		found[m.email] = m.id
	}

	return found, err
}
