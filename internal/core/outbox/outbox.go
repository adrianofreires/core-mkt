// Package outbox keeps what happened to the records of an agency, for automations and for whoever listens from
// outside (EM-78). Each fact is a row of core.outbox_events in the transaction of its change, so that there is
// never one without the other (ADR-02).
package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/sdk"
)

// keptDays is how long a fact stays, for whoever wants to know why an automation did something.
const keptDays = 7

// Fact is one with the name of its event, such as projects.task.finished.v1.
type Fact struct {
	Event   string
	ID      string
	Details map[string]any
}

// Publish writes the facts of a change, many in one statement. by is the membership of who did it, or empty for
// the system. Nothing listens to them yet, so they enter as already dispatched: the first listener of M8C makes
// those that it wants wait.
func Publish(ctx context.Context, tx *sql.Tx, tenant, by, module string, facts ...Fact) error {
	if len(facts) == 0 {
		return nil
	}
	ids, names, kinds, records, payloads := []string{}, []string{}, []string{}, []string{}, []string{}
	for _, fact := range facts {
		if fact.Details == nil {
			fact.Details = map[string]any{}
		}
		payload, err := json.Marshal(map[string]any{"by": by, "details": fact.Details})
		if err != nil {
			return err
		}
		parts := strings.Split(fact.Event, ".") // <module>.<kind>.<name>.v<version>
		if len(parts) != 4 {
			return fmt.Errorf("outbox: %q is not the name of an event", fact.Event)
		}
		ids, names, kinds = append(ids, sdk.NewID()), append(names, fact.Event), append(kinds, parts[1])
		records, payloads = append(records, fact.ID), append(payloads, string(payload))
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO core.outbox_events (id, tenant_id, event_name, module_id, aggregate_type, aggregate_id, payload, status, processed_at)
		SELECT f.id, $1, f.name, $2, f.kind, f.record, f.payload::jsonb, 'dispatched', NOW()
		FROM UNNEST($3::uuid[], $4::text[], $5::text[], $6::uuid[], $7::text[]) f (id, name, kind, record, payload)`,
		tenant, module, ids, names, kinds, records, payloads); err != nil {
		return fmt.Errorf("outbox: publish: %w", err)
	}

	return nil
}

// Tidy deletes what was dispatched some days ago. tx is of the system.
func Tidy(ctx context.Context, tx *sql.Tx, tenant string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `
		DELETE FROM core.outbox_events WHERE tenant_id = $1 AND status = 'dispatched' AND created_at < $2`, tenant, now.AddDate(0, 0, -keptDays))

	return err
}
