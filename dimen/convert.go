package dimen

import (
	"errors"
	"fmt"
	"math"
)

// Rounding selects how a physical dimension is quantized to integer DU.
// Its directions are mathematical, including for negative values; callers
// choose the appropriate mode for a physical size, minimum or receiving limit.
type Rounding uint8

const (
	// Nearest rounds to the nearest DU, with halfway cases away from zero.
	Nearest Rounding = iota
	// Floor rounds toward negative infinity.
	Floor
	// Ceil rounds toward positive infinity.
	Ceil
)

// ErrConversion identifies an invalid rounding mode, nonfinite input or a value
// outside the physical DU domain. Conversion failures wrap this error and return
// zero. Callers may impose additional restrictions such as nonnegative widths.
var ErrConversion = errors.New("invalid dimension conversion")

const duPerCSSPixel = float64(IN) / 96

// FromCSSPixels converts a signed CSS-pixel value to DU using rounding.
// One CSS pixel is 1/96 inch, or 49152 DU. Both the unrounded physical value
// and the rounded result must have magnitude strictly below Fil. Zero is valid.
// Rounding applies to the exact value of the supplied float64 times the unit
// scale, without an intermediate float32 conversion. Failure returns zero and
// an error wrapping ErrConversion. No CSS parsing or property validation occurs.
func FromCSSPixels(px float64, rounding Rounding) (DU, error) {
	return fromScaled(px, duPerCSSPixel, rounding)
}

// FromPoints converts signed big (PDF) points to DU using rounding.
// One big point is 1/72 inch, or 65536 DU; these are not printer points (PT).
// It has the same finite-domain, zero and error contracts as FromCSSPixels.
func FromPoints(bp float64, rounding Rounding) (DU, error) {
	return fromScaled(bp, float64(BP), rounding)
}

// CSSPixels converts a physical DU value to signed float64 CSS pixels.
// It rejects magnitudes at or beyond Fil, including fill sentinels, returning
// zero and an error wrapping ErrConversion. The result uses ordinary float64
// division, not directed bound rounding; it must not be used as an outward
// float32 width summary. CSSPixels followed by FromCSSPixels with Nearest
// preserves every finite physical DU value.
func CSSPixels(d DU) (float64, error) {
	if d <= -Fil || d >= Fil {
		return 0, fmt.Errorf("%w: DU outside finite physical range", ErrConversion)
	}
	return float64(d) / duPerCSSPixel, nil
}

func fromScaled(value, scale float64, rounding Rounding) (DU, error) {
	if rounding > Ceil {
		return 0, fmt.Errorf("%w: unknown rounding mode %d", ErrConversion, rounding)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("%w: nonfinite input", ErrConversion)
	}
	// The explicit conversion forces float64 rounding, preventing permitted
	// compiler fusion from changing later boundary comparisons.
	product := float64(value * scale)
	limit := float64(Fil)
	if product > limit || product < -limit {
		return 0, fmt.Errorf("%w: value outside finite physical range", ErrConversion)
	}
	// FMA recovers the multiplication residual. Near an integer, half-integer
	// or domain edge it tells which side the exact product occupies, even if
	// the intermediate float64 product rounded onto that boundary. The scales
	// are exact integers; accepted products are bounded by the int32 domain.
	residual := math.FMA(value, scale, -product)
	if product == limit && residual >= 0 || product == -limit && residual <= 0 {
		return 0, fmt.Errorf("%w: value outside finite physical range", ErrConversion)
	}
	var rounded float64
	switch rounding {
	case Nearest:
		rounded = math.Round(product)
		if math.Abs(product-math.Trunc(product)) == .5 {
			if product > 0 && residual < 0 {
				rounded--
			} else if product < 0 && residual > 0 {
				rounded++
			}
		}
	case Floor:
		rounded = math.Floor(product)
		if rounded == product && residual < 0 {
			rounded--
		}
	case Ceil:
		rounded = math.Ceil(product)
		if rounded == product && residual > 0 {
			rounded++
		}
	}
	if rounded <= -limit || rounded >= limit {
		return 0, fmt.Errorf("%w: rounded result outside finite physical range", ErrConversion)
	}
	return DU(rounded), nil
}
