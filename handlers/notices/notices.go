// Package notices has the bell, what each person chose to receive, and their reminders (EM-63).
package notices

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/adrianofreires/core-mkt/handlers/form"
	"github.com/adrianofreires/core-mkt/handlers/page"
	"github.com/adrianofreires/core-mkt/handlers/push"
	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/middleware"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

const (
	Path            = "/app/notices"
	PreferencesPath = Path + "/preferences"
	RemindersPath   = mails.RemindersPath
)

// with runs a handler for the person who asks, and answers 404 for what is not theirs.
func with(r *web.Request, fn func(modules.Who) (*web.Response, error)) *web.Response {
	principal, err := auth.MustPrincipalFromContext(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	response, err := fn(modules.Who{Principal: principal, Locale: middleware.CurrentLocale(r.Context()), IP: r.IP()})
	if errors.Is(err, sdk.ErrNotFound) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return response
}

func list(r *web.Request, who modules.Who) (inertia.Props, error) {
	after := r.URL.Query().Get("after")
	if !sdk.IsID(after) {
		after = ""
	}
	unread := r.URL.Query().Get("unread") == "1"
	now := time.Now().UTC()
	found, more, err := notices.List(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, who, unread, after)

	return inertia.Props{"notices": found, "more": more, "onlyUnread": unread, "later": after != "", "until": now.Format(time.RFC3339Nano)}, err
}

// Index lists every notice.
func Index(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		props, err := list(r, who)
		if err != nil {
			return nil, err
		}

		return page.Render(r, "Notices", "core.notices.title", props), nil
	})
}

// Latest answers the panel of the bell.
func Latest(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		props, err := list(r, who)
		if err != nil {
			return nil, err
		}
		if props["unread"], err = notices.Unread(r.Context(), db.From(r).Pool(), who.Principal); err != nil {
			return nil, err
		}
		props["offer"], err = push.Offers(r, who.Principal)

		return web.JSON(props), err
	})
}

// Open goes to the record of a notice, and marks it as read. A record that the person does not see any more
// leaves them in the list.
func Open(r *web.Request) *web.Response {
	return on(r, func(who modules.Who, id string) (*web.Response, error) {
		path, err := notices.Open(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, who, id)
		if path == "" {
			path = Path
		}

		return web.Redirect(path), err
	})
}

// Mark marks a notice as read, or as not read.
func Mark(r *web.Request) *web.Response {
	return on(r, func(who modules.Who, id string) (*web.Response, error) {
		var fields struct {
			Read bool `json:"read"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}

		return web.Back(), notices.Mark(r.Context(), db.From(r).Pool(), who.Principal, id, fields.Read)
	})
}

// MarkAll marks as read what the person had on the screen or before it.
func MarkAll(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var fields struct {
			Until string `json:"until"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		until, err := time.Parse(time.RFC3339Nano, fields.Until)
		if err != nil {
			return nil, sdk.ErrNotFound
		}

		return web.Back(), notices.MarkAll(r.Context(), db.From(r).Pool(), who.Principal, until)
	})
}

// Later brings a reminder back another time.
func Later(r *web.Request) *web.Response {
	return on(r, func(who modules.Who, id string) (*web.Response, error) {
		var fields struct {
			Until string `json:"until"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		day, clock, err := notices.Later(r.Context(), db.From(r).Pool(), who.Principal, id, fields.Until)
		if err != nil {
			return nil, err
		}

		return back(r, "core.notices.later_done", map[string]any{"when": moment(r, day, clock)}), nil
	})
}

// Mute silences the record of a notice.
func Mute(r *web.Request) *web.Response {
	return on(r, func(who modules.Who, id string) (*web.Response, error) {
		if err := notices.MuteOf(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, who, id); err != nil {
			return nil, err
		}

		return back(r, "core.notices.muted", nil), nil
	})
}

// SetMute silences a record from its page, or not any more.
func SetMute(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var fields struct {
			Key   string `json:"key"`
			ID    string `json:"id"`
			Muted bool   `json:"muted"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if !sdk.IsID(fields.ID) {
			return nil, sdk.ErrNotFound
		}
		if err := notices.Mute(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, who, fields.Key, fields.ID, fields.Muted); err != nil {
			return nil, err
		}
		if fields.Muted {
			return back(r, "core.notices.muted", nil), nil
		}

		return back(r, "core.notices.unmuted", nil), nil
	})
}

// Preferences shows what the person chose to receive.
func Preferences(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		chosen, err := notices.ReadPreferences(r.Context(), db.From(r).Pool(), who.Principal)
		if err != nil {
			return nil, err
		}

		browsers, err := push.Of(r, who.Principal)
		if err != nil {
			return nil, err
		}

		return page.Render(r, "NoticePreferences", "core.notices.preferences", inertia.Props{"push": browsers, "chosen": chosen, "hours": notices.Hours, "days": notices.Days, "mailAvailable": mails.Configured(config.From(r))}), nil
	})
}

