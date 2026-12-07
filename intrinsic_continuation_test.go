package khipu

import (
	"errors"
	"reflect"
	"testing"

	"github.com/npillmayer/khipu/dimen"
)

func TestIntrinsicExactManualCarry(t *testing.T) {
	for _, tc := range []struct {
		name, post string
		silent     bool
		lo, hi     dimen.DU
	}{
		{"spelling", "tail", false, 20, 40},
		{"empty", "", false, 5, 20},
		{"silent", "tail", true, 5, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, d, plan := ManualCheckpointFixtureForTest(t, "a-", tc.post, tc.silent)
			cp, err := Checkpoint(plan, 1)
			if err != nil {
				t.Fatal(err)
			}
			before := plan.Lines()
			// The accepted alternative is frozen in the checkpoint. Measurement may
			// not rediscover it or substitute a changed discovery-cache entry.
			delete(d.batches, 0)
			got, err := MeasureIntrinsic(k, d, MeasureRequest{Prefix: cp})
			want := IntrinsicWidths{tc.lo * dimen.BP, tc.hi * dimen.BP}
			if err != nil || got != want {
				t.Fatal("carry", got, err, "want", want)
			}
			again, err := MeasureIntrinsic(k, d, MeasureRequest{Prefix: cp})
			if err != nil || again != got || !reflect.DeepEqual(before, plan.Lines()) {
				t.Fatal("reuse", again, err)
			}
			other, _, _ := ManualCheckpointFixtureForTest(t, "a-", tc.post, tc.silent)
			if w, e := MeasureIntrinsic(other, d, MeasureRequest{Prefix: cp}); !errors.Is(e, ErrIllegalArguments) || w != (IntrinsicWidths{}) {
				t.Fatal("foreign", w, e)
			}
			done, e := Checkpoint(plan, len(plan.Lines()))
			if e != nil {
				t.Fatal(e)
			}
			if w, e := MeasureIntrinsic(k, d, MeasureRequest{Prefix: done}); e != nil || w != (IntrinsicWidths{}) {
				t.Fatal("exhausted", w, e)
			}
		})
	}
}

func TestIntrinsicConsumedAtomicRanges(t *testing.T) {
	q := intrinsicOwner()
	p := intrinsicPrepare(t, q, "\uFFFC \uFFFC", PrepareOptions{})
	k, d := p.material, p.discovery
	binding, err := BindParagraph(k, []AtomicAdvance{{ID: 1, Advance: 100}, {ID: 2, Advance: 20}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := NewTikray(BreakRequest{Binding: binding, Discovery: d, Geometry: GeometryRequest{Shape: geometryShapeFunc(func(int32) dimen.DU { return 200 })}}, []LineDecision{
		{End: BreakBoundary{Kind: OrdinaryBoundary, Knot: 1}, Geometry: LineGeometry{TargetWidth: 200}},
		{End: BreakBoundary{Kind: OrdinaryBoundary, Knot: k.KnotCount() - 1}, Geometry: LineGeometry{TargetWidth: 200}},
	}, PolicyRecord{Algorithm: FirstFitAlgorithm}, BreakDiagnostics{})
	if err != nil {
		t.Fatal(err)
	}
	cp, err := Checkpoint(plan, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []dimen.DU{20, 40} {
		w, e := MeasureIntrinsic(k, d, MeasureRequest{Prefix: cp, Atomics: []AtomicIntrinsic{{ID: 2, MinAdvance: v, MaxAdvance: v + 10}}})
		if e != nil || w != (IntrinsicWidths{v, v + 10}) {
			t.Fatal(w, e)
		}
	}
	for _, atoms := range [][]AtomicIntrinsic{nil, {{ID: 1, MinAdvance: 100, MaxAdvance: 100}, {ID: 2, MinAdvance: 20, MaxAdvance: 30}}, {{ID: 3}}} {
		w, e := MeasureIntrinsic(k, d, MeasureRequest{Prefix: cp, Atomics: atoms})
		if !errors.Is(e, ErrIllegalArguments) || w != (IntrinsicWidths{}) {
			t.Fatal("invalid suffix ranges", w, e)
		}
	}
	if w, e := MeasureIntrinsic(k, d, MeasureRequest{Prefix: &BreakCheckpoint{}}); !errors.Is(e, ErrIllegalArguments) || w != (IntrinsicWidths{}) {
		t.Fatal("zero checkpoint", w, e)
	}
}
