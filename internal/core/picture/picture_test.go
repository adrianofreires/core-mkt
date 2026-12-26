package picture

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestAPictureIsDrawnAgainInASmallSize(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 600, 200))
	for x := range 600 {
		for y := range 200 {
			photo.Set(x, y, color.RGBA{200, 40, 40, 255})
		}
	}
	var file bytes.Buffer
	if err := jpeg.Encode(&file, photo, nil); err != nil {
		t.Fatal(err)
	}
	file.WriteString("<script>alert(1)</script>")

	drawn, checksum, err := Draw(&file)
	if err != nil {
		t.Fatal(err)
	}
	logo, err := png.Decode(bytes.NewReader(drawn))
	if err != nil || checksum != fmt.Sprintf("%x", sha256.Sum256(drawn)) {
		t.Fatalf("got the checksum %q, %v", checksum, err)
	}
	r, g, _, a := logo.At(64, 20).RGBA()
	if got := logo.Bounds().Size(); got != (image.Point{X: 128, Y: 42}) || r>>8 < 190 || g>>8 > 50 || a != 0xffff {
		t.Errorf("got %v with the color %d %d %d", got, r>>8, g>>8, a>>8)
	}
	if bytes.Contains(drawn, []byte("script")) {
		t.Error("the logo kept what came after the image")
	}

	// A small one keeps its size and what is transparent.
	file.Reset()
	if err := png.Encode(&file, image.NewNRGBA(image.Rect(0, 0, 10, 20))); err != nil {
		t.Fatal(err)
	}
	if drawn, _, err = Draw(&file); err != nil {
		t.Fatal(err)
	}
	if logo, _ = png.Decode(bytes.NewReader(drawn)); logo.Bounds().Dx() != 10 {
		t.Errorf("got %v", logo.Bounds())
	} else if _, _, _, a := logo.At(1, 1).RGBA(); a != 0 {
		t.Error("the logo lost its transparency")
	}
}

func TestAFileThatIsNotAPictureIsRefused(t *testing.T) {
	var valid bytes.Buffer
	if err := png.Encode(&valid, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	// The header promises 60,000 by 60,000 pixels, which would take gigabytes of memory.
	bomb := bytes.Clone(valid.Bytes())
	binary.BigEndian.PutUint32(bomb[16:], 60000)
	binary.BigEndian.PutUint32(bomb[20:], 60000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))

	for name, file := range map[string]string{
		"empty":     "",
		"svg":       `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"cut":       valid.String()[:40],
		"bomb":      string(bomb),
		"too large": valid.String() + strings.Repeat("x", MaxBytes),
	} {
		if _, _, err := Draw(strings.NewReader(file)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
