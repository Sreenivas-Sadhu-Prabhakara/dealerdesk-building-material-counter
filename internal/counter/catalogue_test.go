package counter

import "testing"

// Mislead #1: steel billed by weight. The theoretical weight must be exact
// integer arithmetic from the nominal mass, and the two weight sources
// (computed vs weighed) must be kept apart.
func TestTheoreticalWeight(t *testing.T) {
	// 10 pieces of 12 mm TMT, 12 m each, nominal 0.888 kg/m.
	// 10 * 888 g/m * 12 m = 106,560 g = 106.56 kg.
	if g := TheoreticalWeightG(10, 12000, 888); g != 106560 {
		t.Errorf("theoretical weight = %d g, want 106560", g)
	}
	// One 2.5 m cut of 16 mm, nominal 1.580 kg/m = 3.95 kg = 3950 g.
	if g := TheoreticalWeightG(1, 2500, 1580); g != 3950 {
		t.Errorf("cut weight = %d g, want 3950", g)
	}
	// Missing pieces or length yields zero, never a guess.
	if g := TheoreticalWeightG(0, 12000, 888); g != 0 {
		t.Errorf("no pieces should be 0, got %d", g)
	}
}

func TestWeightAmount(t *testing.T) {
	// 106.56 kg at ₹65.00/kg = ₹6,926.40.
	if a := WeightAmount(106560, 6500); a != 692640 {
		t.Errorf("weight amount = %d, want 692640", a)
	}
	// 3.95 kg at ₹72.50/kg = ₹286.375 -> ₹286.38 (half up to the paisa).
	if a := WeightAmount(3950, 7250); a != 28638 {
		t.Errorf("weight amount = %d, want 28638", a)
	}
}

func TestItemValidate(t *testing.T) {
	good := Item{Code: "tmt-12", Name: "TMT 12mm", HSN: "7214", Mode: ByWeight, GramsPerMetre: 888, Rate: 6500}
	if err := good.Validate(); err != nil {
		t.Errorf("good item rejected: %v", err)
	}
	bad := Item{Code: "cement", Name: "Cement", Mode: ByUnit, Rate: 39000} // no unit
	if err := bad.Validate(); err == nil {
		t.Errorf("by-unit item without a unit should be rejected")
	}
}
