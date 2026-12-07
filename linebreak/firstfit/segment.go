package firstfit

import (
	"github.com/npillmayer/khipu"
	"github.com/npillmayer/khipu/linebreak"
)

// segmentState measures the current line, including an optional post-break
// replacement seed. After an ordinary checkpoint is committed, unaccepted
// source is rescanned against the new line rather than carried as aggregate width.
type segmentState struct {
	length, leadingTrim, trailingTrim linebreak.WSS
	seenContent                       bool
}

func (s segmentState) segmentState() segmentState { return s }

type lineItemClass uint8

const (
	licContent lineItemClass = iota
	licTrimDiscardable
	licRetainedNeutral
)

func classifyLineItem(k khipu.KnotCore) lineItemClass {
	if k.IsDiscardable() {
		return licTrimDiscardable
	}
	if k.IsContent() {
		return licContent
	}
	return licRetainedNeutral
}

func (s *segmentState) append(k khipu.KnotCore) {
	w := linebreak.WSS{}.SetFromKnot(k)
	cls := classifyLineItem(k)
	s.appendToState(w, cls)
}

// appendToState advances the visible bookkeeping of the current line. Leading
// discardables accumulate until visible content arrives; afterwards discardable
// material becomes trailing trim at the candidate breakpoint.
func (s *segmentState) appendToState(w linebreak.WSS, cls lineItemClass) {
	s.length = s.length.Add(w)
	switch cls {
	case licTrimDiscardable:
		if s.seenContent {
			s.trailingTrim = s.trailingTrim.Add(w)
		} else {
			s.leadingTrim = s.leadingTrim.Add(w)
		}
	case licContent:
		s.seenContent = true
		s.trailingTrim = linebreak.WSS{}
	}
}

// width returns the effective width of the current candidate line after
// trimming discardable material at both edges and adding paragraph side skips.
func (s *segmentState) width(params khipu.Params) linebreak.WSS {
	segw := s.length.Subtract(s.leadingTrim)
	segw = segw.Subtract(s.trailingTrim)
	segw = segw.Add(linebreak.WSS{}.SetFromKnot(params.LeftSkip))
	segw = segw.Add(linebreak.WSS{}.SetFromKnot(params.RightSkip))
	return segw
}

// clear starts an unseeded line; accepted material is already in the plan.
func (s *segmentState) clear() { *s = segmentState{} }

// segmentSeedFromKnot creates the initial state of the next line after a
// chosen discretionary break. The new line starts with the post-break fragment
// already present, so it can continue to accumulate physical knots normally.
func segmentSeedFromKnot(k khipu.KnotCore) segmentState {
	var seg segmentState
	seg.append(k)
	return seg
}
