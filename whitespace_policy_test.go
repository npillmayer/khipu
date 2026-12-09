package khipu

import (
	"errors"
	"github.com/npillmayer/khipu/contracts"
	"github.com/npillmayer/khipu/dimen"
	"strings"
	"testing"
)

func TestWhitespacePolicyValidationAndPermissions(t *testing.T) {
	for _, policy := range []WhitespacePolicy{
		{Ranges: []WhitespaceRange{{Start: 1, End: 2}}}, // inside é
		{Ranges: []WhitespaceRange{{End: 3}, {Start: 2, End: 4}}},
		{Ranges: []WhitespaceRange{{Start: 2, End: 2}}},
		{Ranges: []WhitespaceRange{{End: 99}}},
		{Boundaries: []WrapBoundary{{ByteOffset: 1}}},
		{Boundaries: []WrapBoundary{{ByteOffset: 2}, {ByteOffset: 2}}},
		{Boundaries: []WrapBoundary{{ByteOffset: 0}}},
		{Boundaries: []WrapBoundary{{ByteOffset: 5}}},
	} {
		bounds, e := readParagraphBoundaries(strings.NewReader("é A\n"))
		if e != nil {
			t.Fatal(e)
		}
		if e = applyWhitespacePolicy(bounds, policy); !errors.Is(e, ErrIllegalArguments) {
			t.Fatal(policy, e)
		}
	}
	b, e := readParagraphBoundaries(strings.NewReader("a b\nc"))
	if e != nil {
		t.Fatal(e)
	}
	original := b[1].penalty
	e = applyWhitespacePolicy(b, WhitespacePolicy{Ranges: []WhitespaceRange{{End: 5, PreserveSpaces: true, NoWrap: true}}, Boundaries: []WrapBoundary{{ByteOffset: 2, Wrap: true}, {ByteOffset: 4}}})
	if e != nil || b[1].penalty != original || !b[1].preserveSpace || b[0].preserveSpace || b[3].penalty != MaxMerit {
		t.Fatal(b, e)
	}
}

func TestRetainedSourceGlueSheltersSpaces(t *testing.T) {
	for _, w := range []int{0, 7} {
		k := KnotCore{Kind: KTGlue, Len: 1, W: dimen.DU(w)}
		if !k.IsContent() {
			t.Fatal("retained source glue is content", w)
		}
		k.Flags = KFDiscardable
		if k.IsContent() {
			t.Fatal("discardable is content")
		}
		k.Flags = 0
		k.Len = 0
		if k.IsContent() {
			t.Fatal("fill is content")
		}
	}
}

func TestWhitespacePolicyAfterAtomicOverrides(t *testing.T) {
	p := preparationParagraph(t, "a\ufffcb")
	for _, permit := range []bool{false, true} {
		b, e := prepareParagraphBoundaries(p)
		if e != nil {
			t.Fatal(e)
		}
		atoms, e := prepareAtomicAnchors(p, b, []contracts.AtomicAnchor{{ID: 1, ByteOffset: 1}})
		if e != nil {
			t.Fatal(e)
		}
		if e = applyAtomicBoundaries(b, atoms, []AtomicBoundary{{ByteOffset: 4, Action: AllowBoundary}}); e != nil {
			t.Fatal(e)
		}
		policy := WhitespacePolicy{Ranges: []WhitespaceRange{{End: 5, NoWrap: true}}}
		if permit {
			policy.Boundaries = []WrapBoundary{{ByteOffset: 4, Wrap: true}}
		}
		if e = applyWhitespacePolicy(b, policy); e != nil {
			t.Fatal(e)
		}
		if (b[1].penalty < MaxPenalty) != permit {
			t.Fatal("atomic edge escaped resolved permission", b)
		}
	}
}
