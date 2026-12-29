/* DealerDesk — the local interface.
 *
 * Every figure is worked out by the Go package behind /api; this file reads the
 * answers and draws them. In particular the whole of a bill — the weights, the
 * tax split, the rounding — comes back from POST /api/price, so there is no
 * second copy of the money arithmetic to drift out of step with the tested one.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * customer name or an item description is whatever was typed, and it goes into
 * the page as text, never as markup, and never as an inline style (a strict CSP
 * blocks those silently). */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function show(n, on) { n.hidden = !on; }

  function flash(msg, level) {
    var box = byId("flash");
    box.textContent = msg || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !msg;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }
  function ok(msg) { flash(msg, "ok"); }

  function api(method, path, body) {
    var opt = { method: method, headers: {} };
    if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    return fetch(path, opt).then(function (res) {
      var type = res.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!res.ok) throw new Error("the tool returned " + res.status);
        return res.text();
      }
      return res.json().then(function (p) {
        if (!res.ok) throw new Error((p && p.error) || ("the tool returned " + res.status));
        return p;
      });
    });
  }

  /* ---------- money and quantity formatting ---------- */

  function groupIntl(n) {
    var s = String(n), out = "", i;
    for (i = 0; i < s.length; i++) {
      if (i > 0 && (s.length - i) % 3 === 0) out += ",";
      out += s[i];
    }
    return out;
  }
  function groupIndian(n) {
    var s = String(n);
    if (s.length <= 3) return s;
    var head = s.slice(0, -3), tail = s.slice(-3), out = "", i;
    for (i = 0; i < head.length; i++) {
      if (i > 0 && (head.length - i) % 2 === 0) out += ",";
      out += head[i];
    }
    return out + "," + tail;
  }
  function pad(n, w) { var s = String(n); while (s.length < w) s = "0" + s; return s; }

  function fmtMoney(paise, currency) {
    currency = currency || (state && state.currency) || "INR";
    var neg = paise < 0, v = Math.abs(paise);
    var whole = Math.floor(v / 100), frac = v % 100;
    var grouped = currency === "INR" ? groupIndian(whole) : groupIntl(whole);
    var sym = currency === "INR" ? "\u20b9" : currency === "PHP" ? "\u20b1" : currency + " ";
    return (neg ? "-" : "") + sym + grouped + "." + pad(frac, 2);
  }
  function plainMoney(paise) {
    var neg = paise < 0, v = Math.abs(paise);
    return (neg ? "-" : "") + Math.floor(v / 100) + "." + pad(v % 100, 2);
  }
  function kgFromG(g) { return (g / 1000).toFixed(3).replace(/\.?0+$/, "") || "0"; }

  /* ---------- state ---------- */

  var state = null;
  var saleLines = [];   // raw line requests the user has added
  var lastPriced = null; // the last /api/price response

  function itemByCode(code) {
    if (!state) return null;
    for (var i = 0; i < state.items.length; i++) if (state.items[i].code === code) return state.items[i];
    return null;
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function openTab(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      var p = byId("panel-" + b.getAttribute("data-tab"));
      if (p) p.hidden = !on;
    });
    flash("");
    if (name === "credit") renderCreditList();
    if (name === "invoices") renderInvoiceList();
    if (name === "catalogue") renderCatalogue();
    if (name === "rates") renderRates();
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { openTab(b.getAttribute("data-tab")); }); });

  /* ---------- load ---------- */

  function load() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      applyMarketUI();
      byId("data-file-full").textContent = s.dataFile;
      fillSettingsForm();
      fillItemSelect();
      if (!byId("s-date").value) byId("s-date").value = s.today;
      renderSaleLines();
      renderCatalogue();
      renderRates();
    });
  }

  function applyMarketUI() {
    var ph = state.system === "VAT";
    show(byId("s-interstate-field"), !ph);
    byId("s-custtax-label").firstChild.textContent = ph ? "Customer TIN " : "Customer GSTIN ";
    show(byId("b-gstin-field"), !ph);
    show(byId("b-state-field"), !ph);
    show(byId("b-tin-field"), ph);
  }

  /* ---------- new sale: line sub-form ---------- */

  function fillItemSelect() {
    var sel = byId("l-item");
    clear(sel);
    var opt0 = el("option", null, "\u2014 type a one-off \u2014");
    opt0.value = "";
    sel.appendChild(opt0);
    state.items.forEach(function (it) {
      var o = el("option", null, it.name + " (" + it.code + ")");
      o.value = it.code;
      sel.appendChild(o);
    });
  }

  function applyLineModeUI() {
    var mode = byId("l-mode").value;
    var weight = mode === "weight";
    show(byId("lf-weight"), weight);
    show(byId("lf-unit"), !weight);
    byId("l-rate-label").firstChild.textContent = weight ? "Rate per kg" : "Rate per unit";
    if (weight) toggleWeighed();
    updateWeightPreview();
  }
  function toggleWeighed() {
    var w = byId("l-weighed").checked;
    show(byId("lf-theoretical"), !w);
    show(byId("lf-weighed"), w);
  }

  function selectedGramsPerMetre() {
    var it = itemByCode(byId("l-item").value);
    return it ? it.gramsPerMetre : 0;
  }
  function updateWeightPreview() {
    var p = byId("l-weight-preview");
    var gpm = selectedGramsPerMetre();
    var pieces = parseFloat(byId("l-pieces").value), len = parseFloat(byId("l-length").value);
    if (!gpm) { p.textContent = "weigh it, or set a mass per metre on the item"; return; }
    if (isFinite(pieces) && isFinite(len) && pieces > 0 && len > 0) {
      var kg = pieces * (gpm / 1000) * len;
      p.textContent = "\u2248 " + kg.toFixed(2) + " kg (theoretical, from IS 1786 nominal mass)";
    } else {
      p.textContent = "weight from the nominal mass " + kgFromG(gpm) + " kg/m";
    }
  }

  function onItemPicked() {
    var it = itemByCode(byId("l-item").value);
    if (!it) { updateWeightPreview(); return; }
    byId("l-mode").value = it.mode;
    byId("l-name").value = it.name;
    byId("l-hsn").value = it.hsn;
    byId("l-rate").value = it.rate ? plainMoney(it.rate) : "";
    byId("l-unit").value = it.unit;
    applyLineModeUI();
  }

  function addLine() {
    var mode = byId("l-mode").value;
    var line = {
      itemCode: byId("l-item").value,
      name: byId("l-name").value.trim(),
      hsn: byId("l-hsn").value.trim(),
      mode: mode,
      unit: byId("l-unit").value.trim(),
      rate: byId("l-rate").value.trim(),
      weighed: false, pieces: "", length: "", weight: "", qty: ""
    };
    if (mode === "weight") {
      line.weighed = byId("l-weighed").checked;
      if (line.weighed) line.weight = byId("l-weight").value.trim();
      else { line.pieces = byId("l-pieces").value.trim(); line.length = byId("l-length").value.trim(); }
    } else {
      line.qty = byId("l-qty").value.trim();
    }
    saleLines.push(line);
    recalc().then(function (good) {
      if (!good) { saleLines.pop(); renderSaleLines(); return; }
      // clear the line inputs for the next line
      ["l-name", "l-rate", "l-pieces", "l-length", "l-weight", "l-qty"].forEach(function (id) { byId(id).value = ""; });
      byId("l-item").value = ""; byId("l-weighed").checked = false;
      applyLineModeUI();
      flash("");
    });
  }

  function saleRequest() {
    return {
      date: byId("s-date").value,
      interState: byId("s-interstate").checked,
      placeOfSupply: byId("s-place").value.trim(),
      customerName: byId("s-cust").value.trim(),
      customerTaxId: byId("s-custtax").value.trim(),
      customerPhone: byId("s-phone").value.trim(),
      onCredit: byId("s-credit").checked,
      notes: byId("s-notes").value.trim(),
      lines: saleLines
    };
  }

  // recalc prices the current lines on the server. Resolves true on success.
  function recalc() {
    if (!saleLines.length) { lastPriced = null; renderSaleLines(); return Promise.resolve(true); }
    var req = saleRequest();
    if (!req.customerName) req.customerName = "(preview)"; // price needs a name; the real one is checked on issue
    return api("POST", "/api/price", req).then(function (res) {
      lastPriced = res; renderSaleLines(); return true;
    }).catch(function (e) { fail(e); lastPriced = null; renderSaleLines(); return false; });
  }

  function lineSummary(l) {
    if (l.mode === "weight") {
      if (l.weighed) return l.weight + " kg (weighed) @ " + l.rate + "/kg";
      return (l.pieces || "?") + " pcs \u00d7 " + (l.length || "?") + " m @ " + l.rate + "/kg";
    }
    return (l.qty || "?") + " " + (l.unit || "no.") + " @ " + l.rate + "/" + (l.unit || "unit");
  }

  function renderSaleLines() {
    var box = byId("s-lines");
    clear(box);
    show(byId("s-lines-empty"), saleLines.length === 0);
    saleLines.forEach(function (l, i) {
      var priced = lastPriced && lastPriced.invoice.lines[i];
      var card = el("div", "record");
      var top = el("div", "top");
      top.appendChild(el("span", "name", l.name || (priced && priced.name) || "line " + (i + 1)));
      if (priced && priced.mode === "weight" && !priced.weighed) top.appendChild(el("span", "badge warn", "theoretical weight"));
      if (priced && priced.weighed) top.appendChild(el("span", "badge ok", "weighed"));
      card.appendChild(top);
      card.appendChild(el("div", "meta", lineSummary(l)));
      if (priced) {
        var dl = el("dl");
        dl.appendChild(kv("Taxable", fmtMoney(priced.tax.taxable, lastPriced.currency)));
        dl.appendChild(kv("Tax", priced.taxLabel + " \u2192 " + fmtMoney(priced.tax.total, lastPriced.currency)));
        if (priced.mode === "weight") dl.appendChild(kv("Weight", kgFromG(priced.weightG) + " kg"));
        card.appendChild(dl);
      }
      var acts = el("div", "acts");
      var rm = el("button", "minibtn danger", "Remove");
      rm.type = "button";
      rm.addEventListener("click", function () { saleLines.splice(i, 1); recalc(); });
      acts.appendChild(rm);
      card.appendChild(acts);
      box.appendChild(card);
    });
    renderDraftAndTotals();
  }

  function kv(label, value, cls) {
    var d = el("div");
    d.appendChild(el("dt", null, label));
    d.appendChild(el("dd", "amt" + (cls ? " " + cls : ""), value));
    return d;
  }

  function renderDraftAndTotals() {
    var draft = byId("s-draft"); clear(draft);
    var tbox = byId("s-totals"); clear(tbox);
    if (!lastPriced) return;
    if (lastPriced.unverified && lastPriced.unverified.length) {
      var d = el("div", "draftbar");
      d.appendChild(el("strong", null, "DRAFT \u2014 cannot be issued. "));
      d.appendChild(document.createTextNode("These rates are not confirmed: " + lastPriced.unverified.join(", ") + ". Confirm them in the Tax rates tab first."));
      draft.appendChild(d);
    }
    var t = lastPriced.invoice.totals, cur = lastPriced.currency;
    var panel = el("div", "totals");
    var dl = el("dl");
    dl.appendChild(trow("Taxable value", fmtMoney(t.taxable, cur)));
    if (t.cgst) { dl.appendChild(trow("CGST", fmtMoney(t.cgst, cur))); dl.appendChild(trow("SGST", fmtMoney(t.sgst, cur))); }
    if (t.igst) dl.appendChild(trow("IGST", fmtMoney(t.igst, cur)));
    if (t.vat) dl.appendChild(trow("VAT", fmtMoney(t.vat, cur)));
    if (t.roundOff) dl.appendChild(trow("Round-off", fmtMoney(t.roundOff, cur)));
    var g = trow("Total payable", fmtMoney(t.total, cur)); g.className = "grand";
    dl.appendChild(g);
    panel.appendChild(dl);
    tbox.appendChild(panel);
  }
  function trow(label, value) {
    var d = el("div");
    d.appendChild(el("dt", null, label));
    d.appendChild(el("dd", null, value));
    return d;
  }

  function issue() {
    var req = saleRequest();
    if (!req.customerName) { fail(new Error("the invoice needs a customer name")); return; }
    if (!saleLines.length) { fail(new Error("add at least one line")); return; }
    api("POST", "/api/invoice", req).then(function (inv) {
      saleLines = []; lastPriced = null;
      ["s-cust", "s-phone", "s-custtax", "s-place", "s-notes"].forEach(function (id) { byId(id).value = ""; });
      byId("s-credit").checked = false; byId("s-interstate").checked = false;
      renderSaleLines();
      return load().then(function () {
        openTab("invoices");
        renderInvoice(inv);
        ok("Issued " + inv.serial + ".");
      });
    }).catch(fail);
  }

  function clearSale() {
    saleLines = []; lastPriced = null;
    ["s-cust", "s-phone", "s-custtax", "s-place", "s-notes", "l-name", "l-rate", "l-pieces", "l-length", "l-weight", "l-qty"].forEach(function (id) { byId(id).value = ""; });
    byId("s-credit").checked = false; byId("s-interstate").checked = false;
    renderSaleLines(); flash("");
  }

  /* ---------- invoices ---------- */

  function renderInvoiceList() {
    var box = byId("inv-list"); clear(box);
    var list = (state.invoices || []).slice().reverse();
    show(byId("inv-empty"), list.length === 0);
    list.forEach(function (s) {
      var row = el("div", "custrow");
      row.appendChild(el("span", "nm", s.serial));
      row.appendChild(el("span", "ph", s.date + " \u00b7 " + s.customer));
      if (s.onCredit) row.appendChild(el("span", "badge tool", "credit"));
      var amt = el("span", "bal", fmtMoney(s.total));
      row.appendChild(amt);
      var open = el("button", "minibtn", "Open");
      open.type = "button";
      open.addEventListener("click", function () {
        api("GET", "/api/invoice?serial=" + encodeURIComponent(s.serial)).then(renderInvoice).catch(fail);
      });
      row.appendChild(open);
      box.appendChild(row);
    });
  }

  function renderInvoice(inv) {
    var box = byId("inv-view"); clear(box);
    var cur = inv.currency;
    var card = el("div", "invoice");

    var head = el("div", "ihead");
    var left = el("div");
    left.appendChild(el("h3", null, inv.system === "VAT" ? "Sales invoice" : "Tax invoice"));
    var who = el("div", "who");
    who.appendChild(el("div", null, inv.supplierName || "(your shop)"));
    if (inv.supplierTaxId) who.appendChild(el("div", null, (inv.system === "VAT" ? "TIN " : "GSTIN ") + inv.supplierTaxId));
    if (inv.supplierAddr) who.appendChild(el("div", null, inv.supplierAddr));
    left.appendChild(who);
    head.appendChild(left);
    var meta = el("div", "meta");
    meta.appendChild(el("div", null, inv.serial));
    meta.appendChild(el("div", null, inv.date));
    if (inv.onCredit) meta.appendChild(el("div", null, "on credit"));
    head.appendChild(meta);
    card.appendChild(head);

    var parties = el("div", "parties");
    var bill = el("div");
    bill.appendChild(el("div", "lab", "Billed to"));
    bill.appendChild(el("div", null, inv.customerName));
    if (inv.customerTaxId) bill.appendChild(el("div", null, inv.customerTaxId));
    parties.appendChild(bill);
    var sup = el("div");
    sup.appendChild(el("div", "lab", inv.system === "VAT" ? "VAT" : (inv.interState ? "Inter-state (IGST)" : "Intra-state (CGST+SGST)")));
    if (inv.placeOfSupply) sup.appendChild(el("div", null, "Place of supply: " + inv.placeOfSupply));
    parties.appendChild(sup);
    card.appendChild(parties);

    var lines = el("div", "ilines");
    inv.lines.forEach(function (l) {
      var row = el("div", "iline");
      var d = el("div", "d", l.name + (l.hsn ? "  (HSN " + l.hsn + ")" : ""));
      row.appendChild(d);
      var q;
      if (l.mode === "weight") {
        q = kgFromG(l.weightG) + " kg" + (l.weighed ? " (weighed)" : " (theoretical)") + " @ " + fmtMoney(l.rate, cur) + "/kg";
      } else {
        q = l.qty + " " + (l.unit || "no.") + " @ " + fmtMoney(l.rate, cur) + " \u00b7 " + l.taxLabel;
      }
      row.appendChild(el("div", "q", q + " \u00b7 " + l.taxLabel.replace(/ \u2014.*/, "")));
      row.appendChild(el("div", "a", fmtMoney(l.tax.taxable, cur)));
      lines.appendChild(row);
    });
    card.appendChild(lines);

    var t = inv.totals;
    var panel = el("div", "totals");
    var dl = el("dl");
    dl.appendChild(trow("Taxable value", fmtMoney(t.taxable, cur)));
    if (t.cgst) { dl.appendChild(trow("CGST", fmtMoney(t.cgst, cur))); dl.appendChild(trow("SGST", fmtMoney(t.sgst, cur))); }
    if (t.igst) dl.appendChild(trow("IGST", fmtMoney(t.igst, cur)));
    if (t.vat) dl.appendChild(trow("VAT", fmtMoney(t.vat, cur)));
    if (t.roundOff) dl.appendChild(trow("Round-off", fmtMoney(t.roundOff, cur)));
    var g = trow("Total", fmtMoney(t.total, cur)); g.className = "grand";
    dl.appendChild(g);
    panel.appendChild(dl);
    card.appendChild(panel);

    if (inv.notes) card.appendChild(el("p", "meta", inv.notes));
    card.appendChild(el("div", "ifoot", "This layout is DealerDesk's own working layout, not the prescribed " + (inv.system === "VAT" ? "BIR" : "GST") + " form. Check it against the current prescribed invoice before filing. Part of Open MSME."));
    box.appendChild(card);

    var acts = el("div", "btnrow");
    var pr = el("button", "btn ghost", "Print this invoice");
    pr.type = "button";
    pr.addEventListener("click", function () { window.print(); });
    acts.appendChild(pr);
    box.appendChild(acts);
    card.scrollIntoView({ behavior: "smooth", block: "start" });
  }

  /* ---------- customers & credit ---------- */

  function renderCreditList() {
    var box = byId("cr-list"); clear(box);
    var list = (state.customers || []).slice().sort(function (a, b) { return b.outstanding - a.outstanding; });
    show(byId("cr-empty"), list.length === 0);
    list.forEach(function (c) {
      var row = el("div", "custrow");
      row.appendChild(el("span", "nm", c.name));
      if (c.phone) row.appendChild(el("span", "ph", c.phone));
      var bal = el("span", "bal " + (c.outstanding > 0 ? "due" : "clear"), fmtMoney(c.outstanding));
      row.appendChild(bal);
      var open = el("button", "minibtn", "Open");
      open.type = "button";
      open.addEventListener("click", function () { openStatement(c.key); });
      row.appendChild(open);
      box.appendChild(row);
    });
  }

  function openStatement(key) {
    api("GET", "/api/statement?key=" + encodeURIComponent(key)).then(renderStatement).catch(fail);
  }

  function renderStatement(st) {
    var box = byId("cr-statement"); clear(box);
    var cur = st.currency;
    var card = el("section", "card");
    card.appendChild(el("h3", "sub", st.customer.name));

    var bal = el("p");
    bal.appendChild(el("strong", null, "Outstanding: "));
    var b = el("strong", st.outstanding > 0 ? "" : "", fmtMoney(st.outstanding, cur));
    bal.appendChild(b);
    card.appendChild(bal);

    if (st.lookAlikes && st.lookAlikes.length) {
      var la = el("div", "lookalike");
      la.appendChild(el("strong", null, "Look-alike names on the books: "));
      la.appendChild(document.createTextNode(st.lookAlikes.map(function (c) { return c.name; }).join(", ") + ". If any of these is the same customer, their balances are split across two accounts \u2014 use one spelling."));
      card.appendChild(la);
    }

    // entries
    var entries = (st.entries || []).slice().reverse();
    if (!entries.length) card.appendChild(el("p", "empty", "No entries on this account yet."));
    entries.forEach(function (e) {
      var rec = el("div", "record" + (e.superseded || e.kind === "void" ? " void" : ""));
      var top = el("div", "top");
      top.appendChild(el("span", "name", kindLabel(e.kind)));
      if (e.superseded) top.appendChild(el("span", "badge bad", "voided"));
      if (e.kind === "void") top.appendChild(el("span", "badge warn", "correction"));
      top.appendChild(el("span", "meta", e.id));
      rec.appendChild(top);
      var dl = el("dl");
      dl.appendChild(kv("Event date", e.eventDate || "\u2014"));
      dl.appendChild(kv("Recorded", (e.recordedAt || "").slice(0, 10)));
      if (e.kind !== "void") dl.appendChild(kv("Amount", (e.kind === "charge" ? "+" : "\u2212") + fmtMoney(e.amount, cur), e.kind === "charge" ? "" : "neg"));
      if (e.invoiceSerial) dl.appendChild(kv("Invoice", e.invoiceSerial));
      if (e.supersedes) dl.appendChild(kv("Voids", e.supersedes));
      if (e.note) dl.appendChild(kv("Note", e.note));
      rec.appendChild(dl);
      if (e.kind !== "void" && !e.superseded) {
        var acts = el("div", "acts");
        var vd = el("button", "minibtn danger", "Void this entry");
        vd.type = "button";
        vd.addEventListener("click", function () { voidEntry(st.customer, e.id); });
        acts.appendChild(vd);
        rec.appendChild(acts);
      }
      card.appendChild(rec);
    });

    // record payment / adjustment
    card.appendChild(recordForm(st.customer));
    // reminder
    card.appendChild(reminderBox(st, cur));

    box.appendChild(card);
    card.scrollIntoView({ behavior: "smooth", block: "start" });
  }

  function kindLabel(k) {
    return { charge: "Invoice on credit", payment: "Payment received", adjustment: "Credit note / adjustment", void: "Correction" }[k] || k;
  }

  function recordForm(cust) {
    var wrap = el("div", "record");
    wrap.appendChild(el("div", "top", "")).appendChild(el("span", "name", "Record a payment or adjustment"));
    var row = el("div", "row2");
    var kindF = el("div", "field");
    kindF.appendChild(el("label", null, "What"));
    var kind = el("select");
    [["payment", "Payment received"], ["adjustment", "Credit note / adjustment"]].forEach(function (o) {
      var opt = el("option", null, o[1]); opt.value = o[0]; kind.appendChild(opt);
    });
    kindF.appendChild(kind);
    row.appendChild(kindF);
    var amtF = el("div", "field");
    amtF.appendChild(el("label", null, "Amount"));
    var amtWrap = el("div", "inp");
    var amt = el("input"); amt.type = "text"; amt.inputMode = "decimal"; amt.placeholder = "4000";
    amtWrap.appendChild(amt); amtF.appendChild(amtWrap);
    row.appendChild(amtF);
    wrap.appendChild(row);

    var row2 = el("div", "row2");
    var dateF = el("div", "field");
    dateF.appendChild(el("label", null, "Date it happened"));
    var dWrap = el("div", "inp");
    var date = el("input"); date.type = "date"; date.value = state.today;
    dWrap.appendChild(date); dateF.appendChild(dWrap);
    row2.appendChild(dateF);
    var noteF = el("div", "field");
    noteF.appendChild(el("label", null, "Note (optional)"));
    var nWrap = el("div", "inp");
    var note = el("input"); note.type = "text"; note.placeholder = "cash / UPI ref";
    nWrap.appendChild(note); noteF.appendChild(nWrap);
    row2.appendChild(noteF);
    wrap.appendChild(row2);

    var acts = el("div", "btnrow");
    var save = el("button", "btn primary", "Record it");
    save.type = "button";
    save.addEventListener("click", function () {
      api("POST", "/api/entry", {
        customerName: cust.name, customerPhone: cust.phone, customerTaxId: cust.taxId,
        kind: kind.value, amount: amt.value.trim(), eventDate: date.value, note: note.value.trim()
      }).then(function () {
        return load().then(function () { renderCreditList(); openStatement(cust.key); ok("Recorded."); });
      }).catch(fail);
    });
    acts.appendChild(save);
    wrap.appendChild(acts);
    return wrap;
  }

  function voidEntry(cust, id) {
    var why = window.prompt("Void entry " + id + "? Type the reason (it stays on the record):", "");
    if (why === null) return;
    if (!why.trim()) { fail(new Error("a correction needs a reason")); return; }
    api("POST", "/api/entry", {
      customerName: cust.name, kind: "void", amount: "", eventDate: state.today, supersedes: id, note: why.trim()
    }).then(function () {
      return load().then(function () { renderCreditList(); openStatement(cust.key); ok("Entry " + id + " voided."); });
    }).catch(fail);
  }

  function reminderBox(st, cur) {
    var cust = st.customer;
    var wrap = el("div", "remind");
    wrap.appendChild(el("div", "top", "")).appendChild(el("span", "name", "Payment reminder"));
    if (!cust.phone) {
      wrap.appendChild(el("p", "hint", "Add a phone number to this customer (on a bill) to prepare a reminder."));
      return wrap;
    }
    var defaultMsg = "Dear " + cust.name + ", your balance with us is " + fmtMoney(st.outstanding, cur) + ". Kindly arrange payment. Thank you.";
    var ta = el("textarea");
    ta.value = defaultMsg;
    wrap.appendChild(ta);
    var acts = el("div", "btnrow");

    var wa = el("a", "btn primary", "Open in WhatsApp");
    wa.target = "_blank"; wa.rel = "noopener";
    var sms = el("a", "btn ghost", "Open in SMS");

    function links() {
      var digits = (cust.phone || "").replace(/[^0-9]/g, "");
      wa.href = "https://wa.me/" + digits + "?text=" + encodeURIComponent(ta.value);
      sms.href = "sms:" + (cust.phone || "") + "?body=" + encodeURIComponent(ta.value);
    }
    links();
    ta.addEventListener("input", links);

    var prep = el("button", "btn ghost", "Log as prepared");
    prep.type = "button";
    prep.addEventListener("click", function () {
      api("POST", "/api/reminder", { key: cust.key, channel: "whatsapp", message: ta.value })
        .then(function () { return load().then(function () { openStatement(cust.key); ok("Logged as prepared. Tap a link above to send it on your phone, then mark it sent."); }); })
        .catch(fail);
    });

    acts.appendChild(wa); acts.appendChild(sms); acts.appendChild(prep);
    wrap.appendChild(acts);
    wrap.appendChild(el("p", "hint", "This tool never sends anything itself. Tap a link to open your own WhatsApp or SMS; it opens with the message ready, you send it. A reminder is shown as sent only after you mark it so."));

    // prepared reminders waiting to be marked sent
    (st.reminders || []).slice().reverse().forEach(function (r) {
      var line = el("div", "record");
      var top = el("div", "top");
      top.appendChild(el("span", "name", r.channel === "sms" ? "SMS reminder" : "WhatsApp reminder"));
      top.appendChild(el("span", "badge " + (r.status === "sent" ? "ok" : "warn"), r.status));
      top.appendChild(el("span", "meta", (r.recordedAt || "").slice(0, 10) + " \u00b7 " + fmtMoney(r.outstanding, cur) + " then"));
      line.appendChild(top);
      if (r.status !== "sent") {
        var a = el("div", "acts");
        var mk = el("button", "minibtn", "I sent this");
        mk.type = "button";
        mk.addEventListener("click", function () {
          api("POST", "/api/reminder/sent?id=" + encodeURIComponent(r.id)).then(function () {
            return load().then(function () { openStatement(cust.key); ok("Marked sent."); });
          }).catch(fail);
        });
        a.appendChild(mk);
        line.appendChild(a);
      }
      wrap.appendChild(line);
    });
    return wrap;
  }

  /* ---------- catalogue ---------- */

  function renderCatalogue() {
    var box = byId("cat-list"); clear(box);
    show(byId("cat-empty"), !state.items.length);
    state.items.forEach(function (it) {
      var rec = el("div", "record");
      var top = el("div", "top");
      top.appendChild(el("span", "name", it.name));
      top.appendChild(el("span", "meta", it.code));
      top.appendChild(el("span", "badge tool", it.mode === "weight" ? "by weight" : "by unit"));
      if (it.nominal && it.gramsPerMetre) top.appendChild(el("span", "badge warn", "nominal mass"));
      rec.appendChild(top);
      var dl = el("dl");
      if (it.hsn) dl.appendChild(kv("HSN", it.hsn));
      if (it.mode === "weight") {
        dl.appendChild(kv("Rate", it.rate ? fmtMoney(it.rate) + " / kg" : "not set"));
        if (it.gramsPerMetre) dl.appendChild(kv("Mass", kgFromG(it.gramsPerMetre) + " kg/m"));
      } else {
        dl.appendChild(kv("Rate", it.rate ? fmtMoney(it.rate) + " / " + (it.unit || "unit") : "not set"));
      }
      rec.appendChild(dl);
      var acts = el("div", "acts");
      var ed = el("button", "minibtn", "Edit");
      ed.type = "button";
      ed.addEventListener("click", function () { editItem(it); });
      var del = el("button", "minibtn danger", "Delete");
      del.type = "button";
      del.addEventListener("click", function () {
        api("DELETE", "/api/item?code=" + encodeURIComponent(it.code)).then(function () { return load(); }).then(function () { ok("Deleted " + it.code); }).catch(fail);
      });
      acts.appendChild(ed); acts.appendChild(del);
      rec.appendChild(acts);
      box.appendChild(rec);
    });
  }

  function applyItemModeUI() {
    var weight = byId("i-mode").value === "weight";
    show(byId("i-weight-row"), weight);
    show(byId("i-unit-field"), !weight);
    byId("i-rate-label").firstChild.textContent = weight ? "Rate per kg" : "Rate per unit";
  }

  function editItem(it) {
    byId("i-code").value = it.code;
    byId("i-mode").value = it.mode;
    byId("i-name").value = it.name;
    byId("i-hsn").value = it.hsn;
    byId("i-rate").value = it.rate ? plainMoney(it.rate) : "";
    byId("i-mass").value = it.gramsPerMetre ? kgFromG(it.gramsPerMetre) : "";
    byId("i-nominal").checked = !!it.nominal;
    byId("i-unit").value = it.unit;
    applyItemModeUI();
    byId("panel-catalogue").scrollIntoView({ behavior: "smooth", block: "start" });
  }

  function saveItem(ev) {
    ev.preventDefault();
    var body = {
      code: byId("i-code").value.trim(), name: byId("i-name").value.trim(), hsn: byId("i-hsn").value.trim(),
      mode: byId("i-mode").value, unit: byId("i-unit").value.trim(), massKgPerM: byId("i-mass").value.trim(),
      nominal: byId("i-nominal").checked, rate: byId("i-rate").value.trim(), note: byId("i-note").value.trim()
    };
    api("PUT", "/api/item", body).then(function () {
      byId("cat-form").reset(); applyItemModeUI();
      return load();
    }).then(function () { ok("Saved."); }).catch(fail);
  }

  /* ---------- tax rates ---------- */

  function renderRates() {
    var box = byId("rate-list"); clear(box);
    (state.taxRates || []).forEach(function (r) {
      var rec = el("div", "record");
      var top = el("div", "top");
      top.appendChild(el("span", "name", r.label));
      top.appendChild(el("span", "badge " + (r.verified ? "ok" : "warn"), r.verified ? "verified" : "unverified"));
      rec.appendChild(top);
      var dl = el("dl");
      dl.appendChild(kv("HSN", r.hsn || "(general)"));
      dl.appendChild(kv("Rate", (r.bps / 100) + "%"));
      dl.appendChild(kv("From", r.effectiveFrom || "\u2014"));
      if (r.notification) dl.appendChild(kv("Basis", r.notification));
      rec.appendChild(dl);
      var acts = el("div", "acts");
      if (!r.verified) {
        var conf = el("button", "minibtn", "Confirm this rate");
        conf.type = "button";
        conf.addEventListener("click", function () {
          putRate({ hsn: r.hsn, percent: String(r.bps / 100), label: r.label, notification: r.notification, effectiveFrom: r.effectiveFrom, verified: true });
        });
        acts.appendChild(conf);
      }
      var ed = el("button", "minibtn", "Edit");
      ed.type = "button";
      ed.addEventListener("click", function () { editRate(r); });
      acts.appendChild(ed);
      var del = el("button", "minibtn danger", "Delete");
      del.type = "button";
      del.addEventListener("click", function () {
        api("DELETE", "/api/taxrate?hsn=" + encodeURIComponent(r.hsn) + "&eff=" + encodeURIComponent(r.effectiveFrom)).then(function (s) { state = s; applyMarketUI(); renderRates(); fillItemSelect(); ok("Deleted."); }).catch(fail);
      });
      acts.appendChild(del);
      rec.appendChild(acts);
      box.appendChild(rec);
    });
  }

  function editRate(r) {
    byId("r-hsn").value = r.hsn;
    byId("r-pct").value = r.bps / 100;
    byId("r-label").value = r.label;
    byId("r-notif").value = r.notification;
    byId("r-eff").value = r.effectiveFrom;
    byId("r-verified").checked = r.verified;
  }

  function putRate(body) {
    api("PUT", "/api/taxrate", body).then(function (s) { state = s; applyMarketUI(); renderRates(); renderSaleLines(); ok("Saved."); }).catch(fail);
  }

  function saveRate(ev) {
    ev.preventDefault();
    putRate({
      hsn: byId("r-hsn").value.trim(), percent: byId("r-pct").value.trim(), label: byId("r-label").value.trim(),
      notification: byId("r-notif").value.trim(), effectiveFrom: byId("r-eff").value, verified: byId("r-verified").checked
    });
    byId("rate-form").reset();
  }

  /* ---------- settings ---------- */

  function fillSettingsForm() {
    var b = state.business;
    byId("b-name").value = b.name || "";
    byId("b-market").value = b.jurisdiction || "IN";
    byId("b-gstin").value = b.gstin || "";
    byId("b-tin").value = b.tin || "";
    byId("b-state").value = b.stateCode || "";
    byId("b-addr").value = b.address || "";
    byId("b-prefix").value = b.serialPrefix || "INV-";
    toggleMarketFields();
  }
  function toggleMarketFields() {
    var ph = byId("b-market").value === "PH";
    show(byId("b-gstin-field"), !ph);
    show(byId("b-state-field"), !ph);
    show(byId("b-tin-field"), ph);
  }

  function saveSettings() {
    api("PUT", "/api/settings", {
      name: byId("b-name").value.trim(), jurisdiction: byId("b-market").value,
      gstin: byId("b-gstin").value.trim(), tin: byId("b-tin").value.trim(),
      stateCode: byId("b-state").value.trim(), address: byId("b-addr").value.trim(),
      serialPrefix: byId("b-prefix").value.trim()
    }).then(function (s) { state = s; applyMarketUI(); fillSettingsForm(); fillItemSelect(); ok("Saved."); }).catch(fail);
  }

  function runVerify() {
    api("GET", "/api/verify").then(function (v) {
      var box = byId("verify-out"); clear(box);
      var d = el("div", "draftbar");
      if (v.ok) { d.textContent = "The ledger verifies: all " + v.entries + " entries are intact."; d.className = "totals"; }
      else d.textContent = "The ledger is BROKEN at entry " + v.brokenAt + ": " + v.reason;
      box.appendChild(d);
    }).catch(fail);
  }

  /* ---------- wire it up ---------- */

  byId("l-item").addEventListener("change", onItemPicked);
  byId("l-mode").addEventListener("change", applyLineModeUI);
  byId("l-weighed").addEventListener("change", toggleWeighed);
  ["l-pieces", "l-length"].forEach(function (id) { byId(id).addEventListener("input", updateWeightPreview); });
  byId("l-add").addEventListener("click", addLine);
  byId("s-issue").addEventListener("click", issue);
  byId("s-clear").addEventListener("click", clearSale);
  byId("cat-tmt").addEventListener("click", function () { api("POST", "/api/preset/tmt").then(function () { return load(); }).then(function () { ok("Standard TMT sizes added \u2014 set today's rate per kg on each."); }).catch(fail); });
  byId("i-mode").addEventListener("change", applyItemModeUI);
  byId("cat-form").addEventListener("submit", saveItem);
  byId("cat-form").addEventListener("reset", function () { setTimeout(applyItemModeUI, 0); });
  byId("rate-form").addEventListener("submit", saveRate);
  byId("b-market").addEventListener("change", toggleMarketFields);
  byId("b-save").addEventListener("click", saveSettings);
  byId("verify-run").addEventListener("click", runVerify);

  applyLineModeUI();
  applyItemModeUI();
  load().catch(fail);
})();
