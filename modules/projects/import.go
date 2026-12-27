package projects

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/adrianofreires/core-mkt/sdk"
)

var (
	startField = sdk.ImportField{
		Field: sdk.Field{Name: "start", Kind: sdk.FieldDate, Label: "projects.project.start"},
		Words: []string{"inicio", "start", "start date", "start date text", "data de inicio", "data inicial", "data de comeco"},
	}
	dueField = sdk.ImportField{
		Field: sdk.Field{Name: "due", Kind: sdk.FieldDate, Label: "projects.project.due"},
		Words: []string{"prazo", "due", "due date", "due date text", "vencimento", "data de vencimento", "data de entrega", "data de conclusao prevista",
			"data limite", "deadline", "date", "data", "prazo final"},
	}
	hoursColumn = sdk.ImportField{
		Field: sdk.Field{Name: "hours", Kind: sdk.FieldHours, Label: "projects.project.hours"},
		Words: []string{"horas", "horas estimadas", "time estimate", "time estimated", "time estimated text", "original estimate", "estimativa",
			"estimativa original", "estimated time", "estimated hours", "tempo estimado", "hours"},
	}
	tagsColumn = sdk.ImportField{
		Field: sdk.Field{Name: "tags", Kind: sdk.FieldTags, Label: "projects.project.tags"}, Many: true, Example: "projects.import.example_tag",
		Words: []string{"tags", "tag", "labels", "label", "etiquetas", "etiqueta", "marcadores", "rotulos", "rotulo", "categorias"},
	}
	noteColumn = sdk.ImportField{
		Field: sdk.Field{Name: "description", Kind: sdk.FieldRich, Label: "projects.project.about"}, Role: sdk.ImportNote, Many: true,
		Words: []string{"descricao", "description", "notes", "notas", "desc", "task content", "conteudo", "observacao", "observacoes", "detalhes",
			"por que", "objetivo", "indicador", "publico", "custo"},
	}
	clientColumn = sdk.ImportField{
		Field: sdk.Field{Name: "client", Kind: sdk.FieldText, Label: "projects.project.client", Max: maxName}, Role: sdk.ImportClient,
		Words: []string{"cliente", "client", "customer", "empresa", "company"},
	}
)

func teamOptions(ctx context.Context, tx sdk.Tx) ([]sdk.Option, error) {
	team, err := tx.Team(ctx)
	options := []sdk.Option{}
	for _, person := range team {
		options = append(options, sdk.PersonOption(person))
	}

	return options, err
}

func importTasks() *sdk.Import {
	return &sdk.Import{Fields: taskColumnsOfFile, Into: kind, Known: knownTasks, Save: saveTasks, Undo: undoTasks, Parts: maxParts}
}

