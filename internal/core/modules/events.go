package modules

import (
	"context"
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
	if len(events) > 0 {
		payload, err := json.Marshal(Told{Actor: r.actor(), Events: events})
		if err != nil {
			return err
		}
		if _, err := r.tx.ExecContext(ctx, `
			INSERT INTO core.outbox_events (id, tenant_id, event_name, module_id, aggregate_type, aggregate_id, payload)
			VALUES ($1, $2, $3, $4, 'change', $1, $5)`, sdk.NewID(), r.tenant(), EventName, r.module, string(payload)); err != nil {
			return fmt.Errorf("modules: leave the events: %w", err)
		}
	}

	return live.Tell(ctx, r.tx, r.tenant(), r.module)
}

func (r *request) actor() string {
	if r.chore {
		return ""
	}

	return r.who.Principal.MembershipID
}

// Key names the kind of record, such as projects.task.
func (e Event) Key() string { return e.Module + "." + e.Kind }
