package counter

import (
	"testing"
	"time"
)

// Mislead #6: two spellings of one customer must resolve to one account, so the
// outstanding is never split (trap 20).
func TestCustomerKeyFolding(t *testing.T) {
	r := testRegister(t)
	now := time.Now()
	for _, name := range []string{"A. Rao", "a rao", "A Rao"} {
		if _, err := r.RecordEntry(name, "", "", Payment, FromMajor(100, 0), Today(), "", "x", now); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.Customers) != 1 {
		t.Fatalf("three spellings made %d accounts, want 1", len(r.Customers))
	}
	if got := r.Outstanding(customerKey("A. Rao")); got != FromMajor(-300, 0) {
		t.Errorf("balance %d, want -30000 (three ₹100 payments on one account)", got)
	}
}

// Look-alikes are surfaced so a genuinely different-but-similar account is not
// silently split.
func TestLookAlikes(t *testing.T) {
	r := testRegister(t)
	now := time.Now()
	r.RecordEntry("Asha Rao", "", "", Payment, 100, Today(), "", "x", now)
	r.RecordEntry("Asha Raoo", "", "", Payment, 100, Today(), "", "x", now) // typo: extra o
	r.RecordEntry("Completely Different", "", "", Payment, 100, Today(), "", "x", now)
	near := r.LookAlikes(customerKey("Asha Rao"))
	if len(near) != 1 || near[0].Name != "Asha Raoo" {
		t.Fatalf("look-alikes = %+v, want just Asha Raoo", near)
	}
}

// Mislead #5 / trap 1: a reminder is prepared, never sent by the tool, and only
// the dealer moves it to "sent".
func TestReminderPreparedNotSent(t *testing.T) {
	r := seedLedger(t)
	key := customerKey("Asha Rao")
	rem, err := r.PrepareReminder(key, "whatsapp", "Please clear your balance", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if rem.Status != "prepared" {
		t.Fatalf("a new reminder must be prepared, got %q", rem.Status)
	}
	if rem.Outstanding != r.Outstanding(key) {
		t.Errorf("reminder should snapshot the outstanding")
	}
	if err := r.MarkReminderSent(rem.ID); err != nil {
		t.Fatal(err)
	}
	if r.Reminders[0].Status != "sent" {
		t.Errorf("after the dealer confirms, status is sent")
	}
}

// Consecutive, gapless invoice serials that never reuse a number across a
// reload (GST rule 46 / BIR sequential numbering).
func TestSerialsConsecutive(t *testing.T) {
	r := testRegister(t)
	now := time.Now()
	var serials []string
	for i := 0; i < 3; i++ {
		inv, err := r.IssueInvoice(InvoiceRequest{
			CustomerName: "Serial Co",
			Date:         MustParseDate("2026-12-29"),
			Lines:        []LineInput{{ItemCode: "cement-opc", Mode: ByUnit, Qty: 1, Rate: 39000}},
		}, now)
		if err != nil {
			t.Fatal(err)
		}
		serials = append(serials, inv.Serial)
	}
	want := []string{"INV-0001", "INV-0002", "INV-0003"}
	for i := range want {
		if serials[i] != want[i] {
			t.Fatalf("serial %d = %q, want %q", i, serials[i], want[i])
		}
	}
	// After a reload (Normalise), the next serial continues, never reusing one.
	r.NextInvoiceSeq = 0
	r.Normalise()
	if r.NextInvoiceSeq != 4 {
		t.Fatalf("next serial after reload = %d, want 4", r.NextInvoiceSeq)
	}
}

// A credit invoice posts a charge for its rounded total; a cash invoice does not
// touch the ledger.
func TestCreditInvoicePostsCharge(t *testing.T) {
	r := testRegister(t)
	now := time.Now()
	cash, err := r.IssueInvoice(InvoiceRequest{
		CustomerName: "Cash Buyer", OnCredit: false, Date: MustParseDate("2026-12-29"),
		Lines: []LineInput{{ItemCode: "cement-opc", Mode: ByUnit, Qty: 5, Rate: 39000}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Outstanding(cash.CustomerKey) != 0 {
		t.Errorf("a cash sale should not create a balance")
	}
	credit, err := r.IssueInvoice(InvoiceRequest{
		CustomerName: "Credit Buyer", OnCredit: true, Date: MustParseDate("2026-12-29"),
		Lines: []LineInput{{ItemCode: "cement-opc", Mode: ByUnit, Qty: 5, Rate: 39000}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Outstanding(credit.CustomerKey) != credit.Totals.Total {
		t.Errorf("credit balance %d != invoice total %d", r.Outstanding(credit.CustomerKey), credit.Totals.Total)
	}
}
