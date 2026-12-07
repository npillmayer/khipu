package firstfit

import (
	"testing"

	"github.com/npillmayer/khipu"
)

// Both a normal space and a generated leading box create an earlier checkpoint.
// A word that cannot hyphenate beside that prefix must be reconsidered alone.
func TestExplicitWordReconsideredAfterEarlierCheckpoint(t *testing.T) {
	for _, source := range []string{"aa ab\u00adcd", "aa ab\u00adcd z"} {
		m, d, _ := manualMaterial(t, source, khipu.ExplicitHyphenation)
		r := manualRequest(t, m, d, 15, nil)
		plan, err := BreakParagraph(r, nil)
		if err != nil {
			t.Fatal(err)
		}
		f, err := khipu.Freeze(plan)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for i := 0; i < f.KnotCount(); i++ {
			tx, ok := f.CopyText(i)
			found = found || ok && tx.IsReplacement
		}
		if !found {
			t.Fatal("soft hyphen lost after committing preceding line", source)
		}
		first, _ := f.Line(0)
		if first.Source.End > 3 {
			t.Fatal("word was not deferred", first)
		}
	}
}