// SavePreferences keeps them.
func SavePreferences(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var chosen notices.Preferences
		if err := r.BindInto(&chosen); err != nil {
			return nil, err
		}

		return web.Back(), notices.SavePreferences(r.Context(), db.From(r).Pool(), who.Principal, chosen)
	})
}

// TurnOff stops one kind of notice, from a notice of it.
func TurnOff(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var fields struct {
			Kind string `json:"kind"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		if err := notices.TurnOff(r.Context(), db.From(r).Pool(), who.Principal, fields.Kind); err != nil {
			return nil, err
		}

		return back(r, "core.notices.turned_off", nil), nil
	})
}

// Reminders lists what the person asked to remember and has not come yet.
func Reminders(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		found, err := notices.Reminders(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, who, "", "")
		if err != nil {
			return nil, err
		}

		return page.Render(r, "Reminders", "core.reminders.title", inertia.Props{"reminders": found}), nil
	})
}

// People lists who else may receive a reminder about a record.
func People(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		key, id := r.URL.Query().Get("key"), r.URL.Query().Get("id")
		if !sdk.IsID(id) {
			return nil, sdk.ErrNotFound
		}
		people, err := notices.Watchers(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, who, key, id)
		people = slices.DeleteFunc(people, func(one notices.Watcher) bool { return one.ID == who.Principal.MembershipID })

		return web.JSON(map[string]any{"people": people}), err
	})
}

// Remind keeps a reminder.
func Remind(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		var fields struct {
			Key    *string `json:"key"` // The framework turns an empty text into null.
			ID     *string `json:"id"`
			Text   *string `json:"text"`
			Day    *string `json:"day"`
			Before *int    `json:"before"`
			Clock  *string `json:"clock"`
			To     *string `json:"to"`
			ByMail bool    `json:"by_mail"`
		}
		if err := r.BindInto(&fields); err != nil {
			return nil, err
		}
		asked := notices.NewReminder{
			Key: text(fields.Key), Record: text(fields.ID), Text: text(fields.Text), Day: text(fields.Day), Before: fields.Before,
			Clock: text(fields.Clock), To: text(fields.To), ByMail: fields.ByMail,
		}
		if asked.Record == "" {
			asked.Key = ""
		}
		if asked.Record != "" && !sdk.IsID(asked.Record) || asked.To != "" && !sdk.IsID(asked.To) {
			return nil, sdk.ErrNotFound
		}
		day, invalid, err := notices.Remind(r.Context(), db.From(r).Pool(), services.From(r.Context()).Modules, who, asked)
		if err != nil {
			return nil, err
		}
		if len(invalid) > 0 {
			var messages validation.Errors
			for _, one := range invalid {
				message, err := form.Text(r, one.Key, one.Values)
				if err != nil {
					return nil, err
				}
				messages.Add(one.Field, message)
			}

			return web.InvalidErrors(messages), nil
		}

		return back(r, "core.reminders.created", map[string]any{"when": moment(r, day, asked.Clock)}), nil
	})
}

// Forget deletes a reminder.
func Forget(r *web.Request) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		id := r.PathValue("reminder")
		if !sdk.IsID(id) {
			return nil, sdk.ErrNotFound
		}
		if err := notices.ForgetReminder(r.Context(), db.From(r).Pool(), who.Principal, id); err != nil {
			return nil, err
		}

		return back(r, "core.reminders.deleted", nil), nil
	})
}

func on(r *web.Request, fn func(modules.Who, string) (*web.Response, error)) *web.Response {
	return with(r, func(who modules.Who) (*web.Response, error) {
		id := r.PathValue("notice")
		if !sdk.IsID(id) {
			return nil, sdk.ErrNotFound
		}

		return fn(who, id)
	})
}

func back(r *web.Request, key string, values map[string]any) *web.Response {
	message, err := form.Text(r, key, values)
	if err != nil {
		return web.Fail(err)
	}

	return web.Back().With("status", message)
}

// moment writes a day and an hour as people of this language do.
func moment(r *web.Request, day, clock string) string {
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	written, err := form.Text(r, "core.format.date", map[string]any{"year": date.Format("2006"), "month": date.Format("01"), "day": date.Format("02")})
	if err != nil {
		return day
	}
	written, err = form.Text(r, "core.format.moment", map[string]any{"date": written, "time": clock})
	if err != nil {
		return day
	}

	return written
}

// text reads what someone wrote, without what PostgreSQL does not store.
func text(value *string) string {
	if value == nil {
		return ""
	}

	return strings.ReplaceAll(strings.ToValidUTF8(*value, ""), "\x00", "")
}
