// Package staff has the people of the agency as records (EM-83): the list of the team, and what the agency knows about
// each person. Their access is in the package auth.
//
// The policies show the profiles and the photos to nobody. Every function here says who may read or write, and checks
// it before it does so as the system.
package staff

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/picture"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// Path is the list of the team, and PhotosPath serves the photos.
	Path       = "/app/team"
	PhotosPath = "/app/photos"

	MaxJobTitle  = 80
	MaxPhone     = 40
	MaxLinks     = 8
	MaxSignature = 1000
	// LongestNote is how many characters a note may have.
	LongestNote = 5000
)

// Profile is what the agency knows about someone of its team. The name and the e-mail are of the person's account.
type Profile struct {
	JobTitle string `json:"jobTitle"`
	Phone    string `json:"phone"`
	// Links are addresses such as https://example.com/ana.
	Links     []string `json:"links"`
	Signature string   `json:"signature"`
	// Photo is the address of the image, or empty.
	Photo string `json:"photo"`
}

// Params is a change to a profile.
type Params struct {
	JobTitle, Phone, Signature string
	Links                      []string
	// Photo is the file of a new image, or nil. RemovePhoto leaves the person without one.
	Photo       []byte
	RemovePhoto bool
}

// Store reads and writes what is about the team.
type Store struct{ db *sql.DB }

// NewStore returns a store.
func NewStore(db *sql.DB) *Store { return &Store{db} }

// Profiles returns the profiles of these people, by membership. Whoever has none yet has an empty one. tx is of the
// system, and the caller checks that the person may see them.
func Profiles(ctx context.Context, tx *sql.Tx, tenant string, ids ...string) (map[string]Profile, error) {
	type line struct {
		id, checksum string
		links        string
		Profile
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT m.id::text, COALESCE(p.job_title, ''), COALESCE(p.phone, ''), COALESCE(ARRAY_TO_STRING(p.links, ' '), ''), COALESCE(p.signature, ''),
			COALESCE(f.checksum, '')
		FROM core.memberships m
		LEFT JOIN core.member_profiles p ON p.tenant_id = m.tenant_id AND p.membership_id = m.id
		LEFT JOIN core.member_photos f ON f.tenant_id = m.tenant_id AND f.membership_id = m.id
		WHERE m.tenant_id = $1 AND m.id = ANY($2::uuid[])`, tenant, ids)
	lines, err := sdk.Collect(rows, err, func(row sdk.Scanner, l *line) error {
		return row.Scan(&l.id, &l.JobTitle, &l.Phone, &l.links, &l.Signature, &l.checksum)
	})
	found := map[string]Profile{}
	for _, l := range lines {
		l.Links, l.Photo = append([]string{}, strings.Fields(l.links)...), photoPath(l.id, l.checksum)
		found[l.id] = l.Profile
	}

	return found, err
}

func photoPath(id, checksum string) string {
	if checksum == "" {
		return ""
	}

	return PhotosPath + "/" + id + "/" + checksum
}

func (params Params) clean() (Params, error) {
	refuse := func(field, key string, longest int) error {
		return &sdk.FieldError{Field: field, Key: key, Values: map[string]any{"max": longest}}
	}
	params.JobTitle, params.Phone = strings.TrimSpace(params.JobTitle), strings.TrimSpace(params.Phone)
	params.Signature = strings.TrimSpace(strings.ReplaceAll(params.Signature, "\r\n", "\n"))
	links := []string{}
	for _, link := range params.Links {
		if link = clients.CleanWebsite(link); link != "" && !slices.Contains(links, link) {
			links = append(links, link)
		}
	}
	params.Links = links
	switch {
	case utf8.RuneCountInString(params.JobTitle) > MaxJobTitle:
		return params, refuse("jobTitle", "core.form.too_long", MaxJobTitle)
	case utf8.RuneCountInString(params.Phone) > MaxPhone:
		return params, refuse("phone", "core.form.too_long", MaxPhone)
	case utf8.RuneCountInString(params.Signature) > MaxSignature:
		return params, refuse("signature", "core.form.too_long", MaxSignature)
	case len(links) > MaxLinks:
		return params, refuse("links", "core.member.too_many_links", MaxLinks)
	case slices.ContainsFunc(links, func(link string) bool { return !clients.IsWebsite(link) }):
		return params, refuse("links", "core.member.link_invalid", MaxLinks)
	}

	return params, nil
}

// Save changes the profile of someone. tx is of the system, and the caller checks that p may do it: the person
// themselves, or whoever reaches them. It returns a [sdk.FieldError], or [picture.ErrInvalid]. The audit trail gets only
// the names of what changed.
func Save(ctx context.Context, tx *sql.Tx, p *auth.Principal, member string, params Params, ip string) error {
	params, err := params.clean()
	if err != nil {
		return err
	}
	known, err := Profiles(ctx, tx, p.TenantID, member)
	if err != nil {
		return err
	}
	before := known[member]
	changed := []string{}
	for _, one := range []struct {
		name string
		is   bool
	}{
		{"job_title", params.JobTitle != before.JobTitle}, {"phone", params.Phone != before.Phone},
		{"links", !slices.Equal(params.Links, before.Links)}, {"signature", params.Signature != before.Signature},
	} {
		if one.is {
			changed = append(changed, one.name)
		}
	}
	if len(changed) > 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.member_profiles (tenant_id, membership_id, job_title, phone, links, signature, updated_by) VALUES ($1, $2, $3, $4, $5::text[], $6, $7)
			ON CONFLICT (tenant_id, membership_id) DO UPDATE SET job_title = $3, phone = $4, links = $5::text[], signature = $6, updated_by = $7, updated_at = NOW()`,
			p.TenantID, member, params.JobTitle, params.Phone, params.Links, params.Signature, p.UserID); err != nil {
			return err
		}
	}
	switch {
	case params.Photo != nil:
		drawn, checksum, err := picture.DrawFace(bytes.NewReader(params.Photo))
		if err != nil {
			return err
		}
		changed = append(changed, "photo")
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.member_photos (tenant_id, membership_id, image, checksum, updated_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, membership_id) DO UPDATE SET image = $3, checksum = $4, updated_by = $5, updated_at = NOW()`,
			p.TenantID, member, drawn, checksum, p.UserID); err != nil {
			return err
		}
	case params.RemovePhoto && before.Photo != "":
		changed = append(changed, "photo")
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.member_photos WHERE tenant_id = $1 AND membership_id = $2`, p.TenantID, member); err != nil {
			return err
		}
	}
	if len(changed) == 0 {
		return nil
	}

	return auth.AuditChange(ctx, tx, p, "core.team.profile_changed", "membership", member, ip, map[string]any{"fields": changed})
}

