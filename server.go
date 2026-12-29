package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/dealerdesk-building-material-counter/internal/counter"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large.
const maxBodyBytes = 2 << 20 // 2 MiB

// Server wires the local web interface and the JSON API over one Store. Every
// request is same-origin: the interface is served from the binary and talks to
// /api on the same loopback address. There is no other origin and no outbound
// request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/invoice", s.handleGetInvoice)
	s.mux.HandleFunc("GET /api/statement", s.handleStatement)
	s.mux.HandleFunc("GET /api/verify", s.handleVerify)

	s.mux.HandleFunc("POST /api/price", s.handlePrice)
	s.mux.HandleFunc("POST /api/invoice", s.handleIssue)
	s.mux.HandleFunc("PUT /api/item", s.handlePutItem)
	s.mux.HandleFunc("DELETE /api/item", s.handleDeleteItem)
	s.mux.HandleFunc("POST /api/preset/tmt", s.handleTMTPreset)
	s.mux.HandleFunc("PUT /api/taxrate", s.handlePutTaxRate)
	s.mux.HandleFunc("DELETE /api/taxrate", s.handleDeleteTaxRate)
	s.mux.HandleFunc("POST /api/entry", s.handleEntry)
	s.mux.HandleFunc("POST /api/reminder", s.handleReminder)
	s.mux.HandleFunc("POST /api/reminder/sent", s.handleReminderSent)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
}

// ---------- reads ----------

type marketInfo struct {
	Code  counter.Jurisdiction `json:"code"`
	Label string               `json:"label"`
}

type customerView struct {
	Key         string        `json:"key"`
	Name        string        `json:"name"`
	Phone       string        `json:"phone"`
	TaxID       string        `json:"taxId"`
	Outstanding counter.Money `json:"outstanding"`
}

type invoiceSummary struct {
	Serial   string        `json:"serial"`
	Date     counter.Date  `json:"date"`
	Customer string        `json:"customer"`
	Total    counter.Money `json:"total"`
	OnCredit bool          `json:"onCredit"`
}

