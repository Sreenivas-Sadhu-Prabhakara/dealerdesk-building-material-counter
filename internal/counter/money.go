package counter

import (
	"fmt"
	"strings"
)

// Money is an amount in minor units — paise for rupees, centavos for pesos —
// held as a whole number so that a bill is added up the way a shopkeeper adds
// it up, exactly, and never as a binary float that drifts a paisa over a long
// invoice. Both currencies this tool serves divide into a hundred, so one
// minor unit is 1/100 of the displayed amount.
type Money int64

// Minor is the number of minor units in one major unit (a rupee or a peso).
const Minor = 100

// FromMajor builds Money from whole and minor parts, e.g. FromMajor(65, 50) is
// ₹65.50. It is for literals in code and tests.
func FromMajor(major, minor int64) Money { return Money(major*Minor + minor) }

// Plain renders the amount with a dot and exactly two places and NO grouping,
// so that a value the tool writes into an input reads back through ParseMoney
// unchanged. Pre-fills and edit forms use this; display text uses Display.
func (m Money) Plain() string {
	neg := m < 0
	v := int64(m)
	if neg {
		v = -v
	}
	s := fmt.Sprintf("%d.%02d", v/Minor, v%Minor)
	if neg {
		return "-" + s
	}
	return s
}

// Display renders the amount for reading: grouped in the Indian system for INR
// and the international system otherwise, with the currency's symbol. It is
// never fed back into a parser; Plain is.
func (m Money) Display(currency string) string {
	neg := m < 0
	v := int64(m)
	if neg {
		v = -v
	}
	whole := v / Minor
	frac := v % Minor
	var grouped string
	if strings.EqualFold(currency, "INR") {
		grouped = groupIndian(whole)
	} else {
		grouped = groupInternational(whole)
	}
	out := fmt.Sprintf("%s%s.%02d", symbolFor(currency), grouped, frac)
	if neg {
		return "-" + out
	}
	return out
}

func symbolFor(currency string) string {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "INR", "":
		return "₹"
	case "PHP":
		return "₱"
	default:
		return strings.ToUpper(strings.TrimSpace(currency)) + " "
	}
}

func groupInternational(n int64) string {
	s := fmt.Sprintf("%d", n)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	return strings.Join(parts, ",")
}

func groupIndian(n int64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	head := s[:len(s)-3]
	tail := s[len(s)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(parts, ",") + "," + tail
}

// ParseMoney reads an amount a human typed and refuses anything it cannot read
// cleanly, rather than guessing.
//
// A comma is accepted only as a well-formed thousands separator, in either the
// Indian grouping (1,00,000) or the international grouping (100,000). A decimal
// comma ("80,50" for eighty and a half) and a stray group ("1,5") are refused
// with a message that quotes what was typed, because silently turning 80,50
// into 8050 is how a bill is wrong by a hundredfold. At most two decimal places
// are taken, since a paisa is the smallest unit there is.
func ParseMoney(raw string) (Money, error) {
	v, err := ParseScaled(stripCurrency(raw), Minor, 2)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount: %w", raw, err)
	}
	return Money(v), nil
}

func stripCurrency(raw string) string {
	s := strings.TrimSpace(raw)
	for _, p := range []string{"₹", "₱", "Rs.", "Rs", "RS", "rs", "INR", "PHP", "P"} {
		if t := strings.TrimPrefix(s, p); t != s {
			return strings.TrimSpace(t)
		}
	}
	return s
}

// ParseScaled reads a human-typed decimal into a whole number of the smallest
// unit, where scale is the number of smallest units in one whole (100 for money
// to the paisa, 1000 for a length in metres read to the millimetre) and
// maxDecimals is how many places after the point are allowed. It applies the
// same strict comma rule as money everywhere a number is typed, so a length or
// a weight cannot be mis-grouped either. The result is exact integer
// arithmetic: no binary float ever touches a billed quantity.
func ParseScaled(raw string, scale int64, maxDecimals int) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("the field is empty")
	}
	neg := false
	switch s[0] {
	case '-':
		neg = true
		s = strings.TrimSpace(s[1:])
	case '+':
		s = strings.TrimSpace(s[1:])
	}
	if s == "" {
		return 0, fmt.Errorf("there are no digits")
	}

	intPart, fracPart := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, fracPart = s[:i], s[i+1:]
		if strings.ContainsRune(fracPart, '.') {
			return 0, fmt.Errorf("it has more than one decimal point")
		}
	}

	wholeDigits, err := ungroup(intPart)
	if err != nil {
		return 0, err
	}
	for _, r := range fracPart {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("the part after the point is not all digits")
		}
	}
	if len(fracPart) > maxDecimals {
		return 0, fmt.Errorf("it has more than %d places after the point", maxDecimals)
	}

	var whole int64
	for _, r := range wholeDigits {
		whole = whole*10 + int64(r-'0')
		if whole > 1<<52 {
			return 0, fmt.Errorf("it is a larger number than this tool takes")
		}
	}
	// Pad the fractional digits out to the scale's width, e.g. ".5" at scale 100
	// is 50 paise, at scale 1000 is 500 millimetres of a metre.
	frac := int64(0)
	width := decimalWidth(scale)
	for i := 0; i < width; i++ {
		frac *= 10
		if i < len(fracPart) {
			frac += int64(fracPart[i] - '0')
		}
	}
	v := whole*scale + frac
	if neg {
		v = -v
	}
	return v, nil
}