// Reach checks that p may change the profile of someone: their own, or that of whoever they manage. tx is of the system.
func Reach(ctx context.Context, tx *sql.Tx, p *auth.Principal, member string) error {
	if member == p.MembershipID {
		return nil
	}
	_, err := auth.ReachMember(ctx, tx, p, member)

	return err
}

// Own returns the profile of p.
func (s *Store) Own(ctx context.Context, p *auth.Principal) (profile Profile, err error) {
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		found, err := Profiles(ctx, tx, p.TenantID, p.MembershipID)
		profile = found[p.MembershipID]

		return err
	})

	return profile, err
}

// Of returns the profile of someone, for whoever manages the team. The caller has found the person with
// [auth.SessionStore.TeamMember].
func (s *Store) Of(ctx context.Context, p *auth.Principal, member string) (profile Profile, err error) {
	if !p.CanManageTeam() {
		return profile, auth.ErrNotFound
	}
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		found, err := Profiles(ctx, tx, p.TenantID, member)
		profile = found[member]

		return err
	})

	return profile, err
}

// Faces are the photos of the team, which every colleague sees beside a name (EM-119).
type Faces struct {
	// Own is the address of the photo of the person, or empty.
	Own string `json:"own"`
	// Team has the others and it, by name: most of what the screens show about a person is only the name. A name that two
	// people of the agency or of its clients have is not here, because nobody could say whose photo it is.
	Team map[string]string `json:"team"`
}

