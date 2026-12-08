# dimen: dimensions and units

`github.com/npillmayer/khipu/dimen` supplies the signed fixed-point `DU` used for
layout widths, plus `Point` and `Rect` page geometry.

## Start with explicit units

```go
package main

import (
    "fmt"
    "github.com/npillmayer/khipu/dimen"
)

func main() {
    width := 72 * dimen.BP
    fmt.Println(width.Points()) // 72 big points = one inch
    fmt.Println(width == dimen.IN) // true
    box := dimen.Rect{BotR: dimen.Point{X: width, Y: 36 * dimen.BP}}
    fmt.Println(box.Width().Points(), box.Height().Points()) // 72 36
}
```

| Constant | Meaning |
| --- | --- |
| `SP` | One DU; 1/65536 big point |
| `BP` | Big point, 1/72 inch; 65536 DU |
| `PT` | Printer point, approximately 1/72.27 inch; 65291 DU |
| `MM`, `CM`, `IN` | Precomputed physical-unit multipliers; millimetre values are rounded |

CSS pixels are 1/96 inch: 96 CSS px equal 72 BP, and one CSS pixel equals
49152 DU. Convert them explicitly with the rounding appropriate to the value;
a CSS pixel is not a big point.

`Points()` returns **big points**, even if a value was constructed using `PT`.
`String()` prints the raw integer with an `sp` suffix. Font-unit positions from
a shaping backend need its `FontScale.ToDU` conversion first.

## Checked physical conversions

`FromCSSPixels(px, rounding)` and `FromPoints(bp, rounding)` accept signed
float64 inputs, including zero, and return `(DU, error)`. `FromPoints` uses big
(PDF) points, not printer points. Select the rounding for the value's purpose:

| Mode | Meaning | Typical caller policy |
| --- | --- | --- |
| `Nearest` | Nearest DU, halfway away from zero | Physical primitives, including signed margins |
| `Floor` | Toward negative infinity | Nonnegative receiving-width limits |
| `Ceil` | Toward positive infinity | Nonnegative required widths and intrinsic bounds |

Both the exact scaled input and the rounded result must have magnitude below
`Fil`. Invalid modes, nonfinite inputs and out-of-domain values return zero and
an error matching `errors.Is(err, dimen.ErrConversion)`. Negative values are
allowed by the unit API; callers enforce positive fonts, nonnegative sizes and
other property rules before rounding can erase a sign.

Rounding uses the exact binary value supplied as float64. It accounts for
multiplication residuals when scaling lands on an integer or half-integer;
decimal CSS source parsing remains the source module's responsibility. Widen a
float32 input directly; do not narrow a float64 frame first. Convert independent
physical primitives before summing them in a widened integer type. Intrinsic
bounds require their own directed conversion.

`CSSPixels(d)` returns `(float64, error)` and rejects fill sentinels and other
values outside the same physical domain. Its ordinary float64 result round-trips
to the original DU with `FromCSSPixels(..., Nearest)`. It is not an outward
float32 bound. Retained fractional big-point geometry must not be quantized to DU
just to convert units; its CSS-summary boundary remains adapter-owned.

See [the executable example and boundary tests](convert_test.go). The tests use
an independent rational oracle for signed ties, adjacent float32/float64 inputs,
subnormal values and finite-domain boundaries.

## Arithmetic and fill orders

`DU` is an `int32`, with storage range -2147483648 through 2147483647. Ordinary
addition and multiplication do not return overflow errors. Use widened arithmetic
and validate before narrowing; a direct Go float-to-DU cast does not provide
checked rounding. Use the conversion functions above for CSS pixels and big points. When accumulating fractional font advances, preserve fractions until
the completed width and round once (the encoder uses nearest DU, ties away from
zero). Reject nonfinite or out-of-range values before conversion.

Khipu's finite layout values have magnitude below `Fil`, a narrower domain than
raw int32 storage. Positive `Fil`, `Fill`, and `Filll` are ordered stretch
sentinels for glue maxima, not enormous physical widths. `Infinity` is the
largest int32 value and is not a supported fill order. Finite natural widths and
shrink minima must not use these sentinels. See [width allocation](../doc/FREEZE.md#width-allocation).

`Point.Shift` mutates and returns its receiver. `Rect.Width`/`Height` subtract
corners without normalizing reversed rectangles. The paper-size and `Origin`
variables are shared mutable values; copy them before customizing them. Paper
sizes use the literal dimensions listed in [dimen.go](dimen.go). There is no
public string parser.
