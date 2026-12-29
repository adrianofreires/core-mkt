package picture

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestAThumbnailIsAsTheCameraWasHeld(t *testing.T) {
	// Red on the left, and blue on the right.
	photo := image.NewRGBA(image.Rect(0, 0, 1200, 600))
	for x := range 1200 {
		for y := range 600 {
			photo.Set(x, y, color.RGBA{R: 255, A: 255})
			if x >= 600 {
				photo.Set(x, y, color.RGBA{B: 255, A: 255})
			}
		}
	}
	var file bytes.Buffer
	if err := jpeg.Encode(&file, photo, nil); err != nil {
		t.Fatal(err)
	}
	// Orientation 6: the camera was turned, so what is on the left goes to the top.
	exif := "\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"
	turned := "\xff\xd8" + exif + file.String()[2:]
	for _, one := range []struct {
		file          string
		width, height int
	}{{file.String(), 480, 240}, {turned, 240, 480}} {
		drawn, kind, err := Thumbnail(strings.NewReader(one.file))
		if err != nil || kind != "image/jpeg" {
			t.Fatal(kind, err)
		}
		got, _, err := image.Decode(bytes.NewReader(drawn))
		if err != nil || got.Bounds().Dx() != one.width || got.Bounds().Dy() != one.height {
			t.Fatalf("%v, %v", got.Bounds(), err)
		}
		if r, _, b, _ := got.At(5, 5).RGBA(); r < 0xE000 || b > 0x2000 {
			t.Error("the red part is not at the start")
		}
		if r, _, b, _ := got.At(one.width-5, one.height-5).RGBA(); b < 0xE000 || r > 0x2000 {
			t.Error("the blue part is not at the end")
		}
	}
}

func TestAThumbnailKeepsWhatIsTransparent(t *testing.T) {
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewNRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	if drawn, kind, err := Thumbnail(&file); err != nil || kind != "image/png" || len(drawn) == 0 {
		t.Error(kind, err)
	}
}

func TestAThumbnailRefusesWhatIsNoImage(t *testing.T) {
	for _, file := range []string{"", "hello", "\xff\xd8\xff\xe1\xff\xff", "<svg/>"} {
		if _, _, err := Thumbnail(strings.NewReader(file)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", file, err)
		}
	}
}
