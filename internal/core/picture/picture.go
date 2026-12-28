// Package picture draws the small images that people send, such as logos.
package picture

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // Decodes what people send.
	"image/png"
	"io"
)

const (
	// MaxBytes is the largest file that Draw reads.
	MaxBytes = 2 << 20
	// A small file can hold an enormous image, which would fill the memory of the server.
	maxPixels = 16 << 20
	// size is twice the largest place where an image appears.
	size = 128
)

// ErrInvalid refuses a file that is not a PNG or a JPEG within the limits.
var ErrInvalid = errors.New("picture: not a PNG or a JPEG, or too large")

// Draw returns the image of a file as a small PNG, and its SHA-256. Drawing it again drops everything else
// that the file had, such as the place where a photo was taken or a script in disguise.
func Draw(file io.Reader) (drawn []byte, checksum string, err error) {
	return draw(file, func(from image.Image) image.Image { return from })
}

// DrawFace is [Draw] for the photo of a person: it keeps the square in the middle.
func DrawFace(file io.Reader) (drawn []byte, checksum string, err error) {
	return draw(file, func(from image.Image) image.Image {
		all := from.Bounds()
		side := min(all.Dx(), all.Dy())
		corner := image.Pt(all.Min.X+(all.Dx()-side)/2, all.Min.Y+(all.Dy()-side)/2)

		return part{from, image.Rectangle{Min: corner, Max: corner.Add(image.Pt(side, side))}}
	})
}

// part is a piece of an image.
type part struct {
	image.Image
	bounds image.Rectangle
}

func (p part) Bounds() image.Rectangle { return p.bounds }

func draw(file io.Reader, crop func(image.Image) image.Image) (drawn []byte, checksum string, err error) {
	raw, err := io.ReadAll(io.LimitReader(file, MaxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("picture: read: %w", err)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || len(raw) > MaxBytes || config.Width < 1 || config.Height < 1 || config.Width > maxPixels/config.Height {
		return nil, "", ErrInvalid
	}
	from, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", ErrInvalid
	}

	var out bytes.Buffer
	if err := png.Encode(&out, shrink(crop(from))); err != nil {
		return nil, "", fmt.Errorf("picture: draw: %w", err)
	}
	sum := sha256.Sum256(out.Bytes())

	return out.Bytes(), hex.EncodeToString(sum[:]), nil
}

// shrink fits an image in a square of size. Each pixel is the average of those that it stands for.
func shrink(from image.Image) image.Image {
	bounds := from.Bounds()
	longest := max(bounds.Dx(), bounds.Dy(), size)
	width, height := max(1, bounds.Dx()*size/longest), max(1, bounds.Dy()*size/longest)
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
