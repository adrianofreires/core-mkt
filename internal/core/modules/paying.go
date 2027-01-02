package modules

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/adrianofreires/core-mkt/internal/core/paylinks"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the records that a client reads and pays by a link (EM-148).

// readsClients is the permission for the e-mails of a client. Without it, a person writes the address.
const readsClients = "core.parties.read"

func (r *Resource) checkPaying() error {
	if r.Paying != nil && (r.Paying.Page == nil || r.ForClient == nil || r.Write == "") {
		return errors.New("Paying needs Page, Write, and ForClient")
	}
	if p := r.Paying; p != nil {
		with := p.Places != nil
		if (p.Paid != nil) != with || (p.Awaits != nil) != with || (p.Returned != nil) != with {
			return errors.New("Paying needs Places, Paid, Awaits, and Returned, or none")
		}
		if (p.Auto != nil) != (p.Turn != nil) {
			return errors.New("Paying needs Auto and Turn, or none")
		}
		if (p.Reminds != nil) != (p.Remind != nil) {
			return errors.New("Paying needs Reminds and Remind, or none")
		}
		if (p.Next != nil) != (p.Told != nil) || p.Next != nil && !with {
			return errors.New("Paying needs Next and Told, with Paid, or none")
		}
	}

	return nil
}

// Behind returns the same modules for a server with this door to the clients.
func (r *Registry) Behind(door portal.Door) *Registry {
	own := *r
	own.door = door
	if door.Exists() {
		return &own
	}

	return own.WithoutPortal()
}

// PayDesk is what the team does with the page of a record.
type PayDesk struct {
	// Asks says that there is something to pay, and Sends that the person may send the page. Mails is whether the server sends
	// e-mails, and Closed that it keeps its pages for clients closed.
	Asks   bool            `json:"asks"`
	Sends  bool            `json:"sends"`
	Stops  bool            `json:"stops"` // The person may turn off the links.
	Mails  bool            `json:"mails"`
	Copies bool            `json:"copies"`
	Closed bool            `json:"closed"`
	Email  string          `json:"email"`
	Locale string          `json:"locale"`
	Max    int             `json:"max"`
	Sent   []paylinks.Sent `json:"sent"`
	// Waits are payments that came by a service and did not fit, and Nameless says that the client cannot pay by it without their
	// number.
	Waits    []paylinks.Waiting `json:"waits"`
	Nameless bool               `json:"nameless"`
	// Payments came by a service, or are on their way, and Refunds says that the person may give them back.
	Payments []paylinks.Payment `json:"payments"`
	Refunds  bool               `json:"refunds"`
	Currency string             `json:"currency"`
	// Automatic is the payment that the client allowed, or nil (EM-154).
	Automatic *paylinks.Automatic `json:"automatic"`
	Due       string              `json:"due"`
}

func (r *request) payOf(kind, id string) paylinks.Of {
	return paylinks.Of{Tenant: r.tenant(), Key: r.entity(kind), ID: id}
}

// mayPay reads the page for who may send it, or answers sdk.ErrNotFound. A chore has no permission of its own, and only its module runs it.
func (r *request) mayPay(ctx context.Context, res *Resource, id string) (*sdk.PayPage, error) {
	if res == nil || res.Paying == nil || !r.Can(res.Write) && !(r.chore && r.module == res.Module) || r.who.Principal.IsPreview {
		return nil, sdk.ErrNotFound
	}

	return res.Paying.Page(ctx, r, id)
}

// PayDeskOf returns it for a record that the person sees.
func PayDeskOf(ctx context.Context, tx sdk.Tx, res *Resource, id string) (*PayDesk, error) {
	r := tx.(*request)
	if res.Paying == nil {
		return nil, nil
	}
	page, err := res.Paying.Page(ctx, r, id)
	if err != nil {
		return nil, err
	}
	door := r.reg.door
	desk := &PayDesk{Asks: page.Asks(), Closed: !door.Exists(), Mails: door.Mails, Copies: door.Mode == portal.Open, Max: paylinks.MaxMessage, Currency: page.Currency, Due: page.Due}
	desk.Stops = r.Can(res.Write) && !r.who.Principal.IsPreview
	desk.Refunds = r.reg.Charged(r.who.Principal) == res
	desk.Sends = desk.Asks && !desk.Closed && desk.Stops

	return desk, rls.AsSystem(ctx, r.tx, func() (err error) {
		if desk.Waits, err = paylinks.Waits(ctx, r.tx, r.payOf(res.Kind, id)); err != nil {
			return err
		}
		if desk.Payments, err = paylinks.Payments(ctx, r.tx, r.payOf(res.Kind, id)); err != nil {
			return err
		}
		if desk.Automatic, err = paylinks.AutomaticOf(ctx, r.tx, r.payOf(res.Kind, id), page); err != nil {
			return err
		}
		if desk.Automatic != nil && !r.Can(readsClients) {
			desk.Automatic.Email = ""
		}
		for i := range desk.Payments {
			one := &desk.Payments[i]
			of := r.reg.Gateway(one.Provider)
			if one.Name = one.Provider; of == nil {
				one.Gone = true

				continue
			}
			one.Name, one.Whole = of.Name, one.Coming || slices.Contains(of.Whole, sdk.PayWay(one.Way))
		}
		if desk.Sent, err = paylinks.All(ctx, r.tx, r.payOf(res.Kind, id)); err != nil || !desk.Sends {
			return err
		}
		services, document, err := paylinks.Services(ctx, r.tx, r.tenant(), r.entity(res.Kind), page.ClientID)
		if err != nil {
			return err
		}
		for _, one := range services {
			of := r.reg.Gateway(one)
			desk.Nameless = desk.Nameless || !document && of != nil && of.NeedsDocument && of.Charges(page.Currency)
		}
		desk.Email, desk.Locale, err = paylinks.Usual(ctx, r.tx, r.tenant(), r.entity(res.Kind), page.ClientID)
		if !r.Can(readsClients) {
			desk.Email = ""
		}

		return err
	})
}

