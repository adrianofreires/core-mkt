// Package files keeps the files and the links that the team adds to the records of any module (EM-86). A file is in the
// storage, and never passes through a request: the browser sends it there, and opens it there, with an address that works
// for a short time. Row-Level Security shows core.attachments to nobody, because only the module knows who sees a record:
// each function first asks it, as the person ([notices.Seen]), and only then reads or writes as the system.
package files

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/live"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/internal/core/storage"
	"github.com/adrianofreires/core-mkt/sdk"
)

const (
	// maxName is the length of a name, in characters.
	maxName = 200
	// shown is how many files a page has, the newest ones.
	shown = 500
	// uploads is how long the address of an upload works. One that has started may take longer.
	uploads = time.Hour
	// opens and plays are how long the address of a file works. A video asks for its parts while it plays.
	opens = 5 * time.Minute
	plays = 2 * time.Hour
	// A thumbnail has the same address for thumbs, so that the browser keeps it, and it works for as long again.
	thumbs = 15 * time.Minute
	// Trash is how long a deleted file may come back.
	Trash = 30 * 24 * time.Hour
)

// Disk is where the files are, and who checks them. The server chooses it, and not the agencies.
type Disk struct {
	// Files is nil on a server without a storage, where people only keep links.
	Files *storage.Bucket
	// Copies has a second copy of every file, in another place, or is nil.
	Copies *storage.Bucket
	// Antivirus is nil on a server without one, which then takes only images that the system opens itself.
	Antivirus *storage.Antivirus
	// Quota is how many bytes each agency may use, or 0 for no limit.
	Quota int64
}

// Store keeps the files of every kind of record.
type Store struct {
	DB   *sql.DB
	Reg  *modules.Registry
	Disk *Disk
}

// Refused says why something was not done, with the key of a text.
type Refused struct {
	Key    string
	Values map[string]any
}

func (r *Refused) Error() string { return "files: refused: " + r.Key }

// File is one as the page shows it.
type File struct {
	ID string `json:"id"`
	// Kind is its icon: image, pdf, video, audio, document, media, design, archive, or link.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// URL is where a link goes.
	URL  string `json:"url,omitempty"`
	Size int64  `json:"size"`
	By   string `json:"by"`
	At   string `json:"at"`
	// State is sending, checking, ready, or refused, and then Why says the reason.
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
	// Thumbnail is an address in the storage that works for a while.
	Thumbnail string `json:"thumbnail,omitempty"`
	// Shows reports that the browser shows it in the page.
	Shows bool `json:"shows"`
	// Keeps reports that the person may rename and delete it.
	Keeps bool `json:"keeps"`
	// From is the record that has it, when the page is of another one.
	From *Origin `json:"from,omitempty"`

	// Shown reports that the client of the record sees it in the portal, and Client that a contact of theirs sent it.
	Shown  bool `json:"shown"`
	Client bool `json:"client"`

	// Signed says that it is the signed PDF of a record, which nobody renames or deletes.
	Signed bool `json:"signed"`

	key, record, mime, thumbnail, shownTo string
}

// Origin is a record with files.
type Origin struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Path string `json:"path"`
	// Label is the key of the name of its kind, in the singular, and Many in the plural.
	Label string `json:"label"`
	Many  string `json:"many"`
}

// Folder is what the page of a record needs to show its files.
type Folder struct {
	Key   string `json:"key"`
	ID    string `json:"id"`
	Files []File `json:"files"`
	// More reports that there are older ones, which the page does not have.
	More bool `json:"more"`
	// Keeps reports that the person may add files to this record.
	Keeps bool `json:"keeps"`
	// Stored is false on a server without a storage, and Scanned on one without an antivirus.
	Stored  bool `json:"stored"`
	Scanned bool `json:"scanned"`
	// Limit is the size of the largest file, in bytes. Accepts are the endings of the names that the agency takes.
	Limit   int64    `json:"limit"`
	Accepts []string `json:"accepts"`
	// Label is the key of the name of the kind of record.
	Label string `json:"label"`
	// Reveals reports that the person may show files of this record to its client.
	Reveals bool `json:"reveals"`
	// Tab is the tab of the page that has them.
	Tab string `json:"tab,omitempty"`
}

func (s *Store) resource(key string) (*modules.Resource, error) {
	res := s.Reg.Find(key)
	if res == nil || res.Files == nil {
		return nil, sdk.ErrNotFound
	}

	return res, nil
}

