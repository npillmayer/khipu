package dimen_test

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"testing"

	"github.com/npillmayer/khipu/dimen"
)

func TestPhysicalConversionUnitsAndRounding(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		convert              func(float64, dimen.Rounding) (dimen.DU, error)
		input                float64
		nearest, floor, ceil dimen.DU
	}{
		{"css inch", dimen.FromCSSPixels, 96, dimen.IN, dimen.IN, dimen.IN},
		{"bp inch", dimen.FromPoints, 72, dimen.IN, dimen.IN, dimen.IN},
		{"css pixel", dimen.FromCSSPixels, 1, 49152, 49152, 49152},
		{"css positive tie", dimen.FromCSSPixels, 1.0 / 32768, 2, 1, 2},
		{"css negative tie", dimen.FromCSSPixels, -1.0 / 32768, -2, -2, -1},
		{"css fraction", dimen.FromCSSPixels, 1.0 / 65536, 1, 0, 1},
		{"bp positive tie", dimen.FromPoints, 1.0 / 131072, 1, 0, 1},
		{"bp negative tie", dimen.FromPoints, -1.0 / 131072, -1, -1, 0},
		{"css zero", dimen.FromCSSPixels, 0, 0, 0, 0},
		{"bp negative zero", dimen.FromPoints, math.Copysign(0, -1), 0, 0, 0},
		{"css tiny", dimen.FromCSSPixels, math.SmallestNonzeroFloat64, 0, 0, 1},
		{"bp tiny negative", dimen.FromPoints, -math.SmallestNonzeroFloat64, 0, -1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for mode, want := range []dimen.DU{tc.nearest, tc.floor, tc.ceil} {
				if got, err := tc.convert(tc.input, dimen.Rounding(mode)); err != nil || got != want {
					t.Fatalf("mode %d: %d, %v; want %d", mode, got, err, want)
				}
			}
		})
	}
}

func TestCSSConversionPreservesMultiplicationResidual(t *testing.T) {
	// Each input lies just below the exact DU boundary, although ordinary
	// float64 multiplication lands on it. The negative cases reverse the side.
	for _, tc := range []struct {
		px   float64
		mode dimen.Rounding
		want dimen.DU
	}{
		{1.0 / 49152, dimen.Floor, 0}, {-1.0 / 49152, dimen.Ceil, 0},
		{0.5 / 49152, dimen.Nearest, 0}, {-0.5 / 49152, dimen.Nearest, 0},
		{math.Nextafter(2.5/49152, 0), dimen.Nearest, 2},
		{-math.Nextafter(2.5/49152, 0), dimen.Nearest, -2},
	} {
		got, err := dimen.FromCSSPixels(tc.px, tc.mode)
		if err != nil || got != tc.want {
			t.Fatalf("%.20g, mode %d: %d, %v", tc.px, tc.mode, got, err)
		}
	}
}

func TestPhysicalConversionRejectsInvalidInput(t *testing.T) {
	for _, convert := range []func(float64, dimen.Rounding) (dimen.DU, error){dimen.FromCSSPixels, dimen.FromPoints} {
		for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), math.MaxFloat64, -math.MaxFloat64} {
			for _, mode := range []dimen.Rounding{dimen.Nearest, dimen.Floor, dimen.Ceil} {
				if got, err := convert(v, mode); got != 0 || !errors.Is(err, dimen.ErrConversion) {
					t.Fatalf("invalid input: %g, %d => %d, %v", v, mode, got, err)
				}
			}
		}
		for _, mode := range []dimen.Rounding{3, 255} {
			if got, err := convert(0, mode); got != 0 || !errors.Is(err, dimen.ErrConversion) {
				t.Fatalf("invalid mode: %d => %d, %v", mode, got, err)
			}
		}
	}
	// Raw values inside the domain can still round onto a reserved sentinel.
	for _, sign := range []float64{-1, 1} {
		bp := sign * (float64(dimen.Fil) - .25) / 65536
		inward := dimen.Floor
		if sign < 0 {
			inward = dimen.Ceil
		}
		if got, err := dimen.FromPoints(bp, inward); err != nil || got != dimen.DU(sign)*(dimen.Fil-1) {
			t.Fatal(got, err)
		}
		if got, err := dimen.FromPoints(bp, dimen.Nearest); got != 0 || !errors.Is(err, dimen.ErrConversion) {
			t.Fatal("rounded sentinel", got, err)
		}
	}
}

