package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // Decodes what people send.
	"image/jpeg"
	"image/png"
	"io"

	scale "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // As above.
)

const (
	// MaxThumbnailBytes is the largest file that Thumbnail reads. It has it in memory.
	MaxThumbnailBytes = 40 << 20
	// thumbnailPixels are those of a photo of 40 megapixels, which takes up to 160 MB of memory.
	thumbnailPixels = 40 << 20
	// thumbnailSize is twice the largest place where one appears.
	thumbnailSize = 480
)

// ErrTooLarge refuses an image that is right, but takes too much memory.
var ErrTooLarge = errors.New("picture: too large to draw")

// Thumbnail returns a small copy of an image, the way that its camera says it goes, and its media type. It returns
// ErrInvalid for what is not a PNG, a JPEG, a GIF, or a WebP, and ErrTooLarge.
func Thumbnail(file io.Reader) (drawn []byte, kind string, err error) {
	raw, err := io.ReadAll(io.LimitReader(file, MaxThumbnailBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("picture: read: %w", err)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width < 1 || config.Height < 1 {
		return nil, "", ErrInvalid
	}
	if len(raw) > MaxThumbnailBytes || config.Width > thumbnailPixels/config.Height {
		return nil, "", ErrTooLarge
	}
	from, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", ErrInvalid
	}
	bounds := from.Bounds()
	longest := max(bounds.Dx(), bounds.Dy(), thumbnailSize)
	small := image.NewNRGBA(image.Rect(0, 0, max(1, bounds.Dx()*thumbnailSize/longest), max(1, bounds.Dy()*thumbnailSize/longest)))
	scale.CatmullRom.Scale(small, small.Bounds(), from, bounds, scale.Src, nil)
	if format == "jpeg" {
		small = turn(small, orientation(raw))
	}

	var out bytes.Buffer
	if small.Opaque() {
		kind, err = "image/jpeg", jpeg.Encode(&out, small, &jpeg.Options{Quality: 82})
	} else {
		kind, err = "image/png", png.Encode(&out, small)
	}
	if err != nil {
		return nil, "", fmt.Errorf("picture: draw: %w", err)
	}

	return out.Bytes(), kind, nil
}

// orientation reads from the EXIF of a JPEG how the camera was held, from 1 to 8. Anything strange is 1.
func orientation(raw []byte) int {
	for at := 2; at+4 <= len(raw) && raw[at] == 0xFF && raw[at+1] != 0xDA; {
		size := int(binary.BigEndian.Uint16(raw[at+2:]))
		end := at + 2 + size
		if size < 2 || end > len(raw) {
			break
		}
		if body := raw[at+4 : end]; raw[at+1] == 0xE1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")) {
			return orientationIn(body[6:])
		}
		at = end
	}

	return 1
}

func orientationIn(tiff []byte) int {
	var order binary.ByteOrder = binary.BigEndian
	if bytes.HasPrefix(tiff, []byte("II")) {
		order = binary.LittleEndian
	}
	if len(tiff) < 8 {
		return 1
	}
	first := int(order.Uint32(tiff[4:]))
	if first < 8 || first > len(tiff)-2 {
		return 1
	}
	for i := range int(order.Uint16(tiff[first:])) {
		entry := first + 2 + i*12
		if entry+12 > len(tiff) {
			break
		}
		if order.Uint16(tiff[entry:]) == 0x0112 {
			if value := int(order.Uint16(tiff[entry+8:])); value >= 1 && value <= 8 {
				return value
			}
		}
	}

	return 1
}

// turn draws an image as the camera was held.
func turn(from *image.NRGBA, way int) *image.NRGBA {
	if way == 1 {
		return from
	}
	w, h := from.Bounds().Dx(), from.Bounds().Dy()
	to := image.NewNRGBA(image.Rect(0, 0, w, h))
	if way >= 5 {
		to = image.NewNRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			toX, toY := x, y
			switch way {
			case 2:
				toX = w - 1 - x
			case 3:
				toX, toY = w-1-x, h-1-y
			case 4:
				toY = h - 1 - y
			case 5:
				toX, toY = y, x
			case 6:
				toX, toY = h-1-y, x
			case 7:
				toX, toY = h-1-y, w-1-x
			case 8:
				toX, toY = y, w-1-x
			}
			to.SetNRGBA(toX, toY, from.NRGBAAt(x, y))
		}
	}

	return to
}
