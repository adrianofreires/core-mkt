package contracts

import (
	"context"
	"strings"

	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	maxSigners = 20
	maxNote    = 1000
)

// signature is what somebody of the agency said about one that happened somewhere else. Nobody changes it: Why is there when
// somebody said later that it was a mistake.
type signature struct {
	id, term, on, place string
	// signing is the version of the Core, or zero for what somebody only told.
	signing int
	names   []string
	why     string
}

// signaturesOf returns those of a contract and of its addenda, the newest first.
func signaturesOf(ctx context.Context, tx sdk.Tx, contractID string) ([]signature, error) {
	rows, err := tx.Query(ctx, `
		SELECT s.id::text, COALESCE(s.term_id::text, ''), s.signed_on::text, s.place, s.signing, ARRAY_TO_STRING(s.names, E'\n'), COALESCE(v.why, '')
		FROM mod_contracts.signatures s LEFT JOIN mod_contracts.signatures v ON v.voids = s.id
		WHERE s.contract_id = $1 AND s.voids IS NULL ORDER BY s.id DESC`, contractID)

	return sdk.Collect(rows, err, func(row sdk.Scanner, s *signature) error {
		var names string
		err := row.Scan(&s.id, &s.term, &s.on, &s.place, &s.signing, &names, &s.why)
		s.names = strings.Split(names, "\n")

		return err
	})
}

// signForm asks what somebody knows about a signature somewhere else. The names start with those of who signs the text.
func signForm(ctx context.Context, tx sdk.Tx, of, id string, revision sdk.Field, about ...sdk.Notice) (*sdk.AskForm, error) {
	today, err := tx.Today(ctx)
	if err != nil {
		return nil, err
	}
	who, err := tx.Signers(ctx, of, id)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, one := range who {
		if one.Name == "" {
			continue
		}
		name := one.Name
		if one.For != "" {
			if name, err = tx.Text("contracts.sign.for", map[string]any{"name": one.Name, "side": one.For}); err != nil {
				return nil, err
			}
		}
		names = append(names, name)
	}

	return &sdk.AskForm{
		About: append([]sdk.Notice{{Key: "contracts.sign.about"}}, about...),
		Fields: []sdk.Field{
			revision,
			{Name: "signed_on", Kind: sdk.FieldDate, Label: "contracts.sign.on", Required: true, Value: []string{today}, Half: true},
			{Name: "place", Kind: sdk.FieldSelect, Label: "contracts.sign.place", Required: true, Options: tx.SignPlaces(), Value: []string{"paper"}, Half: true},
			{Name: "names", Kind: sdk.FieldTextArea, Label: "contracts.sign.who", Hint: "contracts.sign.who_help", Required: true, Max: maxNote, Value: []string{strings.Join(names, "\n")}},
		},
	}, nil
}

// sign keeps a signature of a contract, or of its addendum termID.
func sign(ctx context.Context, tx sdk.Tx, contractID, termID string, sent sdk.Values) error {
	today, err := tx.Today(ctx)
	if err != nil {
		return err
	}
	on, names := sent.Get("signed_on"), []string{}
	if on > today {
		return &sdk.FieldError{Field: "signed_on", Key: "contracts.errors.not_yet"}
	}
	for _, name := range strings.Split(sent.Get("names"), "\n") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 || len(names) > maxSigners {
		return &sdk.FieldError{Field: "names", Key: "contracts.errors.signers", Values: map[string]any{"count": maxSigners}}
	}

	return keepSignature(ctx, tx, contractID, termID, on, sent.Get("place"), names, 0)
}

// keepSignature writes down that everyone signed. signing is the version of the Core that says who and when, or zero.
func keepSignature(ctx context.Context, tx sdk.Tx, contractID, termID, on, place string, names []string, signing int) error {
	who := tx.Person()
	_, err := tx.Exec(ctx, `
		INSERT INTO mod_contracts.signatures (id, tenant_id, contract_id, term_id, signed_on, place, names, author_id, signing) VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9)`,
		sdk.NewID(), who.TenantID, contractID, termID, on, place, names, who.MembershipID, signing)

	return err
}

func voidForm(revision sdk.Field, about string) *sdk.AskForm {
	return &sdk.AskForm{About: []sdk.Notice{{Key: about}}, Fields: []sdk.Field{
		revision, {Name: "why", Kind: sdk.FieldTextArea, Label: "contracts.void.why", Hint: "contracts.void.why_help", Required: true, Max: maxNote, Value: []string{""}},
	}}
}

// void says that the signature of a contract, or of its addendum termID, was a mistake. Both rows stay.
func void(ctx context.Context, tx sdk.Tx, contractID, termID, why string) error {
	who := tx.Person()
	done, err := tx.Exec(ctx, `
		INSERT INTO mod_contracts.signatures (id, tenant_id, contract_id, term_id, voids, why, author_id)
		SELECT $1, $2, s.contract_id, s.term_id, s.id, $5, $6 FROM mod_contracts.signatures s
		WHERE s.contract_id = $3 AND s.term_id IS NOT DISTINCT FROM NULLIF($4, '')::uuid AND s.voids IS NULL
			AND NOT EXISTS (SELECT 1 FROM mod_contracts.signatures v WHERE v.voids = s.id)`,
		sdk.NewID(), who.TenantID, contractID, termID, why, who.MembershipID)
	if err == nil && done == 0 {
		return sdk.ErrNotFound
	}

	return err
}
