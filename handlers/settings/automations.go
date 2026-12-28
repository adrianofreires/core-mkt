package settings

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/automations"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

const (
	// shownRuns is how many runs the page of a rule starts with, and mostRuns where it stops.
	shownRuns = 5
	mostRuns  = 200
)

func rules(r *web.Request) *automations.Store {
	return automations.NewStore(db.From(r).Pool(), services.From(r.Context()).Modules)
}

// Automations lists the rules of the agency.
func Automations(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	all, err := rules(r).List(r, principal, time.Now())
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsAutomations", "core.automations.all", inertia.Props{"automations": all})
}

// Automation has the page of a rule, with its latest runs.
func Automation(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	runs, _ := strconv.Atoi(r.URL.Query().Get("runs"))
	runs = min(max(runs, shownRuns), mostRuns)
	found, err := rules(r).Show(r, principal, r.PathValue("rule"), runs, time.Now())
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return page.Settings(r, "SettingsAutomation", "core.automations.all", inertia.Props{
		"automation": found.Automation, "runs": found.Runs, "more": found.More && runs < mostRuns, "team": found.Team, "timerHours": automations.TimerHours,
	})
}

// back is where a change goes to: the page of the rule, or the list when it came from there.
func back(r *web.Request, list bool) string {
	if list {
		return page.AutomationsPath
	}

	return page.AutomationsPath + "/" + r.PathValue("rule")
}

// SaveAutomation changes when a rule runs and who hears of it.
func SaveAutomation(r *web.Request) *web.Response {
	var fields automations.Settings
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}

	return changeRule(r, back(r, false), "core.automations.saved", func(p *auth.Principal) error {
		return rules(r).Save(r, p, r.PathValue("rule"), fields, r.IP(), time.Now())
	})
}

// TurnAutomation turns a rule on or off.
func TurnAutomation(r *web.Request) *web.Response {
	var fields struct {
		On   bool `json:"on"`
		List bool `json:"list"`
	}
	if err := r.ValidateInto(&fields); err != nil {
		return web.Fail(err)
	}
	done := "core.automations.turned_off"
	if fields.On {
		done = "core.automations.turned_on"
	}

	return changeRule(r, back(r, fields.List), done, func(p *auth.Principal) error {
		return rules(r).Turn(r, p, r.PathValue("rule"), fields.On, r.IP(), time.Now())
	})
}

func changeRule(r *web.Request, path, done string, fn func(*auth.Principal) error) *web.Response {
	return change(r, path, done, nil, func(p *auth.Principal) error {
		if err := fn(p); !errors.Is(err, sdk.ErrNotFound) {
			return err
		}

		return auth.ErrNotFound
	})
}

// PreviewAutomation says who would hear of something if the rule ran now.
func PreviewAutomation(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	preview, err := rules(r).Look(r, principal, r.PathValue("rule"), time.Now())
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(preview).WithHeader("Cache-Control", "no-store")
}

// RunAutomation runs a rule now.
func RunAutomation(r *web.Request) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	result, err := rules(r).Execute(r, principal, r.PathValue("rule"), r.IP(), time.Now())
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return form.Done(r, back(r, false), "core.automations.executed", map[string]any{"count": result.Told})
}
