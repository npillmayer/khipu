package khipu

import (
	"github.com/npillmayer/khipu/contracts"
	"github.com/npillmayer/khipu/dimen"
)

// LeadingBox is one non-discardable generated item before source text. Advance
// includes any retained following gap. Unless NoWrapAfter is set, a soft break
// follows it; none precedes it. It has no source bytes or shaping and attaches
// at paragraph inline-start. Source hard breaks remain mandatory.
// Preparation copies it; its finite nonnegative advance cannot change on resume.
type LeadingBox struct {
	ID      contracts.GeneratedID
	Advance dimen.DU
	// NoWrapAfter suppresses only the generated item's following soft break.
	// This is separate from WhitespacePolicy, whose ranges address source bytes.
	NoWrapAfter bool
}

func (b LeadingBox) valid() bool { return b.ID != 0 && b.Advance >= 0 && b.Advance < dimen.Fil }

func (m *preparedMaterial) prependLeading(b LeadingBox) {
	old := m.planes
	m.planes = knotPlanes{}
	penalty := Penalty(0)
	// A generated-only paragraph ends with this line, including overflow.
	// An optional cut before its trailer would invent an empty second line.
	if b.NoWrapAfter || m.paragraph.Raw().Len() == 0 {
		penalty = MaxPenalty
	}
	m.planes.append(KnotCore{Penalty: penalty, Kind: KTGenerated, Pos: m.paragraph.Offset, W: b.Advance, MinW: b.Advance, MaxW: b.Advance})
	for i := range old.kind {
		m.planes.append(old.knot(i))
	}
	m.boxRefs = append([]shapedBoxID{0}, m.boxRefs...)
	m.shaping.sources = append([]knotSource{{generated: b.ID}}, m.shaping.sources...)
}

// Generated returns the identity of a frozen leading box, independently of
// source-backed atomics and glyphs. The returned identity has no font ownership.
func (f *FrozenKhipu) Generated(i int) (contracts.GeneratedID, bool) {
	if i < 0 || i >= f.KnotCount() {
		return 0, false
	}
	id := f.origins[i].generated
	return id, id != 0
}
