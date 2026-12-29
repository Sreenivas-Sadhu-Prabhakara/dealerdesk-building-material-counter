package counter

import (
	"fmt"
	"sort"
	"strings"
)

// TaxRate is one row of the editable rate table: the rate for an HSN code (an
// empty HSN is a general row the dealer attaches a code to), as a whole number
// of basis points, with the instrument it comes from, the date it took effect,
// and whether the dealer has confirmed it against current rules.
//
// A rate is chosen for a line by HSN and by the DATE OF SUPPLY of the invoice,
// so a bill dated before a rate change gets the rate that was in force then.
// An UNVERIFIED rate makes the invoice a draft and blocks it from being issued
// until the dealer confirms the figure, so a guessed rate can never quietly end
// up on a tax invoice.
type TaxRate struct {
	HSN           string `json:"hsn"`
	Bps           int    `json:"bps"`
	Label         string `json:"label"`
	Notification  string `json:"notification"`
	EffectiveFrom Date   `json:"effectiveFrom"`
	Verified      bool   `json:"verified"`
}

// Validate checks a rate row the dealer is saving.
func (t TaxRate) Validate() error {
	if t.Bps < 0 || t.Bps > MaxBps {
		return fmt.Errorf("a tax rate of %d basis points is out of range (0 to %d)", t.Bps, MaxBps)
	}
	if strings.TrimSpace(t.Label) == "" {
		return fmt.Errorf("a rate needs a label, such as \"GST 18%%\"")
	}
	if len(t.HSN) > 12 {
		return fmt.Errorf("the HSN/SAC code %q is too long", t.HSN)
	}
	return nil
}

func (t TaxRate) canonical() TaxRate {
	t.HSN = clip(t.HSN)
	t.Label = clip(t.Label)
	t.Notification = clip(t.Notification)
	return t
}

// RateFor chooses the rate for an HSN at a date of supply: the row with a
// matching HSN whose effective date is the latest on or before the date. If no
// row matches it returns found=false, and the caller must surface that LOUDLY —
// a missing rate is not a zero-rated supply.
func RateFor(rates []TaxRate, hsn string, on Date) (TaxRate, bool) {
	hsn = strings.TrimSpace(hsn)
	var best TaxRate
	found := false
	for _, r := range rates {
		if !strings.EqualFold(strings.TrimSpace(r.HSN), hsn) {
			continue
		}
		if !on.Zero() && !r.EffectiveFrom.Zero() && r.EffectiveFrom.After(on) {
			continue // not yet in force on the day of supply
		}
		if !found || r.EffectiveFrom.After(best.EffectiveFrom) {
			best = r
			found = true
		}
	}
	return best, found
}

// TaxBreak is how one line's tax splits across the heads that appear on the
// invoice: CGST and SGST within a state, IGST across states, VAT on a BIR
// invoice. Exactly the heads in use are non-zero; the others stay nil.
type TaxBreak struct {
	Taxable Money `json:"taxable"`
	CGST    Money `json:"cgst"`
	SGST    Money `json:"sgst"`
	IGST    Money `json:"igst"`
	VAT     Money `json:"vat"`
	Total   Money `json:"total"`
}

// splitTax computes the tax on a taxable amount and splits it across heads. For
// GST within a state the total tax is split into CGST and SGST so the two halves
// add back to the total exactly (any odd paisa goes to SGST); across states it
// is one IGST figure; on a BIR invoice it is one VAT figure.
func splitTax(taxable Money, bps int, system TaxSystem, interState bool) TaxBreak {
	tax := ApplyRate(taxable, bps)
	b := TaxBreak{Taxable: taxable, Total: tax}
	switch system {
	case VAT:
		b.VAT = tax
	default: // GST
		if interState {
			b.IGST = tax
		} else {
			half := tax / 2
			b.CGST = half
			b.SGST = tax - half
		}
	}
	return b
}

func sortRates(rates []TaxRate) {
	sort.SliceStable(rates, func(i, j int) bool {
		if rates[i].HSN != rates[j].HSN {
			return rates[i].HSN < rates[j].HSN
		}
		return rates[i].EffectiveFrom.Before(rates[j].EffectiveFrom)
	})
}

// SameRates reports whether two rate tables are identical as sets, after
// canonicalisation and ignoring order. It is how the tool tells an untouched
// shipped default table apart from one the dealer has edited, so switching
// market can replace the one but never the other. A false result is the safe
// side: it keeps the dealer's rows rather than overwriting them.
func SameRates(a, b []TaxRate) bool {
	if len(a) != len(b) {
		return false
	}
	// TaxRate is comparable (every field is), so a multiset count compares the
	// two tables regardless of order.
	count := make(map[TaxRate]int, len(a))
	for _, r := range a {
		count[r.canonical()]++
	}
	for _, r := range b {
		count[r.canonical()]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}
