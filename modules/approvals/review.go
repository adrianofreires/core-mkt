package approvals

import (
	"context"
	"slices"

	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the Core asks the module about pieces: who reviews them, who hears of them, and their files.

func reviewing(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Reviewing, error) {
	found, err := some(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	own, err := ownWork(ctx, tx)
	all := map[string]sdk.Reviewing{}
	for _, p := range found {
		all[p.ID] = sdk.Reviewing{Reviewers: p.Reviewers, NeedsAll: p.NeedsAll, Sends: tx.Can(write), OwnWork: own, Author: p.AuthorID, Closed: p.Archived, Client: p.ClientID}
	}

	return all, err
}

func moved(ctx context.Context, tx sdk.Tx, id string, now sdk.ReviewState) error {
	p, err := lock(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE mod_approvals.pieces SET state = $2, version = $3, approved = $4::uuid[], decided = $5, shown_to = NULLIF($6, '')::uuid, asked = $7, answered = $8,
			updated_at = NOW(), updated_by = $9
		WHERE id = $1`,
		id, now.State, now.Version, append([]string{}, now.Approved...), now.Decided, now.ShownTo, now.Asked, now.Answered, tx.Person().UserID); err != nil {
		return err
	}
	topic := topicSent
	if now.Version == p.Version {
		if now.State == p.State {
			return nil
		}
		topic = map[string]string{
			sdk.ReviewWaiting: sdk.TopicReopened, sdk.ReviewChanges: topicChanges, sdk.ReviewApproved: topicApproved,
			sdk.ReviewWithClient: topicToClient, sdk.ReviewClientChanges: topicClientChanges, sdk.ReviewClientApproved: topicClientApproved,
		}[now.State]
		if now.State == sdk.ReviewApproved && p.State == sdk.ReviewWithClient {
			topic = topicBack
		}
	}
	if topic == "" {
		return nil
	}

	return tx.Publish(ctx, sdk.Happening{Kind: kind, ID: id, Topic: topic})
}

// forClient has what a contact reads of the pieces that the team sent to their client. The policies of the table decide which.
func forClient(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.ClientBrief, error) {
	type sent struct{ id, name, channel string }
	rows, err := tx.Query(ctx, `SELECT p.id::text, p.name, p.channel FROM mod_approvals.pieces p WHERE p.tenant_id = core.rls_tenant_id() AND p.id = ANY($1::uuid[])`, ids)
	found, err := sdk.Collect(rows, err, func(row sdk.Scanner, one *sent) error { return row.Scan(&one.id, &one.name, &one.channel) })
	all := map[string]sdk.ClientBrief{}
	for _, one := range found {
		brief := sdk.ClientBrief{Title: one.name}
		if one.channel != "" {
			if brief.About, err = tx.Text("approvals.channel."+one.channel, nil); err != nil {
				return nil, err
			}
			brief.Icon = sdk.ChannelIcon(one.channel, "")
		}
		all[one.id] = brief
	}

	return all, err
}

const isWaiting = `p.state = 'review' AND p.archived_at IS NULL AND p.reviewers @> ARRAY[core.rls_membership_id()] AND NOT p.approved @> ARRAY[core.rls_membership_id()]`

func waiting(ctx context.Context, tx sdk.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT p.id::text FROM mod_approvals.pieces p WHERE p.tenant_id = core.rls_tenant_id() AND `+isWaiting+orderOfPieces)

	return sdk.Collect(rows, err, scanID)
}

// day has what waits for a decision of the person until tomorrow.
func day(ctx context.Context, tx sdk.Tx, q sdk.DayQuery) (work sdk.DayWork, err error) {
	rows, err := tx.Query(ctx, `
		SELECT p.id::text, p.due_on::text FROM mod_approvals.pieces p
		WHERE p.tenant_id = core.rls_tenant_id() AND `+isWaiting+` AND p.due_on <= $1::date + 1 ORDER BY p.due_on, p.id`, q.Today)
	work.Items, err = sdk.Collect(rows, err, func(row sdk.Scanner, item *sdk.DayItem) error { return row.Scan(&item.ID, &item.Due) })

	return work, err
}

func briefs(ctx context.Context, tx sdk.Tx, ids []string) (map[string]sdk.Brief, error) {
	found, err := some(ctx, tx, ids)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	clients := []string{}
	for _, p := range found {
		clients = append(clients, p.ClientID)
	}
	known, err := tx.ClientsByID(ctx, clients...)
	all := map[string]sdk.Brief{}
	for _, p := range found {
		all[p.ID] = sdk.Brief{Title: p.Name, Place: known[p.ClientID].Name, Due: p.DueOn}
	}

	return all, err
}

// crowd has who made the piece and who reviews it.
func crowd(ctx context.Context, tx sdk.Tx, id string) (sdk.Crowd, error) {
	p, err := find(ctx, tx, id)
	all := append([]string{p.AuthorID}, without(p.Reviewers, []string{p.AuthorID})...)

	return sdk.Crowd{All: all, Near: slices.Clone(all)}, err
}

// keeps lets nobody change a file: it is in a version, which never changes.
func keeps(context.Context, sdk.Tx, []string) ([]string, error) { return nil, nil }

func ofClient(ctx context.Context, tx sdk.Tx, client string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT p.id::text FROM mod_approvals.pieces p WHERE p.tenant_id = core.rls_tenant_id() AND p.client_id = $1`, client)

	return sdk.Collect(rows, err, scanID)
}

func clientsOf(ctx context.Context, tx sdk.Tx, ids []string) (map[string]string, error) {
	found, err := some(ctx, tx, ids)
	clients := map[string]string{}
	for _, p := range found {
		clients[p.ID] = p.ClientID
	}

	return clients, err
}
