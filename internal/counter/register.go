package counter

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Business is the dealer's own shop: who the invoices come from.
type Business struct {
	Name         string       `json:"name"`
	Jurisdiction Jurisdiction `json:"jurisdiction"`
	GSTIN        string       `json:"gstin"`     // India
	TIN          string       `json:"tin"`       // Philippines (BIR)
	StateCode    string       `json:"stateCode"` // India place-of-supply state
	Address      string       `json:"address"`
	SerialPrefix string       `json:"serialPrefix"` // invoice number prefix
}

// Currency is the minor-unit currency for the business's market.
func (b Business) Currency() string { return b.Jurisdiction.Currency() }

// TaxID is the GSTIN in India and the BIR TIN in the Philippines.
func (b Business) TaxID() string {
	if b.Jurisdiction == Philippines {
		return b.TIN
	}
	return b.GSTIN
}

func (b *Business) canonical() {
	b.Name = clip(b.Name)
	b.GSTIN = clip(b.GSTIN)
	b.TIN = clip(b.TIN)
	b.StateCode = clip(b.StateCode)
	b.Address = clip(b.Address)
	b.SerialPrefix = clip(b.SerialPrefix)
	if b.Jurisdiction == "" {
		b.Jurisdiction = India
	}
}

// Customer is one credit account. Key is the identity — the name with case,
// spaces and punctuation stripped — so one person is one account however their
// name is spelled on the day.
type Customer struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
	TaxID string `json:"taxId"`
	Note  string `json:"note"`
}

// Reminder is a payment reminder the dealer PREPARED for a customer. The tool
// never sends it: it builds the message and a wa.me / sms: link the dealer taps
// on their own phone. A reminder starts "prepared" and only the dealer marks it
// "sent" — nothing is ever shown as sent that the dealer did not send.
type Reminder struct {
	ID          string    `json:"id"`
	CustomerKey string    `json:"customerKey"`
	RecordedAt  time.Time `json:"recordedAt"`
	Outstanding Money     `json:"outstanding"` // the balance at the moment it was prepared
	Channel     string    `json:"channel"`     // whatsapp or sms
	Message     string    `json:"message"`
	Status      string    `json:"status"` // prepared or sent
}

// Register is the whole data file.
type Register struct {
	Business  Business   `json:"business"`
	Items     []Item     `json:"items"`
	TaxRates  []TaxRate  `json:"taxRates"`
	Customers []Customer `json:"customers"`
	Invoices  []Invoice  `json:"invoices"`
	Ledger    []Entry    `json:"ledger"`
	Reminders []Reminder `json:"reminders"`

	NextInvoiceSeq  int64 `json:"nextInvoiceSeq"`
	NextLedgerSeq   int64 `json:"nextLedgerSeq"`
	NextReminderSeq int64 `json:"nextReminderSeq"`
}

// New starts an empty register for India with the default tax-rate table.
func New() *Register {
	j := India
	return &Register{
		Business:        Business{Jurisdiction: j, SerialPrefix: "INV-"},
		Items:           []Item{},
		TaxRates:        DefaultTaxRates(j),
		Customers:       []Customer{},
		Invoices:        []Invoice{},
		Ledger:          []Entry{},
		Reminders:       []Reminder{},
		NextInvoiceSeq:  1,
		NextLedgerSeq:   1,
		NextReminderSeq: 1,
	}
}

