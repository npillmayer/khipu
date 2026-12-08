package khipu

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/npillmayer/cords/styled"
	"github.com/npillmayer/khipu/contracts"
	"github.com/npillmayer/khipu/dimen"
	"github.com/npillmayer/khipu/helpers"
)

func TestHardBreakStyleAndFeatureOrigins(t *testing.T) {
	p := preparationParagraph(t, "é\n\nβz")
	b, err := prepareParagraphBoundaries(p)
	if err != nil {
		t.Fatal(err)
	}
	d := preparationDefaults()
	d.Features = []contracts.ShapeFeature{{Tag: [4]byte{'l', 'i', 'g', 'a'}, Value: 1, Start: 1, End: 4}}
	runs, err := prepareMixedRuns(p, helpers.DefaultStyleResolver{}, d, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].source != (runSourceRange{0, 2, 0, 1}) || runs[1].source != (runSourceRange{4, 7, 3, 5}) {
		t.Fatal("original byte/scalar domains", runs)
	}
	if len(runs[0].params.shaping.Features) != 0 || !reflect.DeepEqual(runs[1].params.shaping.Features, []contracts.ShapeFeature{{Tag: [4]byte{'l', 'i', 'g', 'a'}, Value: 1, Start: 0, End: 1}}) {
		t.Fatal("feature origin shifted across LF", runs)
	}
	// LF-only style resolution cannot invoke font selection or coverage. Its
	// source/style remains in the paragraph for typography's later strut policy.
	if _, err = p.Style(intersectionStyle("control"), 2, 4); err != nil {
		t.Fatal(err)
	}
	resolver := preparationResolver(func(s styled.Style, d contracts.ResolvedRunStyle) (contracts.ResolvedRunStyle, error) {
		if s != nil {
			return d, errors.New("control requested a font")
		}
		return d, nil
	})
	runs, err = prepareMixedRuns(p, resolver, preparationDefaults(), b, nil)
	if err != nil || len(runs) != 2 {
		t.Fatal(runs, err)
	}
	controls := paragraphLineFeeds(b)
	if !reflect.DeepEqual(controls, []runSourceRange{{2, 3, 1, 2}, {3, 4, 2, 3}}) {
		t.Fatal(controls)
	}
}

func TestHardBreakCancellationAndAtomicPolicy(t *testing.T) {
	p := preparationParagraph(t, "\n\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s, _ := helpers.NewSyntheticStreamingShaper(0)
	got, err := streamCandidateParagraph(ctx, p, helpers.DefaultStyleResolver{}, preparationDefaults(), *newParameters(), KnotCore{MaxW: dimen.Fill}, s, contracts.ShapeBufferOptions{})
	if got != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(got, err)
	}
	select {
	case _, ok := <-s.Glyphs():
		if ok {
			t.Fatal("published glyph")
		}
	default:
		t.Fatal("stream not closed")
	}
	p = preparationParagraph(t, "\n\ufffcA")
	b, err := prepareParagraphBoundaries(p)
	if err != nil {
		t.Fatal(err)
	}
	atomics, err := prepareAtomicAnchors(p, b, []contracts.AtomicAnchor{{ID: 1, ByteOffset: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err = applyAtomicBoundaries(b, atomics, []AtomicBoundary{{ByteOffset: 1, Action: ProhibitBoundary}}); !errors.Is(err, ErrUnsupportedPolicy) {
		t.Fatal("atomic override erased LF", err)
	}
}
