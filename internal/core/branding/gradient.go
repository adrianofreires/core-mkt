package branding

import "math"

// gradientSteps are the points between the two ends where the text has to be read too.
const gradientSteps = 24

// gradient is what fills a button, from one color to the other, and the text on it.
type gradient struct {
	from, to, ink rgb
}

func (g gradient) css() string {
	return "linear-gradient(135deg," + formatHex(g.from) + "," + formatHex(g.to) + ")"
}

// worst is the lowest contrast of the text along the way. Dark text can be harder to read in the middle than at both
// ends, such as between a red and a green.
func (g gradient) worst() float64 {
	lowest := math.Inf(1)
	from, to := quantized(g.from), quantized(g.to)
	for step := range gradientSteps + 1 {
		lowest = min(lowest, ContrastRatio(between(from, to, float64(step)/gradientSteps), g.ink))
	}

	return lowest
}

func between(from, to rgb, at float64) rgb {
	return rgb{from.r + (to.r-from.r)*at, from.g + (to.g-from.g)*at, from.b + (to.b-from.b)*at}
}

func quantized(c rgb) rgb {
	return rgb{float64(channel(c.r)) / 255, float64(channel(c.g)) / 255, float64(channel(c.b)) / 255}
}

// deriveGradients returns the one of each theme. Both ends have the same text: when one color asks for white and the
// other for dark, it takes the text that changes the two colors less.
func deriveGradients(one, two rgb) (light, dark gradient) {
	first, _, _ := srgbToOKLCH(one)
	second, _, _ := srgbToOKLCH(two)
	white, ink := toward(one, two, whiteTextRGB, TargetContrastRatio), toward(one, two, darkTextRGB, TargetContrastRatio)
	switch bright, other := first >= PerceptualLightnessThreshold, second >= PerceptualLightnessThreshold; {
	case bright && other:
		light = ink
	case !bright && !other:
		light = white
	case moved(one, ink.from)+moved(two, ink.to) <= moved(one, white.from)+moved(two, white.to):
		light = ink
	default:
		light = white
	}
	dark = light
	if min(ContrastRatio(light.from, darkBaseRGB), ContrastRatio(light.to, darkBaseRGB)) < minimumOnSurface {
		dark = toward(one, two, darkTextRGB, lighterOnDark)
	}

	return light, dark
}

// toward changes the lightness of the two colors, and nothing else, until the text can be read on all the way.
func toward(one, two, ink rgb, target float64) gradient {
	calibrate := calibrateDown
	if ink == darkTextRGB {
		calibrate = calibrateUp
	}
	g := gradient{ink: ink}
	for {
		g.from, g.to = reach(one, ink, target, calibrate), reach(two, ink, target, calibrate)
		if g.worst() >= 4.5 || target > 14 {
			return g
		}
		target += 0.25
	}
}

func reach(c, ink rgb, target float64, calibrate func(L, C, H float64, against rgb, target float64) rgb) rgb {
	if ContrastRatio(c, ink) >= target {
		return c
	}
	L, C, H := srgbToOKLCH(c)

	return calibrate(L, C, H, ink, target)
}

func moved(from, to rgb) float64 {
	before, _, _ := srgbToOKLCH(from)
	after, _, _ := srgbToOKLCH(to)

	return math.Abs(after - before)
}
