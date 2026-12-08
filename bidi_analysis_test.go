package khipu

import (
	"github.com/npillmayer/uax/bidi"
	"slices"
)

func snapshotBidi(a *bidi.Analysis) any {
	return struct {
		Segments   []bidi.Segment
		Separators []bidi.Separator
		Direction  bidi.Direction
	}{slices.Collect(a.LogicalSegments()), slices.Collect(a.Separators()), a.ParagraphDirection()}
}
