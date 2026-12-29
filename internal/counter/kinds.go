package counter

import (
	"fmt"
	"strings"
	"unicode"
)

// Jurisdiction is the market a register belongs to. It decides the tax system
// (GST in India, VAT on a BIR invoice in the Philippines) and the currency.
type Jurisdiction string

const (
	India       Jurisdiction = "IN"
	Philippines Jurisdiction = "PH"
)

// Label is how a jurisdiction is written in the interface.
func (j Jurisdiction) Label() string {
	switch j {
	case India:
		return "India"
	case Philippines:
		return "Philippines"
	default:
		return string(j)
	}
}

// Currency is the minor-unit currency for a market.
func (j Jurisdiction) Currency() string {
	if j == Philippines {
		return "PHP"
	}
	return "INR"
}

// TaxSystem is GST for India (CGST+SGST within a state, IGST across states) and
// VAT for the Philippine BIR invoice.
func (j Jurisdiction) TaxSystem() TaxSystem {
	if j == Philippines {
		return VAT
	}
	return GST
}

// AllJurisdictions lists the markets in interface order.
func AllJurisdictions() []Jurisdiction { return []Jurisdiction{India, Philippines} }

// ParseJurisdiction reads a market code case-insensitively, defaulting an empty
// one to India.
func ParseJurisdiction(raw string) (Jurisdiction, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "IN", "INDIA":
		return India, nil
	case "PH", "PHL", "PHILIPPINES":
		return Philippines, nil
	default:
		return "", fmt.Errorf("%q is not a market this tool knows: use IN or PH", raw)
	}
}

// TaxSystem names the tax regime on the invoice.
type TaxSystem string

const (
	GST TaxSystem = "GST"
	VAT TaxSystem = "VAT"
)

// PriceMode says how a catalogue item is billed.
type PriceMode string

const (
	// ByWeight bills steel: a nominal mass per metre turns pieces and a
	// cut length into a weight in kilograms, charged at the day's rate per kg —
	// or the dealer enters the weighbridge figure instead.
	ByWeight PriceMode = "weight"
	// ByUnit bills cement by the bag and hardware by the piece: a count times a
	// price per unit.
	ByUnit PriceMode = "unit"
)

// ParsePriceMode validates a price mode.
func ParsePriceMode(raw string) (PriceMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(ByWeight):
		return ByWeight, nil
	case string(ByUnit):
		return ByUnit, nil
	default:
		return "", fmt.Errorf("%q is not a way to bill: use weight or unit", raw)
	}
}

// EntryKind is one kind of movement on a customer's credit account.
type EntryKind string

const (
	// Charge is an invoice sold on credit: the customer owes this.
	Charge EntryKind = "charge"
	// Payment is money received from the customer.
	Payment EntryKind = "payment"
	// Adjust is a credit note or a write-off that reduces the balance.
	Adjust EntryKind = "adjustment"
	// Void supersedes an earlier entry recorded in error. It carries no amount
	// into the balance and the entry it names is left out of the balance too —
	// the mistake and its correction both stay visible in the log.
	Void EntryKind = "void"
)

// ParseEntryKind validates a ledger entry kind.
func ParseEntryKind(raw string) (EntryKind, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(Charge):
		return Charge, nil
	case string(Payment):
		return Payment, nil
	case string(Adjust):
		return Adjust, nil
	case string(Void):
		return Void, nil
	default:
		return "", fmt.Errorf("%q is not a ledger entry kind", raw)
	}
}

// Label is how an entry kind is written in the interface.
func (k EntryKind) Label() string {
	switch k {
	case Charge:
		return "Invoice on credit"
	case Payment:
		return "Payment received"
	case Adjust:
		return "Credit note / adjustment"
	case Void:
		return "Correction (voids an earlier entry)"
	default:
		return string(k)
	}
}

// slug normalises a short code: lower case, a-z, 0-9 and hyphens only. It backs
// an item code, which ends up in a JSON key and a query string.
func slug(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", fmt.Errorf("a code is needed — a short name such as \"tmt-12\"")
	}
	if len(s) > 60 {
		return "", fmt.Errorf("the code %q is too long: keep it under 60 characters", raw)
	}
	for _, r := range s {
		if r == '-' || unicode.IsDigit(r) || (r >= 'a' && r <= 'z') {
			continue
		}
		return "", fmt.Errorf("the code %q may use only a-z, 0-9 and hyphens", raw)
	}
	return s, nil
}

// customerKey is a customer's identity: the name with case, spaces and
// punctuation removed, so "A. Rao", "a rao" and "A Rao" are one account and the
// outstanding is never split across two spellings of the same person.
func customerKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// clip trims a free-text field, folds whitespace and control characters, and
// cuts it to a cap so a pasted paragraph cannot distort the data file.
func clip(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= MaxTextLen {
		return s
	}
	return string([]rune(s)[:MaxTextLen])
}