// Normalise tidies a register loaded from disk WITHOUT touching the ledger: the
// ledger's order and content are what the hash chain protects, so repairing it
// would be rewriting history. It clips text, dedupes items and rate rows, and
// makes the sequence counters at least one past the highest id already in use.
func (r *Register) Normalise() {
	r.Business.canonical()
	if r.Items == nil {
		r.Items = []Item{}
	}
	if r.TaxRates == nil {
		r.TaxRates = []TaxRate{}
	}
	if r.Customers == nil {
		r.Customers = []Customer{}
	}
	if r.Invoices == nil {
		r.Invoices = []Invoice{}
	}
	if r.Ledger == nil {
		r.Ledger = []Entry{}
	}
	if r.Reminders == nil {
		r.Reminders = []Reminder{}
	}

	items := make([]Item, 0, len(r.Items))
	seen := map[string]bool{}
	for _, it := range r.Items {
		code, err := slug(it.Code)
		if err != nil || seen[code] {
			continue
		}
		it.Code = code
		it.canonical()
		seen[code] = true
		items = append(items, it)
		if len(items) >= MaxItems {
			break
		}
	}
	r.Items = items
	sort.SliceStable(r.Items, func(i, j int) bool { return r.Items[i].Code < r.Items[j].Code })

	rates := make([]TaxRate, 0, len(r.TaxRates))
	for _, t := range r.TaxRates {
		rates = append(rates, t.canonical())
	}
	r.TaxRates = rates
	sortRates(r.TaxRates)

	for i := range r.Customers {
		if r.Customers[i].Key == "" {
			r.Customers[i].Key = customerKey(r.Customers[i].Name)
		}
	}

	// Sequence counters must sit past anything already recorded, so a reissued
	// serial can never collide with one on the books.
	for _, inv := range r.Invoices {
		if inv.Seq >= r.NextInvoiceSeq {
			r.NextInvoiceSeq = inv.Seq + 1
		}
	}
	if r.NextInvoiceSeq < 1 {
		r.NextInvoiceSeq = 1
	}
	for _, e := range r.Ledger {
		if e.Seq >= r.NextLedgerSeq {
			r.NextLedgerSeq = e.Seq + 1
		}
	}
	if r.NextLedgerSeq < 1 {
		r.NextLedgerSeq = 1
	}
	for _, rem := range r.Reminders {
		if n := seqOf(rem.ID); n >= r.NextReminderSeq {
			r.NextReminderSeq = n + 1
		}
	}
	if r.NextReminderSeq < 1 {
		r.NextReminderSeq = 1
	}
}

func seqOf(id string) int64 {
	n, _ := strconv.ParseInt(strings.TrimLeft(id, "LR"), 10, 64)
	return n
}

// ---------- catalogue ----------

// FindItem looks one catalogue item up by code.
func (r *Register) FindItem(code string) (Item, bool) {
	code = strings.ToLower(strings.TrimSpace(code))
	for _, it := range r.Items {
		if it.Code == code {
			return it, true
		}
	}
	return Item{}, false
}

// PutItem adds or replaces a catalogue item, validating first so a rejected
// edit changes nothing.
func (r *Register) PutItem(in Item) (Item, error) {
	code, err := slug(in.Code)
	if err != nil {
		return Item{}, err
	}
	in.Code = code
	in.canonical()
	if mode, err := ParsePriceMode(string(in.Mode)); err == nil {
		in.Mode = mode
	}
	if err := in.Validate(); err != nil {
		return Item{}, err
	}
	for i := range r.Items {
		if r.Items[i].Code == code {
			r.Items[i] = in
			return in, nil
		}
	}
	if len(r.Items) >= MaxItems {
		return Item{}, fmt.Errorf("the catalogue already holds %d items", MaxItems)
	}
	r.Items = append(r.Items, in)
	sort.SliceStable(r.Items, func(i, j int) bool { return r.Items[i].Code < r.Items[j].Code })
	return in, nil
}

// RemoveItem drops a catalogue item. Issued invoices keep their own snapshot of
// what was billed, so removing an item here never changes a past bill.
func (r *Register) RemoveItem(code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	for i, it := range r.Items {
		if it.Code == code {
			r.Items = append(r.Items[:i], r.Items[i+1:]...)
			return true
		}
	}
	return false
}

// AddTMTPreset puts the IS 1786 standard-bar catalogue on the register, skipping
// any code already there and leaving the dealer's own rates alone. Each entry is
// marked nominal, with an empty rate for the dealer to fill with today's figure.
func (r *Register) AddTMTPreset() []Item {
	var added []Item
	for _, p := range StandardTMT() {
		if _, found := r.FindItem(p.Code); found {
			continue
		}
		item := Item{
			Code:          p.Code,
			Name:          p.Name,
			HSN:           p.HSN,
			Mode:          ByWeight,
			GramsPerMetre: p.GramsPerMetre,
			Nominal:       true,
			RateNote:      "per kg — set today's TMT rate",
			Note:          "Nominal mass per metre from IS 1786; weigh the bars for an exact bill.",
		}
		if saved, err := r.PutItem(item); err == nil {
			added = append(added, saved)
		}
	}
	return added
}

// ---------- tax rates ----------

// PutTaxRate adds a rate row or replaces the one with the same HSN and
// effective date.
func (r *Register) PutTaxRate(in TaxRate) error {
	in = in.canonical()
	if err := in.Validate(); err != nil {
		return err
	}
	for i := range r.TaxRates {
		if strings.EqualFold(r.TaxRates[i].HSN, in.HSN) && r.TaxRates[i].EffectiveFrom == in.EffectiveFrom {
			r.TaxRates[i] = in
			sortRates(r.TaxRates)
			return nil
		}
	}
	r.TaxRates = append(r.TaxRates, in)
	sortRates(r.TaxRates)
	return nil
}

