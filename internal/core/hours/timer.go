package hours

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/timesheet"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Running is the timer of a person, as every page shows it.
type Running struct {
	// Key and ID are empty while the person has not said what it is about.
	Key string `json:"key"`
	ID  string `json:"id"`
	// Title is empty when the person does not see the record any more.
	Title string `json:"title"`
	Path  string `json:"path"`
	// For is for how many seconds it runs, by the clock of the server.
	For int64 `json:"for"`
	// Since is the instant when it began.
	Since string `json:"since"`
}

// Now returns the timer of the person, or nil.
func (s *Store) Now(ctx context.Context, who modules.Who) (running *Running, err error) {
	if len(s.Reg.Timed(who.Principal)) == 0 {
		return nil, nil
	}
	err = s.open(ctx, who, true, func(ctx context.Context, d *desk) error {
		var timer *timesheet.Timer
		if err := d.system(ctx, func() (err error) {
			timer, err = timesheet.TimerOf(ctx, d.tx, d.tenant(), d.me(), false)

			return err
		}); err != nil || timer == nil {
			return err
		}
		since, err := time.Parse(time.RFC3339, timer.Since)
		if err != nil {
			return err
		}
		running = &Running{Key: timer.Key, ID: timer.Record, Since: timer.Since, For: max(0, int64(time.Since(since).Seconds()))}
		if timer.Key == "" {
			return nil
		}
		record, res, err := d.one(ctx, timer.Key, timer.Record)
		if errors.Is(err, sdk.ErrNotFound) {
			return nil
		}
		running.Title, running.Path = record.Title, pathOf(res, record.ID)

		return err
	})

	return running, err
}

// Answer says how much of a timer was work. Without Given, all of it, which only a timer that nobody can have
// forgotten accepts.
type Answer struct {
	Given   bool
	Minutes int64
	// Key and Record say where the time of a timer without a record goes, and Note what the person did.
	Key, Record, Note string
}

// Clocked is what a timer left.
type Clocked struct {
	// Entry is nil when less than a minute passed, or the person threw the time away.
	Entry *timesheet.Entry
	Title string
	// Since is when a timer without a record began, after the person threw its time away.
	Since string
}

// ErrLong is the refusal of a timer that has to be answered first.
var ErrLong = &Refused{Field: "timer", Key: "core.hours.timer_long"}

// Stop saves the time of the timer, or returns nil when none was running.
func (s *Store) Stop(ctx context.Context, who modules.Who, answer Answer) (left *Clocked, err error) {
	err = s.open(ctx, who, false, func(ctx context.Context, d *desk) (err error) {
		if left, err = d.finish(ctx, answer); err != nil || left == nil {
			return err
		}

		return d.tell(ctx, nil, d.me())
	})

	return left, err
}

// Begin starts a timer without a record, for the person to say later what it is about. One that runs goes on.
func (s *Store) Begin(ctx context.Context, who modules.Who) error {
	if !Tracks(s.Reg, who.Principal) {
		return sdk.ErrNotFound
	}

	return s.open(ctx, who, false, func(ctx context.Context, d *desk) error {
		if err := d.system(ctx, func() error {
			running, err := timesheet.TimerOf(ctx, d.tx, d.tenant(), d.me(), true)
			if err != nil || running != nil {
				return err
			}

			return timesheet.Start(ctx, d.tx, d.tenant(), d.me(), "", "")
		}); err != nil {
			return err
		}

		return d.tell(ctx, nil, d.me())
	})
}

// Assign says what the timer without a record is about, and returns the name of the record. One that has a record
// keeps it.
func (s *Store) Assign(ctx context.Context, who modules.Who, key, id string) (title string, err error) {
	err = s.open(ctx, who, false, func(ctx context.Context, d *desk) error {
		record, res, _, err := d.works(ctx, key, id, d.me())
		if err != nil {
			return err
		}
		title = record.Title
		if err := d.system(ctx, func() error {
			running, err := timesheet.TimerOf(ctx, d.tx, d.tenant(), d.me(), true)
			if err != nil {
				return err
			}
			if running == nil || running.Key != "" {
				return &Refused{Field: "record", Key: "core.hours.timer_changed"}
			}

			return timesheet.Assign(ctx, d.tx, d.tenant(), d.me(), key, id)
		}); err != nil {
			return err
		}

		return d.tell(ctx, res, d.me())
	})

	return title, err
}

