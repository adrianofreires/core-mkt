package clients

import (
	"context"
	"database/sql"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/outbox"
	"github.com/adrianofreires/core-mkt/sdk"
)

// changedClient is the action of the audit trail for a change to the fields of a client.
const changedClient = "core.clients.changed"

// Topics that only clients have.
const (
	TopicArchived = "archived"
	TopicRestored = "restored"
)

const clientKey = "core.client"

// Topics are the events that clients publish. A change names the fields and never says their values, because they
// are personal data.
func Topics() []sdk.Topic {
	return []sdk.Topic{
		{Name: sdk.TopicCreated, Version: 1},
		{Name: sdk.TopicChanged, Version: 1, Details: []string{"fields"}},
		{Name: TopicArchived, Version: 1},
		{Name: TopicRestored, Version: 1},
		{Name: sdk.TopicDeleted, Version: 1},
	}
}

func publish(ctx context.Context, tx *sql.Tx, p *auth.Principal, id, name string, details map[string]any) error {
	return outbox.Publish(ctx, tx, p.TenantID, p.MembershipID, "core", outbox.Fact{
		Event: sdk.Topic{Name: name, Version: 1}.EventName(clientKey), ID: id, Details: details,
	})
}
