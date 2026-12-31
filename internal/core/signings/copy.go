package signings

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/paper"
	"github.com/adrianofreires/core-mkt/internal/core/papers"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// This file has the copy that everyone receives: the file that they signed, byte by byte, with a page at the end that says who
// did it and how the system knows (EM-111). It never says more than that: the system belongs to one of the two sides.

// copyOf returns the last copy of a version, or nil. tx is of the system.
func copyOf(ctx context.Context, tx *sql.Tx, tenant, signing string) (file []byte, sum string, err error) {
	err = tx.QueryRowContext(ctx, `SELECT file, sha256 FROM core.signed_copies WHERE tenant_id = $1 AND signing_id = $2 ORDER BY id DESC LIMIT 1`, tenant, signing).Scan(&file, &sum)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}

	return file, sum, err
}

// keepCopy draws the copy of a version that everyone signed, and leaves it to who signed by a link. tx is of the system.
func (s *Store) keepCopy(ctx context.Context, tx sdk.Tx, of papers.Of, now *papers.Signing, d *sending) error {
	raw, _ := modules.Core(tx)
	signed, err := of.File(ctx, raw, now.Version)
	if err != nil {
		return err
	}
	sheet, err := s.sheet(ctx, tx, of, now, d)
	if err != nil {
		return err
	}
	file, err := paper.Append(signed, sheet)
	if err != nil {
		return fmt.Errorf("signings: put the signatures at the end: %w", err)
	}
	id, sum := sdk.NewID(), sha256.Sum256(file)
	if _, err := raw.ExecContext(ctx, `INSERT INTO core.signed_copies (id, tenant_id, signing_id, file, sha256) VALUES ($1, $2, $3, $4, $5)`,
		id, of.Tenant, now.ID, file, hex.EncodeToString(sum[:])); err != nil {
		return err
	}
	to := []string{}
	for _, one := range d.people {
		to = append(to, one.id)
	}
	for i := range now.People { // Some signed by a link of an earlier sending.
		if by := now.Standing(i).Recipient; by != "" && !slices.Contains(to, by) && d.to(i) == nil {
			to = append(to, by)
		}
	}
	for _, one := range to {
		if err := queue(ctx, raw, of.Tenant, one, mailCopy, "", id, ""); err != nil {
			return err
		}
	}

	return nil
}

