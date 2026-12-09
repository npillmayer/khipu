package khipu

import (
	"fmt"
	"sort"
)

// WhitespacePolicy supplies already-resolved layout facts in paragraph-relative
// UTF-8 bytes. It does not normalize source, interpret CSS or change shaping runs.
// Its zero value retains ordinary trimming, resolver spacing and Unicode wrapping.
// Preparation consumes the slices without retaining them.
type WhitespacePolicy struct {
	Ranges     []WhitespaceRange
	Boundaries []WrapBoundary
}

// WhitespaceRange is a nonempty half-open scalar-aligned range. Ranges must be
// ordered and disjoint; uncovered bytes use the ordinary policy. PreserveSpaces
// retains U+0020 at line edges with fixed shaper-derived advances, overriding
// resolver elasticity. NoWrap independently suppresses optional boundaries after
// scalars in the range, including discretionary replacements. Neither affects LF.
// A shaped cluster is indivisible: if it contains a preserved space, its entire
// whitespace advance is fixed and retained. Policy changes do not split shaping.
type WhitespaceRange struct {
	Start, End             uint64
	PreserveSpaces, NoWrap bool
}

// WrapBoundary overrides optional wrapping permission at one interior scalar
// boundary (sorted and unique). Wrap=true restores the underlying Unicode/atomic
// permission; it never creates an opportunity or splits a shaped cluster. This
// allows callers to resolve mixed-scope joins without exposing their style tree.
// Mandatory boundaries remain mandatory. NoWrap takes precedence over atomic
// AllowBoundary unless an explicit WrapBoundary permits that position.
type WrapBoundary struct {
	ByteOffset uint64
	Wrap       bool
}

// Compile permissions after atomic overrides, before shaping. The original
// soft-hyphen and whitespace identities remain intact for shaping/source/bidi.
func applyWhitespacePolicy(bounds []sourceBoundary, policy WhitespacePolicy) error {
	length := uint64(0)
	if len(bounds) > 0 {
		length = bounds[len(bounds)-1].byteEnd
	}
	index := func(pos uint64) (int, bool) {
		if pos == 0 {
			return -1, true
		}
		i := sort.Search(len(bounds), func(i int) bool { return bounds[i].byteEnd >= pos })
		return i, i < len(bounds) && bounds[i].byteEnd == pos
	}
	bad := func() error {
		return fmt.Errorf("%w: invalid whitespace policy range or boundary", ErrIllegalArguments)
	}
	var prev uint64
	for _, r := range policy.Ranges {
		a, ok := index(r.Start)
		b, endOK := index(r.End)
		if !ok || !endOK || r.Start >= r.End || r.Start < prev || r.End > length {
			return bad()
		}
		for i := a + 1; i <= b; i++ {
			bounds[i].preserveSpace = r.PreserveSpaces && bounds[i].space
			bounds[i].noWrap = r.NoWrap
		}
		prev = r.End
	}
	prev = 0
	for _, b := range policy.Boundaries {
		i, ok := index(b.ByteOffset)
		if !ok || b.ByteOffset <= prev || b.ByteOffset >= length {
			return bad()
		}
		bounds[i].noWrap = !b.Wrap
		prev = b.ByteOffset
	}
	for i := range bounds {
		if bounds[i].noWrap && bounds[i].penalty > MaxMerit {
			bounds[i].penalty = MaxPenalty
		}
	}
	return nil
}

func optionalWrapAllowed(bounds []sourceBoundary, offset uint64) bool {
	i := sort.Search(len(bounds), func(i int) bool { return bounds[i].byteEnd >= offset })
	return i < len(bounds) && bounds[i].byteEnd == offset && !bounds[i].noWrap
}
