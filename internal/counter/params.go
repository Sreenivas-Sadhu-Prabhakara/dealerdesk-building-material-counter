package counter

// Every figure this tool ships lives here, is labelled, and is editable inside
// the tool. Nothing here is a fee: a steel rate changes daily and a cement
// price is the brand's, so both are typed by the dealer. What is shipped is
// (1) the nominal mass per metre of standard TMT bars, which is a published
// engineering constant, and (2) the current GST/VAT rate for cement and steel,
// which the September-2025 rate reform settled — and both are editable.

// Sanity caps. They stop a slipped digit from producing nonsense, not a real
// quantity: a counter sells tonnes of steel, not a kilotonne in one line.
const (
	// MaxTextLen caps every free-text field.
	MaxTextLen = 300
	// MaxItems caps the catalogue.
	MaxItems = 2000
	// MaxLines caps one invoice.
	MaxLines = 200
	// MaxPieces caps the pieces on one line.
	MaxPieces = 100000
	// MaxLengthMM caps a cut length at 100 m, far beyond any bar.
	MaxLengthMM = 100000
	// MaxWeightG caps one line's weight at 1,000 tonnes.
	MaxWeightG = 1_000_000_000
	// MaxQty caps a by-unit count.
	MaxQty = 1_000_000
	// MaxRatePaise caps a per-unit or per-kg rate at ₹10,00,000.
	MaxRatePaise = 100_000_000
	// MaxAmountPaise caps a single ledger amount at ₹10 crore.
	MaxAmountPaise = 100_000_000_000
	// MaxBps caps a tax rate at 100%.
	MaxBps = 10000
)

// ledgerVersion tags the canonical form hashed into every ledger entry. It is
// recorded in each entry so that adding a field to the entry later does not
// make every existing chain verify as broken (the old entries keep hashing
// under their original version). See VerifyChain.
const ledgerVersion = "dd-ledger-v1"

// DefaultTaxRates are the rates this tool ships, each with the instrument and
// the date it took effect. They are VERIFIED where the September-2025 GST rate
// reform settled them and the law_check for this tool confirmed them; the
// dealer may edit any of them and add their own HSN rows.
//
// Only the slabs that actually apply to a building-material counter are
// shipped. The dead 12% and 28% slabs are deliberately NOT offered as a
// default — they went for most goods on 22 September 2025 — but the dealer can
// still add a 12% row for a listed HSN (bricks and roofing tiles are reported
// at 12%, a figure this tool could not confirm against the official text, so it
// is left for the dealer to add and verify).
func DefaultTaxRates(j Jurisdiction) []TaxRate {
	if j == Philippines {
		return []TaxRate{
			{HSN: "", Bps: 1200, Label: "VAT 12%", Notification: "Tax Code s.106/108 (standard-rated); confirm your BIR registration", EffectiveFrom: MustParseDate("2006-11-01"), Verified: false},
			{HSN: "", Bps: 0, Label: "VAT-exempt / zero-rated", Notification: "Tax Code s.109; confirm the exemption applies", EffectiveFrom: MustParseDate("2006-11-01"), Verified: false},
		}
	}
	return []TaxRate{
		{HSN: "7214", Bps: 1800, Label: "TMT bars & rods — GST 18%", Notification: "Notf. 9/2025-CT(Rate), from 22 Sep 2025", EffectiveFrom: MustParseDate("2025-09-22"), Verified: true},
		{HSN: "7308", Bps: 1800, Label: "Structural steel — GST 18%", Notification: "Notf. 9/2025-CT(Rate), from 22 Sep 2025", EffectiveFrom: MustParseDate("2025-09-22"), Verified: true},
		{HSN: "2523", Bps: 1800, Label: "Cement — GST 18%", Notification: "Notf. 9/2025-CT(Rate), from 22 Sep 2025 (was 28%)", EffectiveFrom: MustParseDate("2025-09-22"), Verified: true},
		{HSN: "", Bps: 500, Label: "GST 5%", Notification: "Notf. 9/2025-CT(Rate) — add the HSN this applies to", EffectiveFrom: MustParseDate("2025-09-22"), Verified: false},
		{HSN: "", Bps: 0, Label: "Nil-rated / exempt", Notification: "Notf. 10/2025-CT(Rate) exemption list — confirm the HSN is listed", EffectiveFrom: MustParseDate("2025-09-22"), Verified: false},
	}
}

// steelPreset is a standard TMT bar size: a nominal mass per metre and the HSN
// a dealer most often bills it under. The masses are the nominal masses of
// IS 1786, the Indian standard for high-strength deformed steel bars, equal to
// the diameter squared over 162.28 (steel at 7850 kg/m³). They are NOMINAL: a
// rolled bar varies within the standard's tolerance, so for an exact bill the
// dealer weighs it — this tool marks every weight computed from a nominal mass
// as theoretical.
type steelPreset struct {
	Code          string
	Name          string
	HSN           string
	GramsPerMetre int64
}

// StandardTMT is the IS 1786 nominal-mass table for common bar sizes, shipped
// as an optional starting catalogue the dealer adds and then edits. Source:
// IS 1786:2008, nominal mass per metre.
func StandardTMT() []steelPreset {
	return []steelPreset{
		{Code: "tmt-8", Name: "TMT bar 8 mm (Fe 500)", HSN: "7214", GramsPerMetre: 395},
		{Code: "tmt-10", Name: "TMT bar 10 mm (Fe 500)", HSN: "7214", GramsPerMetre: 617},
		{Code: "tmt-12", Name: "TMT bar 12 mm (Fe 500)", HSN: "7214", GramsPerMetre: 888},
		{Code: "tmt-16", Name: "TMT bar 16 mm (Fe 500)", HSN: "7214", GramsPerMetre: 1580},
		{Code: "tmt-20", Name: "TMT bar 20 mm (Fe 500)", HSN: "7214", GramsPerMetre: 2470},
		{Code: "tmt-25", Name: "TMT bar 25 mm (Fe 500)", HSN: "7214", GramsPerMetre: 3854},
		{Code: "tmt-32", Name: "TMT bar 32 mm (Fe 500)", HSN: "7214", GramsPerMetre: 6313},
		{Code: "tmt-40", Name: "TMT bar 40 mm (Fe 500)", HSN: "7214", GramsPerMetre: 9864},
	}
}
