package firstfit

import (
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/npillmayer/cords/styled"
	"github.com/npillmayer/khipu"
	"github.com/npillmayer/khipu/contracts"
	"github.com/npillmayer/khipu/dimen"
	"github.com/npillmayer/khipu/helpers"
	"github.com/npillmayer/khipu/linebreak"
	"github.com/npillmayer/khipu/linebreak/knuthplass"
	"github.com/npillmayer/uax/bidi"
)

// Only replacement streams may be created after preparation. The hyphenator
// deliberately offers distinct equal-width variants, so retained spelling also
// checks that accepted alternatives are not rediscovered or selected again.
type manualServices struct {
	calls, shapes, resolutions int
	failCall                   int
	err                        error
}

func (s *manualServices) Discretionaries(word string, _ *khipu.Params) ([]khipu.HyphenationFragment, error) {
	s.calls++
	if word != "\u00ad" {
		return nil, errors.New("unexpected automatic discovery")
	}
	if s.calls == s.failCall {
		return nil, s.err
	}
	return []khipu.HyphenationFragment{{PreBreak: "-"}, {PreBreak: "~"}}, nil
}

func (s *manualServices) ResolveStyle(v styled.Style, d contracts.ResolvedRunStyle) (contracts.ResolvedRunStyle, error) {
	s.resolutions++
	if s.resolutions > 1 {
		return d, errors.New("base paragraph resolved again")
	}
	return helpers.DefaultStyleResolver{}.ResolveStyle(v, d)
}

