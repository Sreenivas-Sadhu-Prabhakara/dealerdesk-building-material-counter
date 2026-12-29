package counter

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Entry is one movement on a customer's credit account. The ledger is
// APPEND-ONLY: there is no path that edits or deletes an entry. A mistake is
// corrected by a later Void entry that names the entry it supersedes — both the
// error and the correction stay on the record. The outstanding balance is never
// stored; it is derived by replaying the entries, so it cannot drift out of
// step with them.
//
// EventDate is the day the dealer says the thing happened (the sale, the
// payment). RecordedAt is when it was typed in. They are separate on purpose:
// back-dating the record is impossible, and a payment entered late still shows
// when it was entered.
type Entry struct {
	ID          string    `json:"id"`
	Seq         int64     `json:"seq"`
	CustomerKey string    `json:"customerKey"`
	Kind        EntryKind `json:"kind"`
	Amount      Money     `json:"amount"` // a magnitude; the kind decides the sign
	EventDate   Date      `json:"eventDate"`
	RecordedAt  time.Time `json:"recordedAt"`

	InvoiceSerial string `json:"invoiceSerial"` // set on a charge raised from an invoice
	Supersedes    string `json:"supersedes"`    // set on a void: the ID being corrected
	Note          string `json:"note"`

	Version  string `json:"version"`  // the canonical form this entry was hashed under
	PrevHash string `json:"prevHash"` // the hash of the entry before it in the log
	Hash     string `json:"hash"`     // sha256 over prevHash + this entry's content
}

// content is the canonical byte string hashed for the chain. The version tag is
// part of it, so a future change to this layout bumps the version and leaves
// old entries verifying under the form they were written in.
func (e Entry) content() string {
	return strings.Join([]string{
		e.Version,
		e.ID,
		strconv.FormatInt(e.Seq, 10),
		e.CustomerKey,
		string(e.Kind),
		strconv.FormatInt(int64(e.Amount), 10),
		e.EventDate.String(),
		e.RecordedAt.UTC().Format(time.RFC3339Nano),
		e.InvoiceSerial,
		e.Supersedes,
		e.Note,
	}, "\x1f")
}

// hashWith returns the chain hash of this entry given the previous entry's hash.
func (e Entry) hashWith(prevHash string) string {
	sum := sha256.Sum256([]byte(prevHash + "\x1e" + e.content()))
	return hex.EncodeToString(sum[:])
}

// link stamps the entry with its place in the chain: the previous hash and its
// own hash. Called once, when the entry is appended.
func (e *Entry) link(prevHash string) {
	e.Version = ledgerVersion
	e.PrevHash = prevHash
	e.Hash = e.hashWith(prevHash)
}

// VerifyChain re-walks the whole ledger and reports the first entry whose stored
// hash does not match its recomputed hash, or whose previous-hash does not match
// the entry before it. ok is true only when every link holds. This is what makes
// the word "tamper-evident" honest: a single altered serialised entry breaks the
// chain from that point on, and the index is named.
func VerifyChain(entries []Entry) (ok bool, brokenAt int, reason string) {
	prev := ""
	for i, e := range entries {
		if e.Version == "" {
			return false, i, "entry has no version tag"
		}
		if e.PrevHash != prev {
			return false, i, fmt.Sprintf("previous-hash does not match the entry before it (entry %d)", i)
		}
		if e.hashWith(prev) != e.Hash {
			return false, i, fmt.Sprintf("content does not match its hash (entry %d) — it was changed after it was recorded", i)
		}
		prev = e.Hash
	}
	return true, -1, ""
}

// Balance is a customer's outstanding amount, derived by replaying the whole
// ledger for that key. A charge adds, a payment and an adjustment subtract, a
// void removes both itself and the entry it supersedes. It is a plain sum, so
// the order the entries were recorded in cannot change the answer: a correction
// recorded late gives the same total as one recorded in order.
func Balance(entries []Entry, key string) Money {
	superseded := supersededSet(entries)
	var bal Money
	for _, e := range entries {
		if e.CustomerKey != key || e.Kind == Void || superseded[e.ID] {
			continue
		}
		switch e.Kind {
		case Charge:
			bal += e.Amount
		case Payment, Adjust:
			bal -= e.Amount
		}
	}
	return bal
}

// supersededSet is the set of entry IDs that a Void entry has corrected.
func supersededSet(entries []Entry) map[string]bool {
	out := map[string]bool{}
	for _, e := range entries {
		if e.Kind == Void && strings.TrimSpace(e.Supersedes) != "" {
			out[e.Supersedes] = true
		}
	}
	return out
}

// CustomerEntries returns one customer's entries, and marks which are
// superseded, so the interface can show the full history including corrections.
func CustomerEntries(entries []Entry, key string) ([]Entry, map[string]bool) {
	superseded := supersededSet(entries)
	var out []Entry
	for _, e := range entries {
		if e.CustomerKey == key {
			out = append(out, e)
		}
	}
	return out, superseded
}
