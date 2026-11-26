package khipu_test

import (
	"reflect"
	"runtime"
	"testing"
	"time"
	"weak"

	"github.com/npillmayer/khipu"
	"github.com/npillmayer/khipu/dimen"
	"github.com/npillmayer/khipu/linebreak/firstfit"
)

func TestManualCheckpointEmptyAndSilentReplacement(t *testing.T) {
	for _, tc := range []struct {
		name, pre, post string
		silent          bool
	}{
		{"empty pre and post", "", "", false},
		{"empty post", "LONG-", "", false},
		{"silent post", "a-", "z", true},
		{"changed spelling", "a-", "tail", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, d, p := khipu.ManualCheckpointFixtureForTest(t, tc.pre, tc.post, tc.silent)
			cp, err := khipu.Checkpoint(p, 1)
			if err != nil {
				t.Fatal(err)
			}
			b, err := khipu.BindParagraph(k, nil)
			if err != nil {
				t.Fatal(err)
			}
			seed, err := cp.SeedFor(b)
			if err != nil {
				t.Fatal(err)
			}
			if seed.Resume.Carry != p.Lines()[0].End.Alternative || seed.Resume.NextKnot != 1 || seed.PostBreak.Kind != khipu.KTTextBox || seed.PostBreak.Len != 1 {
				t.Fatal("lost replacement identity/provenance", seed)
			}
			if (tc.post == "" || tc.silent) && seed.PostBreak.W != 0 {
				t.Fatal(seed.PostBreak)
			}
			for _, w := range []dimen.DU{15, 30} {
				r := trialRequest(b, d, w*dimen.BP)
				r.Prefix = cp
				got, e := firstfit.ContinueParagraph(r, nil)
				if e != nil {
					t.Fatal(e)
				}
				if got.Lines()[0] != p.Lines()[0] {
					t.Fatal("prefix changed")
				}
				f, e := khipu.Freeze(got)
				if e != nil {
					t.Fatal(e)
				}
				if w == 15 && (tc.post == "" || tc.silent) && f.LineCount() != 3 {
					t.Fatal("zero-width carry omitted from trimming state", f.LineCount())
				}
				var end uint64
				pre, post, fills := 0, 0, 0
				for i := 0; i < f.LineCount(); i++ {
					l, _ := f.Line(i)
					if l.Source.Start != end {
						t.Fatal("source gap/overlap", l, end)
					}
					end = l.Source.End
				}
				for i := 0; i < f.KnotCount(); i++ {
					knot, _ := f.Knot(i)
					text, ok := f.CopyText(i)
					switch knot.Material {
					case khipu.PreBreakMaterial:
						pre++
						if !ok || !text.IsReplacement || text.ReplacementText != tc.pre || knot.Source.Bytes != (khipu.ByteRange{Start: 0, End: 3}) {
							t.Fatal(knot, text)
						}
					case khipu.PostBreakMaterial:
						post++
						if !ok || !text.IsReplacement || text.ReplacementText != tc.post || knot.Source.Bytes != (khipu.ByteRange{Start: 3, End: 4}) {
							t.Fatal(knot, text)
						}
						if (tc.post == "" || tc.silent) && (knot.W != 0 || len(text.Glyphs) != 0) {
							t.Fatal("silent replacement changed", knot, text)
						}
					case khipu.ParagraphFillMaterial:
						fills++
					}
				}
				if pre != 1 || post != 1 || fills != 1 || end != 8 {
					t.Fatal("lost/duplicated material", pre, post, fills, end)
				}
				next, e := khipu.Checkpoint(got, 2)
				if e != nil {
					t.Fatal(e)
				}
				r = trialRequest(b, d, 20*dimen.BP)
				r.Prefix = next
				last, e := firstfit.ContinueParagraph(r, nil)
				if e != nil {
					t.Fatal(e)
				}
				if !reflect.DeepEqual(last.Lines()[:2], got.Lines()[:2]) {
					t.Fatal("second resume changed prefix")
				}
			}
		})
	}
}

func TestManualCheckpointRetainsOnlyRequiredMaterial(t *testing.T) {
	// The certificate needs selected replacement arenas but no originating plan,
	// discovery/recipe, prior checkpoint, or binding. Frozen output needs neither.
	f, cpWeak, kWeak, bWeak := func() (*khipu.FrozenKhipu, weak.Pointer[khipu.BreakCheckpoint], weak.Pointer[khipu.Khipu], weak.Pointer[khipu.AtomicBinding]) {
		cp, b, f, pWeak, dWeak, kWeak := func() (*khipu.BreakCheckpoint, *khipu.AtomicBinding, *khipu.FrozenKhipu, weak.Pointer[khipu.Tikray], weak.Pointer[khipu.Discovery], weak.Pointer[khipu.Khipu]) {
			k, d, p := khipu.ManualCheckpointFixtureForTest(t, "a-", "", false)
			cp, e := khipu.Checkpoint(p, 1)
			if e != nil {
				t.Fatal(e)
			}
			b, e := khipu.BindParagraph(k, nil)
			if e != nil {
				t.Fatal(e)
			}
			f, e := khipu.Freeze(p)
			if e != nil {
				t.Fatal(e)
			}
			return cp, b, f, weak.Make(p), weak.Make(d), weak.Make(k)
		}()
		awaitManualCollection(t, func() bool { return pWeak.Value() == nil && dWeak.Value() == nil })
		seed, e := cp.SeedFor(b)
		if e != nil || seed.Resume.Carry == (khipu.AlternativeID{}) || seed.PostBreak.Len != 1 {
			t.Fatal("carry lost with discovery", seed, e)
		}
		return f, weak.Make(cp), kWeak, weak.Make(b)
	}()
	awaitManualCollection(t, func() bool { return cpWeak.Value() == nil && bWeak.Value() == nil && kWeak.Value() == nil })
	pre, post := 0, 0
	for i := 0; i < f.KnotCount(); i++ {
		k, _ := f.Knot(i)
		x, ok := f.CopyText(i)
		if k.Material == khipu.PreBreakMaterial {
			pre++
			if !ok || x.ReplacementText != "a-" {
				t.Fatal(x)
			}
		}
		if k.Material == khipu.PostBreakMaterial {
			post++
			if !ok || !x.IsReplacement || x.ReplacementText != "" || k.Source.Bytes.End != 4 {
				t.Fatal(k, x)
			}
		}
	}
	if pre != 1 || post != 1 {
		t.Fatal(pre, post)
	}
	runtime.KeepAlive(f)
}

func awaitManualCollection(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("working handle retained")
		}
		runtime.GC()
		runtime.Gosched()
		time.Sleep(time.Millisecond)
	}
}
