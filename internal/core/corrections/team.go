package corrections

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/portal"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has what the team does with a request.

// Review is a request that waits, for whoever may edit the client.
type Review struct {
	ID   string    `json:"id"`
	By   string    `json:"by"`
	At   time.Time `json:"at"`
	Note string    `json:"note"`
	// Fields are those that the client asked to change. One without Wanted already is as they want.
	Fields []Field `json:"fields"`
}

// Of returns what waits about a client, or nil, and who confirmed the data. The caller has checked that the person sees the
// client.
func Of(ctx context.Context, tx sdk.Tx, reg *modules.Registry, client string) (*Review, *Checked, error) {
	raw, who := modules.Core(tx)
	s, err := open(ctx, raw, reg, who, client)
	if err != nil {
		return nil, nil, err
	}
	checked, err := s.checked(ctx)
	if err != nil || !who.Principal.CanEditClients() {
		return nil, checked, err
	}
	one, err := s.request(ctx, false)
	if err != nil || one == nil || one.answered != nil {
		return nil, checked, err
	}
	fields, err := s.about(ctx, one)

	return &Review{one.id, one.by, one.at, one.note, fields}, checked, err
}

// about are the fields of a request.
func (s *sheet) about(ctx context.Context, one *request) ([]Field, error) {
	names := s.asked(one.wants)
	fields, err := s.fields(ctx, one.wants)

	return slices.DeleteFunc(fields, func(field Field) bool { return !slices.Contains(names, field.Name) }), err
}

// What somebody decided about a field.
const (
	PickNew = "new"
	PickOld = "old"
)

// Decision is the answer of the team: one of the two for each field, and why something stays, which the client reads.
type Decision struct {
	Pick map[string]string
	Why  map[string]string
}

// Decide changes the client as the person decided, in their name, and tells whoever asked. It returns what is wrong with the
// form instead, if anything. The caller checks CanEditClients.
func Decide(ctx context.Context, tx sdk.Tx, reg *modules.Registry, client, id string, decision Decision) ([]modules.Invalid, error) {
	raw, who := modules.Core(tx)
	p := who.Principal
	// The whole client, as the person sees it: this answers that there is none for whoever does not.
	before, err := clients.Get(ctx, raw, p, client)
	if errors.Is(err, auth.ErrNotFound) {
		return nil, sdk.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s, err := open(ctx, raw, reg, who, client)
	if err != nil {
		return nil, err
	}
	s.client = before
	one, err := s.request(ctx, true)
	if err != nil {
		return nil, err
	}
	if one == nil || one.id != id || one.answered != nil {
		return nil, ErrDone
	}
	fields, err := s.about(ctx, one)
	if err != nil {
		return nil, err
	}

	wrong, took, kept, changes := problems{}, []string{}, []Kept{}, []string{}
	for _, field := range fields {
		switch pick := decision.Pick[field.Name]; {
		case field.Wanted == nil: // Somebody has already changed it.
			took = append(took, field.Name)
		case pick == PickNew:
			took, changes = append(took, field.Name), append(changes, field.Name)
		case pick == PickOld:
			why := clean(decision.Why[field.Name])
			wrong.refuse(utf8.RuneCountInString(why) > maxWhy, field.Name, "core.form.too_long", map[string]any{"max": maxWhy})
			kept = append(kept, Kept{field.Name, why})
		default:
			wrong.refuse(true, field.Name, "core.company.choose", nil)
		}
	}
	if len(wrong) > 0 {
		return wrong, nil
	}
	taken := func(name string) bool { return slices.Contains(changes, name) }
	next := one.wants.on(before.Params, taken)
	also, err := s.check(ctx, &next)
	if err != nil {
		return nil, err
	}
	for _, problem := range also {
		wrong.refuse(true, groupOf(problem.Field), problem.Key, problem.Values)
	}
	target := sdk.Target{Operation: sdk.Edit, ID: client}
	inputs, err := modules.CustomForm(ctx, tx, s.res, target)
	if err != nil {
		return nil, err
	}
	values, also := modules.CheckForm(slices.DeleteFunc(inputs, func(field sdk.Field) bool { return !taken(field.Name) }), one.wants.Custom)
	if wrong = append(wrong, also...); len(wrong) > 0 {
		return wrong, nil
	}
	if err := clients.Update(ctx, raw, p, client, next, who.IP); err != nil {
		if refused, ok := errors.AsType[*sdk.FieldError](err); ok {
			return []modules.Invalid{{Field: groupOf(refused.Field), Key: refused.Key, Values: refused.Values}}, nil
		}

		return nil, err
	}
	if err := modules.SaveCustom(ctx, tx, s.res, target, client, values); err != nil {
		return nil, err
	}

	return nil, s.close(ctx, one, took, kept)
}

// close keeps the answer, without what the client had asked for.
func (s *sheet) close(ctx context.Context, one *request, took []string, kept []Kept) error {
	said, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	p := s.who.Principal
	if err := s.system(ctx, func() error {
		if _, err := s.tx.ExecContext(ctx, `
			UPDATE core.client_corrections SET answered_at = NOW(), answered_by = $3, took = $4::text[], kept = $5, wants = '{}', note = '' WHERE tenant_id = $1 AND party_id = $2`,
			p.TenantID, s.client.ID, p.MembershipID, took, string(said)); err != nil {
			return err
		}
		if err := auth.Audit(ctx, s.tx, p.TenantID, p.UserID, "core.company.answered", "party", s.client.ID, s.who.IP); err != nil {
			return err
		}

		return live.Tell(ctx, s.tx, p.TenantID, modules.CoreID)
	}); err != nil || one.contact == "" { // Without anybody, Tell would tell everyone.
		return err
	}

	return portal.Tell(ctx, s.tx, p.TenantID, portal.Heard{
		Client: s.client.ID, Kind: portal.Talk, Event: portal.EventChecked, Key: Key, Record: s.client.ID, To: []string{one.contact}, Area: auth.AreaCompany,
	})
}
