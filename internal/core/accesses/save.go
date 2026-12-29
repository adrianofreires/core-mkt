package accesses

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/custom"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/sdk"
)

// The longest texts of an access, in characters.
const (
	maxName     = 120
	maxURL      = 500
	maxText     = 255
	maxFactor   = 300
	maxPassword = 1000
	maxNote     = 5000
)

// Params is what the form of an access has.
type Params struct {
	Name         string
	Kind         string
	Way          string
	URL          string
	Host         string
	Port         string
	Username     string
	Holder       string
	SecondFactor string
	OnlySome     bool
	// People are memberships.
	People []string
	// Secrets are the new ones, by their slots. An empty one keeps what is there, and Erase takes it away.
	Secrets map[string]string
	Erase   []string
}

// clean takes the spaces away, except from the password, and what does not go with the way.
func (params Params) clean() Params {
	for _, text := range []*string{&params.Name, &params.URL, &params.Host, &params.Port, &params.Username, &params.Holder, &params.SecondFactor} {
		*text = strings.TrimSpace(*text)
	}
	params.URL = clients.CleanWebsite(params.URL)
	if params.Way == Invitation {
		params.Host, params.Port, params.Username, params.SecondFactor, params.Secrets = "", "", "", "", nil
	} else {
		params.Holder = ""
	}
	if !params.OnlySome {
		params.People = nil
	}

	return params
}

// address reports whether a page may link to a text. One with a user would show a password to everyone.
func address(text string) bool {
	at, err := url.Parse(text)

	return err == nil && (at.Scheme == "http" || at.Scheme == "https") && at.Hostname() != "" && at.User == nil && !strings.ContainsAny(text, " \t\n<>\"")
}

// Check returns everything that is wrong with a form. id is empty for a new access.
func (s *Store) Check(ctx context.Context, client, id string, params Params) ([]modules.Invalid, error) {
	params = params.clean()
	var kept []string
	waits := false // Nobody needs a password to change the name of what the client still has to send.
	if id != "" {
		access, err := s.Find(ctx, client, id)
		if err != nil {
			return nil, err
		}
		kept, waits = access.Kept, access.State != Kept
	}
	invalid := problems{}
	refuse, long := invalid.refuse, invalid.long
	refuse(params.Name == "", "name", "core.form.required", nil)
	long("name", params.Name, maxName)
	refuse(!slices.Contains(Kinds, params.Kind), "kind", "core.form.choose", nil)
	refuse(params.Way != Password && params.Way != Invitation, "way", "core.form.choose", nil)
	long("url", params.URL, maxURL)
	refuse(params.URL != "" && !address(params.URL), "url", "core.access.url_invalid", nil)
	long("host", params.Host, maxText)
	refuse(strings.ContainsFunc(params.Host, unicode.IsSpace), "host", "core.access.host_invalid", nil)
	port, err := strconv.Atoi(params.Port)
	refuse(params.Port != "" && (err != nil || port < 1 || port > 65535), "port", "core.access.port_invalid", nil)
	long("username", params.Username, maxText)
	long("holder", params.Holder, maxText)
	long("secondFactor", params.SecondFactor, maxFactor)
	if params.Way == Password {
		refuse(params.Secrets[SlotPassword] == "" && !waits && !slices.Contains(kept, SlotPassword), "secrets.password", "core.form.required", nil)
		long("secrets.password", params.Secrets[SlotPassword], maxPassword)
		long("secrets.note", params.Secrets[SlotNote], maxNote)
		fields, err := s.SecretFields(ctx)
		if err != nil {
			return nil, err
		}
		for _, field := range fields {
			name, value := "secrets."+field.ID, params.Secrets[field.ID]
			stays := slices.Contains(kept, field.ID) && !slices.Contains(params.Erase, field.ID)
			// As with the other fields, a required one never stops what already exists without it.
			refuse(field.Required && value == "" && !stays && (id == "" || slices.Contains(kept, field.ID)), name, "core.form.required", nil)
			if field.Long {
				long(name, value, maxNote)
			} else {
				long(name, value, maxText)
			}
		}
	}
	people, err := s.audience(ctx, params)
	refuse(params.OnlySome && len(people) == 0, "people", "core.access.nobody", nil)

	return invalid, err
}

// problems are what is wrong with a form, one for each field.
type problems []modules.Invalid

func (all *problems) refuse(when bool, field, key string, values map[string]any) {
	if when && !slices.ContainsFunc(*all, func(one modules.Invalid) bool { return one.Field == field }) {
		*all = append(*all, modules.Invalid{Field: field, Key: key, Values: values})
	}
}

func (all *problems) long(field, text string, most int) {
	// The database keeps no text with a zero byte, and would answer with an error of its own.
	all.refuse(strings.ContainsRune(text, 0), field, "core.form.characters", nil)
	all.refuse(utf8.RuneCountInString(text) > most, field, "core.form.too_long", map[string]any{"max": most})
}

// audience are the chosen people who may see an access. Whoever saves it stays among them, or it would vanish before
// their eyes. An owner is never on the list, and always sees it.
func (s *Store) audience(ctx context.Context, params Params) ([]string, error) {
	if !params.OnlySome {
		return []string{}, nil
	}
	viewers, err := s.Viewers(ctx)
	people := []string{}
	for _, viewer := range viewers {
		if slices.Contains(params.People, viewer.ID) || viewer.ID == s.p().MembershipID {
			people = append(people, viewer.ID)
		}
	}

	return people, err
}

