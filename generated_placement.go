package khipu

import (
	"fmt"
	"slices"

	"github.com/npillmayer/uax/bidi"
)

// placeGenerated completes a partial knot ordering without moving or changing
// the knots themselves. A leading box attaches at paragraph inline-start and
// the validated trailer or source-backed LF at inline-end. These edges follow
// paragraph direction, never the first or last text run. Leading and fill
// widths are untouched.
//
// paragraphDir must be the direction used to resolve the source paragraph.
// visualLines supplies it from ResolvedLevels.ParagraphDirection(). Do not infer
// it from text runs, DirectionAt, or the owner's independent Params.BidiDir.
//
// LF is source-backed but unpainted; it needs no segment-derived position.
// Unknown zero-source knots and zero-source fragments have no attachment
// contract and fail atomically. LeftSkip/RightSkip are external breaker inputs,
// not materialized knots; this stage neither creates nor places them. The
// returned indices own their slice; input orderings and logical lines remain
// unchanged, including on failure. This is ordering, not width allocation.
func (line logicalLine) placeGenerated(order *knotOrdering, paragraphDir bidi.Direction) ([]int, error) {
	bad := func(reason string) ([]int, error) {
		return nil, fmt.Errorf("%w: generated placement: %s", ErrIllegalArguments, reason)
	}
	if order == nil || (paragraphDir != bidi.LeftToRight && paragraphDir != bidi.RightToLeft) {
		return bad("missing ordering or invalid paragraph direction")
	}
	seen := make([]bool, len(line.knots))
	fill, leading, control := -1, -1, -1
	for group, indices := range [][]int{order.visual, order.unresolved} {
		for _, i := range indices {
			if i < 0 || i >= len(seen) || seen[i] {
				return bad("invalid or duplicate knot index")
			}
			seen[i] = true
			k := line.knots[i]
			if group == 0 {
				if k.paragraphFill || k.source.byteStart >= k.source.byteEnd {
					return bad("source-less knot already in visual mapping")
				}
				continue
			}
			if k.core.Kind == KTHardBreak {
				if control >= 0 || i != len(line.knots)-1 || k.origin != line.breakpoint || k.box != 0 || k.fragment != logicalOriginal || k.paragraphFill || k.core.W != 0 || k.core.IsDiscardable() || k.core.Penalty != MaxMerit {
					return bad("invalid hard break")
				}
				control = i
				continue
			}
			if k.generated != 0 {
				if leading >= 0 || k.origin != 0 || k.core.Kind != KTGenerated || k.core.Len != 0 || k.source != (runSourceRange{}) || k.fragment != logicalOriginal || k.box != 0 || k.paragraphFill {
					return bad("invalid leading item")
				}
				leading = i
				continue
			}
			if !k.paragraphFill || fill >= 0 || i != len(line.knots)-1 || k.origin != line.breakpoint ||
				k.fragment != logicalOriginal || k.box != 0 || k.core.Kind != KTGlue ||
				k.core.IsDiscardable() || k.core.Penalty > MaxMerit || k.core.Len != 0 ||
				k.source.byteStart != line.byteEnd || k.source.byteEnd != line.byteEnd {
				return bad("unrecognized or invalid generated material")
			}
			fill = i
		}
	}
	if slices.Contains(seen, false) {
		return bad("incomplete knot mapping")
	}
	result := make([]int, 0, len(line.knots))
	if control >= 0 && paragraphDir == bidi.RightToLeft {
		result = append(result, control)
	}
	if fill >= 0 && paragraphDir == bidi.RightToLeft {
		result = append(result, fill)
	}
	if leading >= 0 && paragraphDir == bidi.LeftToRight {
		result = append(result, leading)
	}
	result = append(result, order.visual...)
	if leading >= 0 && paragraphDir == bidi.RightToLeft {
		result = append(result, leading)
	}
	if fill >= 0 && paragraphDir == bidi.LeftToRight {
		result = append(result, fill)
	}
	if control >= 0 && paragraphDir == bidi.LeftToRight {
		result = append(result, control)
	}
	return result, nil
}