// resumable is for how long somebody may take back that they threw a timer away.
const resumable = 7 * 24 * time.Hour

// Resume brings back a timer without a record that the person has just thrown away. They could log the same time by
// hand, so the moment may come from the browser.
func (s *Store) Resume(ctx context.Context, who modules.Who, since time.Time) error {
	if passed := time.Since(since); passed < 0 || passed > resumable || !Tracks(s.Reg, who.Principal) {
		return sdk.ErrNotFound
	}

	return s.open(ctx, who, false, func(ctx context.Context, d *desk) error {
		if err := d.system(ctx, func() error { return timesheet.Resume(ctx, d.tx, d.tenant(), d.me(), since) }); err != nil {
			return err
		}

		return d.tell(ctx, nil, d.me())
	})
}

// Start starts the timer on a record. The one that was running saves its time first, and comes back as left.
func (s *Store) Start(ctx context.Context, who modules.Who, key, id string, answer Answer) (title string, left *Clocked, err error) {
	err = s.open(ctx, who, false, func(ctx context.Context, d *desk) error {
		record, res, err := d.one(ctx, key, id)
		if err == nil && !record.Can {
			err = sdk.ErrNotFound
		}
		if err != nil {
			return err
		}
		title = record.Title
		var running *timesheet.Timer
		if err := d.system(ctx, func() (err error) {
			running, err = timesheet.TimerOf(ctx, d.tx, d.tenant(), d.me(), true)

			return err
		}); err != nil || running != nil && running.Key == key && running.Record == id {
			return err
		}
		if left, err = d.finish(ctx, answer); err != nil {
			return err
		}
		if err := d.system(ctx, func() error { return timesheet.Start(ctx, d.tx, d.tenant(), d.me(), key, id) }); err != nil {
			return err
		}

		return d.tell(ctx, res, d.me())
	})

	return title, left, err
}

func (d *desk) finish(ctx context.Context, answer Answer) (*Clocked, error) {
	var timer *timesheet.Timer
	if err := d.system(ctx, func() (err error) {
		timer, err = timesheet.TimerOf(ctx, d.tx, d.tenant(), d.me(), true)

		return err
	}); err != nil || timer == nil {
		return nil, err
	}
	if timer.Key == "" {
		if answer.Given && answer.Minutes < 1 || !answer.Given && timer.Minutes < 1 {
			return &Clocked{Since: timer.Since}, d.system(ctx, func() error { return timesheet.Clear(ctx, d.tx, d.tenant(), d.me()) })
		}
		if _, _, _, err := d.works(ctx, answer.Key, answer.Record, d.me()); err != nil {
			return nil, err
		}
		if timer.Note = strings.Join(strings.Fields(answer.Note), " "); utf8.RuneCountInString(timer.Note) > timesheet.MaxNote {
			return nil, &Refused{"note", "core.hours.note_long", map[string]any{"max": timesheet.MaxNote}}
		}
		timer.Key, timer.Record = answer.Key, answer.Record
	}
	minutes := timer.Minutes
	if answer.Given {
		minutes = min(max(0, answer.Minutes), timer.Minutes)
	} else if timer.Minutes >= timesheet.Long {
		return nil, ErrLong
	}
	left := &Clocked{}
	record, res, err := d.anyway(ctx, timer.Key, timer.Record)
	if errors.Is(err, sdk.ErrNotFound) { // Its module left the application.
		return left, d.system(ctx, func() error { return timesheet.Clear(ctx, d.tx, d.tenant(), d.me()) })
	}
	if err != nil {
		return nil, err
	}
	if seen, _, err := d.one(ctx, timer.Key, timer.Record); err == nil {
		left.Title = seen.Title
	} else if !errors.Is(err, sdk.ErrNotFound) {
		return nil, err
	}
	err = d.system(ctx, func() (err error) {
		left.Entry, err = timesheet.Finish(ctx, d.tx, d.tenant(), d.user(), d.me(), timer, minutes, res.Place(record))

		return err
	})
	if day, ok := errors.AsType[*timesheet.FullDayError](err); ok {
		return nil, &Refused{"timer", "core.hours.full_day", full(day).Values}
	}
	if err != nil {
		return nil, err
	}

	return left, d.tell(ctx, res)
}

// Tracks reports that the person has something to spend hours on.
func Tracks(reg *modules.Registry, p *auth.Principal) bool { return len(reg.Timed(p)) > 0 }
