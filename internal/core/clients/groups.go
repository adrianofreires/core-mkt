package clients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/tags"
	"github.com/adrianofreires/core-mkt/sdk"
)

// LongestGroup is how many characters the name of a group may have.
const LongestGroup = 60

// Group is a set of clients that the agency names, such as those with a monthly contract.
type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Clients is how many are in it, without the archived ones. Only Groups of a [Store] counts them.
	Clients int `json:"clients"`
}

var errGroupTaken = &sdk.FieldError{Field: "name", Key: "core.groups.name_taken"}

// AllGroups returns the groups of the agency, by name.
func AllGroups(ctx context.Context, tx *sql.Tx, p *auth.Principal) ([]Group, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id::text, name FROM core.client_groups WHERE tenant_id = $1 ORDER BY core.search_text(name), id`, p.TenantID)

	return sdk.Collect(rows, err, func(row sdk.Scanner, g *Group) error { return row.Scan(&g.ID, &g.Name) })
}

// FormChoices returns the rules of the agency and its groups, for the form of a client.
func (s *Store) FormChoices(ctx context.Context, p *auth.Principal) (rules Rules, groups []Group, err error) {
	err = s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if rules, err = ReadRules(ctx, tx, p); err != nil {
			return err
		}
		groups, err = AllGroups(ctx, tx, p)

		return err
	})

	return rules, append([]Group{}, groups...), err
}

// GroupsOf returns the groups of each of these clients that p sees, by name.
func GroupsOf(ctx context.Context, tx *sql.Tx, p *auth.Principal, clientIDs ...string) (map[string][]Group, error) {
	type link struct {
		client string
		group  Group
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT l.party_id::text, g.id::text, g.name FROM core.client_group_links l
		JOIN core.client_groups g ON g.tenant_id = l.tenant_id AND g.id = l.group_id
		WHERE l.tenant_id = $1 AND l.party_id = ANY($2::uuid[]) ORDER BY core.search_text(g.name), g.id`, p.TenantID, clientIDs)
	links, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *link) error { return row.Scan(&l.client, &l.group.ID, &l.group.Name) })
	found := map[string][]Group{}
	for _, l := range links {
		found[l.client] = append(found[l.client], l.group)
	}

	return found, err
}

func groupsOf(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) ([]Group, error) {
	found, err := GroupsOf(ctx, tx, p, id)

	return found[id], err
}

// namesOfGroups returns the names of groups, or an error when one of them does not exist.
func namesOfGroups(ctx context.Context, tx *sql.Tx, p *auth.Principal, ids []string) ([]string, error) {
	all, err := AllGroups(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, group := range all {
		if slices.Contains(ids, group.ID) {
			names = append(names, group.Name)
		}
	}
	if len(names) != len(ids) {
		return nil, &sdk.FieldError{Field: "groups", Key: "core.form.choose"}
	}

	return names, nil
}

// setGroups puts a client in these groups, which exist, and in no other.
func setGroups(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, groups []string) error {
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM core.client_group_links WHERE tenant_id = $1 AND party_id = $2 AND NOT group_id = ANY($3::uuid[])`, p.TenantID, id, groups); err != nil {
		return err
	}
	if len(groups) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO core.client_group_links (tenant_id, party_id, group_id, created_by) SELECT $1, $2, g, $4 FROM UNNEST($3::uuid[]) g
		ON CONFLICT DO NOTHING`, p.TenantID, id, groups, p.UserID)

	return err
}