func (s *Store) as(ctx context.Context, who modules.Who, readOnly bool, fn rls.TxFunc) error {
	return rls.WithTenantTx(sdk.WithTenantContext(ctx, who.Principal.ToTenantContext()), s.DB, &sql.TxOptions{ReadOnly: readOnly}, fn)
}

func (s *Store) address(place, tenant, id string) string { return place + "/" + tenant + "/" + id }

// The places of the storage. A file waits in incoming, where the browser that sent it may still write, and goes to kept
// before the antivirus reads it, so that nobody changes it afterwards.
const (
	incoming = "incoming"
	kept     = "files"
	small    = "thumbnails"
)

const columns = `a.id::text, a.kind, a.name, COALESCE(a.url, ''), a.size_bytes, COALESCE(a.author_id::text, ''), a.created_at, a.state,
	COALESCE(a.refused_for, ''), a.mime_type, COALESCE(a.thumbnail_type, ''), a.record_key, a.record_id::text,
	COALESCE(a.shown_to::text, ''), a.from_client,
	EXISTS (SELECT 1 FROM core.signed_files k WHERE k.tenant_id = a.tenant_id AND k.attachment_id = a.id)`

func scan(row sdk.Scanner, f *File) error {
	var at time.Time
	var kind string
	if err := row.Scan(&f.ID, &kind, &f.Name, &f.URL, &f.Size, &f.By, &at, &f.State, &f.Why, &f.mime, &f.thumbnail, &f.key, &f.record, &f.shownTo, &f.Client, &f.Signed); err != nil {
		return err
	}
	f.At = at.UTC().Format(time.RFC3339)
	if f.Kind = kind; kind == "file" {
		f.Kind = kindOf(f.Name, f.mime)
	}
	f.Shows = f.State == "ready" && inline[f.mime] != ""

	return nil
}

// sight is the records whose files a person sees on one page, by the key of their kind.
type sight map[string]map[string]sdk.Brief

// around returns the record of a page, and those inside it that the person sees and that have files.
func (s *Store) around(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, id string) (sight, error) {
	key := res.ListKey()
	brief, err := s.seen(ctx, tx, who, res, id)
	if err != nil {
		return nil, err
	}
	seen := sight{key: {id: brief}}
	inside, err := s.Reg.FilesInside(ctx, tx, who, res, id)
	if err != nil {
		return nil, err
	}
	for other, ids := range inside {
		var some []string
		if err := rls.AsSystem(ctx, tx, func() error {
			rows, err := tx.QueryContext(ctx, `
				SELECT DISTINCT record_id::text FROM core.attachments
				WHERE tenant_id = $1 AND record_key = $2 AND record_id = ANY($3::uuid[]) AND deleted_at IS NULL`, who.Principal.TenantID, other, ids)
			some, err = sdk.Collect(rows, err, scanText)

			return err
		}); err != nil {
			return nil, err
		}
		// The module may have found more than the person sees.
		if seen[other], err = s.Reg.Briefs(ctx, tx, who, other, some); err != nil {
			return nil, err
		}
	}

	return seen, nil
}

// seen reads the record of some files as the person, and answers sdk.ErrNotFound to whoever may not know of them.
func (s *Store) seen(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, id string) (sdk.Brief, error) {
	brief, err := notices.Seen(ctx, tx, s.Reg, who, res.ListKey(), id)
	if err == nil && !s.Reg.SeesFiles(tx, who, res) {
		return sdk.Brief{}, sdk.ErrNotFound
	}

	return brief, err
}

func scanText(row sdk.Scanner, text *string) error { return row.Scan(text) }

// pairs has the records as two lists of the same length, for a query.
func (s sight) pairs() (keys, ids []string) {
	keys, ids = []string{}, []string{}
	for key, records := range s {
		for id := range records {
			keys, ids = append(keys, key), append(ids, id)
		}
	}

	return keys, ids
}

const within = ` a.tenant_id = $1 AND a.deleted_at IS NULL AND EXISTS (
	SELECT 1 FROM UNNEST($2::text[], $3::uuid[]) r (record_key, record_id) WHERE r.record_key = a.record_key AND r.record_id = a.record_id)`

// Of returns the files of a record, and those of the records inside it.
func (s *Store) Of(ctx context.Context, who modules.Who, key, id string) (*Folder, error) {
	return s.folder(ctx, who, key, id, func(ctx context.Context, tx *sql.Tx, res *modules.Resource) (sight, error) {
		return s.around(ctx, tx, who, res, id)
	}, false)
}

