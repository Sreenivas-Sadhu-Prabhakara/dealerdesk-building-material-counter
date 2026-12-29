package counter

import (
	"fmt"
	"strings"
	"time"
)

// LineInput is one line as the interface sends it, before it is priced. The
// quantity fields used depend on the mode: pieces and length (or a weighed
// figure) for a by-weight item, a count for a by-unit item.
type LineInput struct {
	ItemCode string    `json:"itemCode"`
	Name     string    `json:"name"`
	HSN      string    `json:"hsn"`
	Mode     PriceMode `json:"mode"`
	Unit     string    `json:"unit"`
	Pieces   int64     `json:"pieces"`
	LengthMM int64     `json:"lengthMM"`
	Weighed  bool      `json:"weighed"`
	WeightG  int64     `json:"weightG"`
	Qty      int64     `json:"qty"`
	Rate     Money     `json:"rate"`
}

// Line is a priced invoice line. Every figure that decides the charge — the
// rate, the nominal mass used, the tax rate and whether it was verified — is
// snapshotted here when the bill is made, so a later catalogue or rate change
// cannot rewrite a bill already given.
type Line struct {
	ItemCode string    `json:"itemCode"`
	Name     string    `json:"name"`
	HSN      string    `json:"hsn"`
	Mode     PriceMode `json:"mode"`
	Unit     string    `json:"unit"`

	Pieces        int64 `json:"pieces"`
	LengthMM      int64 `json:"lengthMM"`
	GramsPerMetre int64 `json:"gramsPerMetre"`
	Weighed       bool  `json:"weighed"`
	WeightG       int64 `json:"weightG"`
	Qty           int64 `json:"qty"`

	Rate        Money    `json:"rate"`
	TaxBps      int      `json:"taxBps"`
	TaxLabel    string   `json:"taxLabel"`
	TaxNote     string   `json:"taxNote"`
	TaxVerified bool     `json:"taxVerified"`
	Tax         TaxBreak `json:"tax"`
}

// Totals is an invoice's arithmetic, in minor units.
type Totals struct {
	Taxable  Money `json:"taxable"`
	CGST     Money `json:"cgst"`
	SGST     Money `json:"sgst"`
	IGST     Money `json:"igst"`
	VAT      Money `json:"vat"`
	TaxTotal Money `json:"taxTotal"`
	Subtotal Money `json:"subtotal"`
	RoundOff Money `json:"roundOff"`
	Total    Money `json:"total"`
}

// Invoice is one bill. Once issued it is never edited: a mistake is corrected by
// a credit note or a fresh invoice, never by changing this record. The layout
// this tool prints is ITS OWN working layout — it is not the prescribed GST or
// BIR form, and the dealer must check it against the current prescribed invoice
// before relying on it for filing.
type Invoice struct {
	Serial     string    `json:"serial"`
	Seq        int64     `json:"seq"`
	Date       Date      `json:"date"`
	RecordedAt time.Time `json:"recordedAt"`

	System        TaxSystem `json:"system"`
	Currency      string    `json:"currency"`
	InterState    bool      `json:"interState"`
	PlaceOfSupply string    `json:"placeOfSupply"`

	SupplierName  string `json:"supplierName"`
	SupplierTaxID string `json:"supplierTaxId"`
	SupplierState string `json:"supplierState"`
	SupplierAddr  string `json:"supplierAddr"`

	CustomerKey   string `json:"customerKey"`
	CustomerName  string `json:"customerName"`
	CustomerTaxID string `json:"customerTaxId"`

	Lines    []Line `json:"lines"`
	OnCredit bool   `json:"onCredit"`
	Notes    string `json:"notes"`

	Totals Totals `json:"totals"`
}

// priceLine turns one LineInput into a priced Line against the register's rate
// table, for a date of supply and a tax system. It refuses rather than guesses:
// a by-weight line it cannot weigh, or an HSN with no rate on the day, is an
// error the dealer sees, never a silent zero.
func (r *Register) priceLine(in LineInput, date Date, system TaxSystem, interState bool) (Line, error) {
	line := Line{
		ItemCode: strings.TrimSpace(in.ItemCode),
		Name:     clip(in.Name),
		HSN:      clip(in.HSN),
		Mode:     in.Mode,
		Unit:     clip(in.Unit),
		Pieces:   in.Pieces,
		LengthMM: in.LengthMM,
		Weighed:  in.Weighed,
		WeightG:  in.WeightG,
		Qty:      in.Qty,
		Rate:     in.Rate,
	}

	// Fill blanks from the catalogue item, if one is named.
	if line.ItemCode != "" {
		item, ok := r.FindItem(line.ItemCode)
		if !ok {
			return Line{}, fmt.Errorf("there is no catalogue item with code %q", line.ItemCode)
		}
		if line.Name == "" {
			line.Name = item.Name
		}
		if line.HSN == "" {
			line.HSN = item.HSN
		}
		if line.Mode == "" {
			line.Mode = item.Mode
		}
		if line.Unit == "" {
			line.Unit = item.Unit
		}
		if line.Rate == 0 {
			line.Rate = item.Rate
		}
		line.GramsPerMetre = item.GramsPerMetre
	}

	if strings.TrimSpace(line.Name) == "" {
		return Line{}, fmt.Errorf("a line needs an item name")
	}
	mode, err := ParsePriceMode(string(line.Mode))
	if err != nil {
		return Line{}, err
	}
	line.Mode = mode
	if line.Rate < 0 || line.Rate > MaxRatePaise {
		return Line{}, fmt.Errorf("the rate on %q is out of range", line.Name)
	}

	var taxable Money
	switch mode {
	case ByWeight:
		if err := validateWeightInput(line); err != nil {
			return Line{}, err
		}
		if !line.Weighed {
			if line.GramsPerMetre <= 0 {
				return Line{}, fmt.Errorf("%q has no mass per metre, so its weight cannot be worked out — weigh it and enter the kilograms, or set a mass per metre on the item", line.Name)
			}
			line.WeightG = TheoreticalWeightG(line.Pieces, line.LengthMM, line.GramsPerMetre)
			if line.WeightG <= 0 {
				return Line{}, fmt.Errorf("%q needs a number of pieces and a length to work out its weight", line.Name)
			}
		}
		taxable = WeightAmount(line.WeightG, line.Rate)
	case ByUnit:
		if line.Qty <= 0 || line.Qty > MaxQty {
			return Line{}, fmt.Errorf("%q needs a count between 1 and %d", line.Name, MaxQty)
		}
		if strings.TrimSpace(line.Unit) == "" {
			line.Unit = "no."
		}
		taxable = Money(line.Qty) * line.Rate
	}

	// Choose the tax rate by the HSN and the date of supply.
	rate, found := RateFor(r.TaxRates, line.HSN, date)
	if !found {
		if strings.TrimSpace(line.HSN) == "" {
			return Line{}, fmt.Errorf("%q has no HSN/SAC code and no general rate row matches — set its code, or add a rate row with a blank HSN", line.Name)
		}
		return Line{}, fmt.Errorf("no tax rate is set for HSN %q on %s — add it in the Tax rates tab before billing it", line.HSN, date)
	}
	line.TaxBps = rate.Bps
	line.TaxLabel = rate.Label
	line.TaxNote = rate.Notification
	line.TaxVerified = rate.Verified
	line.Tax = splitTax(taxable, rate.Bps, system, interState)
	return line, nil
}

