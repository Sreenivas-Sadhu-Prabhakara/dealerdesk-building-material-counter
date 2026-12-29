package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/dealerdesk-building-material-counter/internal/counter"
)

// Trap 23: a damaged (empty, cut-off) data file must be refused, not opened as a
// fresh register, which would silently lose a shop's books.
func TestEmptyFileRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("an empty data file must be refused, not opened as new")
	}
}

// A write is atomic and survives a reopen; the credit balance is derived from
// the reloaded ledger.
func TestWriteReopenRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var key string
	err = s.Write(func(reg *counter.Register) error {
		reg.Business = counter.Business{Name: "Shop", Jurisdiction: counter.India, SerialPrefix: "INV-"}
		if _, err := reg.PutItem(counter.Item{Code: "cement", Name: "Cement", HSN: "2523", Mode: counter.ByUnit, Unit: "bag", Rate: 39000}); err != nil {
			return err
		}
		inv, err := reg.IssueInvoice(counter.InvoiceRequest{
			CustomerName: "Ravi", OnCredit: true, Date: counter.MustParseDate("2026-12-29"),
			Lines: []counter.LineInput{{ItemCode: "cement", Mode: counter.ByUnit, Qty: 10, Rate: 39000}},
		}, time.Now())
		if err != nil {
			return err
		}
		key = inv.CustomerKey
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var bal counter.Money
	reopened.Read(func(reg *counter.Register) { bal = reg.Outstanding(key) })
	if bal <= 0 {
		t.Fatalf("balance did not survive the reopen: %d", bal)
	}
}

// A data file whose ledger hash chain is broken is refused at open, so nobody
// adds to a record that has been altered.
func TestBrokenChainRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data.json")
	s, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(func(reg *counter.Register) error {
		reg.Business = counter.Business{Name: "Shop", Jurisdiction: counter.India, SerialPrefix: "INV-"}
		_, err := reg.RecordEntry("Ravi", "", "", counter.Payment, counter.FromMajor(500, 0), counter.MustParseDate("2026-12-29"), "", "cash", time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Tamper with the file: change the amount on the one ledger entry.
	raw, _ := os.ReadFile(path)
	var blob map[string]any
	if err := json.Unmarshal(raw, &blob); err != nil {
		t.Fatal(err)
	}
	ledger := blob["ledger"].([]any)
	ledger[0].(map[string]any)["amount"] = float64(999999)
	out, _ := json.Marshal(blob)
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a tampered ledger must be refused at open")
	}
}
