package counter

import "testing"

// SameRates must tell an untouched shipped default table from an edited one, so
// switching market can reseed the one and never overwrite the other.
func TestSameRates(t *testing.T) {
	in := DefaultTaxRates(India)
	ph := DefaultTaxRates(Philippines)

	if !SameRates(in, DefaultTaxRates(India)) {
		t.Error("an untouched India default table should equal the India defaults")
	}
	// Order must not matter.
	shuffled := append([]TaxRate{in[len(in)-1]}, in[:len(in)-1]...)
	if !SameRates(shuffled, DefaultTaxRates(India)) {
		t.Error("rate tables should compare equal regardless of order")
	}
	if SameRates(in, ph) {
		t.Error("India and Philippines defaults must not compare equal")
	}
	// An edited rate (verified flipped, or a changed bps) is no longer the default.
	edited := append([]TaxRate(nil), in...)
	edited[0].Verified = !edited[0].Verified
	if SameRates(edited, DefaultTaxRates(India)) {
		t.Error("an edited rate table must not read as the untouched default")
	}
	// A different length is never equal.
	if SameRates(in[:len(in)-1], DefaultTaxRates(India)) {
		t.Error("a shorter table must not equal the defaults")
	}
}
