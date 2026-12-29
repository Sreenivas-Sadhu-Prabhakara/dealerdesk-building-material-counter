package counter

import (
	"testing"
	"time"
)

// testRegister is an India counter with verified cement and steel rates and the
// TMT preset loaded.
func testRegister(t *testing.T) *Register {
	t.Helper()
	r := New()
	r.Business = Business{Name: "Test Steel & Cement", Jurisdiction: India, GSTIN: "29ABCDE1234F1Z5", StateCode: "29", SerialPrefix: "INV-"}
	r.AddTMTPreset()
	// Set today's rates on the two steel items we bill.
	for _, code := range []string{"tmt-12", "tmt-16"} {
		it, _ := r.FindItem(code)
		it.Rate = 6500
		if code == "tmt-16" {
			it.Rate = 7250
		}
		if _, err := r.PutItem(it); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.PutItem(Item{Code: "cement-opc", Name: "OPC 53 cement", HSN: "2523", Mode: ByUnit, Unit: "bag", Rate: 39000}); err != nil {
		t.Fatal(err)
	}
	return r
}

// The worked example checked by hand in the docs and in the browser. Every
// figure here is reproduced in docs/index.html.
func TestWorkedExampleTotals(t *testing.T) {
	r := testRegister(t)
	req := InvoiceRequest{
		Date:         MustParseDate("2026-12-29"),
		CustomerName: "Asha Rao",
		Lines: []LineInput{
			{ItemCode: "tmt-12", Mode: ByWeight, Pieces: 10, LengthMM: 12000, Rate: 6500},
			{ItemCode: "cement-opc", Mode: ByUnit, Qty: 50, Rate: 39000},
			{ItemCode: "tmt-16", Mode: ByWeight, Pieces: 1, LengthMM: 2500, Rate: 7250},
		},
	}
	inv, err := r.Price(req)
	if err != nil {
		t.Fatal(err)
	}
	tot := inv.Totals
	want := Totals{
		Taxable:  2671278,
		CGST:     240414,
		SGST:     240416,
		TaxTotal: 480830,
		Subtotal: 3152108,
		RoundOff: -8,
		Total:    3152100,
	}
	if tot != want {
		t.Fatalf("totals = %+v\nwant     %+v", tot, want)
	}
	// CGST + SGST must add back to the total tax exactly.
	if tot.CGST+tot.SGST != tot.TaxTotal {
		t.Errorf("CGST+SGST %d != tax total %d", tot.CGST+tot.SGST, tot.TaxTotal)
	}
	// The round-off must reconcile subtotal to total.
	if tot.Subtotal+tot.RoundOff != tot.Total {
		t.Errorf("round-off does not reconcile")
	}
	// First line weighed theoretically, flagged so.
	if inv.Lines[0].Weighed {
		t.Errorf("line 1 should be theoretical, not weighed")
	}
	if inv.Lines[0].WeightG != 106560 {
		t.Errorf("line 1 weight %d g, want 106560", inv.Lines[0].WeightG)
	}
}

// Mislead #1: a weighbridge figure must override the theoretical weight and be
// marked as weighed.
func TestWeighedOverridesTheoretical(t *testing.T) {
	r := testRegister(t)
	inv, err := r.Price(InvoiceRequest{
		CustomerName: "Weighed Co",
		Date:         MustParseDate("2026-12-29"),
		Lines:        []LineInput{{ItemCode: "tmt-12", Mode: ByWeight, Weighed: true, WeightG: 105000, Rate: 6500}},
	})
	if err != nil {
		t.Fatal(err)
	}
	l := inv.Lines[0]
	if !l.Weighed || l.WeightG != 105000 {
		t.Fatalf("weighed line not honoured: %+v", l)
	}
	if l.Tax.Taxable != WeightAmount(105000, 6500) {
		t.Errorf("weighed taxable wrong")
	}
}

// Mislead #2: the rate is chosen by the DATE OF SUPPLY. A bill dated before a
// rate change gets the old rate; after, the new one.
func TestRateChosenByDate(t *testing.T) {
	r := testRegister(t)
	// Suppose a (hypothetical) later rate change for cement from 2027-04-01.
	if err := r.PutTaxRate(TaxRate{HSN: "2523", Bps: 500, Label: "Cement 5% (test)", EffectiveFrom: MustParseDate("2027-04-01"), Verified: true}); err != nil {
		t.Fatal(err)
	}
	before, _ := RateFor(r.TaxRates, "2523", MustParseDate("2027-03-31"))
	after, _ := RateFor(r.TaxRates, "2523", MustParseDate("2027-04-01"))
	if before.Bps != 1800 {
		t.Errorf("before change: %d bps, want 1800", before.Bps)
	}
	if after.Bps != 500 {
		t.Errorf("after change: %d bps, want 500", after.Bps)
	}
}

// A missing rate is surfaced loudly, never treated as zero-rated (trap 11).
func TestMissingRateIsLoud(t *testing.T) {
	r := testRegister(t)
	_, err := r.Price(InvoiceRequest{
		CustomerName: "No HSN",
		Date:         MustParseDate("2026-12-29"),
		Lines:        []LineInput{{Name: "Mystery item", HSN: "9999", Mode: ByUnit, Unit: "no.", Qty: 1, Rate: 10000}},
	})
	if err == nil {
		t.Fatal("billing an HSN with no rate must fail, not silently zero-rate it")
	}
}

// Mislead #2/trap 3: an unverified rate makes the invoice a draft and blocks
// issuing until it is confirmed.
func TestUnverifiedRateBlocksIssue(t *testing.T) {
	r := testRegister(t)
	// Add an unverified rate row for a new HSN and bill it.
	if err := r.PutTaxRate(TaxRate{HSN: "7308", Bps: 1800, Label: "Structural 18% (unconfirmed)", EffectiveFrom: MustParseDate("2025-09-22"), Verified: false}); err != nil {
		t.Fatal(err)
	}
	req := InvoiceRequest{
		CustomerName: "Draft Co",
		Date:         MustParseDate("2026-12-29"),
		Lines:        []LineInput{{Name: "Angle", HSN: "7308", Mode: ByUnit, Unit: "no.", Qty: 2, Rate: 50000}},
	}
	inv, err := r.Price(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Unverified()) == 0 {
		t.Fatal("invoice with an unverified rate should report it")
	}
	if _, err := r.IssueInvoice(req, time.Now()); err == nil {
		t.Fatal("issuing an invoice with an unverified rate must be refused")
	}
}

// Inter-state supply uses one IGST figure, not a CGST/SGST split.
func TestInterStateIGST(t *testing.T) {
	r := testRegister(t)
	inv, err := r.Price(InvoiceRequest{
		CustomerName: "Out of State",
		Date:         MustParseDate("2026-12-29"),
		InterState:   true,
		Lines:        []LineInput{{ItemCode: "cement-opc", Mode: ByUnit, Qty: 10, Rate: 39000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if inv.Totals.IGST == 0 || inv.Totals.CGST != 0 || inv.Totals.SGST != 0 {
		t.Fatalf("inter-state should be IGST only: %+v", inv.Totals)
	}
}