// Faces returns those that p may see.
func (s *Store) Faces(ctx context.Context, p *auth.Principal) (Faces, error) {
	faces := Faces{Team: map[string]string{}}
	if p.ActorType != sdk.ActorAgencyMember {
		return faces, nil
	}
	type face struct {
		id, name, checksum string
		shared             bool
	}
	err := rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			WITH names AS (
				SELECT u.full_name FROM core.memberships m JOIN core.users u ON u.id = m.user_id
				WHERE m.tenant_id = $1 GROUP BY u.full_name HAVING COUNT(DISTINCT u.id) > 1)
			SELECT m.id::text, u.full_name, f.checksum, u.full_name IN (SELECT n.full_name FROM names n)
			FROM core.member_photos f
			JOIN core.memberships m ON m.tenant_id = f.tenant_id AND m.id = f.membership_id
			JOIN core.users u ON u.id = m.user_id
			WHERE f.tenant_id = $1 AND m.actor_type = 'agency_member' AND m.status = 'active' AND m.deleted_at IS NULL`, p.TenantID)
		all, err := sdk.Collect(rows, err, func(row sdk.Scanner, f *face) error { return row.Scan(&f.id, &f.name, &f.checksum, &f.shared) })
		for _, f := range all {
			if f.id == p.MembershipID {
				faces.Own = photoPath(f.id, f.checksum)
			}
			if !f.shared {
				faces.Team[f.name] = photoPath(f.id, f.checksum)
			}
		}

		return err
	})

	return faces, err
}

// Photo returns an image as a PNG, to anyone of the team who has its address (EM-119). A contact of a client never gets one.
func (s *Store) Photo(ctx context.Context, p *auth.Principal, member, checksum string) (drawn []byte, err error) {
	if !sdk.IsID(member) || p.ActorType != sdk.ActorAgencyMember {
		return nil, auth.ErrNotFound
	}
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `
			SELECT image FROM core.member_photos WHERE tenant_id = $1 AND membership_id = $2 AND checksum = $3`, p.TenantID, member, checksum).Scan(&drawn)
	})
	if errors.Is(err, sql.ErrNoRows) {
		err = auth.ErrNotFound
	}

	return drawn, err
}

// Note is what a person wrote about a colleague for themselves. The policies show it to nobody else, not even to an owner.
type Note struct {
	ID   string    `json:"id"`
	Body string    `json:"body"`
	At   time.Time `json:"at"`
}

func (s *Store) asMember(ctx context.Context, p *auth.Principal, readOnly bool, fn rls.TxFunc) error {
	if !p.CanManageTeam() {
		return auth.ErrNotFound
	}

	return rls.WithTenantTx(sdk.WithTenantContext(ctx, p.ToTenantContext()), s.db, &sql.TxOptions{ReadOnly: readOnly}, fn)
}

// Notes returns the notes of p about someone, the newest first. The caller has found the person.
func (s *Store) Notes(ctx context.Context, p *auth.Principal, about string) (all []Note, err error) {
	err = s.asMember(ctx, p, true, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id::text, body, created_at FROM core.member_notes WHERE tenant_id = $1 AND about_id = $2 AND membership_id = $3
			ORDER BY id DESC`, p.TenantID, about, p.MembershipID)
		all, err = sdk.Collect(rows, err, func(row sdk.Scanner, n *Note) error { return row.Scan(&n.ID, &n.Body, &n.At) })

		return err
	})

	return all, err
}

// AddNote keeps a note of p about someone whom the caller has found. The audit trail does not get it, because it is
// private.
func (s *Store) AddNote(ctx context.Context, p *auth.Principal, about, body string) error {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	switch {
	case body == "":
		return &sdk.FieldError{Field: "body", Key: "core.form.required"}
	case utf8.RuneCountInString(body) > LongestNote:
		return &sdk.FieldError{Field: "body", Key: "core.form.too_long", Values: map[string]any{"max": LongestNote}}
	}

	return s.asMember(ctx, p, false, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO core.member_notes (id, tenant_id, about_id, membership_id, body) VALUES ($1, $2, $3, $4, $5)`,
			sdk.NewID(), p.TenantID, about, p.MembershipID, body)

		return err
	})
}

// DeleteNote takes away a note of p. It returns auth.ErrNotFound for one of someone else.
func (s *Store) DeleteNote(ctx context.Context, p *auth.Principal, about, id string) error {
	return s.asMember(ctx, p, false, func(ctx context.Context, tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
			DELETE FROM core.member_notes WHERE tenant_id = $1 AND about_id::text = $2 AND id::text = $3 AND membership_id = $4`,
			p.TenantID, about, id, p.MembershipID)
		if err != nil {
			return err
		}
		if gone, err := result.RowsAffected(); err != nil || gone == 0 {
			return errors.Join(err, auth.ErrNotFound)
		}

		return nil
	})
}
