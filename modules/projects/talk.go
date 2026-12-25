package projects

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// talkTab is the tab of the comments of a project.
const talkTab = "comments"

// taskCrowd has who does a task and who follows it.
func taskCrowd(ctx context.Context, tx sdk.Tx, id string) (sdk.Crowd, error) {
	var t task
	err := scanTask(tx.QueryRow(ctx, selectTasks+` WHERE t.id = $1`, id), &t)
	all := slices.Concat(t.People, t.Followers)

	return sdk.Crowd{All: all, Near: all}, err
}

// projectCrowd has the team of a project. Of what is not for them, only who answers for it hears.
func projectCrowd(ctx context.Context, tx sdk.Tx, id string) (sdk.Crowd, error) {
	p, err := find(ctx, tx, id)

	return sdk.Crowd{All: p.Team, Near: []string{p.LeadID}}, err
}
