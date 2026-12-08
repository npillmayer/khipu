package khipu

import "fmt"

// paragraphLineFeeds derives control occurrences from the original source scan.
// EOF's penalty is deliberately not a control. Other Unicode separators retain
// their existing analysis; this operation implements source-backed LF only.
func paragraphLineFeeds(boundaries []sourceBoundary) []runSourceRange {
	var result []runSourceRange
	var start uint64
	for i, b := range boundaries {
		if b.lineFeed {
			result = append(result, runSourceRange{start, b.byteEnd, uint64(i), uint64(i + 1)})
		}
		start = b.byteEnd
	}
	return result
}

// LF separates shaping spans, unlike soft hyphens. Preserve the full original
// style domain for feature intersection and leave all scalar/byte origins intact.
// Run exclusion happens before style resolution, face checks and shaping. A
// control-only style therefore cannot cause a glyph coverage/font request here.
func excludeLineFeedIntersections(items []runIntersection, boundaries []sourceBoundary) []runIntersection {
	if len(boundaries) == 0 {
		return items
	}
	var result []runIntersection
	for _, item := range items {
		for i := item.source.scalarStart; i < item.source.scalarEnd; i++ {
			if !boundaries[i].lineFeed {
				continue
			}
			if item.source.scalarStart < i {
				prefix := item
				prefix.source.byteEnd, prefix.source.scalarEnd = boundaries[i].byteEnd-1, i
				result = append(result, prefix)
			}
			item.source.byteStart, item.source.scalarStart = boundaries[i].byteEnd, i+1
		}
		if item.source.scalarStart < item.source.scalarEnd {
			result = append(result, item)
		}
	}
	return result
}

// pushHardBreak inserts source material independently of glyph production. It
// stays separate even beside another control, atomic item or a silent run.
func (a *candidateKnotAccumulator) pushHardBreak(s runSourceRange) error {
	if a.err != nil {
		return a.err
	}
	if a.closed || s.scalarStart < a.lastEnd || s.scalarEnd != s.scalarStart+1 || s.scalarEnd > uint64(len(a.boundaries)) ||
		!a.boundaries[s.scalarStart].lineFeed || s.byteStart != a.byteAt(s.scalarStart) || s.byteEnd != a.byteAt(s.scalarEnd) {
		return a.fail(fmt.Errorf("%w: invalid hard-break source", ErrIllegalArguments))
	}
	b, err := a.gapBoundary(a.lastEnd, s.scalarStart)
	if err != nil {
		return a.fail(err)
	}
	if err := a.flush(b); err != nil {
		return a.fail(err)
	}
	a.result = append(a.result, candidateKnot{
		core:   KnotCore{Kind: KTHardBreak, Pos: a.para.Offset + s.byteStart, Len: 1, Penalty: MaxMerit},
		source: s, breakAfter: a.boundaries[s.scalarStart],
	})
	a.lastEnd = s.scalarEnd
	return nil
}

// Paragraphs end at generated fill or an already terminating LF. Keeping the
// latter as the final source item avoids an extra EOF-only breakpoint/line.
func validParagraphEnd(core KnotCore, source knotSource, offset, end uint64) bool {
	if core.IsDiscardable() || core.Penalty > MaxMerit || source.atomic != 0 || source.generated != 0 {
		return false
	}
	s := source.source
	if core.Kind == KTHardBreak {
		return core.W == 0 && core.MinW == 0 && core.MaxW == 0 && core.Len == 1 &&
			core.Pos == offset+s.byteStart && s.byteEnd == s.byteStart+1 && s.byteEnd == end &&
			s.scalarEnd == s.scalarStart+1 && source.breakAfter.byteEnd == end
	}
	return core.Kind == KTGlue && core.Len == 0 && core.Pos == offset+end && s.byteStart == end && s.byteEnd == end
}
