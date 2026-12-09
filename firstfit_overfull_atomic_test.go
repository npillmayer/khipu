package khipu_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/npillmayer/cords/styled"
	"github.com/npillmayer/khipu"
	"github.com/npillmayer/khipu/contracts"
	"github.com/npillmayer/khipu/dimen"
	"github.com/npillmayer/khipu/helpers"
	"github.com/npillmayer/khipu/linebreak"
	"github.com/npillmayer/khipu/linebreak/firstfit"
	"github.com/npillmayer/uax/bidi"
)

func TestFirstFitCarriedOverfullAtomic(t *testing.T) {
	// Five-BP text cells and zero skips: the prefix fits, the atom cannot,
	// and the suffix fits separately. Carrying the atom after committing the
	// prefix must reconsider the permitted endpoint after its following space,
	// consuming that discarded space without attaching the suffix word.
	const width = 20 * dimen.BP
	for _, prefix := range []string{"", "a "} {
		for _, excess := range []dimen.DU{1, 10 * dimen.BP} {
			t.Run(fmt.Sprintf("prefix=%q/excess=%d", prefix, excess), func(t *testing.T) {
				source := prefix + "\uFFFC z"
				text := styled.TextFromString(source)
				para, err := styled.ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
				if err != nil {
					t.Fatal(err)
				}
				owner := khipu.NewKhipukamayuq(khipu.Config{Streaming: &khipu.StreamingConfig{
					Resolver: helpers.DefaultStyleResolver{}, Defaults: contracts.ResolvedRunStyle{Font: helpers.NewSyntheticFont(), EmSize: 10 * dimen.BP},
					NewShaper: func() (contracts.StreamingShaper, error) { return helpers.NewSyntheticStreamingShaper(8) },
				}})
				at := uint64(len(prefix))
				material, discovery, err := owner.PrepareParagraph(khipu.ParagraphInput{Paragraph: para, Atomics: []contracts.AtomicAnchor{{ID: 1, ByteOffset: at}}}, khipu.PrepareOptions{Hyphenation: khipu.NoHyphenation})
				if err != nil {
					t.Fatal(err)
				}
				binding, err := khipu.BindParagraph(material, []khipu.AtomicAdvance{{ID: 1, Advance: width + excess}})
				if err != nil {
					t.Fatal(err)
				}
				request := khipu.BreakRequest{Binding: binding, Discovery: discovery, Geometry: khipu.GeometryRequest{Shape: linebreak.RectangularParShape(width)}}
				plan, err := firstfit.BreakParagraph(request, nil)
				if err != nil {
					t.Fatal(err)
				}
				frozen, err := khipu.Freeze(plan)
				if err != nil {
					t.Fatal(err)
				}
				atomLine := 0
				want := []khipu.ByteRange{{Start: at, End: at + 4}, {Start: at + 4, End: uint64(len(source))}}
				if prefix != "" {
					atomLine = 1
					want = append([]khipu.ByteRange{{End: at}}, want...)
				}
				if frozen.LineCount() != len(want) {
					t.Fatalf("carried atom swallowed following text: %d lines, want %d", frozen.LineCount(), len(want))
				}
				for i, span := range want {
					line, _ := frozen.Line(i)
					if line.Source != span || line.TargetWidth != width {
						t.Fatal("source/target", i, line, span)
					}
					if i == atomLine {
						if line.Fit != khipu.FitOverfull || line.Width != width+excess || line.Residual != -excess {
							t.Fatal("lost exact atomic overflow", line)
						}
						if line.KnotCount != 1 {
							t.Fatal("atom line contains other material", line)
						}
						id, ok := frozen.Atomic(line.FirstKnot)
						if !ok || id != 1 {
							t.Fatal("lost atomic identity")
						}
					} else if line.Fit == khipu.FitOverfull {
						t.Fatal("avoidable text overflow", line)
					}
				}
				if prefix != "" {
					request.Prefix, err = khipu.Checkpoint(plan, 1)
					if err != nil {
						t.Fatal(err)
					}
					resumed, err := firstfit.ContinueParagraph(request, nil)
					if err != nil {
						t.Fatal(err)
					}
					next, err := khipu.Freeze(resumed)
					if err != nil {
						t.Fatal(err)
					}
					if next.LineCount() != frozen.LineCount() {
						t.Fatal("continuation skipped the atomic endpoint")
					}
					for i := 0; i < next.LineCount(); i++ {
						a, _ := next.Line(i)
						b, _ := frozen.Line(i)
						if !reflect.DeepEqual(a, b) {
							t.Fatal("continuation changed retained source or geometry", i, a, b)
						}
					}
				}
			})
		}
	}
}
