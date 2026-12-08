package khipu_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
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

// Exact WS-00 data, copied without regenerating expected results. Khipu checks
// horizontal material/consumption; struts and height fitting belong to typography.
//
//go:embed testdata/whitespace/explicit-breaks.json
var hardBreakData string

type hardBreakCase struct {
	Name, Text string
	Width      int
	Lines      []struct {
		Ink     string
		Source  [2]uint64
		Control *[2]uint64
	}
}
type hardBreakCases struct {
	Cases         []hardBreakCase
	Continuations []struct {
		Name, Case                     string
		Before, Selected, After, Width int
		Commit                         bool
		Consumed, Remaining            [2]uint64
	}
}

func hardBreakFixtures(t *testing.T) hardBreakCases {
	t.Helper()
	var data hardBreakCases
	if err := json.Unmarshal([]byte(hardBreakData), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

type hardBreakShaper struct {
	silent bool
	contracts.StreamingShaper
	inputs  *[]string
	failure error
}

func (s hardBreakShaper) Shape(ctx context.Context, p contracts.ShapeParams, r contracts.RuneReader, opts contracts.ShapeBufferOptions) error {
	var input strings.Builder
	for {
		c, _, err := r.ReadRune()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if c == '\n' {
			return errors.New("LF reached the shaper")
		}
		input.WriteRune(c)
	}
	*s.inputs = append(*s.inputs, input.String())
	if s.failure != nil && len(*s.inputs) == 2 {
		return s.failure
	}
	if s.silent {
		return nil
	}
	return s.StreamingShaper.Shape(ctx, p, strings.NewReader(input.String()), opts)
}
func hardBreakOwner(inputs *[]string) *khipu.Khipukamayuq {
	return khipu.NewKhipukamayuq(khipu.Config{Streaming: &khipu.StreamingConfig{
		Resolver: helpers.DefaultStyleResolver{},
		Defaults: contracts.ResolvedRunStyle{Font: helpers.NewSyntheticFont(), EmSize: 10 * dimen.BP},
		NewShaper: func() (contracts.StreamingShaper, error) {
			s, err := helpers.NewSyntheticStreamingShaper(0)
			return hardBreakShaper{StreamingShaper: s, inputs: inputs}, err
		},
	}})
}
func hardBreakRequest(b *khipu.AtomicBinding, d *khipu.Discovery, width dimen.DU) khipu.BreakRequest {
	return khipu.BreakRequest{Binding: b, Discovery: d, Geometry: khipu.GeometryRequest{Shape: linebreak.RectangularParShape(width)}}
}
func hardBreakTrial(t *testing.T, engine string, r khipu.BreakRequest) *khipu.Tikray {
	t.Helper()
	var p *khipu.Tikray
	var err error
	if r.Prefix != nil {
		p, err = firstfit.ContinueParagraph(r, nil)
	} else if engine == "firstfit" {
		p, err = firstfit.BreakParagraph(r, nil)
	} else {
		p, err = knuthplass.BreakParagraph(r, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHardBreakFixturesBothBreakers(t *testing.T) {
	for _, tc := range hardBreakFixtures(t).Cases {
		t.Run(tc.Name, func(t *testing.T) {
			var inputs []string
			k, d, b := prepareTrial(t, hardBreakOwner(&inputs), tc.Text, khipu.NoHyphenation)
			wantInputs := strings.Split(tc.Text, "\n")
			wantInputs = slices.DeleteFunc(wantInputs, func(s string) bool { return s == "" })
			if !slices.Equal(inputs, wantInputs) {
				t.Fatal("shaping spans", inputs, wantInputs)
			}
			var minimum dimen.DU
			controls := 0
			for _, l := range tc.Lines {
				minimum = max(minimum, dimen.DU(utf8.RuneCountInString(l.Ink))*5*dimen.BP)
				if l.Control != nil {
					controls++
				}
			}
			m, err := khipu.MeasureIntrinsic(k, d, khipu.MeasureRequest{})
			if err != nil || m.MinContent != minimum || m.MaxContent != minimum {
				t.Fatal("intrinsic boundaries", m, minimum, err)
			}
			var retained *khipu.FrozenKhipu
			var retainedLine khipu.FrozenLine
			for _, engine := range []string{"firstfit", "knuthplass"} {
				p := hardBreakTrial(t, engine, hardBreakRequest(b, d, dimen.DU(tc.Width)*dimen.BP))
				if engine == "knuthplass" && p.Diagnostics().Pass != 1 {
					t.Fatal("short forced line required emergency fallback", p.Diagnostics())
				}
				f, err := khipu.Freeze(p)
				if err != nil {
					t.Fatal(engine, err)
				}
				if tc.Text == "" {
					// Khipu keeps the established EOF bookkeeping plan; typography
					// suppresses its empty assembled vlist. There is no source line.
					knot, _ := f.Knot(0)
					if f.KnotCount() != 1 || knot.Material != khipu.ParagraphFillMaterial || f.SourceLen() != 0 {
						t.Fatal("empty bookkeeping", f)
					}
					continue
				}
				if f.LineCount() != len(tc.Lines) {
					t.Fatalf("%s: %d lines, want %d", engine, f.LineCount(), len(tc.Lines))
				}
				found := 0
				for i, want := range tc.Lines {
					line, _ := f.Line(i)
					if line.Source != (khipu.ByteRange{Start: want.Source[0], End: want.Source[1]}) {
						t.Fatal("consumption", line, want)
					}
					var control khipu.SourceRange
					if want.Control != nil {
						span := *want.Control
						control = khipu.SourceRange{Bytes: khipu.ByteRange{Start: span[0], End: span[1]}, ScalarStart: uint64(utf8.RuneCountInString(tc.Text[:span[0]])), ScalarEnd: uint64(utf8.RuneCountInString(tc.Text[:span[1]]))}
					}
					if line.HardBreak != control {
						t.Fatal("line terminator provenance", line.HardBreak, control)
					}
					glyphs := 0
					for j := line.FirstKnot; j < line.FirstKnot+line.KnotCount; j++ {
						knot, _ := f.Knot(j)
						text, ok := f.CopyText(j)
						glyphs += len(text.Glyphs)
						if knot.Kind == khipu.KTHardBreak {
							found++
							if ok || knot.W != 0 || knot.Flags != 0 || knot.Source != control || knot.Material != khipu.OriginalMaterial {
								t.Fatal("control painted/trimmed or lost source", knot, text)
							}
						}
						for _, g := range text.Glyphs {
							if g.GlyphID == uint32('\n')+1 {
								t.Fatal("fictional LF glyph")
							}
						}
					}
					if glyphs != utf8.RuneCountInString(want.Ink) {
						t.Fatal("glyph count", glyphs, want.Ink)
					}
				}
				if found != controls {
					t.Fatal("lost/duplicate controls", found, controls)
				}
				if retained != nil {
					got, _ := retained.Line(0)
					if got != retainedLine {
						t.Fatal("later breaker mutated frozen output")
					}
				}
				retained = f
				retainedLine, _ = f.Line(0)
			}
			if !slices.Equal(inputs, wantInputs) {
				t.Fatal("layout/measurement reshaped")
			}
		})
	}
}

func TestHardBreakFixtureContinuations(t *testing.T) {
	data := hardBreakFixtures(t)
	cases := make(map[string]hardBreakCase)
	for _, tc := range data.Cases {
		cases[tc.Name] = tc
	}
	for _, a := range data.Continuations {
		if a.Case == "empty" {
			continue
		} // empty assembled-vlist suppression belongs to typography
		for _, engine := range []string{"firstfit", "knuthplass"} {
			t.Run(engine+"/"+a.Name, func(t *testing.T) {
				tc := cases[a.Case]
				var inputs []string
				_, d, b := prepareTrial(t, hardBreakOwner(&inputs), tc.Text, khipu.NoHyphenation)
				p := hardBreakTrial(t, engine, hardBreakRequest(b, d, dimen.DU(tc.Width)*dimen.BP))
				before, _ := khipu.Checkpoint(p, a.Before)
				proposed, err := khipu.Checkpoint(p, a.Before+a.Selected)
				if err != nil {
					t.Fatal(err)
				}
				cp := before
				if a.Commit {
					cp = proposed
				}
				seed, err := cp.SeedFor(b)
				if err != nil || seed.AcceptedLines() != a.After {
					t.Fatal("commit", seed, err)
				}
				if a.After > 0 && seed.Resume.NextKnot != p.Lines()[a.After-1].End.Knot+1 {
					t.Fatal("control did not advance exact cursor")
				}
				r := hardBreakRequest(b, d, dimen.DU(a.Width)*dimen.BP)
				r.Prefix = cp
				continued := hardBreakTrial(t, "firstfit", r)
				if !slices.Equal(continued.Lines()[:a.After], p.Lines()[:a.After]) {
					t.Fatal("accepted geometry changed")
				}
				ends, err := continued.BreakpointPositions()
				if err != nil {
					t.Fatal(err)
				}
				endAt := func(n int) uint64 {
					if n == 0 {
						return 0
					}
					return ends[n-1]
				}
				if a.Consumed != [2]uint64{endAt(a.Before), endAt(a.After)} || a.Remaining != [2]uint64{endAt(a.After), uint64(len(tc.Text))} {
					t.Fatal("consumption", ends, a)
				}
				f, err := khipu.Freeze(continued)
				if err != nil || f.LineCount() != len(tc.Lines) {
					t.Fatal("continued freeze", f, err)
				}
				again := hardBreakTrial(t, "firstfit", r)
				if !reflect.DeepEqual(frozenSnapshot(t, continued), frozenSnapshot(t, again)) {
					t.Fatal("retry changed controls")
				}
			})
		}
	}
}

func TestHardBreakAtomicAndDirection(t *testing.T) {
	for _, direction := range []bidi.Direction{bidi.LeftToRight, bidi.RightToLeft} {
		for _, engine := range []string{"firstfit", "knuthplass"} {
			var inputs []string
			owner := hardBreakOwner(&inputs)
			text := styled.TextFromString("\nאב\n\ufffc\n\n")
			p, err := styled.ParagraphFromText(&text, 0, text.Raw().Len(), direction, nil)
			if err != nil {
				t.Fatal(err)
			}
			k, d, err := owner.PrepareParagraph(khipu.ParagraphInput{Paragraph: p, Atomics: []contracts.AtomicAnchor{{ID: 7, ByteOffset: 6}}}, khipu.PrepareOptions{})
			if err != nil {
				t.Fatal(err)
			}
			for _, advance := range []dimen.DU{0, 5 * dimen.BP} {
				b, err := khipu.BindParagraph(k, []khipu.AtomicAdvance{{ID: 7, Advance: advance}})
				if err != nil {
					t.Fatal(err)
				}
				plan := hardBreakTrial(t, engine, hardBreakRequest(b, d, 20*dimen.BP))
				f, err := khipu.Freeze(plan)
				if err != nil || f.LineCount() != 4 {
					t.Fatal("control/atomic ordering", f, err)
				}
				for i, end := range []uint64{1, 6, 10, 11} {
					l, _ := f.Line(i)
					if l.Source.End != end || l.HardBreak.Bytes != (khipu.ByteRange{Start: end - 1, End: end}) {
						t.Fatal(l)
					}
				}
			}
		}
	}
}

func TestHardBreakFailureDoesNotPublishAndRetry(t *testing.T) {
	failure := errors.New("second shaping run failed")
	failed := true
	var inputs []string
	owner := khipu.NewKhipukamayuq(khipu.Config{Streaming: &khipu.StreamingConfig{
		Resolver: helpers.DefaultStyleResolver{}, Defaults: contracts.ResolvedRunStyle{Font: helpers.NewSyntheticFont(), EmSize: 10 * dimen.BP},
		NewShaper: func() (contracts.StreamingShaper, error) {
			s, err := helpers.NewSyntheticStreamingShaper(0)
			var terminal error
			if failed {
				terminal = failure
			}
			return hardBreakShaper{StreamingShaper: s, inputs: &inputs, failure: terminal}, err
		},
	}})
	input := khipu.ParagraphInput{Paragraph: trialText(t, "\nA\n\nB")}
	k, d, err := owner.PrepareParagraph(input, khipu.PrepareOptions{})
	if k != nil || d != nil || !errors.Is(err, failure) {
		t.Fatal("partial controls escaped failure", k, d, err)
	}
	failed = false
	inputs = nil
	k, d, err = owner.PrepareParagraph(input, khipu.PrepareOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := khipu.BindParagraph(k, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan := hardBreakTrial(t, "firstfit", hardBreakRequest(b, d, 20*dimen.BP))
	f, err := khipu.Freeze(plan)
	if err != nil || f.LineCount() != 4 {
		t.Fatal("retry lost blank lines", f, err)
	}
}

func TestHardBreakDiscretionariesAndWidthChanges(t *testing.T) {
	for _, engine := range []string{"firstfit", "knuthplass"} {
		policy := new(explicitBreakPolicy)
		owner := khipu.NewKhipukamayuq(khipu.Config{Hyphenator: policy, Streaming: &khipu.StreamingConfig{
			Resolver: helpers.DefaultStyleResolver{}, Defaults: contracts.ResolvedRunStyle{Font: helpers.NewSyntheticFont(), EmSize: 10 * dimen.BP},
			NewShaper: func() (contracts.StreamingShaper, error) { return helpers.NewSyntheticStreamingShaper(0) },
		}})
		k, d, b := prepareTrial(t, owner, "ab\u00adcd\n\nEF GH", khipu.ExplicitHyphenation)
		p := hardBreakTrial(t, engine, hardBreakRequest(b, d, 15*dimen.BP))
		f, err := khipu.Freeze(p)
		if err != nil {
			t.Fatal(err)
		}
		var controls []khipu.ByteRange
		for i := 0; i < f.LineCount(); i++ {
			l, _ := f.Line(i)
			if l.HardBreak.Bytes.End > l.HardBreak.Bytes.Start {
				controls = append(controls, l.HardBreak.Bytes)
			}
		}
		if !slices.Equal(controls, []khipu.ByteRange{{Start: 6, End: 7}, {Start: 7, End: 8}}) {
			t.Fatal("replacement skipped mandatory control", controls)
		}
		// Choose the actual blank-line checkpoint, then reflow a suffix whose
		// soft wrapping changes. The accepted LF prefix must be byte-for-byte stable.
		cut := 0
		for i := 0; i < f.LineCount(); i++ {
			l, _ := f.Line(i)
			if l.Source.End == 8 {
				cut = i + 1
			}
		}
		if cut == 0 {
			t.Fatal("blank line missing")
		}
		cp, err := khipu.Checkpoint(p, cut)
		if err != nil {
			t.Fatal(err)
		}
		r := hardBreakRequest(b, d, 50*dimen.BP)
		r.Prefix = cp
		wide := hardBreakTrial(t, "firstfit", r)
		if len(wide.Lines()) != cut+1 || !slices.Equal(wide.Lines()[:cut], p.Lines()[:cut]) {
			t.Fatal("changed-width continuation", wide.Lines(), p.Lines())
		}
		if _, err = khipu.Freeze(wide); err != nil {
			t.Fatal(err)
		}
		m, err := khipu.MeasureIntrinsic(k, d, khipu.MeasureRequest{Prefix: cp})
		if err != nil || m != (khipu.IntrinsicWidths{MinContent: 10 * dimen.BP, MaxContent: 25 * dimen.BP}) {
			t.Fatal("suffix measurement", m, err)
		}
	}
}

func TestHardBreakDoesNotConsumeSilentSuffix(t *testing.T) {
	for _, engine := range []string{"firstfit", "knuthplass"} {
		var inputs []string
		owner := khipu.NewKhipukamayuq(khipu.Config{Streaming: &khipu.StreamingConfig{
			Resolver: helpers.DefaultStyleResolver{}, Defaults: contracts.ResolvedRunStyle{Font: helpers.NewSyntheticFont(), EmSize: 10 * dimen.BP},
			NewShaper: func() (contracts.StreamingShaper, error) {
				s, err := helpers.NewSyntheticStreamingShaper(0)
				return hardBreakShaper{StreamingShaper: s, inputs: &inputs, silent: true}, err
			},
		}})
		_, d, b := prepareTrial(t, owner, "\nX", khipu.NoHyphenation)
		p := hardBreakTrial(t, engine, hardBreakRequest(b, d, 20*dimen.BP))
		f, err := khipu.Freeze(p)
		if err != nil || f.LineCount() != 2 {
			t.Fatal("silent suffix collapsed into LF", f, err)
		}
		first, _ := f.Line(0)
		last, _ := f.Line(1)
		if first.Source != (khipu.ByteRange{Start: 0, End: 1}) || first.HardBreak.Bytes != first.Source || last.Source != (khipu.ByteRange{Start: 1, End: 2}) || last.HardBreak != (khipu.SourceRange{}) {
			t.Fatal(first, last)
		}
	}
}

func TestHardBreakScopeIsolationThroughFreeze(t *testing.T) {
	for _, source := range []string{"א\n1", "\u2067אב\ncd\u2069א 12 ef gh"} {
		for _, dir := range []bidi.Direction{bidi.LeftToRight, bidi.RightToLeft} {
			text := styled.TextFromString(source)
			para, e := styled.ParagraphFromText(&text, 0, text.Raw().Len(), dir, nil)
			if e != nil {
				t.Fatal(e)
			}
			var inputs []string
			owner := hardBreakOwner(&inputs)
			material, discovery, e := owner.PrepareParagraph(khipu.ParagraphInput{Paragraph: para}, khipu.PrepareOptions{})
			if e != nil {
				t.Fatal(e)
			}
			binding, e := khipu.BindParagraph(material, nil)
			if e != nil {
				t.Fatal(e)
			}
			want := strings.Map(func(c rune) rune {
				if c == '\n' || c >= '\u2066' && c <= '\u2069' {
					return -1
				}
				return c
			}, source)
			if strings.Join(inputs, "") != want {
				t.Fatal("scope analysis lost shaping source", inputs, want)
			}
			for _, engine := range []string{"firstfit", "knuthplass"} {
				frozen, e := khipu.Freeze(hardBreakTrial(t, engine, hardBreakRequest(binding, discovery, 200*dimen.BP)))
				if e != nil {
					t.Fatal(e)
				}
				if frozen.LineCount() != 2 {
					t.Fatal("layout paragraph split or lost line")
				}
				for i := 0; i < 2; i++ {
					line, _ := frozen.Line(i)
					levels, e := para.BidiAnalysis().Line(line.Source.Start, line.Source.End)
					if e != nil {
						t.Fatal(e)
					}
					// Every retained text box agrees with the independently resolved scope.
					for k := line.FirstKnot; k < line.FirstKnot+line.KnotCount; k++ {
						tx, ok := frozen.CopyText(k)
						if !ok {
							continue
						}
						knot, _ := frozen.Knot(k)
						for seg := range levels.LogicalSegments() {
							if seg.From <= knot.Source.Bytes.Start && knot.Source.Bytes.Start < seg.To {
								if int(tx.Context.Params.Direction) != int(seg.Dir) {
									t.Fatal("wrong frozen direction", source, knot.Source, tx.Context.Params.Direction, seg)
								}
							}
						}
					}
				}
			}
		}
	}
}