// decimalWidth is the number of decimal places a scale carries: 2 for 100,
// 3 for 1000, 0 for 1.
func decimalWidth(scale int64) int {
	n := 0
	for scale >= 10 {
		scale /= 10
		n++
	}
	return n
}

// ungroup validates a possibly comma-grouped integer string and returns just
// its digits. With no comma, any run of digits is fine. With commas, the groups
// must match the international system (first 1–3 digits, the rest exactly 3) or
// the Indian system (rightmost exactly 3, the rest exactly 2, the leftmost 1 or
// 2) — nothing else.
func ungroup(s string) (string, error) {
	if s == "" {
		return "", fmt.Errorf("no digits before the point")
	}
	if !strings.ContainsRune(s, ',') {
		for _, r := range s {
			if r < '0' || r > '9' {
				return "", fmt.Errorf("it has a character that is not a digit")
			}
		}
		return s, nil
	}
	groups := strings.Split(s, ",")
	for _, g := range groups {
		if g == "" {
			return "", fmt.Errorf("a comma group is empty")
		}
		for _, r := range g {
			if r < '0' || r > '9' {
				return "", fmt.Errorf("a comma group has a character that is not a digit")
			}
		}
	}
	if validInternationalGroups(groups) || validIndianGroups(groups) {
		return strings.Join(groups, ""), nil
	}
	return "", fmt.Errorf("the commas are not a thousands grouping this tool recognises (use 1,00,000 or 100,000)")
}

func validInternationalGroups(groups []string) bool {
	if len(groups) < 2 {
		return false
	}
	if len(groups[0]) < 1 || len(groups[0]) > 3 {
		return false
	}
	for _, g := range groups[1:] {
		if len(g) != 3 {
			return false
		}
	}
	return true
}

func validIndianGroups(groups []string) bool {
	if len(groups) < 2 {
		return false
	}
	last := len(groups) - 1
	if len(groups[last]) != 3 {
		return false
	}
	if len(groups[0]) < 1 || len(groups[0]) > 2 {
		return false
	}
	for _, g := range groups[1:last] {
		if len(g) != 2 {
			return false
		}
	}
	return true
}

// ApplyRate multiplies an amount by a rate given in basis points (hundredths of
// a per cent: 18% is 1800, 2.5% is 250, 0.25% is 25), rounding the result half
// up to the nearest minor unit. Keeping the rate as a whole number of basis
// points means the tax on a line is integer arithmetic from end to end with no
// float anywhere.
func ApplyRate(base Money, bps int) Money {
	return Money(roundDivHalfUp(int64(base)*int64(bps), 10000))
}

// RoundToMajor rounds an amount to the nearest whole major unit (rupee or peso)
// and returns both the rounded amount and the round-off applied, half away from
// zero. A GST tax invoice rounds the total payable to the nearest rupee under
// section 170 of the CGST Act; the round-off line is shown so the figure is
// never silently moved.
func RoundToMajor(m Money) (rounded, roundOff Money) {
	rounded = Money(roundDivHalfUp(int64(m), Minor) * Minor)
	return rounded, rounded - m
}

// roundDivHalfUp divides a by b (b > 0) rounding half away from zero, so .5
// goes to the larger magnitude in either direction. Stated rounding mode:
// round-half-up (away from zero) to the smallest unit.
func roundDivHalfUp(a, b int64) int64 {
	if b == 0 {
		return 0
	}
	if a >= 0 {
		return (a + b/2) / b
	}
	return -((-a + b/2) / b)
}
