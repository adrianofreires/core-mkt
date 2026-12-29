package files

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/clients"
	"github.com/adrianofreires/core-mkt/internal/core/modules"
	"github.com/adrianofreires/core-mkt/internal/core/notices"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
	"github.com/adrianofreires/core-mkt/sdk"
)

// Sizes are the limits that an agency may choose, in MB. The antivirus reads no file of more than 1 GB, and they are
// also in the CHECK of core.tenants.file_limit_mb.
var Sizes = []int{100, 500, 1024}

// Limits are what an agency lets its team send.
type Limits struct {
	MB int `json:"mb"`
	// Off are the Groups that it refuses.
	Off []string `json:"off"`
}

func (l Limits) bytes() int64 { return int64(l.MB) << 20 }

// accepts are the endings of the names that somebody may send.
func (l Limits) accepts(disk *Disk) []string {
	all := []string{}
	for ext, group := range extensions {
		if !slices.Contains(l.Off, group) && (disk.Antivirus != nil || drawn[ext] != "") {
			all = append(all, ext)
		}
	}
	slices.Sort(all)

	return all
}

func readLimits(ctx context.Context, tx *sql.Tx, tenant string) (l Limits, err error) {
	var off string
	if err := tx.QueryRowContext(ctx, `SELECT file_limit_mb, to_json(file_kinds_off)::text FROM core.tenants WHERE id = $1`, tenant).Scan(&l.MB, &off); err != nil {
		return l, err
	}

	return l, json.Unmarshal([]byte(off), &l.Off)
}

// usedBy counts what is in the storage, or on its way to it. tx is of the system.
func usedBy(ctx context.Context, tx *sql.Tx, tenant string) (used int64, err error) {
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(size_bytes), 0) FROM core.attachments
		WHERE tenant_id = $1 AND state <> 'refused' AND NOT (state = 'sending' AND deleted_at IS NOT NULL)`, tenant).Scan(&used)

	return used, err
}

// Usage is how much space the agency uses, and which clients use the most.
type Usage struct {
	Used int64 `json:"used"`
	// Quota is 0 without a limit.
	Quota int64    `json:"quota"`
	Most  []Client `json:"most"`
	// Copied is when the last file went to the second storage, or empty. Waiting is how many still go.
	Copied  string `json:"copied"`
	Waiting int    `json:"waiting"`
}

// Client is one with files.
type Client struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Settings returns what the agency chose, and how much it uses. The caller checks CanManageAgency.
func (s *Store) Settings(ctx context.Context, who modules.Who) (l Limits, u Usage, err error) {
	u.Quota, u.Most = s.Disk.Quota, []Client{}
	tenant := who.Principal.TenantID
	err = s.as(ctx, who, true, func(ctx context.Context, tx *sql.Tx) (err error) {
		if l, err = readLimits(ctx, tx, tenant); err != nil {
			return err
		}
		type part struct {
			key, id string
			size    int64
		}
		var parts []part
		if err := rls.AsSystem(ctx, tx, func() (err error) {
			if u.Used, err = usedBy(ctx, tx, tenant); err != nil {
				return err
			}
			var copied sql.NullTime
			if err := tx.QueryRowContext(ctx, `
				SELECT MAX(copied_at), count(*) FILTER (WHERE copied_at IS NULL) FROM core.attachments
				WHERE tenant_id = $1 AND kind = 'file' AND state = 'ready'`, tenant).Scan(&copied, &u.Waiting); err != nil {
				return err
			}
			if copied.Valid {
				u.Copied = copied.Time.UTC().Format(time.RFC3339)
			}
			rows, err := tx.QueryContext(ctx, `
				SELECT record_key, record_id::text, SUM(size_bytes) FROM core.attachments
				WHERE tenant_id = $1 AND kind = 'file' AND state = 'ready' GROUP BY 1, 2`, tenant)
			parts, err = sdk.Collect(rows, err, func(row sdk.Scanner, p *part) error { return row.Scan(&p.key, &p.id, &p.size) })

			return err
		}); err != nil {
			return err
		}
		records := map[string][]string{}
		for _, one := range parts {
			records[one.key] = append(records[one.key], one.id)
		}
		owners := map[string]string{} // The client of each record.
		for key, ids := range records {
			res := s.Reg.Find(key)
			if key == clients.ClientTags || res == nil || !res.Allows(who.Principal) {
				continue
			}
			of, err := s.Reg.FileClients(ctx, tx, who, res, ids)
			if err != nil {
				return err
			}
			for id, one := range of {
				owners[id] = one
			}
		}
		sums := map[string]int64{}
		for _, one := range parts {
			if one.key == clients.ClientTags {
				owners[one.id] = one.id
			}
			if of := owners[one.id]; of != "" {
				sums[of] += one.size
			}
		}
		ids := []string{}
		for id := range sums {
			ids = append(ids, id)
		}
		slices.SortFunc(ids, func(a, b string) int { return cmp.Or(cmp.Compare(sums[b], sums[a]), cmp.Compare(a, b)) })
		ids = ids[:min(len(ids), 3)]
		names, err := s.Reg.Briefs(ctx, tx, who, clients.ClientTags, slices.Clone(ids))
		for _, id := range ids {
			if brief, sees := names[id]; sees {
				u.Most = append(u.Most, Client{brief.Title, sums[id]})
			}
		}

		return err
	})

	return l, u, err
}

// SaveSettings changes what the team may send. It returns auth.ErrForbidden when the person may no longer do it.
func (s *Store) SaveSettings(ctx context.Context, who modules.Who, l Limits) error {
	l.Off = slices.Compact(slices.Sorted(slices.Values(append([]string{}, l.Off...))))
	if !slices.Contains(Sizes, l.MB) || slices.ContainsFunc(l.Off, func(one string) bool { return !slices.Contains(Groups, one) }) {
		return &Refused{Key: "core.form.choose"}
	}
	if len(l.Off) == len(Groups) {
		return &Refused{Key: "core.files.some_type"}
	}
	tenant := who.Principal.TenantID

	return s.as(ctx, who, false, func(ctx context.Context, tx *sql.Tx) error {
		if err := auth.LockSettings(ctx, tx, who.Principal); err != nil {
			return err
		}
		before, err := readLimits(ctx, tx, tenant)
		if err != nil || before.MB == l.MB && slices.Equal(before.Off, l.Off) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE core.tenants SET file_limit_mb = $2, file_kinds_off = $3::text[], updated_at = NOW() WHERE id = $1`, tenant, l.MB, l.Off); err != nil {
			return err
		}

		return auth.AuditChange(ctx, tx, who.Principal, "core.files.settings_changed", "tenant", tenant, who.IP, map[string]any{
			"file_limit_mb": map[string]any{"from": before.MB, "to": l.MB}, "file_kinds_off": map[string]any{"from": before.Off, "to": l.Off},
		})
	})
}

