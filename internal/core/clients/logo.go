package clients

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // Decodes what people send.
	"image/png"
	"io"

	"github.com/adrianofreires/core-mkt/internal/core/auth"
	"github.com/adrianofreires/core-mkt/internal/core/rls"
)

// Path is the list of clients.
const Path = "/app/clients"

// LogosPath serves the logos. The address of each one has the checksum of the image, which nobody can
// guess: whoever has it received it in a page that shows the client.
const LogosPath = "/app/logos"

const (
	// MaxLogoBytes is the largest file that SetLogo reads.
	MaxLogoBytes = 2 << 20
	// A small file can hold an enormous image, which would fill the memory of the server.
	maxLogoPixels = 16 << 20
	// logoSize is twice the largest place where the logo appears.
	logoSize = 128
)

// ErrLogoInvalid refuses a file that is not a PNG or a JPEG within the limits.
var ErrLogoInvalid = errors.New("clients: the logo is not a PNG or a JPEG, or is too large")

// LogoPath returns the address of a logo, or nothing without one.
func LogoPath(clientID, checksum string) string {
	if checksum == "" {
		return ""
	}

	return LogosPath + "/" + clientID + "/" + checksum
}

// SetLogo gives a client the image of a file.
func (s *Store) SetLogo(ctx context.Context, p *auth.Principal, id string, file io.Reader, ip string) error {
	drawn, err := drawLogo(file)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(drawn)

	return s.change(ctx, p, id, func(ctx context.Context, tx *sql.Tx, _ *Client) error {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO core.party_logos (tenant_id, party_id, image, checksum, updated_by) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, party_id) DO UPDATE SET image = $3, checksum = $4, updated_by = $5, updated_at = NOW()`,
			p.TenantID, id, drawn, hex.EncodeToString(sum[:]), p.UserID); err != nil {
			return err
		}

		return auth.Audit(ctx, tx, p.TenantID, p.UserID, "core.clients.logo_changed", "party", id, ip)
	})
}

// RemoveLogo leaves a client without an image.
func (s *Store) RemoveLogo(ctx context.Context, p *auth.Principal, id, ip string) error {
	return s.change(ctx, p, id, func(ctx context.Context, tx *sql.Tx, _ *Client) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM core.party_logos WHERE tenant_id = $1 AND party_id = $2`, p.TenantID, id); err != nil {
			return err
		}

		return auth.Audit(ctx, tx, p.TenantID, p.UserID, "core.clients.logo_removed", "party", id, ip)
	})
}

// Logo returns the image at an address of [LogoPath], as a PNG. It also serves whoever does not see the
// client but works on one of its projects, so the checksum is what gives access.
func (s *Store) Logo(ctx context.Context, p *auth.Principal, id, checksum string) (drawn []byte, err error) {
	if !isUUID(id) {
		return nil, auth.ErrNotFound
	}
	err = rls.WithSystemTx(ctx, s.db, p.TenantID, &sql.TxOptions{ReadOnly: true}, func(ctx context.Context, tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT image FROM core.party_logos WHERE tenant_id = $1 AND party_id = $2 AND checksum = $3`, p.TenantID, id, checksum).Scan(&drawn)
		if errors.Is(err, sql.ErrNoRows) {
			return auth.ErrNotFound
		}

		return err
	})

	return drawn, err
}

// drawLogo returns the image as a small PNG. Drawing it again drops everything else that the file had,
// such as the place where a photo was taken or a script in disguise.
func drawLogo(file io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(file, MaxLogoBytes+1))
	if err != nil {
		return nil, fmt.Errorf("clients: read the logo: %w", err)
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || len(raw) > MaxLogoBytes || size.Width < 1 || size.Height < 1 || size.Width > maxLogoPixels/size.Height {
		return nil, ErrLogoInvalid
	}
	from, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrLogoInvalid
	}

	var out bytes.Buffer
	if err := png.Encode(&out, shrink(from)); err != nil {
		return nil, fmt.Errorf("clients: draw the logo: %w", err)
	}

	return out.Bytes(), nil
}

// shrink fits an image in a square of logoSize. Each pixel is the average of those that it stands for.
func shrink(from image.Image) image.Image {
	bounds := from.Bounds()
	longest := max(bounds.Dx(), bounds.Dy(), logoSize)
	width, height := max(1, bounds.Dx()*logoSize/longest), max(1, bounds.Dy()*logoSize/longest)
	to := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		top, bottom := y*bounds.Dy()/height, (y+1)*bounds.Dy()/height
		for x := range width {
			start, end := x*bounds.Dx()/width, (x+1)*bounds.Dx()/width
			var r, g, b, a, n uint64
			for fromY := top; fromY < bottom; fromY++ {
				for fromX := start; fromX < end; fromX++ {
					pr, pg, pb, pa := from.At(bounds.Min.X+fromX, bounds.Min.Y+fromY).RGBA()
					r, g, b, a, n = r+uint64(pr), g+uint64(pg), b+uint64(pb), a+uint64(pa), n+1
				}
			}
			to.Set(x, y, color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(b / n), A: uint16(a / n)})
		}
	}

	return to
}
