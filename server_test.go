package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := fs.Sub(os.DirFS("web"), ".")
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, sub)
}

func do(t *testing.T, s *Server, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	out := map[string]any{}
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec, out
}

// End to end over HTTP: set up the shop, add an item, and issue a cash invoice.
func TestIssueInvoiceHTTP(t *testing.T) {
	s := newTestServer(t)
	do(t, s, "PUT", "/api/settings", settingsReq{Name: "Steel Co", Jurisdiction: "IN", GSTIN: "29ABCDE1234F1Z5", StateCode: "29", SerialPrefix: "INV-"})
	do(t, s, "PUT", "/api/item", itemReq{Code: "cement", Name: "OPC cement", HSN: "2523", Mode: "unit", Unit: "bag", Rate: "390"})

	rec, out := do(t, s, "POST", "/api/invoice", invoiceReq{
		Date: "2026-12-29", CustomerName: "Mehta Builders",
		Lines: []lineReq{{ItemCode: "cement", Mode: "unit", Qty: "50", Rate: "390"}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("issue failed: %d %v", rec.Code, out)
	}
	if out["serial"] != "INV-0001" {
		t.Errorf("serial = %v, want INV-0001", out["serial"])
	}
	// 50 x ₹390 = ₹19,500 + 18% = ₹23,010 -> 2,301,000 paise.
	totals := out["totals"].(map[string]any)
	if int(totals["total"].(float64)) != 2301000 {
		t.Errorf("total = %v paise, want 2301000", totals["total"])
	}
}

// Trap 25 at the HTTP boundary: a mis-grouped rate is refused, not silently
// turned into another number.
func TestBadCommaRejectedOverHTTP(t *testing.T) {
	s := newTestServer(t)
	do(t, s, "PUT", "/api/settings", settingsReq{Name: "Steel Co", Jurisdiction: "IN", SerialPrefix: "INV-"})
	do(t, s, "PUT", "/api/item", itemReq{Code: "cement", Name: "Cement", HSN: "2523", Mode: "unit", Unit: "bag", Rate: "390"})
	rec, out := do(t, s, "POST", "/api/price", invoiceReq{
		Date: "2026-12-29", CustomerName: "X",
		Lines: []lineReq{{ItemCode: "cement", Mode: "unit", Qty: "1", Rate: "80,50"}},
	})
	if rec.Code == http.StatusOK {
		t.Fatalf("a rate of 80,50 should be refused, got %v", out)
	}
}

// An unknown customer is a loud 404, never an empty "no dues" (trap 11).
func TestStatementUnknownCustomer(t *testing.T) {
	s := newTestServer(t)
	rec, _ := do(t, s, "GET", "/api/statement?key=ghost", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown customer should 404, got %d", rec.Code)
	}
}

// The ledger verify endpoint reports a clean chain on a fresh ledger.
func TestVerifyEndpoint(t *testing.T) {
	s := newTestServer(t)
	do(t, s, "PUT", "/api/settings", settingsReq{Name: "Shop", Jurisdiction: "IN", SerialPrefix: "INV-"})
	do(t, s, "PUT", "/api/item", itemReq{Code: "cement", Name: "Cement", HSN: "2523", Mode: "unit", Unit: "bag", Rate: "390"})
	do(t, s, "POST", "/api/invoice", invoiceReq{Date: "2026-12-29", CustomerName: "Credit Co", OnCredit: true, Lines: []lineReq{{ItemCode: "cement", Mode: "unit", Qty: "10", Rate: "390"}}})
	_, out := do(t, s, "GET", "/api/verify", nil)
	if out["ok"] != true {
		t.Errorf("verify should report ok, got %v", out)
	}
}
