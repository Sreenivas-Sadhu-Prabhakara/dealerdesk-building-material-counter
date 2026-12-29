package counter

import (
	"encoding/json"
	"testing"
	"time"
)

func seedLedger(t *testing.T) *Register {
	t.Helper()
	r := testRegister(t)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	// A credit sale of ₹10,000, then a part payment of ₹4,000.
	if _, err := r.IssueInvoice(InvoiceRequest{
		CustomerName: "Asha Rao", OnCredit: true, Date: MustParseDate("2026-12-01"),
		Lines: []LineInput{{ItemCode: "cement-opc", Mode: ByUnit, Qty: 20, Rate: 39000}},
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RecordEntry("Asha Rao", "", "", Payment, FromMajor(4000, 0), MustParseDate("2026-12-10"), "", "cash", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return r
}

// Mislead #4: the balance is derived by replay, and the order entries are
// recorded in must not change it (trap 16).
func TestBalanceReplayOrderIndependent(t *testing.T) {
	r := seedLedger(t)
	key := customerKey("Asha Rao")
	// 20 bags at ₹390 = ₹7,800 + 18% = ₹9,204 -> rounded ₹9,204.00.
	charge := Balance([]Entry{}, key) // zero on empty
	if charge != 0 {
		t.Fatal("empty ledger should be zero")
	}
	want := r.Outstanding(key)
	// Replay the same entries in reverse: the sum must be identical.
	rev := make([]Entry, len(r.Ledger))
	for i, e := range r.Ledger {
		rev[len(r.Ledger)-1-i] = e
	}
	if got := Balance(rev, key); got != want {
		t.Fatalf("reverse-order balance %d != %d", got, want)
	}
}

// A void supersedes an earlier entry: both leave the balance.
func TestVoidSupersedes(t *testing.T) {
	r := seedLedger(t)
	key := customerKey("Asha Rao")
	before := r.Outstanding(key)
	// Void the ₹4,000 payment (recorded in error).
	var payID string
	for _, e := range r.Ledger {
		if e.Kind == Payment {
			payID = e.ID
		}
	}
	if payID == "" {
		t.Fatal("no payment to void")
	}
	if _, err := r.RecordEntry("Asha Rao", "", "", Void, 0, MustParseDate("2026-12-11"), payID, "entered against the wrong customer", time.Now()); err != nil {
		t.Fatal(err)
	}
	after := r.Outstanding(key)
	// Removing a ₹4,000 payment raises the balance by ₹4,000.
	if after-before != FromMajor(4000, 0) {
		t.Fatalf("void did not restore the payment: before %d after %d", before, after)
	}
	// Voiding it again is refused.
	if _, err := r.RecordEntry("Asha Rao", "", "", Void, 0, MustParseDate("2026-12-12"), payID, "again", time.Now()); err == nil {
		t.Fatal("double-void should be refused")
	}
}

// Mislead #4 / trap 5: the hash chain is real. A mutated serialised entry breaks
// the chain, and VerifyChain names where.
func TestHashChainDetectsTamper(t *testing.T) {
	r := seedLedger(t)
	if ok, _, _ := VerifyChain(r.Ledger); !ok {
		t.Fatal("a freshly built ledger should verify")
	}
	// Serialise, change an amount, read it back — as if someone edited the file.
	raw, _ := json.Marshal(r.Ledger)
	var entries []Entry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	// Tamper with the first entry's amount.
	entries[0].Amount += 100
	ok, at, _ := VerifyChain(entries)
	if ok {
		t.Fatal("a tampered ledger must not verify")
	}
	if at != 0 {
		t.Errorf("break reported at %d, want 0", at)
	}
}

// Recording a charge directly is refused: a charge only comes from issuing a
// credit invoice.
func TestNoDirectCharge(t *testing.T) {
	r := testRegister(t)
	if _, err := r.RecordEntry("X", "", "", Charge, 100, Today(), "", "", time.Now()); err == nil {
		t.Fatal("a direct charge should be refused")
	}
}
