package counter

import (
	"fmt"
	"strings"
)

// Item is one line of the dealer's catalogue. Steel sections are billed by
// weight: a nominal mass per metre turns pieces and a cut length into kilograms
// at the day's rate per kg. Cement and hardware are billed by unit: a count at
// a price per bag or per piece.
//
// The rate kept here is the dealer's CURRENT rate — the steel rate they update
// as the market moves, the price the cement brand is selling at today. It is a
// convenience that pre-fills a new line; the rate that actually goes on a bill
// is snapshotted onto the invoice line when the bill is made, so a later change
// to this figure never rewrites a bill already given.
type Item struct {
	Code string    `json:"code"`
	Name string    `json:"name"`
	HSN  string    `json:"hsn"`
	Mode PriceMode `json:"mode"`

	// GramsPerMetre is the nominal mass of a by-weight section, used to compute
	// a theoretical weight from pieces and length. Zero means the item has no
	// per-metre figure and must be billed on a weighed quantity.
	GramsPerMetre int64 `json:"gramsPerMetre"`
	// Nominal records that GramsPerMetre is a nominal/standard figure (e.g. from
	// IS 1786), not a measured one — so a weight computed from it is theoretical.
	Nominal bool `json:"nominal"`

	// Unit is the billing unit for a by-unit item: "bag", "piece", "no.".
	Unit string `json:"unit"`

	// Rate is the current rate: paise per kg for a by-weight item, paise per
	// unit for a by-unit item.
	Rate     Money  `json:"rate"`
	RateNote string `json:"rateNote"`
	Note     string `json:"note"`
}

func (i *Item) canonical() {
	i.Name = clip(i.Name)
	i.HSN = clip(i.HSN)
	i.Unit = clip(i.Unit)
	i.RateNote = clip(i.RateNote)
	i.Note = clip(i.Note)
}

// Validate checks an item the dealer is saving.
func (i Item) Validate() error {
	if _, err := slug(i.Code); err != nil {
		return err
	}
	if strings.TrimSpace(i.Name) == "" {
		return fmt.Errorf("the item needs a name")
	}
	if _, err := ParsePriceMode(string(i.Mode)); err != nil {
		return err
	}
	if i.GramsPerMetre < 0 || i.GramsPerMetre > MaxWeightG {
		return fmt.Errorf("a mass per metre of %d g is out of range", i.GramsPerMetre)
	}
	if i.Rate < 0 || i.Rate > MaxRatePaise {
		return fmt.Errorf("a rate of %s is out of range", i.Rate.Plain())
	}
	if i.Mode == ByUnit && strings.TrimSpace(i.Unit) == "" {
		return fmt.Errorf("a by-unit item needs a unit, such as \"bag\" or \"piece\"")
	}
	return nil
}

// TheoreticalWeightG is the weight, in grams, of a number of pieces each cut to
// a length, at a nominal mass per metre. It is integer arithmetic throughout —
// grams per metre times millimetres, divided by the thousand millimetres in a
// metre, rounded half up to the gram — so the figure is exact and reproducible.
//
// It is THEORETICAL: it assumes every bar is exactly its nominal mass. A rolled
// bar is not, so the invoice marks a weight from this as theoretical and lets
// the dealer replace it with the weighbridge figure.
func TheoreticalWeightG(pieces, lengthMM, gramsPerMetre int64) int64 {
	if pieces <= 0 || lengthMM <= 0 || gramsPerMetre <= 0 {
		return 0
	}
	return roundDivHalfUp(pieces*gramsPerMetre*lengthMM, 1000)
}

// WeightAmount is the charge for a weight in grams at a rate in paise per kg,
// rounded half up to the paisa. Integer throughout: grams times paise-per-kg,
// divided by the thousand grams in a kilogram.
func WeightAmount(weightG int64, ratePerKg Money) Money {
	if weightG <= 0 || ratePerKg <= 0 {
		return 0
	}
	return Money(roundDivHalfUp(weightG*int64(ratePerKg), 1000))
}