// Save creates an access, without an ID, or changes one, and returns its ID. The caller has checked the form with
// [Store.Check] in the same transaction, and CanKeepAccesses.
func (s *Store) Save(ctx context.Context, client, id string, params Params) (string, error) {
	params = params.clean()
	tenant := s.p().TenantID
	// A field does not become secret, or stop being it, between the form and the values.
	if err := custom.Lock(ctx, s.raw, tenant, custom.SecretKey); err != nil {
		return "", err
	}
	people, err := s.audience(ctx, params)
	if err != nil {
		return "", err
	}
	slots, err := s.slots(ctx)
	if err != nil {
		return "", err
	}
	erase := slices.DeleteFunc(slots[1:len(slots):len(slots)], func(slot string) bool { return !slices.Contains(params.Erase, slot) })
	before, deeds := &Access{}, []Deed{Stored}
	if id == "" {
		if _, _, err := s.inSight(ctx, client); err != nil {
			return "", err
		}
		id = sdk.NewID()
	} else {
		if before, err = s.lock(ctx, client, id, "FOR UPDATE"); err != nil {
			return "", err
		}
		deeds = []Deed{}
		if params.Secrets[SlotPassword] != "" {
			deeds = append(deeds, PasswordChanged)
		}
		had := []string{}
		for _, viewer := range before.People {
			had = append(had, viewer.ID)
		}
		slices.Sort(had)
		if before.OnlySome != params.OnlySome || !slices.Equal(had, slices.Sorted(slices.Values(people))) {
			deeds = append(deeds, AudienceChanged)
		}
		if len(deeds) == 0 {
			deeds = append(deeds, Changed)
		}
	}
	// Whatever waited for the client is there now, if this brings it.
	brings := params.Way == Invitation || params.Secrets[SlotPassword] != ""
	state := Kept
	if before.ID != "" && !brings {
		state = before.State
	}
	if err := s.asSystem(ctx, func() error {
		if _, err := s.raw.ExecContext(ctx, `
			INSERT INTO core.client_accesses (id, tenant_id, party_id, name, kind, way, url, host, port, username, holder, second_factor, only_some, password_since, created_by, updated_by, state)
			VALUES ($1, $2, $3, $4, $5, $6::text, $7, $8, NULLIF($9, '')::int, $10, $11, $12, $13,
				CASE WHEN $6::text = 'password' AND $16::text = 'kept' THEN CLOCK_TIMESTAMP() END, $14, $14, $16::text)
			ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, kind = EXCLUDED.kind, way = EXCLUDED.way, url = EXCLUDED.url, host = EXCLUDED.host, port = EXCLUDED.port,
				username = EXCLUDED.username, holder = EXCLUDED.holder, second_factor = EXCLUDED.second_factor, only_some = EXCLUDED.only_some, state = EXCLUDED.state,
				password_since = CASE WHEN $15 OR EXCLUDED.password_since IS NULL OR client_accesses.password_since IS NULL THEN EXCLUDED.password_since ELSE client_accesses.password_since END,
				updated_at = NOW(), updated_by = EXCLUDED.updated_by`,
			id, tenant, client, params.Name, params.Kind, params.Way, params.URL, params.Host, params.Port, params.Username, params.Holder, params.SecondFactor,
			params.OnlySome, s.p().UserID, params.Secrets[SlotPassword] != "", state); err != nil {
			return err
		}
		if brings {
			if _, err := s.raw.ExecContext(ctx, `DELETE FROM core.client_access_asks WHERE tenant_id = $1 AND access_id = $2`, tenant, id); err != nil {
				return err
			}
		}
		if _, err := s.raw.ExecContext(ctx, `DELETE FROM core.client_access_people WHERE tenant_id = $1 AND access_id = $2 AND membership_id <> ALL($3::uuid[])`, tenant, id, people); err != nil {
			return err
		}
		if _, err := s.raw.ExecContext(ctx, `
			INSERT INTO core.client_access_people (tenant_id, access_id, membership_id) SELECT $1, $2, UNNEST($3::uuid[]) ON CONFLICT DO NOTHING`, tenant, id, people); err != nil {
			return err
		}
		// Nothing of an account without a password stays behind.
		_, err := s.raw.ExecContext(ctx, `
			DELETE FROM core.client_access_secrets WHERE tenant_id = $1 AND access_id = $2 AND ($3 OR slot = ANY($4::text[]))`,
			tenant, id, params.Way == Invitation, erase)

		return err
	}); err != nil {
		return "", fmt.Errorf("accesses: save: %w", err)
	}
	if err := s.sealAll(ctx, id, params.Secrets); err != nil {
		return "", err
	}
	for _, deed := range deeds {
		if err := s.record(ctx, client, id, params.Name, params.OnlySome, deed); err != nil {
			return "", err
		}
	}

	return id, nil
}

// slots are those that the person may write.
func (s *Store) slots(ctx context.Context) ([]string, error) {
	fields, err := s.SecretFields(ctx)
	slots := []string{SlotPassword, SlotNote}
	for _, field := range fields {
		slots = append(slots, field.ID)
	}

	return slots, err
}

func (s *Store) sealAll(ctx context.Context, id string, secrets map[string]string) error {
	slots, err := s.slots(ctx)
	if err != nil {
		return err
	}
	for _, slot := range slots { // What is not one of these came from nowhere.
		if value := secrets[slot]; value != "" {
			if err := s.seal(ctx, id, slot, value); err != nil {
				return err
			}
		}
	}

	return nil
}