func taskColumnsOfFile(ctx context.Context, tx sdk.Tx) ([]sdk.ImportField, error) {
	statuses, err := statusesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	channels, err := channelsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	people, err := teamOptions(ctx, tx)
	var ranks []sdk.Option
	for _, priority := range priorities {
		ranks = append(ranks, sdk.Option{Value: priority, Label: "projects.priority." + priority})
	}

	return []sdk.ImportField{
		{
			Field: sdk.Field{Name: "title", Kind: sdk.FieldText, Label: "projects.task.name", Required: true, Max: maxName}, Example: "projects.import.example_task",
			Words: []string{"nome da tarefa", "tarefa", "task name", "task", "card name", "title", "titulo", "summary", "resumo", "nome", "name", "cartao",
				"acao", "elemento", "item", "assunto", "subject"},
		},
		{
			Field: sdk.Field{Name: "project", Kind: sdk.FieldText, Label: "projects.import.project", Max: maxName}, Role: sdk.ImportInto,
			Words:   []string{"projeto", "projetos", "project", "projects", "project name", "plan name", "nome do plano", "board", "board name", "quadro", "list name", "relacionado a"},
			Example: "projects.import.example_project",
		},
		clientColumn,
		{
			Field: sdk.Field{Name: "status", Kind: sdk.FieldSelect, Label: "projects.task.status", Options: statuses.options()}, Role: sdk.ImportStatus,
			Words: []string{"status", "situacao", "estado", "progress", "progresso", "andamento", "etapa", "lista", "list", "section/column", "section", "secao",
				"bucket name", "nome do bucket", "grupo", "group", "coluna"},
		},
		{
			Field: sdk.Field{Name: "people", Kind: sdk.FieldPeople, Label: "projects.task.people", Options: people}, Many: true,
			Words: []string{"responsavel", "responsaveis", "assignee", "assignees", "assignee email", "assigned to", "atribuido a", "atribuida a", "atribuir a",
				"membro", "membros", "members", "member", "pessoa", "pessoas", "person", "people", "owner", "destinatario", "destinatarios", "dono"},
		},
		startField, dueField,
		{
			Field: sdk.Field{Name: "priority", Kind: sdk.FieldSelect, Label: "projects.task.priority", Options: ranks}, Role: sdk.ImportRank,
			Words: []string{"prioridade", "priority"},
		},
		hoursColumn,
		{
			Field: sdk.Field{Name: "pieces", Kind: sdk.FieldAmounts, Label: "projects.task.channel", Options: channels.options(nil), Max: maxPieces}, Many: true,
			Words: []string{"canal", "canais", "channel", "channels", "rede social", "redes sociais", "plataforma", "plataformas", "midia"},
		},
		tagsColumn,
		{
			Field: sdk.Field{Name: "checklist", Kind: sdk.FieldChecklists, Label: "projects.tabs.checklist"}, Many: true, Example: "projects.import.example_checklist",
			Words: []string{"checklist", "checklists", "checklist items", "itens da lista de verificacao", "itens da lista de verificacao concluidos",
				"como (passos)", "como", "passos", "itens"},
		},
		{
			Field: sdk.Field{Name: "parent", Kind: sdk.FieldText, Label: "projects.import.parent"}, Role: sdk.ImportPart,
			Words: []string{"tarefa principal", "parent task", "parent", "parent id", "parent name", "parent key", "parent summary", "item pai", "tarefa mae"},
		},
		noteColumn,
		{
			Field: sdk.Field{Name: "finished", Kind: sdk.FieldDate, Label: "projects.import.finished"}, Role: sdk.ImportFinished,
			Words: []string{"completed at", "completed date", "concluida em", "concluido em", "data de conclusao", "date closed", "date done", "resolved",
				"resolvido", "prazo cumprido"},
		},
		{
			Field: sdk.Field{Name: "archived", Kind: sdk.FieldCheck, Label: "projects.import.archived"}, Role: sdk.ImportArchived,
			Words: []string{"arquivada", "arquivado", "archived", "closed"},
		},
	}, err
}

func knownTasks(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow) ([]int, error) {
	names, into := make([]string, len(rows)), make([]string, len(rows))
	for i, row := range rows {
		names[i], into[i] = row.Values.Get("title"), row.Into
	}

	return positions(ctx, tx, `
		SELECT n.at - 1 FROM UNNEST($1::text[], $2::text[]) WITH ORDINALITY n (name, project, at)
		WHERE (NULLIF(n.project, '')::uuid, core.search_text(TRIM(n.name))) IN (
			SELECT t.project_id, core.search_text(t.title) FROM mod_projects.tasks t WHERE t.project_id = ANY(SELECT NULLIF(p, '')::uuid FROM UNNEST($2::text[]) p) AND t.parent_id IS NULL)
			OR n.project = '' AND core.search_text(TRIM(n.name)) IN (
				SELECT core.search_text(t.title) FROM mod_projects.tasks t WHERE t.project_id IS NULL AND t.parent_id IS NULL)
		ORDER BY n.at`, names, into)
}

func positions(ctx context.Context, tx sdk.Tx, query string, args ...any) ([]int, error) {
	rows, err := tx.Query(ctx, query, args...)

	return sdk.Collect(rows, err, func(row sdk.Scanner, at *int) error { return row.Scan(at) })
}

