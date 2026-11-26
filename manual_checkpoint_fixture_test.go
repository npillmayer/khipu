package khipu

import (
	"context"
	"testing"

	"github.com/npillmayer/khipu/contracts"
	"github.com/npillmayer/khipu/dimen"
	"github.com/npillmayer/khipu/helpers"
)

// ManualCheckpointFixtureForTest installs one synthetic replacement pair for
// external continuation tests. Authored SHY discovery retains original letters
// on both sides; this fixture also exercises the neutral carry contract for
// empty generated spelling and silent glyphs, without adding a production API.
func ManualCheckpointFixtureForTest(t *testing.T, pre, post string, silent bool) (*Khipu, *Discovery, *Tikray) {
	t.Helper()
	q, _, _ := explicitOwner(nil)
	k, d, err := q.PrepareParagraph(ParagraphInput{Paragraph: preparationParagraph(t, "aéz b c")}, PrepareOptions{Hyphenation: ExplicitHyphenation})
	if err != nil {
		t.Fatal(err)
	}
	source := k.material.shaping.sources[0].source
	in, err := prepareDiscretionaryInput("aéz", source, HyphenationFragment{PreBreak: pre, PostBreak: post, SourceSplit: SourceSplit{3, true}})
	if err != nil {
		t.Fatal(err)
	}
	params := k.material.shaping.contexts[0].params
	pair, err := shapeDiscretionaryInput(context.Background(), in, params, params, func() (contracts.StreamingShaper, error) { return helpers.NewSyntheticStreamingShaper(8) }, contracts.ShapeBufferOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if silent {
		pair.post.glyphs, pair.post.widths = nil, candidateWidths{}
	}
	a, err := makeAlternative(k, 0, 1, 0, pair)
	if err != nil {
		t.Fatal(err)
	}
	d.batches[0] = &AlternativeSet{incarnation: k.ID(), source: 0, positions: 1, alternatives: []*alternative{a}}
	b, err := BindParagraph(k, nil)
	if err != nil {
		t.Fatal(err)
	}
	geometry := LineGeometry{TargetWidth: 100 * dimen.BP}
	p, err := NewTikray(BreakRequest{Binding: b, Discovery: d, Geometry: GeometryRequest{Shape: geometryShapeFunc(func(int32) dimen.DU { return 100 * dimen.BP })}}, []LineDecision{
		{End: BreakBoundary{Kind: DiscretionaryBoundary, Knot: 0, Alternative: a.id}, Geometry: geometry},
		{End: BreakBoundary{Kind: OrdinaryBoundary, Knot: k.KnotCount() - 1}, Geometry: geometry},
	}, PolicyRecord{Algorithm: FirstFitAlgorithm}, BreakDiagnostics{})
	if err != nil {
		t.Fatal(err)
	}
	return k, d, p
}