// RemoveTaxRate drops a rate row by HSN and effective date.
func (r *Register) RemoveTaxRate(hsn string, eff Date) bool {
	for i := range r.TaxRates {
		if strings.EqualFold(r.TaxRates[i].HSN, strings.TrimSpace(hsn)) && r.TaxRates[i].EffectiveFrom == eff {
			r.TaxRates = append(r.TaxRates[:i], r.TaxRates[i+1:]...)
			return true
		}
	}
	return false
}

// ---------- customers ----------

func (r *Register) findCustomer(key string) (*Customer, bool) {
	for i := range r.Customers {
		if r.Customers[i].Key == key {
			return &r.Customers[i], true
		}
	}
	return nil, false
}

// upsertCustomer resolves a customer by normalised key, creating one if new and
// filling in any detail supplied. It returns the key the entry attaches to.
func (r *Register) upsertCustomer(name, phone, taxID string) (string, error) {
	name = clip(name)
	if name == "" {
		return "", fmt.Errorf("a customer name is needed")
	}
	key := customerKey(name)
	if key == "" {
		return "", fmt.Errorf("that customer name has no letters or digits to identify it by")
	}
	if c, ok := r.findCustomer(key); ok {
		if phone != "" {
			c.Phone = clip(phone)
		}
		if taxID != "" {
			c.TaxID = clip(taxID)
		}
		return key, nil
	}
	r.Customers = append(r.Customers, Customer{Key: key, Name: name, Phone: clip(phone), TaxID: clip(taxID)})
	return key, nil
}

