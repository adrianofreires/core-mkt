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

// TabSize is that of [TabIcon].
const TabSize = 64

// Icon draws the square that a phone or a notification shows for an agency: its logo on white, or the first letter of
// its name on its color, or on the gradient between two. Phones cut the corners, so what matters stays in the middle.
func Icon(size int, name string, logo []byte, from, to color.NRGBA, ink color.Color, letters []byte) ([]byte, error) {
	return square(size, size*62/100, image.White, name, logo, from, to, ink, letters)
}

// TabIcon is [Icon] for the tab of a browser, where nothing cuts the corners: the logo takes the whole square, and
// keeps what is transparent.
func TabIcon(name string, logo []byte, from, to color.NRGBA, ink color.Color, letters []byte) ([]byte, error) {
	return square(TabSize, TabSize, image.Transparent, name, logo, from, to, ink, letters)
}

// square puts the logo in the middle of a square, with its longest side as long as side.
func square(size, side int, behind image.Image, name string, logo []byte, from, to color.NRGBA, ink color.Color, letters []byte) ([]byte, error) {
	icon := image.NewNRGBA(image.Rect(0, 0, size, size))
	if drawn, err := png.Decode(bytes.NewReader(logo)); err == nil {
		scale.Draw(icon, icon.Bounds(), behind, image.Point{}, scale.Src)
		all := drawn.Bounds()
		longest := max(all.Dx(), all.Dy(), 1)
		width, height := max(1, all.Dx()*side/longest), max(1, all.Dy()*side/longest)
		corner := image.Pt((size-width)/2, (size-height)/2)
		scale.CatmullRom.Scale(icon, image.Rectangle{Min: corner, Max: corner.Add(image.Pt(width, height))}, drawn, all, scale.Over, nil)
	} else {
		fill(icon, from, to)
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

// fill goes from one color to the other, from the top corner to the bottom one, as the buttons do.
func fill(icon *image.NRGBA, from, to color.NRGBA) {
	size := icon.Bounds().Dx()
	last := max(2*(size-1), 1)
	between := func(a, b uint8, at int) uint8 { return uint8((int(a)*(last-at) + int(b)*at + last/2) / last) }
	for y := range size {
		for x := range size {
			icon.SetNRGBA(x, y, color.NRGBA{R: between(from.R, to.R, x+y), G: between(from.G, to.G, x+y), B: between(from.B, to.B, x+y), A: 255})
		}
	}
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
