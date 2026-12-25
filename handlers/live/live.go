// Package live keeps a page up to date while it is open (EM-63).
package live

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/services"
)

// Path is where a page listens.
const Path = "/app/live"

const (
	// atMost is how often a page hears something, however much changes.
	atMost = 3 * time.Second
	// lasts is until when a connection stays open. The browser opens another one, which checks the session of
	// the person again.
	lasts = 10 * time.Minute
)

// Show sends the names of what changed: "notices", or a module that the person uses. It never says what, and the
// page asks for it as always.
func Show(r *web.Request) *web.Response {
	p, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	mine := live.ToMember(p.MembershipID)
	topics := []string{mine}
	seen := map[string]bool{modules.CoreID: true}
	for _, resource := range services.From(r.Context()).Modules.Resources() {
		if !seen[resource.Module] && resource.Allows(p) {
			seen[resource.Module], topics = true, append(topics, resource.Module)
		}
	}
	hub, pool := services.From(r.Context()).Live, db.From(r).Pool()

	return web.StreamEvents(func(send func(web.Event) error) error {
		listener := hub.Listen(pool, p.TenantID, topics...)
		defer listener.Close()
		end := time.NewTimer(lasts)
		defer end.Stop()
		for {
			select {
			case <-r.Done():
				return nil
			case <-end.C:
				return nil
			case <-listener.Wake():
			}
			for _, topic := range listener.Fresh() {
				if topic == mine {
					topic = "notices"
				}
				if err := send(web.Event{Name: "changed", Data: topic}); err != nil {
					return err
				}
			}
			select { // What comes meanwhile waits, and comes once.
			case <-r.Done():
				return nil
			case <-time.After(atMost):
			}
		}
	})
}
