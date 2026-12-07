package khipu

import (
	"fmt"
	"math"

	"github.com/npillmayer/khipu/contracts"
	"github.com/npillmayer/khipu/dimen"
)

// IntrinsicWidths are natural inline bounds, not glue stretch/shrink capacities.
// Both are nonnegative and below dimen.Fil, with MinContent <= MaxContent.
type IntrinsicWidths struct {
	MinContent dimen.DU
	MaxContent dimen.DU
}

// AtomicIntrinsic supplies signed inline contributions, including caller-resolved
// horizontal margins. These are not border dimensions or layout elasticity.
// Endpoints must have magnitude below dimen.Fil and MinAdvance <= MaxAdvance.
type AtomicIntrinsic struct {
	ID                     contracts.AtomicID
	MinAdvance, MaxAdvance dimen.DU
}

// MeasureRequest supplies exactly one range per unconsumed atomic occurrence,
// in any ID order. Prefix, when nonnil, selects its exact remaining material,
// including pending discretionary carry. Consumed occurrences must be omitted.
// Requests and checkpoints are never modified or retained by measurement.
type MeasureRequest struct {
	Atomics []AtomicIntrinsic
	Prefix  *BreakCheckpoint
}

// MeasureIntrinsic evaluates prepared natural advances without binding,
// breaking, visual ordering or freezing. Min-content takes all supported optional
// breaks; max-content suppresses them. Both respect mandatory boundaries and trim
// discardables at span edges. Style/knot boundaries alone do not permit breaks.
// Generated paragraph fill, side skips, elasticity and breaker scoring are absent.
//
// NoHyphenation and bounded ExplicitHyphenation are supported. Explicit measurement
// lazily shapes and memoizes replacement pairs; multiple eligible positions in one
// textbox or multiple permitting variants return ErrUnsupportedPolicy. Automatic
// hyphenation remains unsupported, without a fallback to ordinary widths. Signed
// contributions are accumulated in checked int64, then normalized at the result
// boundary. Negative completed layout lines may still be unsupported by Freeze.
//
// Discovery must match the material's incarnation even with NoHyphenation.
// Inputs are consumed synchronously; failures return zero widths. Complete cached
// batches survive failed trials, and intrinsic rejection never poisons layout's
// cache. Borrowed source/styles/services must remain stable.
func MeasureIntrinsic(prepared *Khipu, discovery *Discovery, request MeasureRequest) (IntrinsicWidths, error) {
	if !discovery.validFor(prepared) || prepared.KnotCount() == 0 || prepared.material.paragraph == nil || prepared.KnotCount() != len(prepared.material.shaping.sources) {
		return IntrinsicWidths{}, ErrIllegalArguments
	}
	if prepared.hyphenation != NoHyphenation && prepared.hyphenation != ExplicitHyphenation {
		return IntrinsicWidths{}, fmt.Errorf("%w: automatic intrinsic hyphenation", ErrUnsupportedPolicy)
	}
	// The compiler always appends this generated trailer. Validate that identity;
	// no other zero-source or zero-width knot is excluded from measurement.
	trailer := prepared.KnotCount() - 1
	last, source := prepared.material.planes.knot(trailer), prepared.material.shaping.sources[trailer]
	end := prepared.material.paragraph.Raw().Len()
	if last.Kind != KTGlue || last.IsDiscardable() || last.Penalty > MaxMerit || last.Len != 0 ||
		last.Pos != prepared.material.paragraph.Offset+end || source.atomic != 0 || source.source.byteStart != end || source.source.byteEnd != end {
		return IntrinsicWidths{}, fmt.Errorf("%w: missing prepared paragraph trailer", ErrIllegalArguments)
	}
	start := 0
	var carry *KnotCore
	if cp := request.Prefix; cp != nil {
		if cp.material != prepared || cp.resume.NextKnot < 0 || cp.resume.NextKnot > prepared.KnotCount() {
			return IntrinsicWidths{}, ErrIllegalArguments
		}
		start = cp.resume.NextKnot
		if cp.resume.Carry != (AlternativeID{}) {
			a := cp.replacements[cp.resume.Carry]
			if a == nil || start == 0 || cp.resume.Carry.Source != start-1 {
				return IntrinsicWidths{}, ErrIllegalArguments
			}
			post := a.postCore
			// Carry keeps the original after-textbox boundary, including when
			// its spelling or advance is empty. Do not rediscover this split.
			post.Penalty = prepared.material.planes.knot(start - 1).Penalty
			carry = &post
		}
	}
	atoms := make(map[contracts.AtomicID]AtomicIntrinsic, len(request.Atomics))
	for _, atom := range request.Atomics {
		_, duplicate := atoms[atom.ID]
		if atom.ID == 0 || duplicate || atom.MinAdvance <= -dimen.Fil || atom.MaxAdvance >= dimen.Fil || atom.MinAdvance > atom.MaxAdvance {
			return IntrinsicWidths{}, fmt.Errorf("%w: invalid or duplicate atomic intrinsic range", ErrIllegalArguments)
		}
		atoms[atom.ID] = atom
	}
	// Validate all suffix identities before any discretionary discovery.
	count := 0
	for i := start; i < trailer; i++ {
		if id := prepared.material.shaping.sources[i].atomic; id != 0 {
			if _, ok := atoms[id]; !ok {
				return IntrinsicWidths{}, fmt.Errorf("%w: missing atomic intrinsic range for %d", ErrIllegalArguments, id)
			}
			count++
		}
	}
	if count != len(atoms) {
		return IntrinsicWidths{}, fmt.Errorf("%w: extraneous or consumed atomic intrinsic range", ErrIllegalArguments)
	}
	var minimum, maximum int64
	var minSpan, maxSpan []KnotCore
	finish := func(span *[]KnotCore, widest *int64) error {
		w, err := intrinsicKnotSpan(*span, nil)
		if err != nil {
			return err
		}
		*widest = max(*widest, w)
		*span = (*span)[:0]
		return nil
	}
	appendKnot := func(lo, hi KnotCore) error {
		minSpan, maxSpan = append(minSpan, lo), append(maxSpan, hi)
		if lo.Penalty < MaxPenalty {
			if err := finish(&minSpan, &minimum); err != nil {
				return err
			}
		}
		if hi.Penalty <= MaxMerit {
			if err := finish(&maxSpan, &maximum); err != nil {
				return err
			}
		}
		return nil
	}
	if carry != nil {
		if err := appendKnot(*carry, *carry); err != nil {
			return IntrinsicWidths{}, err
		}
	}
	for i := start; i < trailer; i++ {
		lo := prepared.material.planes.knot(i)
		hi := lo
		if id := prepared.material.shaping.sources[i].atomic; id != 0 {
			lo.W, hi.W = atoms[id].MinAdvance, atoms[id].MaxAdvance
		}
		if prepared.hyphenation == ExplicitHyphenation && lo.Kind == KTTextBox {
			batch, err := discovery.alternatives(i, true)
			if err != nil {
				return IntrinsicWidths{}, err
			}
			for _, replacement := range batch.alternatives {
				if replacement.preCore.Penalty >= MaxPenalty {
					continue
				}
				minSpan = append(minSpan, KnotCore{Kind: KTTextBox, W: replacement.preCore.W})
				if err := finish(&minSpan, &minimum); err != nil {
					return IntrinsicWidths{}, err
				}
				lo = KnotCore{Kind: KTTextBox, W: replacement.postCore.W, Penalty: lo.Penalty}
			}
		}
		if err := appendKnot(lo, hi); err != nil {
			return IntrinsicWidths{}, err
		}
	}
	if err := finish(&minSpan, &minimum); err != nil {
		return IntrinsicWidths{}, err
	}
	if err := finish(&maxSpan, &maximum); err != nil {
		return IntrinsicWidths{}, err
	}
	minimum, maximum = max(int64(0), minimum), max(minimum, maximum)
	if maximum >= int64(dimen.Fil) {
		return IntrinsicWidths{}, fmt.Errorf("%w: intrinsic width outside finite domain", ErrIllegalArguments)
	}
	return IntrinsicWidths{MinContent: dimen.DU(minimum), MaxContent: dimen.DU(maximum)}, nil
}

// Mirror logicalLine.trimAndMeasure's first/last-content rule, but keep signed
// completed widths for intrinsic normalization. Two passes avoid assuming that
// signed prefix widths grow monotonically or rearranging additions across neutral
// retained material. Each knot is visited a bounded number of times per query.
func intrinsicKnotSpan(knots []KnotCore, advance func(int) dimen.DU) (int64, error) {
	first, last := len(knots), -1
	for i, knot := range knots {
		if knot.IsContent() {
			first, last = min(first, i), i
		}
	}
	var width int64
	for i, knot := range knots {
		if knot.IsDiscardable() && (i < first || i > last) {
			continue
		}
		w := knot.W
		if advance != nil {
			w = advance(i)
		}
		var err error
		width, err = addIntrinsicAdvance(width, int64(w))
		if err != nil {
			return 0, err
		}
	}
	return width, nil
}

func addIntrinsicAdvance(sum, advance int64) (int64, error) {
	if (advance > 0 && sum > math.MaxInt64-advance) || (advance < 0 && sum < math.MinInt64-advance) {
		return 0, fmt.Errorf("%w: intrinsic advance accumulation overflow", ErrIllegalArguments)
	}
	return sum + advance, nil
}
