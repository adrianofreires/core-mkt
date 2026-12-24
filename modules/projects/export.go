package projects

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

func export(ctx context.Context, tx sdk.Tx, id string, parts []string) (string, []sdk.Table, error) {
	p, err := find(ctx, tx, id)
	if err != nil {
		return "", nil, err
	}
	var tables []sdk.Table
	if slices.Contains(parts, "project") {
		known, err := lookUp(ctx, tx, p)
		if err != nil {
			return "", nil, err
		}
		status, err := tx.Text("projects.status."+p.Status, nil)
		if err != nil {
			return "", nil, err
		}
		var team, tags []string
		for _, member := range p.Team {
			team = append(team, known.people[member].Name)
		}
		for _, tag := range known.tags[id] {
			tags = append(tags, tag.Name)
		}
		tables = append(tables, sdk.Table{
			Name:    "project",
			Columns: []string{"code", "name", "client", "status", "start", "due", "lead", "team", "estimated_hours", "tags", "description"},
			Rows: [][]string{{
				p.Code, p.Name, known.clients[p.ClientID].Name, status, p.StartsOn, p.DueOn, known.people[p.LeadID].Name,
				strings.Join(team, ", "), strconv.FormatFloat(float64(p.Minutes)/60, 'f', -1, 64), strings.Join(tags, ", "), p.Description,
			}},
		})
	}
	if slices.Contains(parts, "activity") {
		entries, err := activity(ctx, tx, id, 0)
		if err != nil {
			return "", nil, err
		}
		table := sdk.Table{Name: "activity", Columns: []string{"at", "person", "event"}, Rows: [][]string{}}
		for _, e := range entries {
			event, err := tx.Text(e.Label, e.Values)
			if err != nil {
				return "", nil, err
			}
			table.Rows = append(table.Rows, []string{e.At, e.Person, event})
		}
		tables = append(tables, table)
	}

	return p.Code, tables, nil
}
