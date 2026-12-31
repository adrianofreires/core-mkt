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
	"sync"
)

const (
	// MaxBytes is the largest file that Draw reads.
	MaxBytes = 2 << 20
	// maxMemory is what an image may take while it is drawn: 40 megapixels, or half of them with 16 bits for each color. A
	// small file can hold an enormous image, and a logo often leaves the program of a designer with 4,000 pixels or more
	// on each side (EM-119).
	maxMemory = 160 << 20
	// size is twice the largest place where an image appears.
	size = 128
)

// drawing lets one image at a time take that memory.
var drawing sync.Mutex

// ErrInvalid refuses a file that is not a PNG or a JPEG within the limits.
var ErrInvalid = errors.New("picture: not a PNG or a JPEG, or too large")

// Draw returns the image of a file as a small PNG, and its SHA-256. Drawing it again drops everything else
// that the file had, such as the place where a photo was taken or a script in disguise.
func Draw(file io.Reader) (drawn []byte, checksum string, err error) {
	return draw(file, func(from image.Image) image.Image { return shrink(from, size, size) })
}

// DrawWide is [Draw] for an image that is printed, such as a letterhead, and may be wide: it fits in width by height.
func DrawWide(file io.Reader, width, height int) (drawn []byte, checksum string, err error) {
	return draw(file, func(from image.Image) image.Image { return shrink(from, width, height) })
}

// DrawFace is [Draw] for the photo of a person: it keeps the square in the middle.
func DrawFace(file io.Reader) (drawn []byte, checksum string, err error) {
	return draw(file, func(from image.Image) image.Image {
		all := from.Bounds()
		side := min(all.Dx(), all.Dy())
		corner := image.Pt(all.Min.X+(all.Dx()-side)/2, all.Min.Y+(all.Dy()-side)/2)

		return shrink(part{from, image.Rectangle{Min: corner, Max: corner.Add(image.Pt(side, side))}}, size, size)
	})
}

// part is a piece of an image.
type part struct {
	image.Image
	bounds image.Rectangle
}

func (p part) Bounds() image.Rectangle { return p.bounds }

func draw(file io.Reader, fit func(image.Image) image.Image) (drawn []byte, checksum string, err error) {
	raw, err := io.ReadAll(io.LimitReader(file, MaxBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("picture: read: %w", err)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || len(raw) > MaxBytes || config.Width < 1 || config.Height < 1 || config.Width > maxMemory/bytesOf(config.ColorModel)/config.Height {
		return nil, "", ErrInvalid
	}
	drawing.Lock()
	defer drawing.Unlock()
	from, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", ErrInvalid
	}

	var out bytes.Buffer
	if err := png.Encode(&out, fit(from)); err != nil {
		return nil, "", fmt.Errorf("picture: draw: %w", err)
	}
	sum := sha256.Sum256(out.Bytes())

	return out.Bytes(), hex.EncodeToString(sum[:]), nil
}

// bytesOf is the most that a pixel takes in memory.
func bytesOf(model color.Model) int {
	switch model {
	case color.RGBA64Model, color.NRGBA64Model:
		return 8
	}

	return 4
}

// shrink fits an image in mostWide by mostTall, and never makes it larger. Each pixel is the average of those that it stands for.
func shrink(from image.Image, mostWide, mostTall int) image.Image {
	bounds := from.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width > mostWide {
		width, height = mostWide, height*mostWide/width
	}
	if height > mostTall {
		width, height = width*mostTall/height, mostTall
	}
	width, height = max(1, width), max(1, height)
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
