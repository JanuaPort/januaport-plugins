"use strict";
// Die Seite baut nur das Bild, das das Programm schickt. Alle Texte kommen von dort; Namen aus der Anlage werden
// ausschließlich als Text eingesetzt. Kein Element holt sich von selbst den Fokus auf etwas, das startet (F3).
// Solange der Stand gleich bleibt, werden die gezeigten Elemente angeglichen statt ersetzt: Klick, Tastendruck,
// Fokus und Bildlauf überstehen so die sekündliche Aktualisierung. Deshalb hören nur die Dokumentknoten zu.
(function () {
  var seite = document.getElementById("seite");
  var frage = document.getElementById("frage");
  var ansage = document.getElementById("ansage");
  var logo = document.getElementById("logo");
  var ansicht = null;
  var eingabe = { gesendet: "", wert: null };
  var angesagt = ""; // Nummer der Rückfrage, die schon angesagt wurde
  var offen = { roboter: false, kopiert: "" };

  function schicke(befehl, weiter) {
    var m = { befehl: befehl };
    for (var k in weiter || {}) { m[k] = weiter[k]; }
    window.chrome.webview.postMessage(JSON.stringify(m));
  }

  function el(tag, klasse, text) {
    var e = document.createElement(tag);
    if (klasse) { e.className = klasse; }
    if (text) { e.textContent = text; }
    return e;
  }

  function dazu(eltern, tag, klasse, text) {
    return eltern.appendChild(el(tag, klasse, text));
  }

  function klartext(eltern, tag, klasse, text) {
    if (text) { dazu(eltern, tag, klasse, text); }
  }

  // Ein Ziel für den Fokus, wenn das Bild wechselt: Das Vorleseprogramm liest es, ausgelöst wird dort nichts.
  function ziel(e) {
    if (e) { e.tabIndex = -1; e.dataset.ziel = ""; }
    return e;
  }

  function kopftext(eltern, titel, text) {
    var t = titel ? ziel(dazu(eltern, "h1", "", titel)) : null;
    if (text) {
      var p = dazu(eltern, "p", "", text);
      if (!t) { ziel(p); }
    }
  }

  function knopf(k, klasse) {
    var b = el("button", klasse || (k.haupt ? "haupt" : ""), k.text);
    b.type = "button";
    b.disabled = !!k.aus;
    b.dataset.schluessel = k.befehl + ":" + (k.name || "");
    b.dataset.befehl = k.befehl;
    if (k.name) { b.dataset.name = k.name; }
    return b;
  }

  function reihe(eltern, knoepfe, klasse) {
    if (!knoepfe.length) { return; }
    var r = dazu(eltern, "div", "knoepfe");
    knoepfe.forEach(function (k) { r.appendChild(knopf(k, klasse)); });
  }

  function itText(eltern, it) {
    if (!it) { return; }
    var k = dazu(eltern, "div", "kasten");
    dazu(k, "span", "klein", it.titel);
    dazu(k, "p", "", it.text);
    var b = dazu(dazu(k, "div"), "button", "link leise", offen.kopiert === it.text ? it.kopiert : it.knopf);
    b.type = "button";
    b.dataset.schluessel = "kopieren:";
  }

  function adresse(eltern, a) {
    var w = dazu(eltern, "div");
    var feld = null;
    if (a.bild !== "erststart") {
      var z = dazu(w, "div", "anlage");
      dazu(z, "span", "klein", a.adresse_titel);
      dazu(z, "strong", "", a.adresse);
      return z;
    }
    if (a.adresse_fest) {
      dazu(w, "span", "klein", a.adresse_titel);
      dazu(w, "p", "", a.adresse);
    } else {
      var label = dazu(w, "label", "", a.adresse_titel);
      label.htmlFor = "adresse";
      feld = dazu(w, "input");
      feld.id = "adresse";
      feld.type = "text";
      feld.maxLength = 253;
      feld.spellcheck = false;
      feld.autocomplete = "off";
      feld.placeholder = a.adresse_beispiel || "";
      feld.value = eingabe.wert !== null && eingabe.gesendet === (a.adresse || "") ? eingabe.wert : a.adresse || "";
      eingabe.gesendet = a.adresse || "";
      if (a.adresse_fehler) { feld.setAttribute("aria-invalid", "true"); }
    }
    if (a.adresse_hinweis) {
      dazu(w, "div", a.adresse_fehler ? "fehler" : "klein", a.adresse_hinweis).id = "adresse-hinweis";
      if (feld) { feld.setAttribute("aria-describedby", "adresse-hinweis"); }
    }
    return w;
  }

  function mitte(wurzel, a) {
    var m = dazu(wurzel, "div", "mitte");
    if (a.bild !== "laden") { m.appendChild(logo.content.cloneNode(true)); }
    kopftext(m, a.titel, a.text);
    klartext(m, "div", "zahl", a.zahl);
    klartext(m, "div", "hinweis", a.hinweis);
    var andern = null;
    var knoepfe = (a.knoepfe || []).filter(function (k) {
      if (a.adresse_titel && a.bild === "meldung" && k.befehl === "adresse_aendern") { andern = k; return false; }
      return true;
    });
    if (a.adresse_titel) {
      var z = adresse(m, a);
      if (andern) { z.appendChild(knopf(andern, "link")); }
    }
    itText(m, a.it_text);
    reihe(m, knoepfe);
    klartext(m, "p", "klein", a.fusszeile);
    if (a.roboter_link) {
      var f = dazu(m, "div", "fuss");
      var r = dazu(f, "button", "link leise", a.roboter_link);
      r.type = "button";
      r.dataset.schluessel = "roboter:";
      var hinweis = dazu(f, "p", "klein", a.roboter_text);
      hinweis.hidden = !offen.roboter;
    }
  }

  // Häkchen und Regler zeigen den Stand des Programms: Ein Klick meldet nur, die Stellung ändert die nächste Ansicht.
  function schalter(eltern, art, an, gesperrt) {
    var i = dazu(eltern, "input");
    i.type = art;
    i.defaultChecked = an;
    i.checked = an;
    i.disabled = gesperrt;
    return i;
  }

  function haken(eltern, p, zeile) {
    var l = dazu(eltern, "label", "auto");
    l.dataset.schluessel = "plan:" + p.name;
    var i = schalter(l, "checkbox", !!p.an, !!p.schalter.aus);
    i.dataset.befehl = p.schalter.befehl;
    i.dataset.name = p.schalter.name;
    // Alle Häkchen heißen gleich; vorgelesen wird die Zeile mit, wie bei den Knöpfen.
    i.setAttribute("aria-label", zeile + ": " + p.text + (p.info ? " " + p.info : ""));
    var t = dazu(l, "span", "", p.text + " ");
    klartext(t, "span", "grau", p.info);
  }

  // Die Fragen zu geänderten Zeitplänen stehen über den Listen.
  function geaendert(eltern, zeilen) {
    (zeilen || []).forEach(function (z) {
      (z.plaene || []).forEach(function (p) {
        if (!p.banner) { return; }
        var s = dazu(eltern, "section", "banner");
        s.dataset.schluessel = "banner:" + p.name;
        dazu(s, "h2", "", p.banner.titel);
        dazu(s, "p", "", p.banner.text);
        var r = dazu(s, "div", "knoepfe");
        r.appendChild(knopf(p.banner.ja, "haupt"));
        r.appendChild(knopf(p.banner.nein));
      });
    });
  }

  // Die Rückfrage zu Fernstart oder Termin, auch hier (Tastaturweg). Sie nimmt keinen Fokus: Kein data-ziel.
  function rueckfrage(eltern, r) {
    if (!r) { return; }
    var s = dazu(eltern, "section", "banner rueckfrage");
    s.dataset.schluessel = "rueckfrage:" + r.nummer;
    dazu(s, "h2", "", r.titel);
    dazu(s, "p", "", r.text);
    var reihe = dazu(s, "div", "knoepfe");
    [r.ja, r.nein].forEach(function (k) {
      var b = reihe.appendChild(knopf(k));
      b.setAttribute("aria-label", r.skript + ": " + k.text);
    });
  }

  function fusszeile(wurzel, f) {
    if (!f) { return; }
    var u = dazu(wurzel, "footer", f.warn ? "fernwarn" : "");
    var t = dazu(u, "span");
    var i = f.text.indexOf(": ");
    dazu(t, "span", "", f.text.slice(0, i + 2));
    dazu(t, "strong", "", f.text.slice(i + 2));
    var b = u.appendChild(knopf(f.knopf, "link"));
    b.setAttribute("aria-label", "Fernstart ändern");
    // Der Ansagebereich steht immer da, sonst sagt ein Vorleseprogramm die erste Meldung nicht an.
    var m = dazu(u, "span", "meldung", f.meldung);
    m.setAttribute("aria-live", "polite");
  }

  function einwilligung(wurzel, a) {
    var m = dazu(wurzel, "div", "mitte breit");
    ziel(dazu(m, "h1", "", a.titel));
    var l = dazu(m, "dl", "kasten");
    (a.merkmale || []).forEach(function (x) {
      dazu(l, "dt", "", x.titel);
      dazu(l, "dd", "", x.wert);
    });
    dazu(m, "p", "", a.text);
    klartext(m, "p", "klein", a.fusszeile);
    klartext(m, "div", "hinweis", a.hinweis);
    reihe(m, a.knoepfe || []);
  }

  function fernstart(wurzel, a) {
    var m = dazu(wurzel, "div", "mitte breit");
    ziel(dazu(m, "h1", "", a.titel));
    dazu(m, "p", "", a.text);
    var feld = dazu(m, "fieldset");
    dazu(feld, "legend", "nur-vorlesen", "Fernstart auf diesem PC");
    (a.wahl || []).forEach(function (w) {
      var l = dazu(feld, "label", "wahl" + (w.an ? " an" : "") + (w.knopf.aus ? " zu" : ""));
      l.dataset.schluessel = "wahl:" + w.knopf.name;
      var i = schalter(l, "radio", !!w.an, !!w.knopf.aus);
      i.name = w.knopf.befehl;
      i.value = w.knopf.name;
      var t = dazu(l, "span");
      dazu(t, "strong", "", w.knopf.text);
      dazu(t, "span", "klein", w.info);
    });
    klartext(m, "p", "klein", a.fusszeile);
    reihe(m, a.knoepfe || []);
  }

  // Eingaben leben nur in den Feldern dieser Seite: Wechselt das Bild, sind sie weg. Das sekündliche Angleichen fasst
  // ihren Wert nicht an (data-feld).
  function eingabeFeld(eltern, f, nummer) {
    var w = dazu(eltern, "div", "feld");
    w.dataset.schluessel = "feld:" + f.art + ":" + f.name;
    var id = "feld-" + nummer;
    var label = dazu(w, "label", "", f.titel);
    label.htmlFor = id;
    var e = dazu(w, f.art === "auswahl" ? "select" : "input");
    e.id = id;
    e.dataset.feld = f.name;
    if (f.art === "auswahl") {
      (f.optionen || []).forEach(function (o) {
        var x = dazu(e, "option", "", o.text);
        x.value = o.wert;
        // Ändert sich eine Auswahl unter der offenen Ansicht, gilt sie nicht still für einen anderen Wert.
        x.dataset.schluessel = "option:" + o.wert + ":" + o.text;
      });
    } else {
      e.type = "text";
      e.autocomplete = "off";
      e.spellcheck = false;
      if (f.art === "zahl") { e.inputMode = "decimal"; }
    }
    e.value = f.wert || "";
    if (f.pflicht) { e.setAttribute("aria-required", "true"); }
    var beschreibt = [];
    if (f.hilfe) {
      dazu(w, "span", "klein", f.hilfe).id = id + "-hilfe";
      beschreibt.push(id + "-hilfe");
    }
    if (f.fehler) {
      dazu(w, "span", "fehler", f.fehler).id = id + "-fehler";
      beschreibt.push(id + "-fehler");
      e.setAttribute("aria-invalid", "true");
    }
    if (beschreibt.length) { e.setAttribute("aria-describedby", beschreibt.join(" ")); }
  }

  function eingabeBild(wurzel, a) {
    var m = dazu(wurzel, "div", "mitte breit");
    ziel(dazu(m, "h1", "", a.titel));
    klartext(m, "span", "klein", a.technisch);
    klartext(m, "p", "", a.text);
    (a.felder || []).forEach(function (f, i) { eingabeFeld(m, f, i); });
    klartext(m, "div", "hinweis", a.hinweis);
    reihe(m, a.knoepfe || []);
  }

  function werte() {
    var w = Object.create(null);
    seite.querySelectorAll("[data-feld]").forEach(function (e) { w[e.dataset.feld] = e.value; });
    return JSON.stringify(w);
  }

  // Der Anzeigename kommt aus der Anlage; Befehle und Schlüssel hängen weiter am technischen Namen.
  function anzeige(z) { return z.anzeige || z.name; }

  function liste(eltern, titel, text, zeilen) {
    if (!zeilen) { return; }
    var s = dazu(eltern, "section");
    s.dataset.schluessel = "liste:" + titel;
    dazu(s, "h2", "", titel);
    klartext(s, "p", "klein", text);
    var ul = dazu(s, "ul");
    zeilen.forEach(function (z) {
      var li = dazu(ul, "li");
      li.dataset.schluessel = "zeile:" + z.name;
      var was = dazu(li, "div", "was");
      var kopf = dazu(was, "div", "kopf");
      dazu(kopf, "span", "", anzeige(z));
      var technisch = z.anzeige ? z.name : "";
      if (technisch && z.info && !z.warnung && !z.ohne_knopf) {
        dazu(kopf, "span", "klein", technisch + " · " + z.info);
      } else {
        klartext(kopf, "span", "klein", technisch);
        klartext(kopf, "span", z.warnung ? "klein warn" : "klein", z.info);
      }
      klartext(kopf, "span", "klein", z.beschreibung);
      (z.plaene || []).forEach(function (p) { if (p.schalter) { haken(was, p, anzeige(z)); } });
      klartext(was, "span", "klein notiz", z.notiz);
      if (z.ohne_knopf) { return; }
      var b = li.appendChild(knopf(z.knopf));
      // Alle Zeilenknöpfe heißen gleich; vorgelesen wird die Zeile mit.
      b.setAttribute("aria-label", anzeige(z) + ": " + z.knopf.text);
    });
  }

  function startseite(wurzel, a) {
    var kopf = dazu(wurzel, "header");
    var wer = dazu(kopf, "div", "wer");
    ziel(dazu(wer, "strong", "", a.person));
    dazu(wer, "span", "klein", a.seit);
    var oben = ["person_wechseln", "abmelden"];
    (a.knoepfe || []).forEach(function (k) {
      if (oben.indexOf(k.befehl) >= 0) { kopf.appendChild(knopf(k, "link")); }
    });
    var i = dazu(wurzel, "div", "inhalt");
    rueckfrage(i, a.rueckfrage);
    if (a.hinweis) {
      var h = dazu(i, "div", a.hinweis_ruhig ? "klein" : "hinweis");
      dazu(h, "span", "", a.hinweis);
      if (a.hinweis_knopf) { h.appendChild(knopf(a.hinweis_knopf, "link")); }
    }
    geaendert(i, a.skripte);
    liste(i, a.apps_titel, "", a.apps);
    liste(i, a.skripte_titel, a.skripte_text, a.skripte);
    var unten = (a.knoepfe || []).filter(function (k) { return oben.indexOf(k.befehl) < 0; });
    if (a.titel) {
      var m = dazu(wurzel, "div", "mitte");
      dazu(m, "h1", "", a.titel);
      klartext(m, "p", "", a.text);
      itText(m, a.it_text);
      reihe(m, unten);
    }
    fusszeile(wurzel, a.fern);
  }

  // Ein Element bleibt nur, wenn es dasselbe bedeutet. Bei Knöpfen gehören Befehl, Name, Beschriftung und Sperre
  // dazu: Wird unter dem gedrückten Knopf aus „Abbrechen“ ein „Starten“, löst das Loslassen nichts aus.
  function merkmal(n) {
    if (n.nodeType !== 1) { return "#" + n.nodeType; }
    var m = n.nodeName + "|" + (n.dataset.schluessel || n.getAttribute("class") || "");
    return n.nodeName === "BUTTON" ? m + "|" + n.disabled + "|" + n.textContent : m;
  }

  function angleichen(alt, neu) {
    if (alt.nodeType !== 1) {
      if (alt.nodeValue !== neu.nodeValue) { alt.nodeValue = neu.nodeValue; }
      return;
    }
    Array.from(alt.attributes).forEach(function (a) { if (!neu.hasAttribute(a.name)) { alt.removeAttribute(a.name); } });
    Array.from(neu.attributes).forEach(function (a) {
      if (alt.getAttribute(a.name) !== a.value) { alt.setAttribute(a.name, a.value); }
    });
    if (alt.nodeName === "INPUT") {
      if (alt.dataset.feld !== undefined) { return; }
      if (alt.value !== neu.value) { alt.value = neu.value; }
      // Nach einem Klick folgt die Stellung nicht mehr dem Attribut.
      alt.checked = neu.checked;
      return;
    }
    kinder(alt, neu);
  }

  function kinder(alt, neu) {
    var frei = Array.from(alt.childNodes);
    var paare = Array.from(neu.childNodes).map(function (n) {
      var i = frei.findIndex(function (a) { return merkmal(a) === merkmal(n); });
      return { neu: n, alt: i < 0 ? null : frei.splice(i, 1)[0] };
    });
    // Erst wegräumen, dann einfügen: So wandert kein bleibendes Element ohne Not.
    frei.forEach(function (a) { alt.removeChild(a); });
    paare.forEach(function (p, i) {
      if (p.alt) { angleichen(p.alt, p.neu); }
      var knoten = p.alt || p.neu;
      if (alt.childNodes[i] !== knoten) { alt.insertBefore(knoten, alt.childNodes[i] || null); }
    });
  }

  function dialog(f) {
    var neu = el("div");
    if (f) {
      var h = dazu(neu, "div", "dunkel");
      h.dataset.schluessel = "frage:" + f.titel;
      var d = dazu(h, "div", "dialog");
      d.setAttribute("role", "alertdialog");
      d.setAttribute("aria-modal", "true");
      d.setAttribute("aria-labelledby", "frage-titel");
      d.setAttribute("aria-describedby", "frage-text");
      dazu(d, "h2", "", f.titel).id = "frage-titel";
      dazu(d, "p", "", f.text).id = "frage-text";
      var r = dazu(d, "div", "knoepfe");
      r.appendChild(knopf(f.nein));
      r.appendChild(knopf(f.ja));
    }
    var vorher = frage.firstChild;
    kinder(frage, neu);
    seite.inert = !!f;
    // Die sichere Antwort ist vorgewählt, und nur, wenn die Rückfrage eben erst erschienen ist.
    if (f && frage.firstChild !== vorher) { frage.querySelector('[data-befehl="nein"]').focus(); }
  }

  // Das Ergebnis eines Laufs wird genau einmal angesagt, der Sekundenzähler nie; ebenso, dass sich ein Zeitplan unter
  // der offenen Einwilligung geändert hat.
  function sage(alt, a) {
    if ((a.bild === "einwilligung" || a.bild === "eingabe") && a.hinweis && a.hinweis !== alt.hinweis) { ansage.textContent = a.hinweis; }
    var vorher = Object.create(null);
    (alt.skripte || []).forEach(function (z) { vorher[z.name] = z; });
    (a.skripte || []).forEach(function (z) {
      var v = vorher[z.name];
      if (!v) { return; }
      if (z.ergebnis && (!v.ergebnis || v.info !== z.info)) { ansage.textContent = anzeige(z) + ": " + z.info; }
      if (z.knopf.befehl === "lauf_abbrechen" && v.knopf.befehl !== "lauf_abbrechen") { ansage.textContent = ""; }
    });
  }

  // Der Fokus geht nur beim Wechsel des Standes auf die Überschrift, den Namen oder das Feld, nie auf einen Knopf und
  // nie bei der Aktualisierung; zurück ins Feld auch, wenn dort eben ein Fehler erschienen ist. Er bleibt in der Seite.
  function lenke(alt, a, gleich) {
    var feld = document.getElementById("adresse");
    var fehlt = a.fehlerfeld && (!gleich || alt.fehlerfeld !== a.fehlerfeld) &&
      Array.from(seite.querySelectorAll("[data-feld]")).find(function (e) { return e.dataset.feld === a.fehlerfeld; });
    if (feld && a.adresse_fehler && (!gleich || !alt.adresse_fehler || alt.adresse_hinweis !== a.adresse_hinweis)) {
      feld.focus();
    } else if (fehlt) {
      fehlt.focus();
    } else if (!gleich) {
      var t = seite.querySelector("[data-ziel]");
      if (t) { t.focus(); }
    }
  }

  // Eine neue Rückfrage wird genau einmal angesagt, samt Eingabe und Frist.
  function sageFrage(r) {
    if (r && r.nummer !== angesagt) {
      angesagt = r.nummer;
      ansage.textContent = r.titel + " " + r.text;
    }
  }

  function zeichne(a) {
    var aktiv = document.activeElement;
    var imKasten = !!aktiv.closest(".rueckfrage");
    var alt = ansicht;
    var gleich = !!alt && alt.stand === a.stand;
    ansicht = a;
    if (!gleich) {
      offen.roboter = false;
      if (a.bild !== "erststart") { eingabe.wert = null; }
    }
    var neu = el("main");
    var bauen = { startseite: startseite, einwilligung: einwilligung, fernstart: fernstart, eingabe: eingabeBild }[a.bild] || mitte;
    bauen(neu, a);
    if (gleich) { kinder(seite, neu); } else { seite.replaceChildren.apply(seite, Array.from(neu.childNodes)); }
    lenke(alt, a, gleich);
    if (gleich) { sage(alt, a); }
    sageFrage(a.rueckfrage);
    dialog(a.frage);
    // Endet die Frage mit dem Fokus darin, geht er auf die Überschrift, nie auf den nächsten Knopf.
    if (imKasten && !aktiv.isConnected) {
      var t = seite.querySelector("[data-ziel]");
      if (t) { t.focus(); }
    }
    // Nur genau dasselbe Element bekommt den Fokus zurück, falls es umgehängt wurde; was neu ist, nie.
    if (aktiv !== document.body && aktiv.isConnected && document.activeElement === document.body) {
      aktiv.focus({ preventScroll: true });
    }
  }

  function entschaerfe() {
    var aktiv = document.activeElement;
    if (aktiv && aktiv !== document.body) { aktiv.blur(); }
  }

  document.addEventListener("click", function (e) {
    var b = e.target.closest("button");
    if (!b || b.disabled) { return; }
    var befehl = b.dataset.befehl;
    if (befehl === "anmelden") {
      var feld = document.getElementById("adresse");
      schicke(befehl, feld ? { adresse: feld.value } : null);
    } else if (befehl === "eingabe_starten") {
      schicke(befehl, { name: b.dataset.name, werte: werte() });
    } else if (befehl) {
      schicke(befehl, b.dataset.name ? { name: b.dataset.name } : null);
    } else if (b.dataset.schluessel === "kopieren:") {
      var it = ansicht.it_text;
      navigator.clipboard.writeText(it.text).then(function () {
        offen.kopiert = it.text;
        b.textContent = it.kopiert;
      }, function () {});
    } else if (b.dataset.schluessel === "roboter:") {
      offen.roboter = !offen.roboter;
      b.nextElementSibling.hidden = !offen.roboter;
    }
  });
  document.addEventListener("change", function (e) {
    var t = e.target;
    if (t.type !== "checkbox" && t.type !== "radio") { return; }
    var befehl = t.type === "radio" ? t.name : t.dataset.befehl;
    var name = t.type === "radio" ? t.value : t.dataset.name;
    document.querySelectorAll('input[type="' + t.type + '"]').forEach(function (i) { i.checked = i.defaultChecked; });
    schicke(befehl, { name: name });
  });
  document.addEventListener("input", function (e) {
    if (e.target.id === "adresse") { eingabe.wert = e.target.value; }
  });
  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && ansicht && ansicht.frage) { schicke("nein"); }
    // In einem Eingabefeld startet Enter nichts; gestartet wird nur über den Knopf.
    if (e.key === "Enter" && e.target.tagName === "INPUT" && e.target.dataset.feld !== undefined) { e.preventDefault(); }
    if (e.key === "Enter" && e.target.id === "adresse") {
      e.preventDefault();
      schicke("anmelden", { adresse: e.target.value });
    }
  });
  window.chrome.webview.addEventListener("message", function (e) {
    var m = JSON.parse(e.data);
    if (m.typ === "ansicht") { zeichne(m); } else if (m.typ === "vorn") { entschaerfe(); }
  });
  schicke("bereit");
})();