type stateResponse struct {
	Today     counter.Date       `json:"today"`
	DataFile  string             `json:"dataFile"`
	Business  counter.Business   `json:"business"`
	Currency  string             `json:"currency"`
	System    counter.TaxSystem  `json:"system"`
	Items     []counter.Item     `json:"items"`
	TaxRates  []counter.TaxRate  `json:"taxRates"`
	Customers []customerView     `json:"customers"`
	Invoices  []invoiceSummary   `json:"invoices"`
	Reminders []counter.Reminder `json:"reminders"`
	Markets   []marketInfo       `json:"markets"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:     counter.Today(),
		DataFile:  s.store.Path(),
		Items:     []counter.Item{},
		TaxRates:  []counter.TaxRate{},
		Customers: []customerView{},
		Invoices:  []invoiceSummary{},
		Reminders: []counter.Reminder{},
	}
	for _, j := range counter.AllJurisdictions() {
		out.Markets = append(out.Markets, marketInfo{Code: j, Label: j.Label()})
	}
	s.store.Read(func(reg *counter.Register) {
		out.Business = reg.Business
		out.Currency = reg.Business.Currency()
		out.System = reg.Business.Jurisdiction.TaxSystem()
		out.Items = append(out.Items, reg.Items...)
		out.TaxRates = append(out.TaxRates, reg.TaxRates...)
		for _, c := range reg.Customers {
			out.Customers = append(out.Customers, customerView{
				Key: c.Key, Name: c.Name, Phone: c.Phone, TaxID: c.TaxID,
				Outstanding: reg.Outstanding(c.Key),
			})
		}
		for _, inv := range reg.Invoices {
			out.Invoices = append(out.Invoices, invoiceSummary{
				Serial: inv.Serial, Date: inv.Date, Customer: inv.CustomerName,
				Total: inv.Totals.Total, OnCredit: inv.OnCredit,
			})
		}
		out.Reminders = append(out.Reminders, reg.Reminders...)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetInvoice(w http.ResponseWriter, r *http.Request) {
	serial := strings.TrimSpace(r.URL.Query().Get("serial"))
	var inv counter.Invoice
	found := false
	s.store.Read(func(reg *counter.Register) { inv, found = reg.FindInvoice(serial) })
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no invoice %q", serial))
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

type entryView struct {
	counter.Entry
	Superseded bool `json:"superseded"`
}

type statementResponse struct {
	Customer    counter.Customer   `json:"customer"`
	Outstanding counter.Money      `json:"outstanding"`
	Currency    string             `json:"currency"`
	Entries     []entryView        `json:"entries"`
	LookAlikes  []counter.Customer `json:"lookAlikes"`
	Reminders   []counter.Reminder `json:"reminders"`
}

func (s *Server) handleStatement(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("which customer? a key is needed"))
		return
	}
	out := statementResponse{Entries: []entryView{}, LookAlikes: []counter.Customer{}, Reminders: []counter.Reminder{}}
	found := false
	s.store.Read(func(reg *counter.Register) {
		for _, c := range reg.Customers {
			if c.Key == key {
				out.Customer = c
				found = true
			}
		}
		out.Currency = reg.Business.Currency()
		out.Outstanding = reg.Outstanding(key)
		entries, superseded := counter.CustomerEntries(reg.Ledger, key)
		for _, e := range entries {
			out.Entries = append(out.Entries, entryView{Entry: e, Superseded: superseded[e.ID]})
		}
		out.LookAlikes = append(out.LookAlikes, reg.LookAlikes(key)...)
		for _, rem := range reg.Reminders {
			if rem.CustomerKey == key {
				out.Reminders = append(out.Reminders, rem)
			}
		}
	})
	if !found {
		// A customer that does not exist is a loud 404, never an empty "no dues"
		// that reads as settled (trap 11).
		writeError(w, http.StatusNotFound, fmt.Errorf("no customer with key %q on the books", key))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type verifyResponse struct {
	OK       bool   `json:"ok"`
	BrokenAt int    `json:"brokenAt"`
	Reason   string `json:"reason"`
	Entries  int    `json:"entries"`
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var out verifyResponse
	s.store.Read(func(reg *counter.Register) {
		out.Entries = len(reg.Ledger)
		out.OK, out.BrokenAt, out.Reason = counter.VerifyChain(reg.Ledger)
	})
	writeJSON(w, http.StatusOK, out)
}

// ---------- invoice build & issue ----------

type lineReq struct {
	ItemCode string `json:"itemCode"`
	Name     string `json:"name"`
	HSN      string `json:"hsn"`
	Mode     string `json:"mode"`
	Unit     string `json:"unit"`
	Pieces   string `json:"pieces"`
	Length   string `json:"length"` // metres
	Weighed  bool   `json:"weighed"`
	Weight   string `json:"weight"` // kilograms
	Qty      string `json:"qty"`
	Rate     string `json:"rate"` // per kg or per unit
}

type invoiceReq struct {
	Date          string    `json:"date"`
	InterState    bool      `json:"interState"`
	PlaceOfSupply string    `json:"placeOfSupply"`
	CustomerName  string    `json:"customerName"`
	CustomerTaxID string    `json:"customerTaxId"`
	CustomerPhone string    `json:"customerPhone"`
	OnCredit      bool      `json:"onCredit"`
	Notes         string    `json:"notes"`
	Lines         []lineReq `json:"lines"`
}

// toRequest converts the string-typed HTTP request into the domain request,
// parsing every typed number through the strict, comma-aware parser so a
// mis-grouped figure is refused here, at the boundary, and never billed.
func (in invoiceReq) toRequest() (counter.InvoiceRequest, error) {
	date, err := counter.ParseDate(in.Date)
	if err != nil {
		return counter.InvoiceRequest{}, err
	}
	req := counter.InvoiceRequest{
		Date: date, InterState: in.InterState, PlaceOfSupply: in.PlaceOfSupply,
		CustomerName: in.CustomerName, CustomerTaxID: in.CustomerTaxID,
		CustomerPhone: in.CustomerPhone, OnCredit: in.OnCredit, Notes: in.Notes,
	}
	for i, l := range in.Lines {
		mode, err := counter.ParsePriceMode(l.Mode)
		if err != nil {
			return counter.InvoiceRequest{}, fmt.Errorf("line %d: %w", i+1, err)
		}
		dl := counter.LineInput{ItemCode: l.ItemCode, Name: l.Name, HSN: l.HSN, Mode: mode, Unit: l.Unit, Weighed: l.Weighed}
		if l.Rate != "" {
			rate, err := counter.ParseMoney(l.Rate)
			if err != nil {
				return counter.InvoiceRequest{}, fmt.Errorf("line %d rate: %w", i+1, err)
			}
			dl.Rate = rate
		}
		switch mode {
		case counter.ByWeight:
			if l.Weighed {
				if dl.WeightG, err = scaled(l.Weight, 1000, 3); err != nil {
					return counter.InvoiceRequest{}, fmt.Errorf("line %d weight: %w", i+1, err)
				}
			} else {
				if dl.Pieces, err = scaled(l.Pieces, 1, 0); err != nil {
					return counter.InvoiceRequest{}, fmt.Errorf("line %d pieces: %w", i+1, err)
				}
				if dl.LengthMM, err = scaled(l.Length, 1000, 3); err != nil {
					return counter.InvoiceRequest{}, fmt.Errorf("line %d length: %w", i+1, err)
				}
			}
		case counter.ByUnit:
			if dl.Qty, err = scaled(l.Qty, 1, 0); err != nil {
				return counter.InvoiceRequest{}, fmt.Errorf("line %d count: %w", i+1, err)
			}
		}
		req.Lines = append(req.Lines, dl)
	}
	return req, nil
}

type priceResponse struct {
	Invoice    counter.Invoice `json:"invoice"`
	Unverified []string        `json:"unverified"`
	Currency   string          `json:"currency"`
}

func (s *Server) handlePrice(w http.ResponseWriter, r *http.Request) {
	var in invoiceReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req, err := in.toRequest()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out priceResponse
	var perr error
	s.store.Read(func(reg *counter.Register) {
		out.Currency = reg.Business.Currency()
		out.Invoice, perr = reg.Price(req)
	})
	if perr != nil {
		writeError(w, http.StatusBadRequest, perr)
		return
	}
	out.Unverified = out.Invoice.Unverified()
	if out.Unverified == nil {
		out.Unverified = []string{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleIssue(w http.ResponseWriter, r *http.Request) {
	var in invoiceReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req, err := in.toRequest()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var inv counter.Invoice
	if err := s.store.Write(func(reg *counter.Register) error {
		var e error
		inv, e = reg.IssueInvoice(req, time.Now())
		return e
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

// ---------- catalogue ----------

type itemReq struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	HSN        string `json:"hsn"`
	Mode       string `json:"mode"`
	Unit       string `json:"unit"`
	MassKgPerM string `json:"massKgPerM"`
	Nominal    bool   `json:"nominal"`
	Rate       string `json:"rate"`
	RateNote   string `json:"rateNote"`
	Note       string `json:"note"`
}

func (in itemReq) toItem() (counter.Item, error) {
	mode, err := counter.ParsePriceMode(in.Mode)
	if err != nil {
		return counter.Item{}, err
	}
	item := counter.Item{Code: in.Code, Name: in.Name, HSN: in.HSN, Mode: mode, Unit: in.Unit, Nominal: in.Nominal, RateNote: in.RateNote, Note: in.Note}
	if in.MassKgPerM != "" {
		if item.GramsPerMetre, err = scaled(in.MassKgPerM, 1000, 3); err != nil {
			return counter.Item{}, fmt.Errorf("mass per metre: %w", err)
		}
	}
	if in.Rate != "" {
		if item.Rate, err = counter.ParseMoney(in.Rate); err != nil {
			return counter.Item{}, fmt.Errorf("rate: %w", err)
		}
	}
	return item, nil
}

func (s *Server) handlePutItem(w http.ResponseWriter, r *http.Request) {
	var in itemReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	item, err := in.toItem()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved counter.Item
	if err := s.store.Write(func(reg *counter.Register) error {
		var e error
		saved, e = reg.PutItem(item)
		return e
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if err := s.store.Write(func(reg *counter.Register) error {
		if !reg.RemoveItem(code) {
			return fmt.Errorf("no item with code %q", code)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": code})
}

func (s *Server) handleTMTPreset(w http.ResponseWriter, r *http.Request) {
	var added []counter.Item
	if err := s.store.Write(func(reg *counter.Register) error {
		added = reg.AddTMTPreset()
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if added == nil {
		added = []counter.Item{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": added})
}

// ---------- tax rates ----------

type taxRateReq struct {
	HSN           string `json:"hsn"`
	Percent       string `json:"percent"` // e.g. "18" or "2.5"
	Label         string `json:"label"`
	Notification  string `json:"notification"`
	EffectiveFrom string `json:"effectiveFrom"`
	Verified      bool   `json:"verified"`
}

func (s *Server) handlePutTaxRate(w http.ResponseWriter, r *http.Request) {
	var in taxRateReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	bps, err := scaled(in.Percent, 100, 2)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("rate percent: %w", err))
		return
	}
	eff, err := counter.ParseDate(in.EffectiveFrom)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rate := counter.TaxRate{HSN: in.HSN, Bps: int(bps), Label: in.Label, Notification: in.Notification, EffectiveFrom: eff, Verified: in.Verified}
	if err := s.store.Write(func(reg *counter.Register) error { return reg.PutTaxRate(rate) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handleDeleteTaxRate(w http.ResponseWriter, r *http.Request) {
	hsn := r.URL.Query().Get("hsn")
	eff, err := counter.ParseDate(r.URL.Query().Get("eff"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *counter.Register) error {
		if !reg.RemoveTaxRate(hsn, eff) {
			return fmt.Errorf("no rate for HSN %q from %s", hsn, eff)
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	s.handleState(w, r)
}

// ---------- ledger entries ----------

type entryReq struct {
	CustomerName  string `json:"customerName"`
	CustomerPhone string `json:"customerPhone"`
	CustomerTaxID string `json:"customerTaxId"`
	Kind          string `json:"kind"`
	Amount        string `json:"amount"`
	EventDate     string `json:"eventDate"`
	Supersedes    string `json:"supersedes"`
	Note          string `json:"note"`
}

func (s *Server) handleEntry(w http.ResponseWriter, r *http.Request) {
	var in entryReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	kind, err := counter.ParseEntryKind(in.Kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	eventDate, err := counter.ParseDate(in.EventDate)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var amount counter.Money
	if kind != counter.Void {
		if amount, err = counter.ParseMoney(in.Amount); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	}
	var saved counter.Entry
	if err := s.store.Write(func(reg *counter.Register) error {
		var e error
		saved, e = reg.RecordEntry(in.CustomerName, in.CustomerPhone, in.CustomerTaxID, kind, amount, eventDate, in.Supersedes, in.Note, time.Now())
		return e
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// ---------- reminders ----------

type reminderReq struct {
	Key     string `json:"key"`
	Channel string `json:"channel"`
	Message string `json:"message"`
}

func (s *Server) handleReminder(w http.ResponseWriter, r *http.Request) {
	var in reminderReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved counter.Reminder
	if err := s.store.Write(func(reg *counter.Register) error {
		var e error
		saved, e = reg.PrepareReminder(in.Key, in.Channel, in.Message, time.Now())
		return e
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleReminderSent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(reg *counter.Register) error { return reg.MarkReminderSent(id) }); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"sent": id})
}

// ---------- settings ----------

type settingsReq struct {
	Name         string `json:"name"`
	Jurisdiction string `json:"jurisdiction"`
	GSTIN        string `json:"gstin"`
	TIN          string `json:"tin"`
	StateCode    string `json:"stateCode"`
	Address      string `json:"address"`
	SerialPrefix string `json:"serialPrefix"`
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsReq
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	j, err := counter.ParseJurisdiction(in.Jurisdiction)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *counter.Register) error {
		was := reg.Business.Jurisdiction
		reg.Business.Name = in.Name
		reg.Business.Jurisdiction = j
		reg.Business.GSTIN = in.GSTIN
		reg.Business.TIN = in.TIN
		reg.Business.StateCode = in.StateCode
		reg.Business.Address = in.Address
		if strings.TrimSpace(in.SerialPrefix) != "" {
			reg.Business.SerialPrefix = in.SerialPrefix
		}
		// Switching market reseeds that market's default rate table, but only
		// when the dealer has not built their own yet: an empty table, or one
		// still identical to the old market's shipped defaults. This matters for
		// money: the India defaults are GST rows keyed by HS codes (cement 2523,
		// steel 7214) that are equally valid in the Philippines, marked verified;
		// left in place under the VAT system they would charge 18% VAT, not 12%,
		// on a PH bill with no draft warning. A dealer who has edited the table
		// keeps their rows untouched.
		if was != j && (len(reg.TaxRates) == 0 || counter.SameRates(reg.TaxRates, counter.DefaultTaxRates(was))) {
			reg.TaxRates = counter.DefaultTaxRates(j)
		}
		reg.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func scaled(raw string, scale int64, maxDec int) (int64, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, nil
	}
	return counter.ParseScaled(raw, scale, maxDec)
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
