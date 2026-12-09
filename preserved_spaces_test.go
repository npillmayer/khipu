package khipu_test

import (
	"context"
	"fmt"
	"io"
	"math"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/npillmayer/cords/styled"
	"github.com/npillmayer/khipu"
	"github.com/npillmayer/khipu/contracts"
	"github.com/npillmayer/khipu/dimen"
	"github.com/npillmayer/khipu/helpers"
	"github.com/npillmayer/khipu/linebreak"
	"github.com/npillmayer/khipu/linebreak/firstfit"
	"github.com/npillmayer/khipu/linebreak/knuthplass"
	"github.com/npillmayer/uax/bidi"
)

// Deliberately non-nominal space width, delivered with repeated anchors. This
// rules out counting characters, substituting NBSP or reading a nominal metric.
// Producer operations are serialized by khipu; Finish is called after joining it.
type preShaper struct {
	out          chan contracts.ShapedGlyph
	next         uint32
	closed       bool
	seen         *strings.Builder
	spaceAdvance int32
}

func (s *preShaper) CheckFace(contracts.FontFace) error   { return nil }
func (s *preShaper) Glyphs() <-chan contracts.ShapedGlyph { return s.out }
func (s *preShaper) Err() error                           { return nil }
func (s *preShaper) SetInitialCluster(n uint32) error     { s.next = n; return nil }
func (s *preShaper) Finish() error {
	if !s.closed {
		s.closed = true
		close(s.out)
	}
	return nil
}
func (s *preShaper) Shape(ctx context.Context, p contracts.ShapeParams, r contracts.RuneReader, _ contracts.ShapeBufferOptions) error {
	for {
		c, _, e := r.ReadRune()
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
		if c == '\n' || c == '\t' || c == '\u00ad' || c == '\u00a0' {
			return fmt.Errorf("unexpected shaping input %U", c)
		}
		s.seen.WriteRune(c)
		advances := []int32{500}
		if c == ' ' {
			advances = []int32{s.spaceAdvance / 2, s.spaceAdvance - s.spaceAdvance/2}
		}
		for _, a := range advances {
			g := contracts.ShapedGlyph{GlyphID: uint32(c) + 1, Cluster: s.next, XAdvance: a}
			select {
			case s.out <- g:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		s.next++
	}
}

type preHyphenator func(string, *khipu.Params) ([]khipu.HyphenationFragment, error)

func (f preHyphenator) Discretionaries(s string, p *khipu.Params) ([]khipu.HyphenationFragment, error) {
	return f(s, p)
}
func preConfig(seen *strings.Builder, shapes, hyphens *int) khipu.Config {
	return khipu.Config{Streaming: &khipu.StreamingConfig{
		Resolver: helpers.DefaultStyleResolver{}, Defaults: contracts.ResolvedRunStyle{Font: helpers.NewSyntheticFont(), EmSize: 10 * dimen.BP, Spacing: contracts.SpacingElastic},
		NewShaper: func() (contracts.StreamingShaper, error) {
			*shapes++
			return &preShaper{out: make(chan contracts.ShapedGlyph), seen: seen, spaceAdvance: 137}, nil
		},
	}, Hyphenator: preHyphenator(func(string, *khipu.Params) ([]khipu.HyphenationFragment, error) {
		*hyphens++
		return []khipu.HyphenationFragment{{PreBreak: "-"}}, nil
	})}
}
func prePolicy(s string) khipu.WhitespacePolicy {
	if s == "" {
		return khipu.WhitespacePolicy{}
	}
	return khipu.WhitespacePolicy{Ranges: []khipu.WhitespaceRange{{End: uint64(len(s)), PreserveSpaces: true, NoWrap: true}}}
}
func prePrepare(t *testing.T, source string, dir bidi.Direction, policy khipu.WhitespacePolicy, atoms []contracts.AtomicAnchor) (*khipu.Khipu, *khipu.Discovery, *int, *int) {
	t.Helper()
	text := styled.TextFromString(source)
	para, e := styled.ParagraphFromText(&text, 0, text.Raw().Len(), dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	var seen strings.Builder
	shapes, hyphens := new(int), new(int)
	owner := khipu.NewKhipukamayuq(preConfig(&seen, shapes, hyphens))
	k, d, e := owner.PrepareParagraph(khipu.ParagraphInput{Paragraph: para, Whitespace: policy, Atomics: atoms}, khipu.PrepareOptions{Hyphenation: khipu.ExplicitHyphenation})
	if e != nil {
		t.Fatal(e)
	}
	want := strings.NewReplacer("\n", "", "\u00ad", "").Replace(source)
	if len(atoms) > 0 {
		want = strings.ReplaceAll(want, "\ufffc", "")
	}
	if seen.String() != want {
		t.Fatalf("shaping source = %q; want %q", seen.String(), want)
	}
	return k, d, shapes, hyphens
}
func preBreak(t *testing.T, k *khipu.Khipu, d *khipu.Discovery, kp bool, width dimen.DU, atoms []khipu.AtomicAdvance) (*khipu.Tikray, *khipu.FrozenKhipu) {
	t.Helper()
	b, e := khipu.BindParagraph(k, atoms)
	if e != nil {
		t.Fatal(e)
	}
	req := khipu.BreakRequest{Binding: b, Discovery: d, Geometry: khipu.GeometryRequest{Shape: linebreak.RectangularParShape(width), RightSkip: khipu.KnotCore{MaxW: dimen.Fill}}}
	var plan *khipu.Tikray
	if kp {
		plan, e = knuthplass.BreakParagraph(req, nil)
	} else {
		plan, e = firstfit.BreakParagraph(req, nil)
	}
	if e != nil {
		t.Fatal(e)
	}
	f, e := khipu.Freeze(plan)
	if e != nil {
		t.Fatal(e)
	}
	return plan, f
}
func TestPreservedSpacesBothBreakers(t *testing.T) {
	for _, kp := range []bool{false, true} {
		for _, dir := range []bidi.Direction{bidi.LeftToRight, bidi.RightToLeft} {
			for _, source := range []string{" ", "   ", "  a  ", "\n  \n\n a  \n", "ab-cd中文 ab\u00adcd  ", "אב  cd  "} {
				t.Run(fmt.Sprintf("kp=%v/%v/%q", kp, dir, source), func(t *testing.T) {
					k, d, shapes, hyphens := prePrepare(t, source, dir, prePolicy(source), nil)
					// Policy slices are not retained, and normal resolver elasticity is overridden.
					for i := 0; i < k.KnotCount(); i++ {
						v, _ := k.Knot(i)
						if v.Core.Kind == khipu.KTGlue && v.Core.Len > 0 {
							if v.Core.IsDiscardable() || !v.Core.IsContent() || v.Core.MinW != v.Core.W || v.Core.MaxW != v.Core.W {
								t.Fatal(v)
							}
						}
					}
					lines := strings.Split(source, "\n")
					if strings.HasSuffix(source, "\n") {
						lines = lines[:len(lines)-1]
					}
					var first *khipu.FrozenKhipu
					for _, width := range []dimen.DU{0, 1, 100 * dimen.BP} {
						_, f := preBreak(t, k, d, kp, width, nil)
						if first == nil {
							first = f
						}
						if f.LineCount() != len(lines) {
							t.Fatalf("wrapped: %d != %d", f.LineCount(), len(lines))
						}
						at := uint64(0)
						for i, line := range lines {
							end := at + uint64(len(line))
							if end < uint64(len(source)) {
								end++
							}
							fl, _ := f.Line(i)
							if fl.Source != (khipu.ByteRange{Start: at, End: end}) {
								t.Fatal(fl)
							}
							var natural dimen.DU
							spaceBytes := 0
							for n := fl.FirstKnot; n < fl.FirstKnot+fl.KnotCount; n++ {
								knot, _ := f.Knot(n)
								if knot.Material == khipu.ParagraphFillMaterial {
									continue
								}
								natural += knot.W
								if knot.Kind == khipu.KTGlue {
									raw := source[knot.Source.Bytes.Start:knot.Source.Bytes.End]
									spaces := strings.Count(raw, " ")
									spaceBytes += spaces
									want := dimen.DU(math.Round(float64(spaces) * 137 * float64(10*dimen.BP) / 1000))
									if knot.W != want || knot.Flags&khipu.KFDiscardable != 0 {
										t.Fatal("altered shaper space width", knot, want)
									}
								}
							}
							if spaceBytes != strings.Count(line, " ") {
								t.Fatal("lost spaces", spaceBytes, line)
							}
							visible := strings.ReplaceAll(line, "\u00ad", "")
							textWidth := dimen.DU(utf8.RuneCountInString(strings.ReplaceAll(visible, " ", ""))) * 5 * dimen.BP
							if natural < textWidth {
								t.Fatal("lost text advances")
							}
							if natural > width && (fl.Fit != khipu.FitOverfull || fl.Width != natural || fl.Residual != width-natural) {
								t.Fatal("wrong overflow", fl, natural)
							}
							at = end
						}
					}
					if *shapes != 1 || *hyphens != 0 {
						t.Fatal("no-wrap discovered replacements", *shapes, *hyphens)
					}
					widths, e := khipu.MeasureIntrinsic(k, d, khipu.MeasureRequest{})
					if e != nil || widths.MinContent != widths.MaxContent {
						t.Fatal(widths, e)
					}
					if *shapes != 1 || *hyphens != 0 {
						t.Fatal("intrinsic discovery")
					}
					// LF-delimited continuation keeps accepted material at its old target width.
					if first.LineCount() > 1 {
						plan, f := preBreak(t, k, d, kp, 1, nil)
						cp, e := khipu.Checkpoint(plan, 1)
						if e != nil {
							t.Fatal(e)
						}
						b, _ := khipu.BindParagraph(k, nil)
						next, e := firstfit.ContinueParagraph(khipu.BreakRequest{Binding: b, Discovery: d, Prefix: cp, Geometry: khipu.GeometryRequest{Shape: linebreak.RectangularParShape(2)}}, nil)
						if e != nil {
							t.Fatal(e)
						}
						resumed, e := khipu.Freeze(next)
						if e != nil {
							t.Fatal(e)
						}
						a, _ := f.Line(0)
						z, _ := resumed.Line(0)
						if !reflect.DeepEqual(a, z) || resumed.LineCount() != f.LineCount() {
							t.Fatal("changed accepted prefix")
						}
					}
				})
			}
		}
	}
}

func TestPreservedSpacesAtomicAndMixedPermissions(t *testing.T) {
	for _, kp := range []bool{false, true} {
		source := "  a\ufffc b  "
		policy := prePolicy(source)
		k, d, _, _ := prePrepare(t, source, bidi.LeftToRight, policy, []contracts.AtomicAnchor{{ID: 7, ByteOffset: 3}})
		policy.Ranges[0] = khipu.WhitespaceRange{} // prove ownership
		_, f := preBreak(t, k, d, kp, 1, []khipu.AtomicAdvance{{ID: 7, Advance: 9 * dimen.BP}})
		if f.LineCount() != 1 {
			t.Fatal("wrapped at atomic edge")
		}
		// Preserve spaces with wrapping enabled is independent of no-wrap. A join
		// can restore an existing Unicode opportunity without creating one in a word.
		source = "a b c"
		policy = prePolicy(source)
		policy.Boundaries = []khipu.WrapBoundary{{ByteOffset: 2, Wrap: true}}
		k, d, _, _ = prePrepare(t, source, bidi.LeftToRight, policy, nil)
		_, f = preBreak(t, k, d, kp, 12*dimen.BP, nil)
		if f.LineCount() != 2 {
			t.Fatal("lost permitted mixed join", f.LineCount())
		}
		source = "abc"
		policy = prePolicy(source)
		policy.Boundaries = []khipu.WrapBoundary{{ByteOffset: 1, Wrap: true}}
		k, d, _, _ = prePrepare(t, source, bidi.LeftToRight, policy, nil)
		_, f = preBreak(t, k, d, kp, 1, nil)
		if f.LineCount() != 1 {
			t.Fatal("invented break")
		}
	}
}

func TestNoWrapFiltersIndividualDiscretionaries(t *testing.T) {
	source := "ab\u00adcd\u00adef"
	policy := prePolicy(source)
	policy.Boundaries = []khipu.WrapBoundary{{ByteOffset: 4, Wrap: true}}
	for _, kp := range []bool{false, true} {
		k, d, shapes, hyphens := prePrepare(t, source, bidi.LeftToRight, policy, nil)
		widths, e := khipu.MeasureIntrinsic(k, d, khipu.MeasureRequest{})
		if e != nil || widths.MinContent != 20*dimen.BP || widths.MaxContent != 30*dimen.BP {
			t.Fatal("counted forbidden marker", widths, e)
		}
		_, f := preBreak(t, k, d, kp, 20*dimen.BP, nil)
		if f.LineCount() != 2 {
			t.Fatal(f.LineCount())
		}
		a, _ := f.Line(0)
		if a.Source.End != 4 {
			t.Fatal("wrong discretionary", a)
		}
		if *hyphens != 1 || *shapes != 3 {
			t.Fatal("shaped forbidden alternative", *hyphens, *shapes)
		}
	}
}

func TestPreservedZeroAdvanceAndExactOverflow(t *testing.T) {
	for _, space := range []int32{0, 137} {
		for _, kp := range []bool{false, true} {
			source := "  a  "
			text := styled.TextFromString(source)
			para, e := styled.ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
			if e != nil {
				t.Fatal(e)
			}
			var seen strings.Builder
			shapes, hyphens := 0, 0
			cfg := preConfig(&seen, &shapes, &hyphens)
			cfg.Streaming.NewShaper = func() (contracts.StreamingShaper, error) {
				shapes++
				return &preShaper{out: make(chan contracts.ShapedGlyph), seen: &seen, spaceAdvance: space}, nil
			}
			owner := khipu.NewKhipukamayuq(cfg)
			k, d, e := owner.PrepareParagraph(khipu.ParagraphInput{Paragraph: para, Whitespace: prePolicy(source)}, khipu.PrepareOptions{Hyphenation: khipu.AutomaticHyphenation})
			if e != nil {
				t.Fatal(e)
			}
			var natural dimen.DU
			for n := 0; n < k.KnotCount(); n++ {
				v, _ := k.Knot(n)
				natural += v.Core.W
			}
			_, out := preBreak(t, k, d, kp, natural-1, nil)
			line, _ := out.Line(0)
			if out.LineCount() != 1 || line.Residual != -1 || line.Fit != khipu.FitOverfull {
				t.Fatal("one-DU overflow", line)
			}
			spaces := uint64(0)
			for n := 0; n < out.KnotCount(); n++ {
				v, _ := out.Knot(n)
				if v.Kind == khipu.KTGlue && v.Material != khipu.ParagraphFillMaterial {
					spaces += v.Source.Bytes.End - v.Source.Bytes.Start
					if space == 0 && v.W != 0 {
						t.Fatal(v)
					}
				}
			}
			if spaces != 4 || hyphens != 0 || shapes != 1 {
				t.Fatal("lost zero-width content or automatic discovery", spaces, hyphens, shapes)
			}
		}
	}
}

func TestPreservedLongSpaceSequence(t *testing.T) {
	// The source length exceeds one knot's uint16 capacity. Structural splitting
	// must not create wrap permission or lose spaces. Keep advances in DU range.
	source := strings.Repeat(" ", 70000)
	text := styled.TextFromString(source)
	para, e := styled.ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if e != nil {
		t.Fatal(e)
	}
	var seen strings.Builder
	shapes, hyphens := 0, 0
	cfg := preConfig(&seen, &shapes, &hyphens)
	cfg.Streaming.Defaults.EmSize = 1
	k, d, e := khipu.NewKhipukamayuq(cfg).PrepareParagraph(khipu.ParagraphInput{Paragraph: para, Whitespace: prePolicy(source)}, khipu.PrepareOptions{})
	if e != nil {
		t.Fatal(e)
	}
	for _, kp := range []bool{false, true} {
		_, f := preBreak(t, k, d, kp, 1, nil)
		if f.LineCount() != 1 {
			t.Fatal("length split allowed wrapping")
		}
		var bytes uint64
		knots := 0
		for n := 0; n < f.KnotCount(); n++ {
			v, _ := f.Knot(n)
			if v.Material == khipu.OriginalMaterial {
				bytes += v.Source.Bytes.End - v.Source.Bytes.Start
				knots++
			}
		}
		if bytes != uint64(len(source)) || knots < 2 {
			t.Fatal("lost long space sequence", bytes, knots)
		}
	}
}