// link is a link of a record that the person may send now.
func (r *request) link(ctx context.Context, res *Resource, id string) (l paylinks.Link, usual string, err error) {
	page, err := r.mayPay(ctx, res, id)
	if err != nil {
		return l, "", err
	}
	switch {
	case !r.reg.door.Exists():
		return l, "", &sdk.Refusal{Key: "core.pay.closed"}
	case !page.Asks():
		return l, "", &sdk.Refusal{Key: "core.pay.nothing"}
	}
	l = paylinks.Link{Of: r.payOf(res.Kind, id), Client: page.ClientID, Author: r.who.Principal.MembershipID}
	err = rls.AsSystem(ctx, r.tx, func() (err error) {
		usual, l.Locale, err = paylinks.Usual(ctx, r.tx, l.Tenant, l.Key, l.Client)
		l.Locale = r.reg.texts.Match(l.Locale)

		return err
	})

	return l, usual, err
}

func (r *request) send(ctx context.Context, l paylinks.Link, said string) error {
	return rls.AsSystem(ctx, r.tx, func() error { return paylinks.Send(ctx, r.tx, l, strings.TrimSpace(said)) })
}

func (r *request) SendPage(ctx context.Context, kind, id string) error {
	l, usual, err := r.link(ctx, r.reg.byKey(r.entity(kind)), id)
	if err != nil {
		return err
	}
	if !r.reg.door.Mails {
		return &sdk.Refusal{Key: "core.pay.no_mails"}
	}
	if usual == "" {
		return &sdk.Refusal{Key: "core.pay.no_email"}
	}
	var wrong string
	if l.Email, wrong = paylinks.Address(r.reg.door, usual); wrong != "" {
		return &sdk.Refusal{Key: wrong}
	}

	return r.send(ctx, l, "")
}

func (r *request) PageSent(ctx context.Context, kind, id string) (sent bool, err error) {
	err = rls.AsSystem(ctx, r.tx, func() error {
		sent, err = paylinks.EverSent(ctx, r.tx, r.payOf(kind, id))

		return err
	})

	return sent, err
}

func (r *request) RemindPage(ctx context.Context, kind, id string) (sdk.PaySilence, error) {
	if !r.chore {
		return "", sdk.ErrNotFound
	}

	return r.reminds(ctx, kind, id, true)
}

func (r *request) PageReminds(ctx context.Context, kind, id string) (sdk.PaySilence, error) {
	return r.reminds(ctx, kind, id, false)
}

func (r *request) reminds(ctx context.Context, kind, id string, send bool) (why sdk.PaySilence, err error) {
	res := r.reg.byKey(r.entity(kind))
	if res == nil || res.Paying == nil {
		return "", sdk.ErrNotFound
	}
	if !r.reg.door.Exists() || !r.reg.door.Mails {
		return sdk.PaySilentClosed, nil
	}
	page, err := res.Paying.Page(ctx, r, id)
	if err != nil {
		return "", err
	}
	err = rls.AsSystem(ctx, r.tx, func() error {
		of := r.payOf(kind, id)
		link, silent, err := paylinks.Reminds(ctx, r.tx, r.reg.door, of, page)
		if why = silent; err != nil || why != "" || !send {
			return err
		}

		return paylinks.Remind(ctx, r.tx, of, link, r.who.Principal.MembershipID)
	})

	return why, err
}

// inField is a refusal at the top of a form.
func inField(err error, field string) error {
	if refusal, ok := errors.AsType[*sdk.Refusal](err); ok {
		return &sdk.FieldError{Field: field, Key: refusal.Key, Values: refusal.Values}
	}

	return err
}

