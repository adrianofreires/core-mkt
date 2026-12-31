package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"

	"github.com/adrianofreires/core-mkt/internal/core/files"
	"github.com/adrianofreires/core-mkt/internal/core/storage"
	"github.com/adrianofreires/core-mkt/sdk"
	"github.com/adrianofreires/core-mkt/services"
)

// oldList is the age from which a list of viruses is a problem. A new one usually comes every day.
const oldList = 7 * 24 * time.Hour

// StorageCheck tries the storage, the second one, and the antivirus, so that the operator sees at once what is wrong.
type StorageCheck struct{ origin string }

func (*StorageCheck) Name() string        { return "storage:check" }
func (*StorageCheck) Description() string { return "Try the storage of files and the antivirus" }

func (s *StorageCheck) Flags(flags *flag.FlagSet) {
	flags.StringVar(&s.origin, "origin", "", "Address of an agency, such as https://erp.example.com (default: APP_URL)")
}

func (s *StorageCheck) Run(ctx context.Context, c *console.Console) error {
	disk := services.From(ctx).Disk
	if disk.Files == nil {
		return errors.New("no storage is configured: set STORAGE_ENDPOINT, STORAGE_BUCKET, STORAGE_ACCESS_KEY, and STORAGE_SECRET_KEY")
	}
	if err := try(ctx, disk.Files); err != nil {
		return err
	}
	c.Successf("The storage writes, copies, reads, and deletes files.")
	origin := strings.TrimRight(s.origin, "/")
	if origin == "" {
		origin = strings.TrimRight(config.From(ctx).App.URL, "/")
	}
	allowed, err := disk.Files.AllowsOrigin(ctx, origin)
	if err != nil {
		return err
	}
	if !allowed {
		return errors.New("the storage refuses files that a browser sends from " + origin + ": allow this origin, the method PUT, and the header Content-Type in the CORS rules of the bucket")
	}
	c.Successf("The storage accepts files from %s.", origin)
	if disk.Copies == nil {
		c.Line("There is no second storage (STORAGE_COPY_*): if this one is lost, the files are lost.")
	} else {
		if err := try(ctx, disk.Copies); err != nil {
			return errors.Join(errors.New("the second storage does not work"), err)
		}
		c.Successf("The second storage works.")
	}
	if disk.Antivirus == nil {
		c.Line("There is no antivirus (CLAMAV_ADDRESS): people may only send images.")

		return nil
	}
	version, err := disk.Antivirus.Version(ctx)
	if err != nil {
		return err
	}
	c.Successf("The antivirus answers: %s.", version)
	made, known := storage.ListDate(version)
	if !known {
		return errors.New("the antivirus does not say the date of its list of viruses: the log of the service clamav says why")
	}
	if age := time.Since(made); age > oldList {
		return fmt.Errorf("the list of viruses is %d days old, so the antivirus misses the newest ones: it should change by itself, and the lines of freshclam in the log of the service clamav say why it does not", int(age.Hours()/24))
	}

	return nil
}

func try(ctx context.Context, bucket *storage.Bucket) error {
	ctx, stop := context.WithTimeout(ctx, time.Minute)
	defer stop()
	const body = "Core MKT"
	from, to := "check/"+sdk.NewID(), "check/"+sdk.NewID()
	if err := bucket.Put(ctx, from, strings.NewReader(body), int64(len(body))); err != nil {
		return err
	}
	err := bucket.Copy(ctx, from, to)
	if err == nil {
		var size int64
		if size, err = bucket.Size(ctx, to); err == nil && size != int64(len(body)) {
			err = errors.New("the storage changed the size of a file")
		}
	}

	return errors.Join(err, bucket.Delete(ctx, from), bucket.Delete(ctx, to))
}

// FilesCheck looks for every file in the storage, and brings those that are missing from the second one.
type FilesCheck struct{ bring bool }

func (*FilesCheck) Name() string { return "files:check" }
func (*FilesCheck) Description() string {
	return "Look for every file in the storage, and bring the missing ones from the second storage"
}

func (f *FilesCheck) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&f.bring, "restore", false, "Bring the missing files from the second storage")
}

func (f *FilesCheck) Run(ctx context.Context, c *console.Console) error {
	disk := services.From(ctx).Disk
	if f.bring && disk.Copies == nil {
		return errors.New("there is no second storage: set STORAGE_COPY_*")
	}
	found, err := files.Recover(ctx, db.From(ctx).Pool(), disk, f.bring)
	if err != nil {
		return err
	}
	c.Linef("Files: %d. Missing: %d. Brought back: %d.", found.Files, found.Missing, found.Brought)
	if left := found.Missing - found.Brought; left > 0 {
		return errors.New("some files are not in the storage")
	}

	return nil
}