func manualMaterial(t *testing.T, source string, mode khipu.HyphenationMode) (*khipu.Khipu, *khipu.Discovery, *manualServices) {
	t.Helper()
	s := new(manualServices)
	params := khipu.DefaultParams()
	params.SpaceStretchPercent, params.SpaceShrinkPercent = 0, 0
	q := khipu.NewKhipukamayuq(khipu.Config{Params: &params, Hyphenator: s, Streaming: &khipu.StreamingConfig{
		Resolver: s, Defaults: contracts.ResolvedRunStyle{Font: helpers.NewSyntheticFont(), EmSize: 10 * dimen.BP},
		NewShaper: func() (contracts.StreamingShaper, error) { s.shapes++; return helpers.NewSyntheticStreamingShaper(8) },
	}})
	text := styled.TextFromString(source)
	p, err := styled.ParagraphFromText(&text, 0, text.Raw().Len(), bidi.LeftToRight, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.Offset = 37
	var anchors []contracts.AtomicAnchor
	for pos, r := range source {
		if r == '\uFFFC' {
			anchors = append(anchors, contracts.AtomicAnchor{ID: contracts.AtomicID(len(anchors) + 1), ByteOffset: uint64(pos)})
		}
	}
	k, d, err := q.PrepareParagraph(khipu.ParagraphInput{Paragraph: p, Atomics: anchors}, khipu.PrepareOptions{Hyphenation: mode})
	if err != nil {
		t.Fatal(err)
	}
	if s.shapes != 1 || s.calls != 0 {
		t.Fatal("eager replacements", s)
	}
	return k, d, s
}

func manualRequest(t *testing.T, k *khipu.Khipu, d *khipu.Discovery, width dimen.DU, cp *khipu.BreakCheckpoint, atomics ...khipu.AtomicAdvance) khipu.BreakRequest {
	t.Helper()
	b, err := khipu.BindParagraph(k, atomics)
	if err != nil {
		t.Fatal(err)
	}
	return khipu.BreakRequest{Binding: b, Discovery: d, Prefix: cp, Geometry: khipu.GeometryRequest{Shape: linebreak.RectangularParShape(width * dimen.BP)}}
}

// Check untrimmed logical coverage independently of generated spelling and
// check each emitted replacement against its original source partition.
func manualFrozen(t *testing.T, p *khipu.Tikray) (*khipu.FrozenKhipu, []string, []uint64) {
	t.Helper()
	f, err := khipu.Freeze(p)
	if err != nil {
		t.Fatal(err)
	}
	var words []string
	var ends []uint64
	var end uint64
	fills := 0
	for i := 0; i < f.LineCount(); i++ {
		l, _ := f.Line(i)
		if l.Source.Start != end {
			t.Fatal("source gap/overlap", l, end)
		}
		end = l.Source.End
		ends = append(ends, end)
		var text strings.Builder
		for j := l.FirstKnot; j < l.FirstKnot+l.KnotCount; j++ {
			k, _ := f.Knot(j)
			if k.Material == khipu.ParagraphFillMaterial {
				fills++
				if i != f.LineCount()-1 {
					t.Fatal("early fill")
				}
				continue
			}
			if k.Source.Bytes.Start < l.Source.Start || k.Source.Bytes.End > l.Source.End {
				t.Fatal("replacement outside source line", k, l)
			}
			x, ok := f.CopyText(j)
			if ok && x.IsReplacement {
				text.WriteString(x.ReplacementText)
			} else {
				r, e := f.SourceReader(k.Source.Bytes)
				if e != nil {
					t.Fatal(e)
				}
				v, e := io.ReadAll(r)
				if e != nil {
					t.Fatal(e)
				}
				text.Write(v)
			}
		}
		words = append(words, strings.TrimSpace(strings.ReplaceAll(text.String(), "\u00ad", "")))
	}
	if end != f.SourceLen() || fills != 1 || f.SourceOffset() != 37 {
		t.Fatal("incomplete paragraph", end, fills)
	}
	return f, words, ends
}

func TestContinueManualBeforeAtAfterAndRepeated(t *testing.T) {
	k, d, s := manualMaterial(t, "zz\nzz ab\u00adcd ef\u00adgh ij kl", khipu.ExplicitHyphenation)
	r := manualRequest(t, k, d, 30, nil)
	p, err := BreakParagraph(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	f, words, ends := manualFrozen(t, p)
	if !slices.Equal(words, []string{"zz", "zz ab-", "cd ef-", "gh ij", "kl"}) || !slices.Equal(ends, []uint64{3, 10, 17, 23, 25}) {
		t.Fatal(words, ends)
	}
	if s.calls != 2 || s.shapes != 9 {
		t.Fatal("replacement batches", s)
	}
	for count := 0; count <= len(p.Lines()); count++ {
		cp, e := khipu.Checkpoint(p, count)
		if e != nil {
			t.Fatal(e)
		}
		for _, width := range []dimen.DU{20, 30, 40} {
			req := manualRequest(t, k, d, width, cp)
			shape := &continuationShape{prefix: make([]dimen.DU, count), tail: width * dimen.BP}
			req.Geometry.Shape = shape
			got, e := ContinueParagraph(req, nil)
			if e != nil {
				t.Fatal(count, width, e)
			}
			g, ws, es := manualFrozen(t, got)
			checkContinuationPrefix(t, f, g, count)
			for _, n := range shape.visits {
				if int(n) <= count {
					t.Fatal("accepted width queried", count, n)
				}
			}
			if width == 30 && !reflect.DeepEqual(p.Lines(), got.Lines()) {
				t.Fatal("same-width continuation changed", count, ws, es)
			}
			if count == 2 && width == 40 && (!slices.Equal(ws, []string{"zz", "zz ab-", "cd efgh", "ij kl"}) || !slices.Equal(es, []uint64{3, 10, 20, 25})) {
				t.Fatal("lost carried width", ws, es)
			}
		}
	}
	cp, err := khipu.Checkpoint(p, 2)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := ContinueParagraph(manualRequest(t, k, d, 30, cp), nil)
	if err != nil {
		t.Fatal(err)
	}
	cp2, err := khipu.Checkpoint(p2, 3)
	if err != nil {
		t.Fatal(err)
	}
	p3, err := ContinueParagraph(manualRequest(t, k, d, 20, cp2), nil)
	if err != nil {
		t.Fatal(err)
	}
	g, words, _ := manualFrozen(t, p3)
	checkContinuationPrefix(t, f, g, 3)
	if !slices.Equal(words, []string{"zz", "zz ab-", "cd ef-", "gh", "ij", "kl"}) {
		t.Fatal(words)
	}
	seed, err := cp.SeedFor(r.Binding)
	if err != nil {
		t.Fatal(err)
	}
	if seed.Resume.Carry != p.Lines()[1].End.Alternative || seed.PostBreak.W != 10*dimen.BP {
		t.Fatal("lost selected carry", seed)
	}
	seed.Prefix[0] = khipu.LineDecision{}
	again, err := cp.SeedFor(r.Binding)
	if err != nil || again.Prefix[0] != p.Lines()[0] {
		t.Fatal("mutable checkpoint", again, err)
	}
	if s.calls != 2 || s.shapes != 9 || s.resolutions != 1 {
		t.Fatal("accepted material replayed", s)
	}
}

func TestContinueManualLazyFailureRetryAndConcurrentReuse(t *testing.T) {
	k, d, s := manualMaterial(t, "zz\nzz ab\u00adcd ef\u00adgh ij kl", khipu.ExplicitHyphenation)
	p, err := BreakParagraph(manualRequest(t, k, d, 100, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	f, _, _ := manualFrozen(t, p)
	cp, err := khipu.Checkpoint(p, 1)
	if err != nil {
		t.Fatal(err)
	}
	if s.calls != 0 || s.shapes != 1 {
		t.Fatal("wide trial discovered replacements", s)
	}
	s.err, s.failCall = errors.New("replacement service unavailable"), 2
	r := manualRequest(t, k, d, 30, cp)
	if got, e := ContinueParagraph(r, nil); got != nil || !errors.Is(e, s.err) {
		t.Fatal("partial failure", got, e)
	}
	if s.calls != 2 || s.shapes != 5 {
		t.Fatal("failed batch publication", s)
	}
	s.failCall = 0
	p2, err := ContinueParagraph(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	g, ws, _ := manualFrozen(t, p2)
	checkContinuationPrefix(t, f, g, 1)
	if !slices.Equal(ws, []string{"zz", "zz ab-", "cd ef-", "gh ij", "kl"}) || s.calls != 3 || s.shapes != 9 {
		t.Fatal("retry rediscovered cached pair", ws, s)
	}
	// Warm concurrent trials share only immutable material, checkpoints and batches.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			got, e := ContinueParagraph(r, nil)
			if e != nil {
				t.Error(e)
				return
			}
			if !reflect.DeepEqual(got.Lines(), p2.Lines()) {
				t.Error("nondeterministic retry")
			}
			if _, e = khipu.Freeze(got); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	f2, _, _ := manualFrozen(t, p)
	checkContinuationPrefix(t, f, f2, f.LineCount())
}

func TestContinueManualAtomicRebindingAndPolicy(t *testing.T) {
	const source = "\uFFFC\nzz ab\u00adcd ef\u00adgh \uFFFC kl"
	k, d, _ := manualMaterial(t, source, khipu.ExplicitHyphenation)
	adv := []khipu.AtomicAdvance{{ID: 1, Advance: 5 * dimen.BP}, {ID: 2, Advance: 5 * dimen.BP}}
	r := manualRequest(t, k, d, 30, nil, adv...)
	p, err := BreakParagraph(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	f, _, _ := manualFrozen(t, p)
	cp, err := khipu.Checkpoint(p, 2)
	if err != nil {
		t.Fatal(err)
	}
	if p.Lines()[1].End.Kind != khipu.DiscretionaryBoundary {
		t.Fatal("fixture lacks carry")
	}
	adv[1].Advance = 15 * dimen.BP
	p2, err := ContinueParagraph(manualRequest(t, k, d, 40, cp, adv...), nil)
	if err != nil {
		t.Fatal(err)
	}
	g, _, _ := manualFrozen(t, p2)
	checkContinuationPrefix(t, f, g, 2)
	for i := 0; i < g.KnotCount(); i++ {
		id, ok := g.Atomic(i)
		if ok {
			knot, _ := g.Knot(i)
			if knot.W != adv[id-1].Advance {
				t.Fatal("lost atomic binding", id, knot)
			}
		}
	}
	adv[0].Advance++
	if got, e := ContinueParagraph(manualRequest(t, k, d, 40, cp, adv...), nil); got != nil || !errors.Is(e, khipu.ErrIllegalArguments) {
		t.Fatal("accepted atomic changed", got, e)
	}
	other, otherD, _ := manualMaterial(t, source, khipu.ExplicitHyphenation)
	if got, e := ContinueParagraph(manualRequest(t, other, otherD, 40, cp, adv...), nil); got != nil || !errors.Is(e, khipu.ErrIllegalArguments) {
		t.Fatal("foreign incarnation", got, e)
	}
	a, ad, _ := manualMaterial(t, "zz ab\u00adcd", khipu.AutomaticHyphenation)
	ap, err := BreakParagraph(manualRequest(t, a, ad, 100, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, e := khipu.Checkpoint(ap, 0); got != nil || !errors.Is(e, khipu.ErrUnsupportedPolicy) {
		t.Fatal("automatic admitted", got, e)
	}
}

func TestContinueManualKnuthPlassPrefix(t *testing.T) {
	k, d, _ := manualMaterial(t, "zz ab\u00adcd ef\u00adgh ij kl", khipu.ExplicitHyphenation)
	r := manualRequest(t, k, d, 15, nil)
	r.Geometry.RightSkip = khipu.KnotCore{MaxW: dimen.Fil}
	p, err := knuthplass.BreakParagraph(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	f, _, _ := manualFrozen(t, p)
	count := 0
	for i, l := range p.Lines() {
		if l.End.Kind == khipu.DiscretionaryBoundary {
			count = i + 1
			break
		}
	}
	if count == 0 {
		t.Fatal("fixture lacks selected manual alternative")
	}
	cp, err := khipu.Checkpoint(p, count)
	if err != nil {
		t.Fatal(err)
	}
	// Change both suffix width and side skips; accepted geometry and KP policy
	// must remain exact, while the suffix records first-fit's policy.
	got, err := ContinueParagraph(manualRequest(t, k, d, 40, cp), nil)
	if err != nil {
		t.Fatal(err)
	}
	g, _, _ := manualFrozen(t, got)
	checkContinuationPrefix(t, f, g, count)
	for i := range got.Lines() {
		policy, ok := got.PolicyForLine(i)
		if !ok {
			t.Fatal("missing policy")
		}
		if i < count {
			old, _ := p.PolicyForLine(i)
			if policy != old {
				t.Fatal("accepted policy changed")
			}
		} else if policy.Algorithm != khipu.FirstFitAlgorithm {
			t.Fatal("suffix policy", policy)
		}
	}
}
