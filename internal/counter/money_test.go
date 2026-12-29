package counter

import "testing"

func TestParseMoneyPlainAndGrouped(t *testing.T) {
	cases := []struct {
		in   string
		want Money
	}{
		{"0", 0},
		{"65", 6500},
		{"65.5", 6550},
		{"65.50", 6550},
		{"1,00,000", 10000000},      // Indian grouping
		{"100,000", 10000000},       // international grouping
		{"1,00,000.00", 10000000},   // Indian with decimals
		{"12,34,567.89", 123456789}, // longer Indian grouping
		{"1,234,567.89", 123456789}, // longer international grouping
		{"₹1,250.75", 125075},       // pasted-back display value
		{"Rs 1250", 125000},
		{"999999999", 99999999900},
	}
	for _, c := range cases {
		got, err := ParseMoney(c.in)
		if err != nil {
			t.Errorf("ParseMoney(%q) errored: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseMoney(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

// These are the comma traps: a decimal comma or a stray group must be refused,
// never silently read as a different number (trap 25).
func TestParseMoneyRejectsBadCommas(t *testing.T) {
	bad := []string{"1,5", "1,00,00", "80,50", "1,0000", "12,34,5678.0", "", ",", "1,,000", "1.2.3", "1.234", "abc", "1,00,000.123"}
	for _, in := range bad {
		if got, err := ParseMoney(in); err == nil {
			t.Errorf("ParseMoney(%q) should have failed, got %d", in, got)
		}
	}
}

// Every value the tool itself pre-fills must read back through the parser
// unchanged (trap 25, last line).
func TestMoneyPlainRoundTrips(t *testing.T) {
	for _, m := range []Money{0, 1, 99, 100, 6550, 10000000, 123456789, -4250} {
		got, err := ParseMoney(m.Plain())
		if err != nil {
			t.Fatalf("ParseMoney(%q) from Plain(%d): %v", m.Plain(), m, err)
		}
		if got != m {
			t.Fatalf("round-trip %d -> %q -> %d", m, m.Plain(), got)
		}
	}
}

func TestDisplayGrouping(t *testing.T) {
	if got := Money(12345678).Display("INR"); got != "₹1,23,456.78" {
		t.Errorf("INR display = %q", got)
	}
	if got := Money(12345678).Display("PHP"); got != "₱123,456.78" {
		t.Errorf("PHP display = %q", got)
	}
	if got := Money(500).Display("INR"); got != "₹5.00" {
		t.Errorf("small INR display = %q", got)
	}
}

func TestParseScaled(t *testing.T) {
	cases := []struct {
		raw    string
		scale  int64
		maxDec int
		want   int64
	}{
		{"2.5", 1000, 3, 2500},   // metres -> millimetres
		{"12", 1000, 3, 12000},   // whole metres
		{"0.888", 1000, 3, 888},  // kg/m -> grams/m
		{"10.6", 1000, 3, 10600}, // kg -> grams
		{"18", 100, 2, 1800},     // percent -> basis points
		{"2.5", 100, 2, 250},     // 2.5% -> 250 bps
		{"0.25", 100, 2, 25},     // 0.25% -> 25 bps
		{"50", 1, 0, 50},         // a whole count
		{"1,000", 1, 0, 1000},    // grouped count
	}
	for _, c := range cases {
		got, err := ParseScaled(c.raw, c.scale, c.maxDec)
		if err != nil {
			t.Errorf("ParseScaled(%q,%d,%d) errored: %v", c.raw, c.scale, c.maxDec, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseScaled(%q,%d,%d) = %d, want %d", c.raw, c.scale, c.maxDec, got, c.want)
		}
	}
	// A fractional count and a mis-grouped number are both refused.
	if _, err := ParseScaled("5.5", 1, 0); err == nil {
		t.Error("a fractional count should be refused")
	}
	if _, err := ParseScaled("1,5", 1000, 3); err == nil {
		t.Error("a mis-grouped number should be refused")
	}
}

func TestApplyRateHalfUp(t *testing.T) {
	// 18% of ₹100.00 = ₹18.00 exactly.
	if got := ApplyRate(10000, 1800); got != 1800 {
		t.Errorf("18%% of 10000 = %d, want 1800", got)
	}
	// 18% of ₹692.64: 69264*1800/10000 = 12467.52 -> 12468 (half up).
	if got := ApplyRate(69264, 1800); got != 12468 {
		t.Errorf("18%% of 69264 = %d, want 12468", got)
	}
	// A deliberate .5 boundary: 2.5% of ₹2.00 = 5.0 -> 5 paise.
	if got := ApplyRate(200, 250); got != 5 {
		t.Errorf("2.5%% of 200 = %d, want 5", got)
	}
	// 0.25% special rate works through the same path.
	if got := ApplyRate(100000, 25); got != 250 {
		t.Errorf("0.25%% of 100000 = %d, want 250", got)
	}
}

func TestRoundToMajor(t *testing.T) {
	cases := []struct {
		in                Money
		wantRounded, wOff Money
	}{
		{12468, 12500, 32},  // .68 up to the next rupee, +32 paise round-off
		{12432, 12400, -32}, // .32 down, -32 paise
		{12450, 12500, 50},  // exactly half rounds up (away from zero)
		{12500, 12500, 0},   // already whole
	}
	for _, c := range cases {
		r, off := RoundToMajor(c.in)
		if r != c.wantRounded || off != c.wOff {
			t.Errorf("RoundToMajor(%d) = (%d, %d), want (%d, %d)", c.in, r, off, c.wantRounded, c.wOff)
		}
		if r != c.in+off {
			t.Errorf("round-off does not reconcile: %d + %d != %d", c.in, off, r)
		}
	}
}
