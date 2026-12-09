package khipu_test

import (
	"fmt"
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

func TestLeadingNoWrapAfterBothBreakers(t *testing.T) {
	for _, kp := range []bool{false, true} {
		for _, dir := range []bidi.Direction{bidi.LeftToRight, bidi.RightToLeft} {
			for _, source := range []string{"", "aa aa", "aa aa\nbb", "\naa", "\n\n"} {
				t.Run(fmt.Sprintf("kp=%v/dir=%v/%q", kp, dir, source), func(t *testing.T) {
					text := styled.TextFromString(source)
					para, err := styled.ParagraphFromText(&text, 0, text.Raw().Len(), dir, nil)
					if err != nil {
						t.Fatal(err)
					}
					cfg := khipu.Config{ParFillSkip: &khipu.KnotCore{}, Streaming: &khipu.StreamingConfig{Resolver: helpers.DefaultStyleResolver{}, Defaults: contracts.ResolvedRunStyle{Font: helpers.NewSyntheticFont(), EmSize: 10 * dimen.BP, Spacing: contracts.SpacingElastic}, NewShaper: func() (contracts.StreamingShaper, error) { return helpers.NewSyntheticStreamingShaper(8) }}}
					leading := khipu.LeadingBox{ID: 91, Advance: 17 * dimen.BP, NoWrapAfter: true}
					material, discovery, err := khipu.NewKhipukamayuq(cfg).PrepareParagraph(khipu.ParagraphInput{Paragraph: para, Leading: &leading, Whitespace: prePolicy(source)}, khipu.PrepareOptions{})
					if err != nil {
						t.Fatal(err)
					}
					leading.NoWrapAfter = false // the prepared policy must be copied
					wantWidth := 17 * dimen.BP
					if source == "aa aa" || source == "aa aa\nbb" {
						wantWidth += 25 * dimen.BP
					}
					widths, err := khipu.MeasureIntrinsic(material, discovery, khipu.MeasureRequest{})
					if err != nil || widths != (khipu.IntrinsicWidths{MinContent: wantWidth, MaxContent: wantWidth}) {
						t.Fatal("intrinsic generated gap split", widths, err)
					}
					bound, err := khipu.BindParagraph(material, nil)
					if err != nil {
						t.Fatal(err)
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
					frozen, err := khipu.Freeze(plan)
					if err != nil {
						t.Fatal(err)
					}
					wantLines := 1
					if source == "aa aa\nbb" || source == "\naa" || source == "\n\n" {
						wantLines = 2
					}
					if frozen.LineCount() != wantLines {
						t.Fatalf("got %d lines, want %d", frozen.LineCount(), wantLines)
					}
					first, _ := frozen.Line(0)
					if source == "aa aa" && first.Source.End != 5 || source == "aa aa\nbb" && first.Source.End != 6 || (source == "\naa" || source == "\n\n") && first.Source.End != 1 {
						t.Fatal("prefix was split before source/LF", first)
					}
					found := 0
					for k := 0; k < frozen.KnotCount(); k++ {
						if id, ok := frozen.Generated(k); ok {
							found++
							core, _ := frozen.Knot(k)
							if id != 91 || core.W != 17*dimen.BP || core.Source != (khipu.SourceRange{}) {
								t.Fatal("generated ownership", core)
							}
						}
					}
					if found != 1 {
						t.Fatal("generated count", found)
					}
					rd, err := frozen.SourceReader(khipu.ByteRange{End: uint64(len(source))})
					if err != nil {
						t.Fatal(err)
					}
					raw, err := io.ReadAll(rd)
					if err != nil || string(raw) != source {
						t.Fatal("source changed", string(raw), err)
					}
					if wantLines > 1 {
						checkpoint, err := khipu.Checkpoint(plan, 1)
						if err != nil {
							t.Fatal(err)
						}
						suffixWidths, err := khipu.MeasureIntrinsic(material, discovery, khipu.MeasureRequest{Prefix: checkpoint})
						if err != nil {
							t.Fatal(err)
						}
						suffixWant := 10 * dimen.BP
						if source == "\n\n" {
							suffixWant = 0
						}
						if suffixWidths != (khipu.IntrinsicWidths{MinContent: suffixWant, MaxContent: suffixWant}) {
							t.Fatal("consumed marker still affects suffix", suffixWidths)
						}
						req.Prefix = checkpoint
						req.Geometry.Shape = leadingShape(100 * dimen.BP)
						next, err := firstfit.ContinueParagraph(req, nil)
						if err != nil {
							t.Fatal(err)
						}
						tail, err := khipu.Freeze(next)
						if err != nil {
							t.Fatal(err)
						}
						locked, _ := tail.Line(0)
						if !reflect.DeepEqual(locked, first) || tail.LineCount() != wantLines {
							t.Fatal("changed-width continuation changed prefix")
						}
					}
				})
			}
		}
	}
}
