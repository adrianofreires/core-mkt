package reviews

import (
	"context"
	"slices"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/guest"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Outward is what the page of a record says to the team about its client. Whoever works on the record reads the answers and
// the conversation, also when they do not see the client: only what is of the client themselves is empty then.
type Outward struct {
	// Name and ID are of the client, for who sees them.
	Name string `json:"name"`
	ID   string `json:"id,omitempty"`
	// Sends, Withdraws, and Registers are what the person may do now, and Speaks lets them answer the comments.
	Sends     bool `json:"sends"`
	Withdraws bool `json:"withdraws"`
	Registers bool `json:"registers"`
	Speaks    bool `json:"speaks"`
	// Approvers are who may receive it. They come with Sends, and with Chosen and NeedsAll of the last time.
	Approvers []portal.Approver `json:"approvers,omitempty"`
	Chosen    []string          `json:"chosen,omitempty"`
	NeedsAll  bool              `json:"needsAll,omitzero"`
	Today     string            `json:"today,omitempty"`
	// Names says that the client reads who of the team writes.
	Names    bool   `json:"names"`
	Sendings []Sent `json:"sendings"`
	// Missing are who may still answer about the version that is with the client now.
	Missing []Missing `json:"missing"`
	Notes   []Note    `json:"notes"`
	// Path is the address in the portal, for who may see it as the client does.
	Path string `json:"path,omitempty"`
	Max  int    `json:"max"`
}

// Missing is a contact who has not answered.
type Missing struct {
	Named
	// Link says that they answer by a link, which the person may copy.
	Link bool `json:"link"`
	// Sees says that they have an account in the portal, as whom somebody may look at it.
	Sees bool `json:"sees"`
}

// Sent is a version that went to the client.
type Sent struct {
	Version  int        `json:"version"`
	By       string     `json:"by"`
	At       string     `json:"at"`
	To       []string   `json:"to"`
	NeedsAll bool       `json:"needsAll"`
	Due      string     `json:"due,omitempty"`
	Message  string     `json:"message,omitempty"`
	State    string     `json:"state"`
	BackBy   string     `json:"backBy,omitempty"`
	BackAt   string     `json:"backAt,omitempty"`
	Answers  []Received `json:"answers"`
}

// Received is an answer, for the team.
type Received struct {
	Name string `json:"name"`
	At   string `json:"at"`
	Kind string `json:"kind"`
	Via  string `json:"via"`
	// By is who of the team wrote it down.
	By          string   `json:"by,omitempty"`
	Reasons     []string `json:"reasons"`
	Message     string   `json:"message,omitempty"`
	Fingerprint string   `json:"fingerprint"`
}

func (s *Store) outward(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, h *history, of sdk.Reviewing) (*Outward, error) {
	open := false
	var err error
	if res.Review.Client != nil && of.Client != "" {
		if open, err = tx.InPortal(ctx, res.Review.Client.Area); err != nil {
			return nil, err
		}
	}
	if !open && len(h.sendings) == 0 {
		return nil, nil
	}
	raw, _, who := modules.Inside(tx)
	p, now := who.Principal, h.standing(of)
	page := &Outward{Sendings: []Sent{}, Missing: []Missing{}, Notes: []Note{}, Max: maxText}
	if page.Name, err = portal.NameOf(ctx, raw, p, of.Client); err != nil {
		return nil, err
	}
	if page.Name != "" {
		page.ID = of.Client
	}
	rules, err := portal.RulesOf(ctx, raw, p.TenantID)
	if err != nil {
		return nil, err
	}
	page.Names = rules.Names
	out := h.out()
	acts := res.Review.Client != nil && page.Name != "" && tx.Can(res.Review.Client.Permission)
	page.Speaks = acts
	page.Sends = acts && open && !of.Closed && now.State == sdk.ReviewApproved
	page.Registers = acts && now.State == sdk.ReviewWithClient
	page.Withdraws = page.Registers && len(out.answers) == 0
	if open && page.Name != "" && now.ShownTo != "" && p.CanPreviewPortal() {
		page.Path = "/portal/" + res.Review.Client.Path + "/" + id
	}
	if page.Sends {
		if page.Today, err = tx.Today(ctx); err != nil {
			return nil, err
		}
	}
	err = rls.AsSystem(ctx, raw, func() error {
		approvers := []portal.Approver{}
		if page.Sends || page.Registers {
			if approvers, err = s.Door.Approvers(ctx, raw, p.TenantID, of.Client, res.Review.Client.Area); err != nil {
				return err
			}
		}
		if page.Sends {
			page.Approvers = approvers
		}
		if now.State == sdk.ReviewWithClient {
			for _, left := range out.missing() {
				at := slices.IndexFunc(approvers, func(a portal.Approver) bool { return a.ID == left.ID })
				page.Missing = append(page.Missing, Missing{left, open && at >= 0 && approvers[at].Way == portal.ByLink, open && at >= 0 && approvers[at].Way == portal.ByPortal})
			}
		}
		people := []string{}
		for _, one := range h.sendings {
			people = append(people, one.author, one.backBy)
			for _, a := range one.answers {
				people = append(people, a.by)
			}
		}
		names, err := notices.NamesOf(ctx, raw, p.TenantID, people)
		if err != nil {
			return err
		}
		for _, one := range h.sendings {
			sent := Sent{
				Version: h.version(one.version).number, By: names[one.author], At: one.at.UTC().Format(time.RFC3339), To: []string{}, NeedsAll: one.needsAll, Due: one.due,
				Message: one.message, State: one.state(), BackBy: names[one.backBy], Answers: []Received{},
			}
			page.Chosen, page.NeedsAll = nil, one.needsAll
			for _, to := range one.to {
				sent.To, page.Chosen = append(sent.To, to.Name), append(page.Chosen, to.ID)
			}
			if !one.back.IsZero() {
				sent.BackAt = one.back.UTC().Format(time.RFC3339)
			}
			for _, a := range one.answers {
				sent.Answers = append(sent.Answers, Received{a.name, a.at.UTC().Format(time.RFC3339), a.kind, a.via, names[a.by], a.reasons, a.message, a.sum})
			}
			page.Sendings = append(page.Sendings, sent)
		}
		page.Notes, err = readNotes(ctx, raw, p.TenantID, of.Client, res.ListKey(), id)

		return err
	})

	return page, err
}

// Link makes a link for a contact who may still answer and has no account in the portal. Its token is nowhere else: another
// link is another one, and both work.
func (s *Store) Link(ctx context.Context, tx sdk.Tx, res *modules.Resource, id, contact string) (token string, err error) {
	of, _, err := speaks(ctx, tx, res, id)
	if err != nil {
		return "", err
	}
	if open, err := tx.InPortal(ctx, res.Review.Client.Area); err != nil || !open {
		return "", firstOf(err, sdk.ErrNotFound)
	}
	raw, _, who := modules.Inside(tx)
	err = rls.AsSystem(ctx, raw, func() error {
		h, err := read(ctx, raw, who.Principal.TenantID, res.ListKey(), id)
		if err != nil {
			return err
		}
		if h.standing(of).State != sdk.ReviewWithClient || !h.out().waitsFor(contact) {
			return movedOn
		}
		all, err := s.Door.Approvers(ctx, raw, who.Principal.TenantID, of.Client, res.Review.Client.Area)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(all, func(a portal.Approver) bool { return a.ID == contact && a.Way == portal.ByLink })
		if at < 0 {
			return sdk.ErrNotFound
		}
		token, err = guest.IssueForContact(ctx, raw, who.Principal, guest.ContactLink{
			Client: of.Client, Contact: contact, Email: all[at].Email, Module: res.Module, Kind: res.Kind, Record: id, IP: who.IP,
		})

		return err
	})

	return token, err
}

func firstOf(err, other error) error {
	if err != nil {
		return err
	}

	return other
}