// ChangeGroups puts a client in some groups and takes it out of others. The caller checks CanEditClients.
func ChangeGroups(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string, add, remove []string, ip string) error {
	before, err := lock(ctx, tx, p, id)
	if err != nil {
		return err
	}
	wanted := slices.DeleteFunc(append(slices.Clone(before.Groups), add...), func(group string) bool { return slices.Contains(remove, group) })
	slices.Sort(wanted)
	wanted = slices.Compact(wanted)
	if sameSet(before.Groups, wanted) {
		return nil
	}
	names, err := namesOfGroups(ctx, tx, p, wanted)
	if err != nil {
		return err
	}
	if err := setGroups(ctx, tx, p, id, wanted); err != nil {
		return err
	}

	return changes{"groups": auth.Change{From: before.GroupNames, To: names}}.record(ctx, tx, p, "core.clients.updated", id, id, ip)
}

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// Groups returns the groups of the agency and how many clients each one has. The caller checks CanManageAgency.
func (s *Store) Groups(ctx context.Context, p *auth.Principal) (all []Group, err error) {
	err = s.read(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT g.id::text, g.name, (
				SELECT count(*) FROM core.client_group_links l JOIN core.parties c ON c.tenant_id = l.tenant_id AND c.id = l.party_id
				WHERE l.tenant_id = g.tenant_id AND l.group_id = g.id AND c.status = 'active' AND c.deleted_at IS NULL)
			FROM core.client_groups g WHERE g.tenant_id = $1 ORDER BY core.search_text(g.name), g.id`, p.TenantID)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, g *Group) error { return row.Scan(&g.ID, &g.Name, &g.Clients) })

		return err
	})

	return all, err
}

func cleanGroup(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "":
		return "", &sdk.FieldError{Field: "name", Key: "core.form.required"}
	case utf8.RuneCountInString(name) > LongestGroup:
		return "", &sdk.FieldError{Field: "name", Key: "core.form.too_long", Values: map[string]any{"max": LongestGroup}}
	}

	return name, nil
}

// CreateGroup adds a group, still without clients. The caller checks CanManageAgency.
func (s *Store) CreateGroup(ctx context.Context, p *auth.Principal, name, ip string) error {
	name, err := cleanGroup(name)
	if err != nil {
		return err
	}

	return s.changeSettings(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		id := sdk.NewID()
		added, err := affected(tx.ExecContext(ctx, `
			INSERT INTO core.client_groups (id, tenant_id, name, created_by, updated_by) VALUES ($1, $2, $3, $4, $4)
			ON CONFLICT (tenant_id, core.search_text(name)) DO NOTHING`, id, p.TenantID, name, p.UserID))
		if err != nil {
			return err
		}
		if added == 0 {
			return errGroupTaken
		}

		return auth.AuditChange(ctx, tx, p, "core.client_groups.created", "client_group", id, ip, map[string]any{"name": name})
	})
}

// RenameGroup gives a group another name. It returns auth.ErrNotFound.
func (s *Store) RenameGroup(ctx context.Context, p *auth.Principal, id, name, ip string) error {
	name, err := cleanGroup(name)
	if err != nil {
		return err
	}

	return s.changeSettings(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		before, err := findGroup(ctx, tx, p, id)
		if err != nil || before == name {
			return err
		}
		// LockSettings leaves nobody else to take the name between here and the end.
		renamed, err := affected(tx.ExecContext(ctx, `
			UPDATE core.client_groups SET name = $3, updated_at = NOW(), updated_by = $4
			WHERE tenant_id = $1 AND id = $2 AND NOT EXISTS (
				SELECT 1 FROM core.client_groups o WHERE o.tenant_id = $1 AND o.id <> $2 AND core.search_text(o.name) = core.search_text($3))`,
			p.TenantID, id, name, p.UserID))
		if err != nil {
			return err
		}
		if renamed == 0 {
			return errGroupTaken
		}

		return auth.AuditChange(ctx, tx, p, "core.client_groups.changed", "client_group", id, ip, map[string]any{"name": auth.Change{From: before, To: name}})
	})
}

// DeleteGroup takes every client out of a group, and the group away. It returns auth.ErrNotFound.
func (s *Store) DeleteGroup(ctx context.Context, p *auth.Principal, id, ip string) error {
	return s.changeSettings(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		before, err := findGroup(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.client_groups WHERE tenant_id = $1 AND id = $2`, p.TenantID, id); err != nil {
			return fmt.Errorf("clients: delete a group: %w", err)
		}
		if err := tags.Unsave(ctx, tx, p.TenantID, id, ""); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, p, "core.client_groups.deleted", "client_group", id, ip, map[string]any{"name": before})
	})
}

func (s *Store) changeSettings(ctx context.Context, p *auth.Principal, fn func(context.Context, *sql.Tx) error) error {
	return s.write(ctx, p, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, p); err != nil {
			return err
		}

		return fn(ctx, tx)
	})
}

func findGroup(ctx context.Context, tx *sql.Tx, p *auth.Principal, id string) (name string, err error) {
	err = tx.QueryRowContext(ctx, `SELECT name FROM core.client_groups WHERE tenant_id = $1 AND id::text = $2 FOR UPDATE`, p.TenantID, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		err = auth.ErrNotFound
	}

	return name, err
}

func affected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}

	return res.RowsAffected()
}