// Gone is a deleted file that may still come back.
type Gone struct {
	File
	// Until is when it goes for good.
	Until string `json:"until"`
}

// Deleted lists the deleted files that the person may bring back, the last ones first.
func (s *Store) Deleted(ctx context.Context, who modules.Who) (gone []Gone, err error) {
	gone = []Gone{}
	err = s.as(ctx, who, true, func(ctx context.Context, tx *sql.Tx) error {
		var found []Gone
		if err := rls.AsSystem(ctx, tx, func() error {
			rows, err := tx.QueryContext(ctx, `
				SELECT a.purge_at, `+columns+` FROM core.attachments a
				WHERE a.tenant_id = $1 AND a.deleted_at IS NOT NULL AND a.state = 'ready' AND a.purge_at > NOW() ORDER BY a.deleted_at DESC, a.id LIMIT $2`, who.Principal.TenantID, shown)
			found, err = sdk.Collect(rows, err, func(row sdk.Scanner, g *Gone) error {
				var until time.Time
				if err := scan(after{row, &until}, &g.File); err != nil {
					return err
				}
				g.Until = until.UTC().Format(time.RFC3339)

				return nil
			})

			return err
		}); err != nil {
			return err
		}
		records := map[string][]string{}
		for _, one := range found {
			records[one.key] = append(records[one.key], one.record)
		}
		seen, keeps := sight{}, map[string][]string{}
		for key, ids := range records {
			res, err := s.resource(key)
			if err != nil || key == clients.BrandKey {
				continue // Of a module that left, or of a brand, where only its page brings a file back.
			}
			// The records that someone deleted are not here, and neither are their files.
			if seen[key], err = s.Reg.Briefs(ctx, tx, who, key, ids); err != nil {
				return err
			}
			some := []string{}
			for id := range seen[key] {
				some = append(some, id)
			}
			if keeps[key], err = s.Reg.KeepsFiles(ctx, tx, who, res, some); err != nil {
				return err
			}
		}
		people := []string{}
		for _, one := range found {
			if !slices.Contains(keeps[one.key], one.record) {
				continue
			}
			one.From = s.origin(&one.File, seen[one.key][one.record])
			people = append(people, one.By)
			gone = append(gone, one)
		}
		names, err := notices.NamesOf(ctx, tx, who.Principal.TenantID, people)
		for i := range gone {
			gone[i].By = names[gone[i].By]
		}

		return err
	})

	return gone, err
}

// after reads one more column before those of a file.
type after struct {
	sdk.Scanner
	first any
}

func (a after) Scan(to ...any) error { return a.Scanner.Scan(append([]any{a.first}, to...)...) }

// webAddress reads the address of a link.
func webAddress(text string) (*url.URL, error) {
	link, err := url.Parse(text)
	if err != nil || link.Scheme != "https" || !strings.Contains(link.Hostname(), ".") || link.User != nil || len(link.String()) > 2000 {
		return nil, &Refused{Key: "core.files.link_wrong"}
	}

	return link, nil
}