// ordered refuses a row that ends before it starts.
func ordered(at int, start, due string) error {
	if start != "" && due != "" && due < start {
		return &sdk.RowError{Row: at, FieldError: sdk.FieldError{Field: "due", Key: "projects.errors.due_before_start"}}
	}

	return nil
}

// saveTasks creates the tasks of a file. Whoever receives one enters the team of its project.
func saveTasks(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow) ([]string, error) {
	if err := holdStatuses(ctx, tx, false); err != nil {
		return nil, err
	}
	if err := holdChannels(ctx, tx, false); err != nil {
		return nil, err
	}
	// Someone may have taken one away since the Core checked the rows.
	statuses, err := statusesOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	channels, err := channelsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	all, people, added := make([]task, len(rows)), map[string][]string{}, map[string]int{}
	for i, row := range rows {
		t := task{
			Title: row.Values.Get("title"), Description: row.Values.Get("description"), ProjectID: row.Into, Status: cmp.Or(row.Values.Get("status"), todo),
			Priority: cmp.Or(row.Values.Get("priority"), "normal"), StartsOn: row.Values.Get("start"), DueOn: row.Values.Get("due"),
			Minutes: number(row.Values.Get("hours")), People: row.Values["people"], DoneOn: row.Values.Get("finished"),
			Pieces: piecesOf(row.Values, "pieces"),
		}
		if t.ProjectID == "" {
			t.ClientID = row.Client
		}
		if t.DoneOn != "" {
			t.Status = done
		}
		if err := ordered(i, t.StartsOn, t.DueOn); err != nil {
			return nil, err
		}
		if _, ok := statuses.find(t.Status); !ok {
			return nil, &sdk.RowError{Row: i, FieldError: sdk.FieldError{Field: "status", Key: "projects.errors.status_gone"}}
		}
		if slices.ContainsFunc(t.Pieces, func(p piece) bool { at := channels.at(p.Channel); return at < 0 || channels[at].off }) {
			return nil, &sdk.RowError{Row: i, FieldError: sdk.FieldError{Field: "pieces", Key: "projects.errors.channel_gone"}}
		}
		if row.Part > 0 { // It is in the project of its whole.
			t.ProjectID = all[row.Part-1].ProjectID
		}
		if t.ProjectID != "" {
			people[t.ProjectID] = append(people[t.ProjectID], t.People...)
			if row.Part == 0 {
				added[t.ProjectID]++
			}
		}
		all[i] = t
	}
	for _, id := range slices.Sorted(maps.Keys(people)) { // In one order, for two imports at once.
		if err := welcome(ctx, tx, id, people[id]); err != nil {
			return nil, err
		}
	}

	// First the main tasks, and then what is inside them.
	var wholes, parts []*task
	for i := range all {
		if rows[i].Part == 0 {
			wholes = append(wholes, &all[i])
		} else {
			parts = append(parts, &all[i])
		}
	}
	if err := putTasks(ctx, tx, wholes); err != nil {
		return nil, err
	}
	for i := range all {
		if whole := rows[i].Part - 1; whole >= 0 {
			all[i].join(all[whole])
		}
	}
	if len(parts) > 0 {
		if err := putTasks(ctx, tx, parts); err != nil {
			return nil, err
		}
	}
	ids, tags := make([]string, len(rows)), map[string][]string{}
	for i := range all {
		ids[i], tags[all[i].ID] = all[i].ID, rows[i].Values["tags"]
	}
	if err := tx.AddTags(ctx, taskKind, tags); err != nil {
		return nil, err
	}
	if err := finishedLists(ctx, tx, ids, rows); err != nil {
		return nil, err
	}
	for _, id := range slices.Sorted(maps.Keys(added)) {
		if err := log(ctx, tx, ofProject(id), "tasks_imported", map[string]string{"count": strconv.Itoa(added[id])}); err != nil {
			return nil, err
		}
	}

	return ids, nil
}