// An independent rational oracle interprets the input float exactly. It does
// not multiply floats or use FMA/math.Round to determine the expected integer.
func exactConversion(value float64, scale int64, mode dimen.Rounding) (dimen.DU, bool) {
	x := new(big.Rat).SetFloat64(value)
	if x == nil {
		return 0, false
	}
	x.Mul(x, big.NewRat(scale, 1))
	if new(big.Rat).Abs(x).Cmp(big.NewRat(int64(dimen.Fil), 1)) >= 0 {
		return 0, false
	}
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(x.Num(), x.Denom(), r)
	sign := x.Sign()
	adjust := mode == dimen.Floor && sign < 0 && r.Sign() != 0 || mode == dimen.Ceil && sign > 0 && r.Sign() != 0
	if mode == dimen.Nearest {
		adjust = new(big.Int).Lsh(new(big.Int).Abs(r), 1).Cmp(x.Denom()) >= 0
	}
	if adjust {
		q.Add(q, big.NewInt(int64(sign)))
	}
	if new(big.Int).Abs(q).Cmp(big.NewInt(int64(dimen.Fil))) >= 0 {
		return 0, false
	}
	return dimen.DU(q.Int64()), true
}

func TestPhysicalConversionBoundaryOracle(t *testing.T) {
	for _, unit := range []struct {
		name    string
		scale   int64
		convert func(float64, dimen.Rounding) (dimen.DU, error)
	}{{"CSS", 49152, dimen.FromCSSPixels}, {"BP", 65536, dimen.FromPoints}} {
		t.Run(unit.name, func(t *testing.T) {
			values := []float64{0, math.SmallestNonzeroFloat64, -math.SmallestNonzeroFloat64}
			for _, du := range []int64{0, 1, 2, 3, 7, 839001, 16777215, 16777216, 16777217, 500000001, int64(dimen.Fil) - 1, int64(dimen.Fil), int64(dimen.Fil) + 1} {
				for _, half := range []float64{-.5, 0, .5} {
					v := (float64(du) + half) / float64(unit.scale)
					for _, sign := range []float64{-1, 1} {
						x := sign * v
						values = append(values, x, math.Nextafter(x, math.Inf(-1)), math.Nextafter(x, math.Inf(1)))
					}
				}
			}
			for _, px := range []float32{0, 0.1, 20.3, 100, 17.455019, math.SmallestNonzeroFloat32} {
				values = append(values, float64(px), float64(math.Nextafter32(px, float32(math.Inf(-1)))), float64(math.Nextafter32(px, float32(math.Inf(1)))))
			}
			rng := rand.New(rand.NewSource(42))
			for range 1000 {
				values = append(values, (rng.Float64()*2-1)*float64(dimen.Fil)/float64(unit.scale), math.Float64frombits(rng.Uint64()))
			}
			for _, v := range values {
				for _, mode := range []dimen.Rounding{dimen.Nearest, dimen.Floor, dimen.Ceil} {
					want, valid := exactConversion(v, unit.scale, mode)
					got, err := unit.convert(v, mode)
					if valid && (err != nil || got != want) || !valid && (got != 0 || !errors.Is(err, dimen.ErrConversion)) {
						t.Fatalf("input %.20g mode %d => %d, %v; want %d, valid=%v", v, mode, got, err, want, valid)
					}
				}
			}
		})
	}
}

func TestCSSPixelsFiniteDomainAndRoundTrip(t *testing.T) {
	for _, d := range []dimen.DU{0, 1, -1, 49152, -49152, dimen.BP, dimen.IN, 16777217, -16777217, dimen.Fil - 1, -dimen.Fil + 1} {
		px, err := dimen.CSSPixels(d)
		if err != nil {
			t.Fatal(d, err)
		}
		got, err := dimen.FromCSSPixels(px, dimen.Nearest)
		if err != nil || got != d {
			t.Fatal("round trip", d, px, got, err)
		}
		if d == 49152 && px != 1 || d == dimen.IN && px != 96 || d == dimen.BP && px != 4.0/3 {
			t.Fatal("unit scale", d, px)
		}
	}
	for _, d := range []dimen.DU{dimen.Fil, -dimen.Fil, dimen.Fill, -dimen.Fill, dimen.Filll, -dimen.Filll, dimen.Infinity, -dimen.Infinity, math.MinInt32} {
		if px, err := dimen.CSSPixels(d); px != 0 || !errors.Is(err, dimen.ErrConversion) {
			t.Fatal("accepted nonphysical DU", d, px, err)
		}
	}
}

func ExampleFromCSSPixels() {
	physical, _ := dimen.FromCSSPixels(1.0/32768, dimen.Nearest)
	available, _ := dimen.FromCSSPixels(1.0/32768, dimen.Floor)
	required, _ := dimen.FromCSSPixels(1.0/32768, dimen.Ceil)
	inch, _ := dimen.FromPoints(72, dimen.Nearest)
	pixels, _ := dimen.CSSPixels(inch)
	fmt.Println(physical, available, required)
	fmt.Println(pixels)
	// Output:
	// 2sp 1sp 2sp
	// 96
}
