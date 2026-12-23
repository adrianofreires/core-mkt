package secondfactor

import (
	"fmt"
	"strings"

	"rsc.io/qr"
)

// quietZone is the empty border that readers need around the code.
const quietZone = 4

// qrCode draws a QR code as the path of an SVG with the given width and height.
func qrCode(content string) (size int, path string, err error) {
	code, err := qr.Encode(content, qr.M)
	if err != nil {
		return 0, "", fmt.Errorf("draw the QR code: %w", err)
	}
	var b strings.Builder
	for y := range code.Size {
		for x := 0; x < code.Size; x++ {
			start := x
			for code.Black(x, y) {
				x++
			}
			if x > start {
				fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", start+quietZone, y+quietZone, x-start, x-start)
			}
		}
	}

	return code.Size + 2*quietZone, b.String(), nil
}
