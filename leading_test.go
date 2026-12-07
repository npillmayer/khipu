package khipu_test

import (
	"io"
	"reflect"
	"testing"

	"github.com/npillmayer/cords/styled"
	"github.com/npillmayer/khipu"
	"github.com/npillmayer/khipu/contracts"
	"github.com/npillmayer/khipu/dimen"
	"github.com/npillmayer/khipu/helpers"
	"github.com/npillmayer/khipu/linebreak/firstfit"
	"github.com/npillmayer/khipu/linebreak/knuthplass"
	"github.com/npillmayer/uax/bidi"
)

type leadingShape dimen.DU

func (s leadingShape) LineLength(int32) dimen.DU { return dimen.DU(s) }
func TestLeadingBoxBreakFreezeAndResume(t *testing.T) {
	for _, dir := range []bidi.Direction{bidi.LeftToRight, bidi.RightToLeft} {
		for _, adv := range []dimen.DU{0, 17 * dimen.BP, 18 * dimen.BP} {
			for _, text := range []string{"", "aa aa", "ab אב 12"} {
				for _, kp := range []bool{false, true} {
					st := styled.TextFromString(text)
					para, err := styled.ParagraphFromText(&st, 0, st.Raw().Len(), dir, nil)
					if err != nil {
						t.Fatal(err)
					}
					cfg := khipu.Config{Streaming: &khipu.StreamingConfig{Resolver: helpers.DefaultStyleResolver{}, Defaults: contracts.ResolvedRunStyle{Font: helpers.NewSyntheticFont(), EmSize: 10 * dimen.BP, Spacing: contracts.SpacingElastic}, NewShaper: func() (contracts.StreamingShaper, error) { return helpers.NewSyntheticStreamingShaper(8) }}}
					b := khipu.LeadingBox{ID: 91, Advance: adv}
					material, discovery, err := khipu.NewKhipukamayuq(cfg).PrepareParagraph(khipu.ParagraphInput{Paragraph: para, Leading: &b}, khipu.PrepareOptions{})
					if err != nil {
						t.Fatal(err)
					}
					b.Advance = 999
					bound, err := khipu.BindParagraph(material, nil)
					if err != nil {
						t.Fatal(err)
					}
					w, err := khipu.MeasureIntrinsic(material, discovery, khipu.MeasureRequest{})
					if err != nil {
						t.Fatal(err)
					}
					if text == "" && w != (khipu.IntrinsicWidths{MinContent: adv, MaxContent: adv}) {
						t.Fatal(w)
					}
					if text == "aa aa" && w != (khipu.IntrinsicWidths{MinContent: max(adv, 10*dimen.BP), MaxContent: adv + 25*dimen.BP}) {
						t.Fatal(w)
					}
					req := khipu.BreakRequest{Binding: bound, Discovery: discovery, Geometry: khipu.GeometryRequest{Shape: leadingShape(17 * dimen.BP)}}
					var plan *khipu.Tikray
					if kp {
						plan, err = knuthplass.BreakParagraph(req, nil)
					} else {
						plan, err = firstfit.BreakParagraph(req, nil)
					}
					if err != nil {
						t.Fatal(err)
					}
					f, err := khipu.Freeze(plan)
					if err != nil {
						t.Fatalf("%q rtl=%v kp=%v: %v", text, dir, kp, err)
					}
					if text == "" && f.LineCount() != 1 {
						t.Fatalf("empty leading paragraph has %d lines, advance=%v, kp=%v", f.LineCount(), adv, kp)
					}
					if text == "" && adv > 17*dimen.BP {
						line, _ := f.Line(0)
						if line.Width != adv || line.Fit != khipu.FitOverfull {
							t.Fatal("overfull leading line", line)
						}
					}
					found := 0
					for i := 0; i < f.KnotCount(); i++ {
						if id, ok := f.Generated(i); ok {
							found++
							k, _ := f.Knot(i)
							if id != 91 || k.W != adv || k.Source != (khipu.SourceRange{}) || k.Material != khipu.LeadingBoxMaterial {
								t.Fatal(k)
							}
						}
					}
					if found != 1 || f.SourceLen() != uint64(len(text)) {
						t.Fatal("generated/source coverage", found)
					}
					rd, err := f.SourceReader(khipu.ByteRange{End: uint64(len(text))})
					if err != nil {
						t.Fatal(err)
					}
					raw, err := io.ReadAll(rd)
					if err != nil || string(raw) != text {
						t.Fatal(string(raw), err)
					}
					if text == "aa aa" && adv != 0 {
						cp, err := khipu.Checkpoint(plan, 1)
						if err != nil {
							t.Fatal(err)
						}
						seed, err := cp.SeedFor(bound)
						if err != nil || seed.Resume.NextKnot != 1 {
							t.Fatal(seed, err)
						}
						widths, err := khipu.MeasureIntrinsic(material, discovery, khipu.MeasureRequest{Prefix: cp})
						if err != nil || widths != (khipu.IntrinsicWidths{MinContent: 10 * dimen.BP, MaxContent: 25 * dimen.BP}) {
							t.Fatal(widths, err)
						}
						req.Prefix = cp
						req.Geometry.Shape = leadingShape(100 * dimen.BP)
						tail, err := firstfit.ContinueParagraph(req, nil)
						if err != nil {
							t.Fatal(err)
						}
						rf, err := khipu.Freeze(tail)
						if err != nil {
							t.Fatal(err)
						}
						a, _ := f.Line(0)
						c, _ := rf.Line(0)
						if !reflect.DeepEqual(a, c) {
							t.Fatal("locked prefix changed", a, c)
						}
					}
				}
			}
		}
	}
}
func TestLeadingBoxInvalid(t *testing.T) {
	text := styled.TextFromString("")
	p, err := styled.ParagraphFromText(&text, 0, 0, bidi.LeftToRight, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []khipu.LeadingBox{{}, {ID: 1, Advance: -1}, {ID: 1, Advance: dimen.Fil}} {
		m, d, err := khipu.NewKhipukamayuq(khipu.Config{}).PrepareParagraph(khipu.ParagraphInput{Paragraph: p, Leading: &b}, khipu.PrepareOptions{})
		if err == nil || m != nil || d != nil {
			t.Fatal("invalid leading item published")
		}
	}
}
