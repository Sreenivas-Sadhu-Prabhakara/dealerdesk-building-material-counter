# DealerDesk — Building-Material Counter Billing

A free, single-binary counter-billing tool for a building-material shop. **TMT steel is billed by weight at the day's rate**, cement by the bag, rods cut to length — on one **GST tax invoice** (India) or **BIR sales invoice** (Philippines) — with an **append-only per-customer credit ledger** that shows the outstanding and prepares payment reminders you send yourself.

It runs on your own machine, serves a small web interface from the binary itself, and stores everything in one local JSON file. It makes no outbound network call of any kind. Part of **Open MSME** — free, open-source tools for micro and small businesses in India and the Philippines.

## What it does

Generic retail billing does not fit a cement-and-steel counter: steel sells by weight at a rate that changes with the day, rods are cut to length, cement goes by brand at a per-bag price, and most of it moves on credit. DealerDesk bills each the way it is actually sold:

- **Steel by weight.** Pieces and cut length become kilograms from the bar's mass per metre (IS 1786 nominal masses are one button away), charged at the rate per kilogram you set for the day. A weight worked out from a nominal mass is marked **theoretical**; enter the weighbridge kilograms instead for an exact bill and the invoice says which it used.
- **Cement and hardware by unit** — a count at a price per bag or piece.
- **Rods cut to length** — one piece of any length, the same weight calculation.
- **A GST or BIR tax invoice** — CGST+SGST within a state or IGST across it in India; a VAT sales invoice for the Philippine BIR. Each line's rate is chosen by its HSN code **and the date of the bill**.
- **A credit account per customer** — the outstanding is derived by replaying an append-only ledger, never stored, so it cannot drift; corrections are a visible void, never an edit; the whole log is sealed in a SHA-256 hash chain the tool re-checks on open.
- **Payment reminders you send yourself** — a prepared message and a WhatsApp / SMS link you tap on your own phone. Nothing is ever sent by the tool, and a reminder is shown as sent only once you mark it so.

## Who it's for

Cement, steel (TMT) and hardware dealers and building-material shops in **India** and the **Philippines** — the counter where the person making the bill is also the person minding the credit book.

## The named rules it implements

Each figure is user-editable, annotated with its basis and effective date in the tool, and shown as **unverified** until you confirm it; a bill that uses an unverified rate is a **draft that cannot be issued**.

| Rule the tool implements | Instrument | Source (checked) |
| --- | --- | --- |
| GST main slabs since 22 Sep 2025 are nil / 5% / 18% with 40% on specified goods; the 12% and 28% slabs went for most goods | Notification 9/2025-CT(Rate); exemptions now 10/2025-CT(Rate) | [taxguru](https://taxguru.in/goods-and-service-tax/gst-exemption-list-updated-key-goods-tax-free-wef-22nd-sep-2.html) · [simpletaxindia](https://www.simpletaxindia.net/2026/12/next-gen-gst-20-december-2026-process.html) — law_check, 22 Dec 2026 |
| Cement (HSN 2523): **18%** (was 28%); TMT bars & iron/steel (HSN 7214 etc.): **18%** | Notification 9/2025-CT(Rate), from 22 Sep 2025 | [taxaj](https://www.taxaj.com/learn/gst-rate-on-cement-and-steel/) — law_check, 22 Dec 2026 |
| GST tax-invoice particulars and **consecutive serial numbers** (≤16 chars) | Rule 46, CGST Rules, 2017 | [cbic (Rule 46)](https://cbic-gst.gov.in/) — confirm the field layout against your current form |
| E-invoice (IRN) compulsory above ₹5 crore turnover; no document older than 30 days reportable at ₹10 crore+ | Notf. 13/2020-CT as amended by 10/2023-CT | [mahagst advisory](https://www.mahagst.gov.in/) — law_check, 22 Dec 2026 |
| Steel bar **nominal mass per metre** (8 mm 0.395 … 40 mm 9.864 kg/m) | IS 1786:2008 (nominal mass; = D²/162.28) | Indian Standard IS 1786 — a published engineering constant |
| Total payable **rounded to the nearest rupee** | Section 170, CGST Act, 2017 | CBIC — rounding shown as a round-off line |
| Philippines: a BIR **sales invoice** with VAT | Tax Code s.237 / Ease of Paying Taxes Act (RA 11976) | **not re-verified here** — confirm the current prescribed BIR invoice and VAT treatment before use |

The GST slab figures (cement and steel at 18%, the dead 12%/28% slabs) are the ones `law_check` settled against sources on 22 December 2026 and ship **verified**. Everything else — the Rule 46 field layout, the Philippine invoice, any rate you add — ships **unverified** for you to confirm.

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o dealerdesk-building-material-counter .
./dealerdesk-building-material-counter

# or run it straight from the source directory
go run .

# choose a different port or data file
./dealerdesk-building-material-counter -addr 127.0.0.1:8137 -data ~/shop.json
```

Then open <http://127.0.0.1:8080/>.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only, so the tool is not reachable from your network. |
| `-data` | `./dealerdesk-building-material-counter-data.json` | Path to the local data file. |

Run the tests with `go test ./...`. Start in **Shop & data** to set your market and GSTIN/TIN, add your items under **Catalogue** (the standard TMT sizes are one button away), and set today's rate per kilogram.

## Where your data is stored

In the single JSON file named by `-data`, holding your catalogue, your invoices and your customers' credit balances. It is written with owner-only permissions and written atomically. The credit ledger is a SHA-256 hash chain: if the saved file is altered, the tool refuses to open it and names the entry that broke. Only you, the owner of the file, can read it; customer phone numbers and tax IDs never appear in logs or in any filename.

**Nothing leaves your machine.** The interface is embedded in the binary, the tool binds to loopback, and it makes no outbound network call of any kind — no account, no telemetry, no update check, no connection to any tax portal. The WhatsApp and SMS reminder links open on your own phone when you tap them.

## Money and rounding

Every amount is an integer number of minor units (paise or centavos); every rate is whole basis points; every weight is whole grams. No binary float ever touches a billed figure. Line tax is rounded half-up to the paisa; the invoice total is rounded half-up to the nearest rupee or peso under section 170 of the CGST Act, with the round-off shown as its own line so the figure is never silently moved.

## Scope and accuracy — what it does NOT do

- **It is not the prescribed GST or BIR form.** The invoice layout it prints is **its own working layout**. Check it against the current prescribed invoice before you rely on it for filing. The one place the layout lives is the invoice renderer; nothing in the tool claims it is the published spec.
- **It does not generate an e-invoice (IRN) or file anything.** It prepares the invoice; you report it on the portal. It submits nothing and is connected to no government system.
- **It ships no price list.** Steel and cement rates are yours — they change daily — and the tool bills on the rate you set.
- **It asserts no Philippine rate.** PH VAT and BIR invoice particulars ship unverified for you to confirm; `law_check` did not cover Philippine rules.
- **A nominal weight is not a weighed weight.** Weights from IS 1786 nominal masses are theoretical and marked so; weigh the bars for an exact bill.
- **Reminders are not sent by the tool.** It prepares the message and a link; you send it from your own phone.
- **Same-machine only.** There is no cloud and no device sync. The data file is one shop's book on one machine; copy the file to back it up or move it.

Confirm every rate, threshold, invoice field and deadline against the current notification or your tax adviser before you bill or file on it.

MIT licensed.