// welcome puts people in the team of a project.
func welcome(ctx context.Context, tx sdk.Tx, id string, people []string) error {
	p, err := lock(ctx, tx, id)
	if err != nil {
		return err
	}
	team := slices.Clone(p.Team)
	for _, person := range people {
		if slices.Contains(team, person) {
			continue
		}
		team = append(team, person)
		if err := log(ctx, tx, ofProject(id), "person_added", map[string]string{"person": person}); err != nil {
			return err
		}
	}
	if len(team) == len(p.Team) {
		return nil
	}

	return changeTeam(ctx, tx, id, team)
}

// finishedLists adds the checklists of new tasks, with what the other tool had as done.
func finishedLists(ctx context.Context, tx sdk.Tx, tasks []string, rows []sdk.ImportRow) error {
	var ids, owners, names, items, of, texts, abouts []string
	var places []int
	var done []bool
	for i, row := range rows {
		lists, err := row.Values.Checklists("checklist")
		if err != nil {
			return &sdk.RowError{Row: i, FieldError: *sdk.ErrChecklist}
		}
		for _, list := range lists {
			id := sdk.NewID()
			ids, owners, names = append(ids, id), append(owners, tasks[i]), append(names, list.Name)
			for at, item := range list.Items {
				items, of, places = append(items, sdk.NewID()), append(of, id), append(places, at+1)
				texts, abouts, done = append(texts, item.Text), append(abouts, item.About), append(done, item.By != "")
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.checklists (id, tenant_id, task_id, name, created_at)
		SELECT n.id, $1, n.task, n.name, NOW() + n.at * INTERVAL '1 microsecond'
		FROM UNNEST($2::uuid[], $3::uuid[], $4::text[]) WITH ORDINALITY n (id, task, name, at)`, tx.Person().TenantID, ids, owners, names); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_projects.checklist_items (id, tenant_id, checklist_id, position, text, about, done_by, done_at)
		SELECT n.id, $1, n.list, n.place, n.text, n.about, CASE WHEN n.done THEN $2::uuid END, CASE WHEN n.done THEN NOW() END
		FROM UNNEST($3::uuid[], $4::uuid[], $5::int[], $6::text[], $7::text[], $8::boolean[]) n (id, list, place, text, about, done)`,
		tx.Person().TenantID, tx.Person().MembershipID, items, of, places, texts, abouts, done)

	return err
}

// brought is a record of an import, and whether someone used it since.
type brought struct {
	id, title, unit, project string
	changed                  bool
}

// noted returns those of the records that have a note, a comment, or hours, of anyone. Nobody learns whose it is.
func noted(ctx context.Context, tx sdk.Tx, kind, column string, ids []string) (found []string, err error) {
	err = tx.WholeAgency(ctx, func() error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT `+column+`::text FROM mod_projects.notes WHERE `+column+` = ANY($1::uuid[])`, ids)
		found, err = sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })

		return err
	})
	if err != nil {
		return nil, err
	}
	kept, err := tx.Kept(ctx, kind, ids...)

	return append(found, kept...), err
}

// undoTasks takes tasks away. A task and its subtasks go or stay together.
func undoTasks(ctx context.Context, tx sdk.Tx, ids []string) (left []sdk.Left, err error) {
	notes, err := noted(ctx, tx, taskKind, "task_id", ids)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, t.title, COALESCE(t.parent_id, t.id)::text, COALESCE(t.project_id::text, ''),
			t.id <> ALL($1::uuid[]) OR t.id = ANY($2::uuid[]) OR t.updated_at > t.created_at
				OR EXISTS (SELECT 1 FROM mod_projects.activity a WHERE a.task_id = t.id AND a.created_at > t.created_at)
		FROM mod_projects.tasks t WHERE t.id = ANY($1::uuid[]) OR t.parent_id = ANY($1::uuid[]) ORDER BY t.parent_id IS NOT NULL, t.id FOR UPDATE`, ids, notes)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, b *brought) error {
		return row.Scan(&b.id, &b.title, &b.unit, &b.project, &b.changed)
	})
	if err != nil {
		return nil, err
	}
	stays := map[string]bool{}
	for _, one := range all {
		stays[one.unit] = stays[one.unit] || one.changed
	}
	gone, projects, seen := []string{}, map[string]int{}, map[string]bool{}
	for _, one := range all {
		seen[one.id] = true
		if stays[one.unit] {
			if slices.Contains(ids, one.id) {
				left = append(left, sdk.Left{ID: one.id, Title: one.title, Why: sdk.ErrChangedSince})
			}
			continue
		}
		gone = append(gone, one.id)
		if one.project != "" && one.unit == one.id {
			projects[one.project]++
		}
	}
	hidden, err := beyond(ctx, tx, "tasks", ids, seen)
	if err != nil {
		return nil, err
	}
	if err := tx.Forget(ctx, taskKind, gone...); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mod_projects.tasks WHERE id = ANY($1::uuid[]) AND parent_id IS NULL`, gone); err != nil {
		return nil, err
	}
	for _, id := range slices.Sorted(maps.Keys(projects)) {
		if known, err := projectsByID(ctx, tx, id); err != nil {
			return nil, err
		} else if _, ok := known[id]; !ok {
			continue
		}
		if err := log(ctx, tx, ofProject(id), "tasks_unimported", map[string]string{"count": strconv.Itoa(projects[id])}); err != nil {
			return nil, err
		}
	}

	return append(left, hidden...), nil
}

// beyond has the records that still exist where the person no longer sees them. They stay, without a name.
func beyond(ctx context.Context, tx sdk.Tx, table string, ids []string, seen map[string]bool) (left []sdk.Left, err error) {
	err = tx.WholeAgency(ctx, func() error {
		rows, err := tx.Query(ctx, `SELECT id::text FROM mod_projects.`+table+` WHERE id = ANY($1::uuid[])`, ids)
		all, err := sdk.Collect(rows, err, func(row sdk.Scanner, id *string) error { return row.Scan(id) })
		for _, id := range all {
			if !seen[id] {
				left = append(left, sdk.Left{ID: id, Why: sdk.ErrChangedSince})
			}
		}

		return err
	})

	return left, err
}

func importProjects() *sdk.Import {
	return &sdk.Import{Fields: projectColumnsOfFile, Takers: projectsForTasks, Known: knownProjects, Save: saveProjects, Undo: undoProjects}
}

func projectColumnsOfFile(ctx context.Context, tx sdk.Tx) ([]sdk.ImportField, error) {
	people, err := teamOptions(ctx, tx)

	return []sdk.ImportField{
		{
			Field: sdk.Field{Name: "name", Kind: sdk.FieldText, Label: "projects.project.name", Required: true, Max: maxName}, Example: "projects.import.example_project",
			Words: []string{"nome do projeto", "project name", "projeto", "project", "nome", "name", "titulo", "title"},
		},
		clientColumn,
		{
			Field: sdk.Field{Name: "status", Kind: sdk.FieldSelect, Label: "projects.project.status", Options: statusOptions()}, Role: sdk.ImportStatus,
			Words: []string{"status", "situacao", "estado"},
		},
		{
			Field: sdk.Field{Name: "people", Kind: sdk.FieldPeople, Label: "projects.import.lead", Options: people}, Many: true,
			Words: []string{"responsavel", "owner", "lead", "dono", "gerente", "membros", "members", "equipe", "team"},
		},
		startField, dueField, hoursColumn, tagsColumn, noteColumn,
	}, err
}

// projectsForTasks are those that take new tasks.
func projectsForTasks(ctx context.Context, tx sdk.Tx) ([]sdk.Option, error) {
	rows, err := tx.Query(ctx, selectProjects+`
		WHERE p.tenant_id = core.rls_tenant_id() AND p.status IN ('planned', 'active', 'paused') AND 'tasks' = ANY(p.tabs) ORDER BY LOWER(p.name), p.id`)
	open, err := sdk.Collect(rows, err, scan)
	if err != nil {
		return nil, err
	}
	var clients []string
	for _, p := range open {
		clients = append(clients, split(p.ClientID)...)
	}
	known, err := tx.ClientsByID(ctx, clients...)
	options := []sdk.Option{}
	for _, p := range open {
		options = append(options, sdk.Option{Value: p.ID, Text: p.Name, Detail: known[p.ClientID].Name})
	}

	return options, err
}

func knownProjects(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow) ([]int, error) {
	names := make([]string, len(rows))
	for i, row := range rows {
		names[i] = row.Values.Get("name")
	}

	return positions(ctx, tx, `
		SELECT n.at - 1 FROM UNNEST($1::text[]) WITH ORDINALITY n (name, at)
		WHERE core.search_text(TRIM(n.name)) IN (SELECT core.search_text(p.name) FROM mod_projects.projects p) ORDER BY n.at`, names)
}

// saveProjects creates projects. The first person of each one leads it, or whoever imports.
func saveProjects(ctx context.Context, tx sdk.Tx, rows []sdk.ImportRow) ([]string, error) {
	me := tx.Person().MembershipID
	ids := make([]string, len(rows))
	for i, row := range rows {
		people := row.Values["people"]
		p := project{
			ID: sdk.NewID(), Name: row.Values.Get("name"), Description: row.Values.Get("description"), ClientID: row.Client,
			Status: cmp.Or(row.Values.Get("status"), "active"), StartsOn: row.Values.Get("start"), DueOn: row.Values.Get("due"),
			Minutes: number(row.Values.Get("hours")), LeadID: me, Team: slices.Clone(people), Tabs: tabs,
		}
		if len(people) > 0 {
			p.LeadID = people[0]
		}
		if !slices.Contains(p.Team, me) {
			p.Team = append(p.Team, me)
		}
		if err := ordered(i, p.StartsOn, p.DueOn); err != nil {
			return nil, err
		}
		if err := insert(ctx, tx, p, sdk.Target{Operation: sdk.Create}, sdk.Values{"tags": row.Values["tags"]}); err != nil {
			return nil, err
		}
		ids[i] = p.ID
	}

	return ids, nil
}

// undoProjects takes projects away, after their tasks. What this same transaction did to them is not a
// change.
func undoProjects(ctx context.Context, tx sdk.Tx, ids []string) (left []sdk.Left, err error) {
	notes, err := noted(ctx, tx, kind, "project_id", ids)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT p.id::text, p.name, p.id::text, '',
			p.id = ANY($2::uuid[]) OR p.updated_at > p.created_at OR EXISTS (SELECT 1 FROM mod_projects.tasks t WHERE t.project_id = p.id)
				OR EXISTS (SELECT 1 FROM mod_projects.activity a WHERE a.project_id = p.id AND a.created_at > p.created_at AND a.created_at <> NOW())
		FROM mod_projects.projects p WHERE p.id = ANY($1::uuid[]) ORDER BY p.id FOR UPDATE`, ids, notes)
	all, err := sdk.Collect(rows, err, func(row sdk.Scanner, b *brought) error {
		return row.Scan(&b.id, &b.title, &b.unit, &b.project, &b.changed)
	})
	if err != nil {
		return nil, err
	}
	gone, seen := []string{}, map[string]bool{}
	for _, one := range all {
		seen[one.id] = true
		if one.changed {
			left = append(left, sdk.Left{ID: one.id, Title: one.title, Why: sdk.ErrChangedSince})
		} else {
			gone = append(gone, one.id)
		}
	}
	hidden, err := beyond(ctx, tx, "projects", ids, seen)
	if err != nil {
		return nil, err
	}
	if err := tx.Forget(ctx, kind, gone...); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM mod_projects.projects WHERE id = ANY($1::uuid[])`, gone)

	return append(left, hidden...), err
}