// sheet draws the page with the signatures, on the letterhead that the document has.
func (s *Store) sheet(ctx context.Context, tx sdk.Tx, of papers.Of, now *papers.Signing, d *sending) ([]byte, error) {
	raw, _ := modules.Core(tx)
	kept, err := of.Page(ctx, raw, now.Version)
	if err != nil {
		return nil, err
	}
	page := &modules.PaperPage{}
	if err := json.Unmarshal(kept, page); err != nil {
		return nil, err
	}
	authors := []string{d.author}
	for i := range now.People {
		authors = append(authors, now.Standing(i).Author)
	}
	names, err := notices.NamesOf(ctx, raw, of.Tenant, slices.DeleteFunc(authors, func(id string) bool { return id == "" }))
	if err != nil {
		return nil, err
	}
	var failed error
	text := func(key string, values map[string]any) string {
		said, err := modules.InLanguage(tx, page.Locale, key, values)
		failed = errors.Join(failed, err)

		return said
	}
	moment := func(at time.Time) string {
		day, err := s.day(page.Locale, at.Format(time.DateOnly))
		failed = errors.Join(failed, err)

		return text("core.sign.moment", map[string]any{"date": day, "time": at.Format("15:04:05"), "zone": "UTC" + at.Format("-07:00")})
	}
	at, err := clock(ctx, raw, of.Tenant)
	if err != nil {
		return nil, err
	}
	made, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return nil, err
	}
	out := &strings.Builder{}
	say := func(tag string, lines ...string) {
		fmt.Fprintf(out, "<%s>%s</%[1]s>", tag, strings.Join(lines, "<br>"))
	}
	fact := func(key, value string) string {
		return "<strong>" + html.EscapeString(text(key, nil)) + ":</strong> " + html.EscapeString(value)
	}
	title := text("core.sign.sheet", nil)
	say("h2", html.EscapeString(title))
	say("p", fact("core.sign.sheet_document", strings.Join([]string{page.Title, page.Code, text("core.signing.version", map[string]any{"number": now.Version})}, ", ")),
		fact("core.sign.sheet_sum", now.Sum),
		fact("core.sign.sheet_sent", text("core.sign.sheet_sent_by", map[string]any{"agency": page.Agency, "name": names[d.author], "at": moment(d.at.In(made.Location()))})))
	phrases := []string{}
	for i, one := range now.People {
		event := now.Standing(i)
		lines := []string{"<strong>" + html.EscapeString(one.Name) + "</strong>" + html.EscapeString(about(one, func(key string) string { return text(key, nil) }))}
		if proof := event.Proof; proof != nil {
			when, err := time.Parse(time.RFC3339, proof.At)
			if err != nil {
				return nil, err
			}
			if proof.Document != "" {
				lines = append(lines, fact(cmp.Or(page.Signers.Document, "core.companies.person_document"), proof.Document))
			}
			how := "core.sign.how_link"
			switch {
			case event.Place == papers.BySystem:
				how = "core.sign.how_system"
			case proof.Portal && proof.Code:
				how = "core.sign.how_portal_code"
			case proof.Portal:
				how = "core.sign.how_portal"
			case proof.Code:
				how = "core.sign.how_code"
			case proof.Copied:
				how = "core.sign.how_copied"
			}
			lines = append(lines, fact("core.sign.email", proof.Email), fact("core.sign.sheet_when", moment(when)), fact("core.sign.network", proof.IP), fact("core.sign.browser", proof.Browser), fact("core.sign.sheet_how", text(how, nil)))
			if !slices.Contains(phrases, proof.Phrase) {
				phrases = append(phrases, proof.Phrase)
			}
		} else {
			day, err := s.day(page.Locale, event.On)
			if err != nil {
				return nil, err
			}
			lines = append(lines, fact("core.sign.sheet_on", day), fact("core.sign.sheet_where", text(tx.SignPlace(event.Place), nil)), fact("core.sign.sheet_how", text("core.sign.how_told", map[string]any{"name": names[event.Author]})))
		}
		say("p", slices.DeleteFunc(lines, func(line string) bool { return strings.HasSuffix(line, ":</strong> ") })...)
	}
	for _, phrase := range phrases {
		say("p", fact("core.sign.sheet_phrase", "“"+phrase+"”"))
	}
	say("p", "<em>"+html.EscapeString(text("core.sign.sheet_note", map[string]any{"agency": page.Agency}))+"</em>")
	if failed != nil {
		return nil, failed
	}
	letter, err := modules.LetterOf(ctx, tx, page)
	if err != nil {
		return nil, err
	}
	letter.Body, letter.Fields, letter.Numbers, letter.Justified, letter.State, letter.Page = out.String(), map[string]paper.Filled{}, "none", false, "", title

	return paper.DrawText(*letter)
}

// about says for whom a person signs, and as what.
func about(one papers.Person, text func(key string) string) string {
	lines := slices.DeleteFunc([]string{one.Job, one.For}, func(line string) bool { return line == "" })
	if one.Side == papers.Witness {
		lines = append(lines, text("core.paper.witness"))
	}
	if len(lines) == 0 {
		return ""
	}

	return ", " + strings.Join(lines, ", ")
}

// SignedCopy returns the copy of a version for the team, or sdk.ErrNotFound when it has none.
func (s *Store) SignedCopy(ctx context.Context, tx sdk.Tx, res *modules.Resource, id string, number int) (code string, file []byte, err error) {
	raw, _ := modules.Core(tx)
	// It asks whether the person may read the document.
	if code, _, err = modules.SignedPaper(ctx, tx, res, id, number); err != nil {
		return "", nil, err
	}
	all, err := ofRecord(tx, res, id).Signings(ctx, raw)
	if err != nil {
		return "", nil, err
	}
	at := slices.IndexFunc(all, func(one papers.Signing) bool { return one.Version == number })
	if at < 0 || !all[at].Complete() {
		return "", nil, sdk.ErrNotFound
	}
	err = rls.AsSystem(ctx, raw, func() error {
		file, _, err = copyOf(ctx, raw, ofRecord(tx, res, id).Tenant, all[at].ID)

		return err
	})
	if err == nil && file == nil {
		err = sdk.ErrNotFound
	}

	return code, file, err
}