func (s *Store) folder(ctx context.Context, who modules.Who, key, id string, look func(context.Context, *sql.Tx, *modules.Resource) (sight, error), readOnly bool) (*Folder, error) {
	res, err := s.resource(key)
	if err != nil {
		return nil, err
	}
	folder := &Folder{Key: key, ID: id, Files: []File{}, Stored: s.Disk.Files != nil, Scanned: s.Disk.Antivirus != nil, Label: res.Key(res.Module, "one"), Tab: res.Files.Tab}
	err = s.as(ctx, who, true, func(ctx context.Context, tx *sql.Tx) error {
		seen, err := look(ctx, tx, res)
		if err != nil {
			return err
		}
		keeps := map[string][]string{}
		for other, records := range seen {
			if readOnly {
				break
			}
			ids := []string{}
			for one := range records {
				ids = append(ids, one)
			}
			if keeps[other], err = s.Reg.KeepsFiles(ctx, tx, who, s.Reg.Find(other), ids); err != nil {
				return err
			}
		}
		folder.Keeps = slices.Contains(keeps[key], id)
		limits, err := readLimits(ctx, tx, who.Principal.TenantID)
		if err != nil {
			return err
		}
		folder.Limit, folder.Accepts = limits.bytes(), limits.accepts(s.Disk)
		views := map[string]map[string]sdk.PortalView{}
		for other, records := range seen {
			if views[other], err = s.views(ctx, tx, who, s.Reg.Find(other), slices.Collect(maps.Keys(records))); err != nil {
				return err
			}
		}
		folder.Reveals = !readOnly && views[key][id].Shown && who.Principal.HasPermission(res.Portal.Permission)

		return rls.AsSystem(ctx, tx, func() error {
			keys, ids := seen.pairs()
			rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM core.attachments a WHERE`+within+`
				-- What did not arrive is only for who sends it.
				AND (a.state IN ('ready', 'checking') OR a.author_id = $4)
				ORDER BY a.id DESC LIMIT $5`, who.Principal.TenantID, keys, ids, who.Principal.MembershipID, shown+1)
			found, err := sdk.Collect(rows, err, scan)
			if err != nil {
				return err
			}
			if folder.More = len(found) > shown; folder.More {
				found = found[:shown]
			}
			if err := s.finish(ctx, tx, who, found); err != nil {
				return err
			}
			for i := range found {
				f := &found[i]
				f.Keeps = !f.Signed && slices.Contains(keeps[f.key], f.record)
				f.Shown = f.shownBy(views[f.key][f.record])
				if f.key != key || f.record != id {
					f.From = s.origin(f, seen[f.key][f.record])
				}
			}
			folder.Files = append(folder.Files, found...)

			return nil
		})
	})
	if err != nil {
		return nil, err
	}

	return folder, nil
}

func (s *Store) origin(f *File, brief sdk.Brief) *Origin {
	res := s.Reg.Find(f.key)

	return &Origin{Key: f.key, Name: brief.Title, Path: "/app/" + res.Path + "/" + f.record, Label: res.Key(res.Module, "one"), Many: res.Key(res.Module, "title")}
}

// finish writes the names of people and the addresses of the thumbnails.
func (s *Store) finish(ctx context.Context, tx *sql.Tx, who modules.Who, found []File) error {
	people := []string{}
	for _, f := range found {
		people = append(people, f.By)
	}
	names, err := notices.NamesOf(ctx, tx, who.Principal.TenantID, people)
	if err != nil {
		return err
	}
	from := time.Now().Truncate(thumbs)
	for i := range found {
		f := &found[i]
		f.By = names[f.By]
		if f.thumbnail != "" && s.Disk.Files != nil {
			f.Thumbnail = s.Disk.Files.Address(s.address(small, who.Principal.TenantID, f.ID), storage.View{Type: f.thumbnail, Name: "thumbnail", Inline: true, Keeps: thumbs}, from, 3*thumbs)
		}
	}

	return nil
}

// Count is how many files a record has, with those inside it, for whoever sees it. The caller has read it as the person.
func (s *Store) Count(ctx context.Context, tx *sql.Tx, who modules.Who, key, id string) (count int, err error) {
	res, err := s.resource(key)
	if err != nil {
		return 0, err
	}
	seen, err := s.around(ctx, tx, who, res, id)
	if err != nil {
		return 0, err
	}
	err = rls.AsSystem(ctx, tx, func() error {
		keys, ids := seen.pairs()

		return tx.QueryRowContext(ctx, `SELECT count(*) FROM core.attachments a WHERE`+within+` AND a.state = 'ready'`, who.Principal.TenantID, keys, ids).Scan(&count)
	})

	return count, err
}

// on runs a change to the files of a record, which the person has to be able to change. A contact of a client never comes
// through here: see portal.go.
func (s *Store) on(ctx context.Context, who modules.Who, key, id string, fn func(ctx context.Context, tx *sql.Tx, res *modules.Resource) error) error {
	if key == Tray {
		return s.as(ctx, who, false, func(ctx context.Context, tx *sql.Tx) error {
			return s.inTray(ctx, tx, who, id, func() error { return fn(ctx, tx, nil) })
		})
	}
	res, err := s.resource(key)
	if err != nil {
		return err
	}

	return s.as(ctx, who, false, func(ctx context.Context, tx *sql.Tx) error {
		return s.change(ctx, tx, who, res, id, func() error { return fn(ctx, tx, res) })
	})
}

func (s *Store) change(ctx context.Context, tx *sql.Tx, who modules.Who, res *modules.Resource, id string, fn func() error) error {
	if _, err := s.seen(ctx, tx, who, res, id); err != nil {
		return err
	}
	keeps, err := s.Reg.KeepsFiles(ctx, tx, who, res, []string{id})
	if err != nil {
		return err
	}
	if !slices.Contains(keeps, id) {
		return sdk.ErrNotFound
	}
	if err := rls.AsSystem(ctx, tx, fn); err != nil {
		return err
	}

	return live.Tell(ctx, tx, who.Principal.TenantID, res.Module)
}

// at is a change to one file. fn receives it locked, as the system.
func (s *Store) at(ctx context.Context, who modules.Who, id string, deleted bool, fn func(ctx context.Context, tx *sql.Tx, f *File) error) error {
	return s.as(ctx, who, false, func(ctx context.Context, tx *sql.Tx) error {
		f, err := s.find(ctx, tx, who, id, deleted, " FOR UPDATE")
		if err != nil {
			return err
		}
		if f.key == Tray {
			return s.inTray(ctx, tx, who, f.record, func() error { return fn(ctx, tx, f) })
		}
		res, err := s.resource(f.key)
		if err != nil {
			return err
		}

		return s.change(ctx, tx, who, res, f.record, func() error { return fn(ctx, tx, f) })
	})
}

// find reads a file before anyone knows whether the person sees its record: the caller has to ask.
func (s *Store) find(ctx context.Context, tx *sql.Tx, who modules.Who, id string, deleted bool, lock string) (*File, error) {
	f := &File{}
	err := rls.AsSystem(ctx, tx, func() error {
		return scan(tx.QueryRowContext(ctx, `
			SELECT `+columns+` FROM core.attachments a WHERE a.tenant_id = $1 AND a.id = $2 AND (a.deleted_at IS NOT NULL) = $3`+lock, who.Principal.TenantID, id, deleted), f)
	})
	if errors.Is(err, sql.ErrNoRows) {
		err = sdk.ErrNotFound
	}

	return f, err
}

func audit(ctx context.Context, tx *sql.Tx, who modules.Who, deed, id, key, record string) error {
	if key == Tray { // It is of no record yet.
		return nil
	}
	// The trail outlives the file, so it has no name (EM-67). The history of a client reads what is of the client.
	if key == clients.ClientTags {
		return auth.AuditChange(ctx, tx, who.Principal, "core.files."+deed, "party", record, who.IP, map[string]any{"attachment_id": id})
	}

	return auth.AuditChange(ctx, tx, who.Principal, "core.files."+deed, "attachment", id, who.IP, map[string]any{"record_key": key, "record_id": record})
}

// Sending is what the browser needs to send a file.
type Sending struct {
	ID     string         `json:"id"`
	Upload storage.Upload `json:"upload"`
}

// Start takes the place of a file that the browser sends next.
func (s *Store) Start(ctx context.Context, who modules.Who, key, record, name string, size int64) (*Sending, error) {
	name = clean(name)
	tenant := who.Principal.TenantID
	sending := &Sending{ID: sdk.NewID()}
	if err := s.on(ctx, who, key, record, func(ctx context.Context, tx *sql.Tx, _ *modules.Resource) error {
		return s.reserve(ctx, tx, who, sending.ID, key, record, name, size, "")
	}); err != nil {
		return nil, err
	}
	sending.Upload = s.Disk.Files.Upload(s.address(incoming, tenant, sending.ID), size, uploads)

	return sending, nil
}

// reserve checks what somebody wants to send, and takes its place. client is who a contact sends it for, or empty. tx is
// of the system.
func (s *Store) reserve(ctx context.Context, tx *sql.Tx, who modules.Who, id, key, record, name string, size int64, client string) error {
	tenant := who.Principal.TenantID
	if s.Disk.Files == nil {
		return &Refused{Key: "core.files.no_storage"}
	}
	// Two uploads at the same time would both see the space as free.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('core.files:' || $1::text, 0))`, tenant); err != nil {
		return err
	}
	limits, err := readLimits(ctx, tx, tenant)
	if err != nil {
		return err
	}
	switch accepts := limits.accepts(s.Disk); {
	case s.Disk.Antivirus == nil && drawn[extension(name)] == "":
		return &Refused{Key: "core.files.only_images"}
	case !slices.Contains(accepts, extension(name)):
		return &Refused{Key: "core.files.refused_type"}
	case size < 1:
		return &Refused{Key: "core.files.is_empty"}
	case size > limits.bytes():
		return &Refused{Key: "core.files.too_large", Values: map[string]any{"max": limits.MB}}
	}
	used, err := usedBy(ctx, tx, tenant)
	if err != nil {
		return err
	}
	if s.Disk.Quota > 0 && used+size > s.Disk.Quota {
		return &Refused{Key: "core.files.full"}
	}
	_, err = tx.ExecContext(ctx, `
			INSERT INTO core.attachments (id, tenant_id, record_key, record_id, kind, name, size_bytes, state, author_id, purge_at, shown_to, from_client)
			VALUES ($1, $2, $3, $4, 'file', $5, $6, 'sending', $7, NOW() + INTERVAL '1 day', NULLIF($8, '')::uuid, $8 <> '')`,
		id, tenant, key, record, name, size, who.Principal.MembershipID, client)

	return err
}

// Sent says that the browser finished. A worker checks the file next.
func (s *Store) Sent(ctx context.Context, who modules.Who, id string) error {
	return s.arrived(ctx, who, id, func(ctx context.Context, fn func(context.Context, *sql.Tx, *File) error) error {
		return s.at(ctx, who, id, false, fn)
	})
}

// arrived is Sent for a file that at finds and locks.
func (s *Store) arrived(ctx context.Context, who modules.Who, id string, at func(context.Context, func(context.Context, *sql.Tx, *File) error) error) error {
	if s.Disk.Files == nil {
		return sdk.ErrNotFound
	}
	mine := func(_ context.Context, _ *sql.Tx, f *File) error {
		if f.State != "sending" || f.By != who.Principal.MembershipID {
			return sdk.ErrNotFound
		}

		return nil
	}
	if err := at(ctx, mine); err != nil {
		return err
	}
	// The storage answers outside of the transaction, which would hold a connection meanwhile.
	size, err := s.Disk.Files.Size(ctx, s.address(incoming, who.Principal.TenantID, id))
	if errors.Is(err, storage.ErrMissing) {
		return &Refused{Key: "core.files.not_there"}
	}
	if err != nil {
		return err
	}

	return at(ctx, func(ctx context.Context, tx *sql.Tx, f *File) error {
		if err := mine(ctx, tx, f); err != nil {
			return err
		}
		if f.Size != size {
			return &Refused{Key: "core.files.not_there"}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.attachments SET state = 'checking', next_at = NOW(), purge_at = CASE WHEN record_key = $3 THEN NOW() + INTERVAL '1 day' END
			WHERE tenant_id = $1 AND id = $2`, who.Principal.TenantID, id, Tray); err != nil {
			return err
		}

		return audit(ctx, tx, who, "added", id, f.key, f.record)
	})
}

// Link keeps the address of a file that is somewhere else.
func (s *Store) Link(ctx context.Context, who modules.Who, key, record, address, name string) error {
	if key == Tray {
		return sdk.ErrNotFound
	}
	address, name = strings.TrimSpace(address), clean(name)
	link, err := webAddress(address)
	if err != nil {
		return err
	}
	if name == "" {
		name = link.Hostname()
	}

	return s.on(ctx, who, key, record, func(ctx context.Context, tx *sql.Tx, _ *modules.Resource) error {
		id := sdk.NewID()
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.attachments (id, tenant_id, record_key, record_id, kind, name, url, state, author_id)
			VALUES ($1, $2, $3, $4, 'link', $5, $6, 'ready', $7)`, id, who.Principal.TenantID, key, record, name, link.String(), who.Principal.MembershipID); err != nil {
			return err
		}

		return audit(ctx, tx, who, "added", id, key, record)
	})
}

// Rename gives another name to a file, whose ending stays: it says what the file is.
func (s *Store) Rename(ctx context.Context, who modules.Who, id, name string) error {
	name = clean(name)

	return s.at(ctx, who, id, false, func(ctx context.Context, tx *sql.Tx, f *File) error {
		if f.Signed {
			return &Refused{Key: "core.files.signed"}
		}
		if name == "" {
			return &Refused{Key: "core.form.required"}
		}
		if f.Kind != "link" && extension(name) != extension(f.Name) {
			return &Refused{Key: "core.files.same_ending"}
		}
		if name == f.Name {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.attachments SET name = $3 WHERE tenant_id = $1 AND id = $2`, who.Principal.TenantID, id, name); err != nil {
			return err
		}

		return audit(ctx, tx, who, "renamed", id, f.key, f.record)
	})
}

// Delete takes a file away, and returns its name when it may still come back. One that nobody could open yet goes for
// good.
func (s *Store) Delete(ctx context.Context, who modules.Who, id string) (name string, err error) {
	err = s.at(ctx, who, id, false, func(ctx context.Context, tx *sql.Tx, f *File) error {
		if f.Signed {
			return &Refused{Key: "core.files.signed"}
		}
		// The browser may still be sending one, with an address that works for a while.
		wait := 2 * uploads
		if f.State == "ready" {
			name, wait = f.Name, Trash
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE core.attachments SET deleted_at = NOW(), deleted_by = $3, purge_at = NOW() + make_interval(secs => $4) WHERE tenant_id = $1 AND id = $2`,
			who.Principal.TenantID, id, who.Principal.MembershipID, wait.Seconds()); err != nil || f.State == "sending" || f.State == "refused" {
			return err
		}

		return audit(ctx, tx, who, "deleted", id, f.key, f.record)
	})

	return name, err
}

// Restore brings back a file that the person may delete.
func (s *Store) Restore(ctx context.Context, who modules.Who, id string) error {
	return s.at(ctx, who, id, true, func(ctx context.Context, tx *sql.Tx, f *File) error {
		if f.State != "ready" {
			return sdk.ErrNotFound
		}
		// The worker may be taking it from the storage right now.
		done, err := tx.ExecContext(ctx, `
			UPDATE core.attachments SET deleted_at = NULL, deleted_by = NULL, purge_at = NULL WHERE tenant_id = $1 AND id = $2 AND purge_at > NOW()`, who.Principal.TenantID, id)
		if err != nil {
			return err
		}
		if count, err := done.RowsAffected(); err != nil || count == 0 {
			return errors.Join(err, sdk.ErrNotFound)
		}

		return audit(ctx, tx, who, "restored", id, f.key, f.record)
	})
}

// Open returns an address of the storage that opens a file now, in the page or to save it.
func (s *Store) Open(ctx context.Context, who modules.Who, id string, save bool) (address string, err error) {
	return s.open(ctx, who, id, save, s.sees(who))
}

// sees permits a file to whoever sees its record.
func (s *Store) sees(who modules.Who) permit {
	return func(ctx context.Context, tx *sql.Tx, f *File) error {
		if f.key == Tray {
			return s.inTray(ctx, tx, who, f.record, func() error { return nil })
		}
		res, err := s.resource(f.key)
		if err != nil {
			return err
		}
		_, err = s.seen(ctx, tx, who, res, f.record)

		return err
	}
}

func (s *Store) open(ctx context.Context, who modules.Who, id string, save bool, may permit) (address string, err error) {
	err = s.as(ctx, who, true, func(ctx context.Context, tx *sql.Tx) error {
		f, err := s.find(ctx, tx, who, id, false, "")
		if err != nil {
			return err
		}
		if err := may(ctx, tx, f); err != nil {
			return err
		}
		if f.Kind == "link" || f.State != "ready" || s.Disk.Files == nil {
			return sdk.ErrNotFound
		}
		view, lasts := storage.View{Type: unknown, Name: f.Name}, opens
		if kind := inline[f.mime]; kind != "" && !save {
			view.Type, view.Inline = f.mime, true
			if kind == "video" || kind == "audio" {
				lasts = plays
			}
		}
		address = s.Disk.Files.Address(s.address(kept, who.Principal.TenantID, id), view, time.Now(), lasts)

		return nil
	})

	return address, err
}
