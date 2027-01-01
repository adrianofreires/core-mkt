package jobs

import (
	"context"
	"errors"
	"net/url"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/mail"

	"github.com/adrianofreires/core-mkt/internal/core/announcements"
	"github.com/adrianofreires/core-mkt/internal/core/automations"
	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/heard"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/push"
	"github.com/adrianofreires/core-mkt/internal/core/signings"
	"github.com/adrianofreires/core-mkt/mails"
	"github.com/adrianofreires/core-mkt/services"
)

// The names of the ticks of the worker.
const (
	NoticesTick = "core.notices"
	AgendaTick  = "core.agenda"
	MailsTick   = "core.notice_mails"
	FilesTick   = "core.files"
	CopiesTick  = "core.file_copies"
	HeardTick   = "core.contact_notices"
	NewsTick    = "core.announcements"
	PushTick    = "core.push"
	SignTick    = "core.signings"
	PayTick     = "core.pay_links"
	MoneyTick   = "core.gateways"
	TidyTick    = "core.contact_notices_tidy"
)

// Ticks are what the worker does without a job of the queue: it delivers the events that the changes left in
// core.outbox_events, and looks at the clock. Every worker runs them, and the database gives each piece of
// work to only one (EM-63).
func Ticks(registry *modules.Registry) []laravel.Tick {
	worker := func(host laravel.Host) bool { return host.IsWorker() }

	return []laravel.Tick{
		{Name: NoticesTick, Every: 2 * time.Second, When: worker, Run: func(ctx context.Context) error {
			return notices.Relay(ctx, db.From(ctx).Pool(), registry)
		}},
		{Name: AgendaTick, Every: 20 * time.Second, Immediately: true, When: worker, Run: func(ctx context.Context) error {
			pool, now := db.From(ctx).Pool(), time.Now()
			known := services.From(ctx).Modules // A chore may send the page of a record, so it has to know whether anybody may open it.

			return errors.Join(notices.Agenda(ctx, pool, known, now), automations.Run(ctx, pool, registry, now))
		}},
		{Name: MailsTick, Every: 20 * time.Second, When: worker, Run: func(ctx context.Context) error {
			pool, now := db.From(ctx).Pool(), time.Now()

			return errors.Join(notices.Mails(ctx, pool, registry, now, sendReminder), notices.Letters(ctx, pool, registry, now, sendLetter))
		}},
		{Name: HeardTick, Every: 20 * time.Second, When: worker, Run: func(ctx context.Context) error {
			return heardOf(ctx, registry).Work(ctx, time.Now(), sendToClient)
		}},
		{Name: NewsTick, Every: 20 * time.Second, When: worker, Run: func(ctx context.Context) error {
			store := &announcements.Store{DB: db.From(ctx).Pool(), Reg: registry, Door: services.From(ctx).Portal}

			return store.Work(ctx, time.Now(), announcements.Senders{Team: sendLetter, Client: sendToClient})
		}},
		{Name: TidyTick, Every: time.Hour, Immediately: true, When: worker, Run: func(ctx context.Context) error {
			return errors.Join(heardOf(ctx, registry).Tidy(ctx, time.Now()), browsers(ctx).Tidy(ctx, time.Now()), signingsOf(ctx, registry).Tidy(ctx, time.Now()))
		}},
		{Name: SignTick, Every: 20 * time.Second, When: worker, Run: func(ctx context.Context) error {
			return signingsOf(ctx, registry).Work(ctx, time.Now(), sendToSigner)
		}},
		{Name: PayTick, Every: 20 * time.Second, When: worker, Run: func(ctx context.Context) error {
			all := services.From(ctx)

			return (&paylinks.Store{DB: db.From(ctx).Pool(), Reg: registry, Door: all.Portal}).Work(ctx, time.Now(), sendToPayer)
		}},
		{Name: MoneyTick, Every: 5 * time.Second, When: worker, Run: func(ctx context.Context) error {
			return services.From(ctx).GatewayStore(db.From(ctx).Pool(), config.From(ctx).App.URL).Work(ctx, time.Now())
		}},
		{Name: PushTick, Every: 10 * time.Second, When: worker, Run: func(ctx context.Context) error {
			return browsers(ctx).Work(ctx, time.Now(), services.From(ctx).PushSender(db.From(ctx).Pool(), config.From(ctx).App.URL))
		}},
		{Name: FilesTick, Every: 2 * time.Second, When: worker, Run: func(ctx context.Context) error {
			return files.Work(ctx, db.From(ctx).Pool(), registry, services.From(ctx).Disk)
		}},
		{Name: CopiesTick, Every: time.Hour, Immediately: true, When: worker, Run: func(ctx context.Context) error {
			return files.CatchUp(ctx, db.From(ctx).Pool(), services.From(ctx).Disk)
		}},
	}
}

func browsers(ctx context.Context) *push.Store {
	return &push.Store{DB: db.From(ctx).Pool(), Keys: services.From(ctx).VaultKeys}
}

func heardOf(ctx context.Context, registry *modules.Registry) *heard.Store {
	return &heard.Store{DB: db.From(ctx).Pool(), Reg: registry, Door: services.From(ctx).Portal}
}

func signingsOf(ctx context.Context, registry *modules.Registry) *signings.Store {
	return &signings.Store{DB: db.From(ctx).Pool(), Reg: registry, Door: services.From(ctx).Portal}
}

// sendToSigner returns the error as it is, as [sendToClient].
func sendToSigner(ctx context.Context, letter signings.Letter) error {
	address, err := portal.Address(ctx, db.From(ctx).Pool(), letter.Tenant, config.From(ctx).App.URL)
	if err != nil {
		return err
	}

	return mail.To(mail.Address{Email: letter.Email}).Send(ctx, mails.ToSigner{Letter: letter, URL: address})
}

// sendToPayer returns the error as it is, as [sendToClient].
func sendToPayer(ctx context.Context, letter paylinks.Letter) error {
	address, err := portal.Address(ctx, db.From(ctx).Pool(), letter.Tenant, config.From(ctx).App.URL)
	if err != nil {
		return err
	}

	return mail.To(mail.Address{Email: letter.Email}).Send(ctx, mails.ToPayer{Letter: letter, URL: address})
}

// sendToClient returns the error as it is: the notice itself keeps when to try again.
func sendToClient(ctx context.Context, letter heard.Letter) error {
	address, err := portal.Address(ctx, db.From(ctx).Pool(), letter.Tenant, config.From(ctx).App.URL)
	if err != nil {
		return err
	}

	return mail.To(mail.Address{Email: letter.Email}).Send(ctx, mails.ToClient{Letter: letter, URL: address})
}

func sendReminder(ctx context.Context, reminder notices.Mail) error {
	return send(ctx, reminder.Email, mails.Reminder{Mail: reminder, URL: addressOf(config.From(ctx).App.URL, reminder.Domain)})
}

func sendLetter(ctx context.Context, letter notices.Letter) error {
	return send(ctx, letter.Email, mails.Work{Letter: letter, URL: addressOf(config.From(ctx).App.URL, letter.Domain)})
}

// addressOf is the address of an agency, with the scheme and the port of this installation.
func addressOf(app, domain string) string {
	address, err := url.Parse(app)
	if err != nil || address.Scheme == "" {
		address = &url.URL{Scheme: "https"}
	}
	if port := address.Port(); port != "" {
		domain += ":" + port
	}

	return address.Scheme + "://" + domain
}