// SendPay sends the page of a record to an address, with what the person wrote.
func SendPay(ctx context.Context, tx sdk.Tx, res *Resource, id, email, said string) (string, error) {
	r := tx.(*request)
	l, _, err := r.link(ctx, res, id)
	if err != nil {
		return "", inField(err, "pay")
	}
	if !r.reg.door.Mails {
		return "", &sdk.FieldError{Field: "pay", Key: "core.pay.no_mails"}
	}
	var wrong string
	if l.Email, wrong = paylinks.Address(r.reg.door, email); wrong != "" {
		return "", &sdk.FieldError{Field: "email", Key: wrong}
	}

	return l.Email, inField(r.send(ctx, l, said), "pay")
}

// CopyPay returns the end of a new address of the page, once.
func CopyPay(ctx context.Context, tx sdk.Tx, res *Resource, id string) (path string, err error) {
	r := tx.(*request)
	l, _, err := r.link(ctx, res, id)
	if err != nil {
		return "", inField(err, "pay")
	}
	if r.reg.door.Mode != portal.Open {
		return "", &sdk.FieldError{Field: "pay", Key: "core.pay.only_tests"}
	}
	err = rls.AsSystem(ctx, r.tx, func() error {
		path, err = paylinks.Copy(ctx, r.tx, l)

		return err
	})

	return path, err
}

// StopPay ends every link of a record.
func StopPay(ctx context.Context, tx sdk.Tx, res *Resource, id string) error {
	r := tx.(*request)
	if _, err := r.mayPay(ctx, res, id); err != nil {
		return err
	}

	return rls.AsSystem(ctx, r.tx, func() error {
		_, err := paylinks.Stop(ctx, r.tx, r.payOf(res.Kind, id))

		return err
	})
}

// StopAutomatic turns off the automatic payment that a client allowed (EM-154). Only they turn it on again.
func StopAutomatic(ctx context.Context, tx sdk.Tx, res *Resource, id string) error {
	r := tx.(*request)
	page, err := r.mayPay(ctx, res, id)
	if err != nil {
		return err
	}
	var a *paylinks.Agreement
	if err := rls.AsSystem(ctx, r.tx, func() error {
		if a, err = paylinks.AgreementOf(ctx, r.tx, r.tenant(), r.entity(res.Kind), page); err != nil || a == nil {
			return err
		}

		return paylinks.EndAgreement(ctx, r.tx, a.Tenant, a.ID, "team")
	}); err != nil || a == nil {
		return err
	}

	return res.Paying.Told(ctx, tx, id, sdk.PayAutoOff)
}

// PayLocale is the language in which the client of a page reads it.
func PayLocale(ctx context.Context, tx sdk.Tx, res *Resource, client string) (locale string, err error) {
	r := tx.(*request)
	err = rls.AsSystem(ctx, r.tx, func() error {
		_, locale, err = paylinks.Usual(ctx, r.tx, r.tenant(), res.ListKey(), client)

		return err
	})

	return r.reg.texts.Match(locale), err
}

// outside runs fn for who has a link, in their language. The module may be off by now, and then there is nothing.
func (r *Registry) outside(ctx context.Context, tx *sql.Tx, l paylinks.Link, fn func(run *request, res *Resource) error) error {
	res := r.byKey(l.Key)
	if res == nil || res.Paying == nil {
		return sdk.ErrNotFound
	}

	return r.asAgency(ctx, tx, l.Tenant, l.Author, l.Locale, "", res, func(run *request) error { return fn(run, res) })
}

// PayPage is that of [paylinks.Reader].
func (r *Registry) PayPage(ctx context.Context, tx *sql.Tx, l paylinks.Link) (page *sdk.PayPage, amount, due string, err error) {
	err = r.outside(ctx, tx, l, func(run *request, res *Resource) error {
		if page, err = res.Paying.Page(ctx, run, l.ID); err != nil {
			return err
		}
		if page.ClientID != l.Client { // It is of another client now, and this one learns nothing about it.
			return sdk.ErrNotFound
		}
		amount = run.Amount(page.Pay, page.Currency)
		due, err = run.Date(page.Due)

		return err
	})

	return page, amount, due, err
}

// PayFile is that of [paylinks.Reader].
func (r *Registry) PayFile(ctx context.Context, tx *sql.Tx, l paylinks.Link) (name string, document *sdk.Document, day string, err error) {
	if _, _, _, err := r.PayPage(ctx, tx, l); err != nil {
		return "", nil, "", err
	}
	err = r.outside(ctx, tx, l, func(run *request, res *Resource) error {
		if day, err = run.Today(ctx); err != nil {
			return err
		}
		if day, err = run.Date(day); err != nil {
			return err
		}
		name, document, err = res.ForClient(ctx, run, l.ID)

		return err
	})

	return name, document, day, err
}
