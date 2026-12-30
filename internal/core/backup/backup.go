// Package backup keeps copies of the backups of the database away from the server (EM-107).
//
// Each one is encrypted before it leaves, with age (https://age-encryption.org). The server only has the public key, so
// whoever invades it, or the storage, opens none of them. The private key is with the person who answers for the server,
// and the program age opens a backup without this software.
package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/adrianofreires/core-mkt/internal/core/storage"
)

const (
	folder = "backups/"
	ending = ".age"
)

var names = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,150}$`)

// Store is the place of the copies.
type Store struct {
	bucket *storage.Bucket
	public *age.X25519Recipient
}

// New returns the place of a configuration, or nil when all of it is empty. Half of one is an error.
func New(c storage.Config, public string) (*Store, error) {
	bucket, err := storage.New(c)
	if err != nil {
		return nil, err
	}
	public = strings.TrimSpace(public)
	switch {
	case bucket == nil && public == "":
		return nil, nil
	case strings.HasPrefix(strings.ToUpper(public), "AGE-SECRET-KEY-"):
		return nil, errors.New("backup: BACKUP_PUBLIC_KEY has the private key. Take it away from this server, and make another pair with backup:key")
	case public == "":
		return nil, errors.New("backup: BACKUP_PUBLIC_KEY is missing, and nothing leaves without encryption. Make it with backup:key")
	case bucket == nil:
		return nil, errors.New("backup: BACKUP_ENDPOINT, BACKUP_BUCKET, BACKUP_ACCESS_KEY, and BACKUP_SECRET_KEY are missing")
	}
	key, err := age.ParseX25519Recipient(public)
	if err != nil {
		return nil, errors.New("backup: BACKUP_PUBLIC_KEY is not a public key of backup:key, which starts with age1")
	}

	return &Store{bucket: bucket, public: key}, nil
}

// NewKey makes a pair of keys.
func NewKey() (public, private string, err error) {
	key, err := age.GenerateX25519Identity()
	if err != nil {
		return "", "", err
	}

	return key.Recipient().String(), key.String(), nil
}

func keyOf(name string) (string, error) {
	if !names.MatchString(name) {
		return "", errors.New("backup: this is not the name of a backup")
	}

	return folder + name + ending, nil
}

// Send encrypts a backup and keeps it under a name. It returns how many bytes the storage has.
func (s *Store) Send(ctx context.Context, name string, body io.Reader) (int64, error) {
	key, err := keyOf(name)
	if err != nil {
		return 0, err
	}
	sealed, err := age.EncryptReader(body, s.public)
	if err != nil {
		return 0, fmt.Errorf("backup: encrypt: %w", err)
	}

	return s.bucket.Send(ctx, key, sealed)
}

// Copy is one that the storage has.
type Copy struct {
	Name string
	Size int64
	At   time.Time
}

// List returns the copies, the oldest first.
func (s *Store) List(ctx context.Context) ([]Copy, error) {
	objects, err := s.bucket.List(ctx, folder)
	if err != nil {
		return nil, err
	}
	var all []Copy
	for _, o := range objects {
		name, ours := strings.CutSuffix(strings.TrimPrefix(o.Key, folder), ending)
		if ours && names.MatchString(name) {
			all = append(all, Copy{name, o.Size, o.At})
		}
	}

	return all, nil
}

// Fetch opens a copy with the private key and writes it. An error means that what it wrote is worth nothing.
func (s *Store) Fetch(ctx context.Context, name, private string, to io.Writer) error {
	key, err := keyOf(name)
	if err != nil {
		return err
	}
	identity, err := age.ParseX25519Identity(strings.TrimSpace(private))
	if err != nil {
		return errors.New("backup: this is not a private key, which starts with AGE-SECRET-KEY-1") // The error could have a part of it.
	}
	sealed, _, err := s.bucket.Open(ctx, key)
	if errors.Is(err, storage.ErrMissing) {
		return errors.New("backup: the storage has no backup with this name")
	} else if err != nil {
		return err
	}
	defer func() { _ = sealed.Close() }()
	open, err := age.Decrypt(sealed, identity)
	if _, other := errors.AsType[*age.NoIdentityMatchError](err); other {
		return errors.New("backup: this private key does not open this backup: another pair of keys made it")
	} else if err != nil {
		return fmt.Errorf("backup: open: %w", err)
	}
	if _, err := io.Copy(to, open); err != nil {
		return fmt.Errorf("backup: the copy is damaged or incomplete: %w", err)
	}

	return nil
}

// Check writes, finds, and deletes a small file. A bucket that keeps every version still has it for a while.
func (s *Store) Check(ctx context.Context, name string) error {
	if !names.MatchString(name) {
		return errors.New("backup: this is not a name")
	}
	key := "check/" + name + ending
	sealed, err := age.EncryptReader(strings.NewReader("Core MKT"), s.public)
	if err != nil {
		return err
	}
	if _, err := s.bucket.Send(ctx, key, sealed); err != nil {
		return fmt.Errorf("it does not write: %w", err)
	}
	found, err := s.bucket.List(ctx, key)
	if err == nil && len(found) != 1 {
		err = errors.New("the file is not in the list")
	}
	if err != nil {
		err = fmt.Errorf("it does not list: %w", err)
	}

	return errors.Join(err, s.bucket.Delete(ctx, key))
}
