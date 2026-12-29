package picture

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"unicode"
	"unicode/utf8"

	scale "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// IconSizes are those of [Icon], in pixels.
var IconSizes = []int{180, 192, 512}

// Icon draws the square that a phone or a notification shows for an agency: its logo on white, or the first letter of
// its name on its color. Phones cut the corners, so what matters stays in the middle.
func Icon(size int, name string, logo []byte, back, ink color.Color, letters []byte) ([]byte, error) {
	icon := image.NewNRGBA(image.Rect(0, 0, size, size))
	if from, err := png.Decode(bytes.NewReader(logo)); err == nil {
		scale.Draw(icon, icon.Bounds(), image.White, image.Point{}, scale.Src)
		side, all := size*62/100, from.Bounds()
		longest := max(all.Dx(), all.Dy(), 1)
		width, height := all.Dx()*side/longest, all.Dy()*side/longest
		corner := image.Pt((size-width)/2, (size-height)/2)
		scale.CatmullRom.Scale(icon, image.Rectangle{Min: corner, Max: corner.Add(image.Pt(width, height))}, from, all, scale.Over, nil)
	} else {
		scale.Draw(icon, icon.Bounds(), image.NewUniform(back), image.Point{}, scale.Src)
		if err := write(icon, initial(name), ink, letters); err != nil {
			return nil, err
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, icon); err != nil {
		return nil, fmt.Errorf("picture: draw an icon: %w", err)
	}

	return out.Bytes(), nil
}

func initial(name string) string {
	first, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(name, func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) }))
	if first == utf8.RuneError {
		return ""
	}

	return string(unicode.ToUpper(first))
}

func write(icon *image.NRGBA, letter string, ink color.Color, letters []byte) error {
	parsed, err := opentype.Parse(letters)
	if err != nil {
		return fmt.Errorf("picture: read the font: %w", err)
	}
	size := icon.Bounds().Dx()
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: float64(size) * 0.5, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return fmt.Errorf("picture: read the font: %w", err)
	}
	defer face.Close()
	bounds, _ := font.BoundString(face, letter)
	middle := fixed.I(size) / 2
	pen := font.Drawer{Dst: icon, Src: image.NewUniform(ink), Face: face, Dot: fixed.Point26_6{X: middle - (bounds.Min.X+bounds.Max.X)/2, Y: middle - (bounds.Min.Y+bounds.Max.Y)/2}}
	pen.DrawString(letter)

	return nil
}