func validateWeightInput(line Line) error {
	if line.Weighed {
		if line.WeightG <= 0 || line.WeightG > MaxWeightG {
			return fmt.Errorf("%q needs a weighed quantity between 1 g and %d g", line.Name, MaxWeightG)
		}
		return nil
	}
	if line.Pieces < 0 || line.Pieces > MaxPieces {
		return fmt.Errorf("%q: a piece count of %d is out of range", line.Name, line.Pieces)
	}
	if line.LengthMM < 0 || line.LengthMM > MaxLengthMM {
		return fmt.Errorf("%q: a length of %d mm is out of range", line.Name, line.LengthMM)
	}
	return nil
}

// Price builds a full, priced (but not issued) invoice from a request, summing
// the lines into totals and reporting whether any rate on it is unverified.
// This is what the interface previews before the dealer commits.
func (r *Register) Price(req InvoiceRequest) (Invoice, error) {
	system := r.Business.Jurisdiction.TaxSystem()
	currency := r.Business.Currency()
	date := req.Date
	if date.Zero() {
		date = Today()
	}

	inv := Invoice{
		Date:          date,
		System:        system,
		Currency:      currency,
		InterState:    req.InterState,
		PlaceOfSupply: clip(req.PlaceOfSupply),
		SupplierName:  r.Business.Name,
		SupplierTaxID: r.Business.TaxID(),
		SupplierState: r.Business.StateCode,
		SupplierAddr:  r.Business.Address,
		CustomerName:  clip(req.CustomerName),
		CustomerTaxID: clip(req.CustomerTaxID),
		OnCredit:      req.OnCredit,
		Notes:         clip(req.Notes),
		Lines:         []Line{},
	}
	inv.CustomerKey = customerKey(inv.CustomerName)

	// A BIR/VAT invoice has no inter-state split; force it off so the preview
	// cannot imply an IGST that does not exist in the Philippines.
	if system == VAT {
		inv.InterState = false
	}

	if strings.TrimSpace(inv.CustomerName) == "" {
		return Invoice{}, fmt.Errorf("the invoice needs a customer name")
	}
	if len(req.Lines) == 0 {
		return Invoice{}, fmt.Errorf("the invoice has no lines")
	}
	if len(req.Lines) > MaxLines {
		return Invoice{}, fmt.Errorf("an invoice takes at most %d lines", MaxLines)
	}

	var t Totals
	for _, in := range req.Lines {
		line, err := r.priceLine(in, date, system, inv.InterState)
		if err != nil {
			return Invoice{}, err
		}
		inv.Lines = append(inv.Lines, line)
		t.Taxable += line.Tax.Taxable
		t.CGST += line.Tax.CGST
		t.SGST += line.Tax.SGST
		t.IGST += line.Tax.IGST
		t.VAT += line.Tax.VAT
		t.TaxTotal += line.Tax.Total
	}
	t.Subtotal = t.Taxable + t.TaxTotal
	t.Total, t.RoundOff = RoundToMajor(t.Subtotal)
	inv.Totals = t
	return inv, nil
}

// InvoiceRequest is what the interface posts to build or issue an invoice.
type InvoiceRequest struct {
	Date          Date        `json:"date"`
	InterState    bool        `json:"interState"`
	PlaceOfSupply string      `json:"placeOfSupply"`
	CustomerName  string      `json:"customerName"`
	CustomerTaxID string      `json:"customerTaxId"`
	CustomerPhone string      `json:"customerPhone"`
	OnCredit      bool        `json:"onCredit"`
	Notes         string      `json:"notes"`
	Lines         []LineInput `json:"lines"`
}

// Unverified returns the labels of any tax rate on the invoice the dealer has
// not confirmed. While this is non-empty the invoice is a DRAFT and cannot be
// issued.
func (inv Invoice) Unverified() []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range inv.Lines {
		if !l.TaxVerified {
			label := l.TaxLabel
			if label == "" {
				label = "HSN " + l.HSN
			}
			if !seen[label] {
				seen[label] = true
				out = append(out, label)
			}
		}
	}
	return out
}