// LookAlikes returns other customers whose names are suspiciously close to this
// one's — a different account that might be the same person entered twice. They
// are shown beside the balance so a split outstanding is caught, never hidden.
func (r *Register) LookAlikes(key string) []Customer {
	var out []Customer
	for _, c := range r.Customers {
		if c.Key == key || len(c.Key) < 3 || len(key) < 3 {
			continue
		}
		if strings.Contains(c.Key, key) || strings.Contains(key, c.Key) || editDistance1(c.Key, key) {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// editDistance1 reports whether two strings are within one insert, delete or
// substitution of each other — enough to catch a typo or a dropped letter.
func editDistance1(a, b string) bool {
	if a == b {
		return true
	}
	la, lb := len(a), len(b)
	if la > lb {
		a, b, la, lb = b, a, lb, la
	}
	if lb-la > 1 {
		return false
	}
	i, j, diff := 0, 0, 0
	for i < la && j < lb {
		if a[i] == b[j] {
			i++
			j++
			continue
		}
		diff++
		if diff > 1 {
			return false
		}
		if la == lb {
			i++
			j++
		} else {
			j++ // skip the extra character in the longer string
		}
	}
	return true
}

// ---------- invoices ----------

// IssueInvoice prices the request, refuses it if any rate on it is unverified,
// assigns the next consecutive serial, records it immutably, and — when it is a
// credit sale — posts a charge to the customer's ledger for the rounded total.
func (r *Register) IssueInvoice(req InvoiceRequest, now time.Time) (Invoice, error) {
	inv, err := r.Price(req)
	if err != nil {
		return Invoice{}, err
	}
	if un := inv.Unverified(); len(un) > 0 {
		return Invoice{}, fmt.Errorf("this invoice is a draft: confirm the tax rate for %s in the Tax rates tab before issuing it", strings.Join(un, ", "))
	}
	key, err := r.upsertCustomer(req.CustomerName, req.CustomerPhone, req.CustomerTaxID)
	if err != nil {
		return Invoice{}, err
	}
	inv.CustomerKey = key
	inv.Seq = r.NextInvoiceSeq
	inv.Serial = fmt.Sprintf("%s%04d", r.Business.SerialPrefix, inv.Seq)
	inv.RecordedAt = now.UTC()
	r.NextInvoiceSeq++
	r.Invoices = append(r.Invoices, inv)

	if inv.OnCredit && inv.Totals.Total > 0 {
		r.appendEntry(Entry{
			CustomerKey:   key,
			Kind:          Charge,
			Amount:        inv.Totals.Total,
			EventDate:     inv.Date,
			InvoiceSerial: inv.Serial,
			Note:          "Invoice " + inv.Serial + " on credit",
		}, now)
	}
	return inv, nil
}

// FindInvoice looks an issued invoice up by serial.
func (r *Register) FindInvoice(serial string) (Invoice, bool) {
	for _, inv := range r.Invoices {
		if inv.Serial == serial {
			return inv, true
		}
	}
	return Invoice{}, false
}

// ---------- ledger ----------

// appendEntry stamps an entry with its sequence, id, time and chain hash and
// appends it. The previous hash is the last entry's, so the chain spans the
// whole ledger in the order entries were recorded.
func (r *Register) appendEntry(e Entry, now time.Time) Entry {
	e.Seq = r.NextLedgerSeq
	e.ID = "L" + strconv.FormatInt(e.Seq, 10)
	e.RecordedAt = now.UTC()
	e.Note = clip(e.Note)
	prev := ""
	if n := len(r.Ledger); n > 0 {
		prev = r.Ledger[n-1].Hash
	}
	e.link(prev)
	r.Ledger = append(r.Ledger, e)
	r.NextLedgerSeq++
	return e
}

// RecordEntry adds a payment, a credit-note adjustment, or a void correction.
// It validates by kind: a payment or adjustment needs a positive amount; a void
// carries no amount and must name an existing entry of the same customer that is
// not already superseded.
func (r *Register) RecordEntry(name, phone, taxID string, kind EntryKind, amount Money, eventDate Date, supersedes, note string, now time.Time) (Entry, error) {
	kind, err := ParseEntryKind(kind2raw(kind))
	if err != nil {
		return Entry{}, err
	}
	if kind == Charge {
		return Entry{}, fmt.Errorf("a charge is raised by issuing a credit invoice, not entered directly")
	}
	key, err := r.upsertCustomer(name, phone, taxID)
	if err != nil {
		return Entry{}, err
	}

	if kind == Void {
		target := strings.TrimSpace(supersedes)
		if target == "" {
			return Entry{}, fmt.Errorf("a correction must name the entry it voids")
		}
		found := false
		for _, e := range r.Ledger {
			if e.ID == target {
				if e.CustomerKey != key {
					return Entry{}, fmt.Errorf("entry %s belongs to a different customer", target)
				}
				if e.Kind == Void {
					return Entry{}, fmt.Errorf("entry %s is itself a correction and cannot be voided", target)
				}
				found = true
			}
		}
		if !found {
			return Entry{}, fmt.Errorf("there is no entry %s to void", target)
		}
		if supersededSet(r.Ledger)[target] {
			return Entry{}, fmt.Errorf("entry %s has already been voided", target)
		}
		if strings.TrimSpace(note) == "" {
			return Entry{}, fmt.Errorf("a correction needs a note saying why")
		}
		return r.appendEntry(Entry{CustomerKey: key, Kind: Void, EventDate: eventDate, Supersedes: target, Note: note}, now), nil
	}

	if amount <= 0 || amount > MaxAmountPaise {
		return Entry{}, fmt.Errorf("the amount must be more than zero")
	}
	if eventDate.Zero() {
		return Entry{}, fmt.Errorf("enter the date this happened")
	}
	return r.appendEntry(Entry{CustomerKey: key, Kind: kind, Amount: amount, EventDate: eventDate, Note: note}, now), nil
}

func kind2raw(k EntryKind) string { return string(k) }

// Outstanding is one customer's balance.
func (r *Register) Outstanding(key string) Money { return Balance(r.Ledger, key) }

// ---------- reminders ----------

// PrepareReminder records that the dealer is about to remind a customer, with
// the outstanding at this moment and the message snapshotted. It does NOT send
// anything; the interface builds the wa.me / sms: link the dealer taps.
func (r *Register) PrepareReminder(key, channel, message string, now time.Time) (Reminder, error) {
	if _, ok := r.findCustomer(key); !ok {
		return Reminder{}, fmt.Errorf("no customer with key %q", key)
	}
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch != "whatsapp" && ch != "sms" {
		return Reminder{}, fmt.Errorf("a reminder channel is whatsapp or sms")
	}
	rem := Reminder{
		ID:          "R" + strconv.FormatInt(r.NextReminderSeq, 10),
		CustomerKey: key,
		RecordedAt:  now.UTC(),
		Outstanding: r.Outstanding(key),
		Channel:     ch,
		Message:     clip(message),
		Status:      "prepared",
	}
	r.NextReminderSeq++
	r.Reminders = append(r.Reminders, rem)
	return rem, nil
}

// MarkReminderSent is the only way a reminder becomes "sent": the dealer tapped
// the link and confirms they sent it. It moves one reminder from prepared to
// sent and never the other way.
func (r *Register) MarkReminderSent(id string) error {
	for i := range r.Reminders {
		if r.Reminders[i].ID == id {
			r.Reminders[i].Status = "sent"
			return nil
		}
	}
	return fmt.Errorf("no reminder %q", id)
}
