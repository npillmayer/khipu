package khipu

import (
	"strings"
	"testing"
	"testing/iotest"
)

// WS-00: these neutral cases pin source analysis, not future blank-line layout.
// LF now has independent prepared controls; other separators retain their
// existing, narrower representation policy.
func TestExplicitBreakSourceBoundaries(t *testing.T) {
	const P, F = MaxPenalty, MaxMerit
	for _, tc := range []struct {
		name, text string
		ends       []uint64
		penalties  []Penalty
	}{
		{"empty", "", nil, nil},
		{"text", "A", []uint64{1}, []Penalty{F}},
		{"only-break", "\n", []uint64{1}, []Penalty{F}},
		{"leading", "\nA", []uint64{1, 2}, []Penalty{F, F}},
		{"terminal", "A\n", []uint64{1, 2}, []Penalty{P, F}},
		{"interior", "A\nB", []uint64{1, 2, 3}, []Penalty{P, F, F}},
		{"consecutive", "A\n\nB", []uint64{1, 2, 3, 4}, []Penalty{P, F, F, F}},
		{"two-blank", "\n\n", []uint64{1, 2}, []Penalty{F, F}},
		{"terminal-blank", "A\n\n", []uint64{1, 2, 3}, []Penalty{P, F, F}},
		{"multibyte", "é\n\nβ", []uint64{2, 3, 4, 6}, []Penalty{P, F, F, F}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readParagraphBoundaries(iotest.OneByteReader(strings.NewReader(tc.text)))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.ends) {
				t.Fatalf("source boundaries (no synthetic EOF): %+v; want %v", got, tc.ends)
			}
			for i, b := range got {
				if b.byteEnd != tc.ends[i] || b.scalarEnd != uint64(i+1) || b.penalty != tc.penalties[i] {
					t.Fatalf("boundary %d = %+v; want byte %d scalar %d penalty %v", i, b, tc.ends[i], i+1, tc.penalties[i])
				}
			}
		})
	}
}
