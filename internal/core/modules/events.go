package modules

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/sdk"
)

// EventName is that of the events of sdk.Tx.Tell in core.outbox_events.
const EventName = "core.notices"

// Told are the events of one transaction, as they wait in core.outbox_events.
type Told struct {
	// Actor is the membership of who did it, or empty for what the system did.
	Actor  string  `json:"actor,omitempty"`
	Events []Event `json:"events"`
}

// Event is one that a module told.
type Event struct {
	Module string `json:"module"`
	sdk.Event
	// Comment is that of an event of the comments, which only the Core tells.
	Comment string `json:"comment,omitempty"`
}

// leave writes what the modules told in the transaction, as one row, and tells the open pages that something
// changed. It is in the same transaction as the change, so that there is never one without the other (ADR-02).
func (r *request) leave(ctx context.Context) error {
	events := *r.told
	for _, event := range events {
		res := r.reg.byKey(event.Key())
		if res == nil || !slices.Contains(res.Notices, event.Notice) || event.Notice == sdk.NoticeDeadline || !sdk.IsID(event.ID) {
			return fmt.Errorf("modules: %s told %q about %q, which has no notices", event.Module, event.Notice, event.Kind)
		}
	}

	return Leave(ctx, r.tx, r.tenant(), r.module, Told{Actor: r.actor(), Events: events})
}

// Leave writes the events of a transaction and tells the open pages of the module.
func Leave(ctx context.Context, tx *sql.Tx, tenant, module string, told Told) error {
	if len(told.Events) > 0 {
		payload, err := json.Marshal(told)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.outbox_events (id, tenant_id, event_name, module_id, aggregate_type, aggregate_id, payload)
			VALUES ($1, $2, $3, $4, 'change', $1, $5)`, sdk.NewID(), tenant, EventName, module, string(payload)); err != nil {
			return fmt.Errorf("modules: leave the events: %w", err)
		}
	}

	return live.Tell(ctx, tx, tenant, module)
}

func (r *request) actor() string {
	if r.chore {
		return ""
	}

	return r.who.Principal.MembershipID
}

// Key names the kind of record, such as projects.task.
func (e Event) Key() string { return e.Module + "." + e.Kind }
