"""Mutationen für Fensteraufbau und jnpt.element (JanuaPort/januaport#1919 D1): je Filter-, Such- und
Aufbewahrungsregel mindestens ein Mutant.

Jeder Mutant muss kompilieren und dann an seinem benannten Test scheitern (rot). Läuft lokal mit Go und Python, ohne
Docker und ohne Windows; der Windows-Leser (platform/uia_windows.go) ist hier nicht mutiert, ihn belegen nur die
nativen Proben der Windows-CI. Alle geänderten Bytes werden in finally exakt wiederhergestellt. Es werden keine
Berichtsdateien geschrieben.

  python3 probe/oberflaeche_mutations.py [label ...]
"""
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
PURE = "internal/oberflaeche/"
AUFBAU = PURE + "aufbau.go"
REGELN = PURE + "regeln.go"
KENNUNG = PURE + "kennung.go"
SUCHE = PURE + "suche.go"
TYPEN = PURE + "typen.go"
TABELLE = PURE + "tabelle.go"
ELEMENT = "internal/client/element.go"
ENGINE = "internal/client/engine.go"
SCHALTER = "internal/client/oberflaeche_schalter.go"
HTTP = "internal/client/http.go"
STATE = "internal/client/state.go"
P, C = "internal/oberflaeche", "internal/client"


def edit(file, old, new, count=1):
    return file, old, new, count


def case(label, package, tests, *edits):
    return label, package, tests, list(edits)


# (label, Paket, Testnamen (Alternative mit |), Änderungen)
CASES = [
    # Filter (SEC L2).
    case("filter-jede-art-traegt-namen", P, "TestAufbauGelieheneNamen|TestGoldenFilter",
         edit(AUFBAU, "!mitBeschriftung(a) || !beschriftungForm(s)", "!beschriftungForm(s)")),
    case("filter-ohne-form", P, "TestAufbauBeschriftungen", edit(AUFBAU, "!beschriftungForm(s) || ", "")),
    case("filter-ohne-ziffernregel", P, "TestAufbauBeschriftungen", edit(AUFBAU, "ziffernfolge(s, 3) || ", "")),
    case("filter-ziffern-erst-ab-vier", P, "TestAufbauBeschriftungen", edit(AUFBAU, "ziffernfolge(s, 3)", "ziffernfolge(s, 4)")),
    case("filter-ohne-adressregel", P, "TestAufbauBeschriftungen", edit(AUFBAU, "adresse(s) || ", "")),
    case("filter-ohne-tarnzeichen", P, "TestAufbauBeschriftungen",
         edit(AUFBAU, "adressen.MatchString(getarnt.Replace(s))", "adressen.MatchString(s)")),
    case("filter-unvollstaendig-egal", P, "TestAufbauAbgleichUnvollstaendig", edit(AUFBAU, "f.unvollstaendig || ", "")),
    case("filter-ohne-abgleich", P, "TestAufbauBeschriftungen", edit(AUFBAU, " || f.trifft(s):", ":")),
    case("filter-woerter-ab-zwei", P, "TestAufbauBeschriftungen", edit(AUFBAU, ">= 3 {", ">= 2 {")),
    case("filter-gross-klein-zaehlt", P, "TestAufbauBeschriftungen",
         edit(AUFBAU, "strings.ToLower(strings.ToUpper(w))", "w")),
    case("filter-ohne-tabellenausnahme", P, "TestAufbauBeschriftungen",
         edit(AUFBAU, "case suchbar(a) && bekannt[s]:", "case false && bekannt[s]:")),
    case("filter-feldname-aus-jeder-art", P, "TestAufbauEingabefeldName|TestGoldenFilter",
         edit(AUFBAU, "bekannt = f.feldnamen", "bekannt = f.texte")),
    case("filter-hinweisfenster-alles", P, "TestAufbauHinweisfenster",
         edit(AUFBAU, "stumm := l.Hinweisfenster && e.Art != ArtKnopf", "stumm := false")),
    case("filter-hinweisfenster-kennung", P, "TestAufbauHinweisfenster", edit(AUFBAU, "if !stumm {", "if true {")),
    case("abgleich-ohne-fenstertitel", P, "TestAufbauAbgleichQuellenImBaum",
         edit(TYPEN, "return inDaten || k.Typ == TypFenster || ", "return inDaten || ")),
    case("abgleich-ohne-wurzel", P, "TestAufbauTitelBeiJedemWurzeltyp",
         edit(AUFBAU, "if i == 0 || NameZaehltZumAbgleich", "if NameZaehltZumAbgleich")),
    case("aufbau-trotz-art-im-dokument", P, "TestAufbauGesuchteArtImDokument",
         edit(AUFBAU, " && !(ok && imDokument(l, e.Art))", " && (ok || !ok || e.Art == \"\")")),
    case("dokument-jede-art-leert", P, "TestAufbauGesuchteArtImDokument",
         edit(AUFBAU, " && art(k.Typ) == a {", ' && (a == a || k.Typ == 0) {')),
    case("dokument-rahmen-zaehlt", P, "TestAufbauGesuchteArtImDokument",
         edit(AUFBAU, "wo[i].inDok && !wo[i].rahmen && art", "wo[i].inDok && art")),
    case("abgleich-ohne-daten", P, "TestAufbauAbgleichQuellenImBaum",
         edit(TYPEN, "return inDaten || ", "return ")),
    case("abgleich-ohne-zahlen-der-eingabe", P, "TestEingabeTexte", edit(AUFBAU, "out = append(out, x.String())", "_ = x")),
    case("ausgabe-mit-datenzeilen", P, "TestAufbauWasFehlt",
         edit(AUFBAU, "wo[i].rahmen || wo[i].inDaten || wo[i].inDok", "wo[i].rahmen || wo[i].inDok")),
    case("ausgabe-mit-webinhalt", P, "TestAufbauWasFehlt",
         edit(AUFBAU, "wo[i].inDaten || wo[i].inDok", "wo[i].inDaten")),
    case("ausgabe-mit-rahmen", P, "TestAufbauWasFehlt",
         edit(AUFBAU, "i == 0 || wo[i].rahmen || wo[i].inDaten || wo[i].inDok", "i == 0 || wo[i].inDaten || wo[i].inDok")),
    case("ausgabe-mit-freiem-text", P, "TestAufbauWasFehlt", edit(AUFBAU, "|| k.Typ == TypText ", "")),
    case("ausgabe-ueber-300", P, "TestAufbauGrenzen", edit(AUFBAU, "len(e) <= MaxElemente", "len(e) >= 0")),
    case("ausgabe-ueber-32k", P, "TestAufbauGrenzen", edit(AUFBAU, "len(raw) > MaxAufbauBytes", "len(raw) < 0")),
    case("ausgabe-gekuerzter-baum", P, "TestAufbauGrenzen", edit(AUFBAU, "l.BaumVollstaendig && !(ok", "!(ok")),
    case("name-vom-text-davor", P, "TestAufbauGelieheneNamen",
         edit(REGELN, "if vomTextDavor(knoten, i) {", "if false && vomTextDavor(knoten, i) {")),
    case("name-ohne-fenstertext", P, "TestAufbauGelieheneNamen",
         edit(REGELN, "if k.Handle != 0 && (", "if k.Handle == 0 && (")),
    case("name-mit-kurzwahlzeichen", P, "TestAufbauGelieheneNamen",
         edit(REGELN, "ohneUnd(k.Fenstertext) != k.Name", "k.Fenstertext != k.Name")),
    case("kennung-gleich-handle", P, "TestAufbauKennungKlasseVariabel|TestSuche",
         edit(REGELN, " || istHandle(k.Kennung, k.Handle)", "")),
    case("kennung-jede-form", P, "TestAufbauKennungKlasseVariabel",
         edit(REGELN, "!kennungOk(k.Kennung) || ", "")),
    case("klasse-jede-form", P, "TestAufbauKennungKlasseVariabel",
         edit(REGELN, 'if k.Klasse == "" || kennungOk(k.Klasse) {', "if true {")),
    # Kennungen in der Ausgabe (#2163).
    case("kennung-ungefiltert", P, "TestAufbauKennungGefiltert|TestAufbauKennungUndEigenerName",
         edit(AUFBAU, "e.Kennung = f.ausgabeKennung(k, eigen)", "e.Kennung = kennung(k); _ = eigen")),
    case("kennung-tabelle-nicht-ausgenommen", P, "TestAufbauKennungGefiltert|TestAufbauTabellenkennungNieVariabel",
         edit(KENNUNG, "if f.kennungen[knoten.Kennung] {", "if false {")),
    case("kennung-handle-marke-vor-tabelle", P, "TestAufbauTabellenkennungNieVariabel",
         edit(KENNUNG, "if f.kennungen[knoten.Kennung] {", "if f.kennungen[knoten.Kennung] && kennung(knoten) != Variabel {")),
    case("kennung-unvollstaendig-egal", P, "TestAufbauKennungGefiltert|TestAufbauAbgleichUnvollstaendig",
         edit(KENNUNG, "f.unvollstaendig || ", "")),
    case("kennung-ohne-ziffernregel", P, "TestAufbauKennungGefiltert", edit(KENNUNG, " || datennummer(k)", "")),
    case("kennung-ohne-win32-ausnahme", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "return err != nil && ", "return (err != nil || true) && ")),
    case("kennung-ohne-abgleich", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "f.kennungVergleich[w] || eigen[w]", "eigen[w]")),
    case("kennung-ohne-eigenen-namen", P, "TestAufbauKennungUndEigenerName",
         edit(KENNUNG, "f.kennungVergleich[w] || eigen[w]", "f.kennungVergleich[w]")),
    case("kennung-tabellenwort-zaehlt", P, "TestAufbauKennungGefiltert", edit(KENNUNG, "if !f.tabellenwoerter[w] && ", "if ")),
    case("kennung-ohne-faltung", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "menge[grundform(w)] = true", "")),
    case("kennung-ohne-umlaute", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "grundform(umlaute.Replace(w))", "grundform(w)")),
    case("kennung-ohne-eigene-akzentzeichen", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "if unicode.IsMark(r) {", "if false {")),
    case("kennung-ohne-teilwort", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "if f.enthaeltWort(k, f.kennungVergleich) || ", "if ")),
    case("kennung-teilwort-ohne-eigenen-namen", P, "TestAufbauKennungUndEigenerName",
         edit(KENNUNG, " || f.enthaeltWort(k, eigen) {", " {")),
    case("kennung-teilwort-kurz", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "len([]rune(w)) >= 5", "len([]rune(w)) >= 4")),
    case("kennung-teilwort-lang", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "len([]rune(w)) >= 5", "len([]rune(w)) >= 6")),
    case("kennung-teilwort-tabelle-zaehlt", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "&& !f.tabellenwoerter[w] && strings", "&& strings")),
    case("kennung-teilwort-mit-trennzeichen", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, 'strings.Join(teile(k), "")', "k")),
    case("kennung-ohne-ungetrennte-teile", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "out = append(out, woerter(teil)...)\n", "\n")),
    case("kennung-ohne-camelcase", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "unicode.IsLower(a) && unicode.IsUpper(b) ||", "")),
    case("kennung-ohne-abkuerzungsgrenze", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "i+1 < len(r) && unicode.IsLower(r[i+1])", "i < 0")),
    case("kennung-ohne-zifferngrenze", P, "TestAufbauKennungGefiltert",
         edit(KENNUNG, "unicode.IsNumber(a) != unicode.IsNumber(b) ||", "false ||")),
    case("kennung-feldname-zaehlt", P, "TestGoldenFilter|TestAufbauKennungUndEigenerName",
         edit(AUFBAU, "(mitBeschriftung(e.Art) || !vomTextDavor(l.Knoten, i))", "true")),
    case("kennung-geliehener-knopfname", P, "TestAufbauKennungUndEigenerName",
         edit(AUFBAU, "(mitBeschriftung(e.Art) || !vomTextDavor(l.Knoten, i))", "!vomTextDavor(l.Knoten, i)")),
    # Suche (SEC L10).
    case("suche-im-rahmen", P, "TestSuche", edit(SUCHE, "wo[i].rahmen || ", "")),
    case("suche-in-datenzeilen", P, "TestSuche", edit(SUCHE, "wo[i].inDaten || ", "")),
    case("suche-ohne-art", P, "TestSuche", edit(SUCHE, " || art(k.Typ) != e.Art", "")),
    case("suche-ohne-kennung", P, "TestSuche",
         edit(SUCHE, "(kennung(k) != e.Kennung || e.Kennung == Variabel)", "e.Kennung == Variabel")),
    case("suche-marke-trifft", P, "TestSuche", edit(SUCHE, " || e.Kennung == Variabel", "")),
    case("suche-ohne-klasse", P, "TestSuche", edit(SUCHE, '(e.Klasse != "" && k.Klasse != e.Klasse) || ', "")),
    case("suche-ohne-beschriftung", P, "TestSuche",
         edit(SUCHE, '(e.Beschriftung != "" && beschriftung(l.Knoten, i) != e.Beschriftung)', "false")),
    case("suche-mit-geliehenem-namen", P, "TestSuche",
         edit(SUCHE, "beschriftung(l.Knoten, i) != e.Beschriftung", "k.Name != e.Beschriftung")),
    case("mehrere-sind-ein-treffer", C, "TestElementSuchregel",
         edit(ELEMENT, "len(treffer) == 1 && l.BaumVollstaendig", "len(treffer) >= 1 && l.BaumVollstaendig")),
    case("mehrere-warten-auf-frist", C, "TestElementSuchregel", edit(ELEMENT, "len(treffer) > 1 || rest <= 0", "rest <= 0")),
    case("treffer-im-gekuerzten-baum", C, "TestElementSuchregel",
         edit(ELEMENT, "len(treffer) == 1 && l.BaumVollstaendig", "len(treffer) == 1")),
    case("treffer-im-hinweisfenster", C, "TestElementSuchregel",
         edit(ELEMENT, "if !l.Hinweisfenster {", "if true {")),
    case("kein-warten-bis-zur-frist", C, "TestElementErscheintVorDerFrist",
         edit(ELEMENT, "len(treffer) > 1 || rest <= 0", "len(treffer) > 1 || rest <= 1<<62")),
    case("suchtext-geht-hinaus", C, "TestElementUnbekannterEintrag",
         edit(ELEMENT, "var ziel oberflaeche.Ziel //", 'ziel := oberflaeche.Ziel{Eintrag: q.Eintrag, Fenster: "a"} //')),
    case("rahmen-mit-zusatz", C, "TestElementRahmenStreng", edit(ELEMENT, " || len(felder) != 4", "")),
    case("nach-fehlgriff-weiterlesen", C, "TestElementFehlgriffEndetRotUndLiestNichtMehr",
         edit(ELEMENT, "if h.stand.fehlgriff {", "if false {")),
    case("fehlgriff-bleibt-gruen", C, "TestElementFehlgriffEndetRotUndLiestNichtMehr",
         edit(ENGINE, "helpers.stand.fehlgriff && out.End", "false && out.End")),
    case("ungueltige-tabelle-laeuft", C, "TestElementUngueltigeTabelleStartetNichts",
         edit(ENGINE, 'logManifest("Oberfläche")\n\t\t\treturn refused(r, ErrManifest)', 'logManifest("Oberfläche")')),
    case("tabelle-doppelte-schluessel", P, "TestTabelleStreng|TestGoldenTabelle",
         edit(TABELLE, " || gesehen[k] {", " {")),
    case("tabelle-unbekannte-schluessel", P, "TestTabelleStreng|TestGoldenTabelle",
         edit(TABELLE, 'return beschriftungForm(s)\n\t\t}\n\t\treturn false', 'return beschriftungForm(s)\n\t\t}\n\t\treturn true')),
    # Abbruch.
    case("widerruf-bricht-lesen-nicht-ab", C, "TestElementAbbruchWaehrendDesLesens",
         edit(ENGINE, "if e.helferStop != nil {\n\t\te.helferStop()\n\t}", "")),
    case("lesen-ohne-grenze", C, "TestElementLesegrenze",
         edit(ELEMENT, "context.WithTimeout(ctx, elementLeseGrenze)", "context.WithTimeout(ctx, time.Hour)")),
    # Aufbewahren und Senden (SEC L1, L3).
    case("aufbau-ohne-faehigkeit-gelesen", C, "TestAufbauNurMitFaehigkeit",
         edit(ELEMENT, "aufbauen := h.aufbauErlaubt(ctx)", "aufbauen := true")),
    case("aufbau-im-testlauf", C, "TestAufbauNurMitFaehigkeit", edit(ELEMENT, " || h.stand.testlauf", "")),
    case("aufbau-offline", C, "TestAufbauNurMitFaehigkeit",
         # Zwei Schichten: beim Bilden und beim Senden.
         edit(ELEMENT, "h.stand.lauf.RanOffline || ", ""),
         edit(ELEMENT, ' && r.End == "error" && !r.RanOffline', ' && r.End == "error"')),
    case("senden-ohne-faehigkeit", C, "TestAufbauFaehigkeitFaelltVorDemSenden|TestSchalterFrischBeimFehlgriffUndVorDemSenden",
         edit(ELEMENT, "if erlaubt && frage == nil {", "if true || erlaubt && frage == nil {")),
    # Der Schalter des Kerns (K2): frisch gefragt, streng gelesen, nie ein Fehler als Ja.
    case("frage-schon-vor-der-suche", C, "TestSchalterKeineFrageOhneAnlass",
         edit(ELEMENT, "	eintrag, bekannt := ", "	h.aufbauErlaubt(ctx)\n	eintrag, bekannt := ")),
    case("fehler-beim-fehlgriff-gilt-als-ja", C, "TestSchalterFrischBeimFehlgriffUndVorDemSenden",
         edit(ELEMENT, "return ok && err == nil", "return ok || err != nil")),
    case("netzfehler-der-frage-wirft-weg", C, "TestSchalterNetzfehlerBehaeltDenAufbau",
         edit(ELEMENT, "if frage == nil || !isNetworkFailure(frage) {", "if true {")),
    case("nein-des-kerns-behaelt", C, "TestAufbauFaehigkeitFaelltVorDemSenden",
         edit(ELEMENT, "if frage == nil || !isNetworkFailure(frage) {", "if false {")),
    case("widerruf-der-frage-legt-ab", C, "TestSchalterWiderrufBeimFehlgriff",
         edit(ELEMENT, "	if ctx.Err() != nil {\n		return nil\n	}\n	if aufbauen {", "	aufbauen = aufbauen || ctx.Err() != nil\n	if aufbauen {")),
    case("frage-ohne-frist", C, "TestSchalterHaengenderKern",
         edit(SCHALTER, "2 * time.Second", "time.Hour")),
    case("frage-ohne-geraet", C, "TestSchalterFrischBeimFehlgriffUndVorDemSenden", edit(SCHALTER, "geraet != e.Credential.DeviceID", 'geraet == ""')),
    case("frage-ohne-skriptname", C, "TestSchalterFrischBeimFehlgriffUndVorDemSenden",
         edit(SCHALTER, "slices.Contains(skripte, pin)", "slices.Contains(skripte, pin) || len(skripte) > 0")),
    case("frage-ohne-header", C, "TestOberflaecheHeaderNurBeiDerFrage",
         edit(HTTP, "ctx.Value(oberflaecheKey{}) != nil", "false")),
    case("header-an-jeder-anfrage", C, "TestOberflaecheHeaderNurBeiDerFrage",
         edit(HTTP, "ctx.Value(oberflaecheKey{}) != nil", "true")),
    case("server-fragt", C, "TestOberflaecheHeaderNurBeiDerFrage",
         edit(SCHALTER, "a.Contract() != WindowsContract", "false")),
    case("liste-doppeltes-feld", C, "TestOberflaecheSkripteStreng",
         edit(SCHALTER, "_, err = canonical(b); err != nil", "err != nil")),
    case("liste-null", C, "TestOberflaecheSkripteStreng", edit(SCHALTER, "skripte == nil || ", "")),
    case("liste-ohne-namen", C, "TestOberflaecheSkripteStreng",
         edit(SCHALTER, "!hotkeyName.MatchString(name) || ", "")),
    case("liste-doppelte-erlaubt", C, "TestOberflaecheSkripteStreng",
         edit(SCHALTER, "namen[i-1] >= name", "namen[i-1] > name")),
    case("main-ohne-schalter", C, "TestAufbauNurDerWindowsLaeuferFragt",
         edit("main.go", "engine.AufbauErlaubt = engine.OberflaecheErlaubt",
              "engine.AufbauErlaubt = func(context.Context, string) (bool, error) { return true, nil }")),
    # Das Signal element_fehlt (SEC N3).
    case("signal-ohne-faehigkeit", C, "TestElementSignalGehtMitDemErgebnis",
         edit(ELEMENT, "!e.bundle.Config.ElementFehlt || ", "")),
    case("signal-nie", C, "TestElementSignalGehtMitDemErgebnis",
         edit(ELEMENT, "!e.bundle.Config.ElementFehlt || e.signalAbgelehnt == r.Key()", "true")),
    case("signal-mit-text-des-skripts", C, "TestElementSignalGehtMitDemErgebnis",
         edit(ELEMENT, "h.stand.fehlt = ziel.Eintrag", "h.stand.fehlt = q.Eintrag")),
    case("signal-nur-bei-error", C, "TestElementSignalAuchNachAbbruch",
         edit(ENGINE, "		if helpers.stand.fehlgriff {", '		if helpers.stand.fehlgriff && out.End == "error" {')),
    case("signal-trotz-400", C, "TestElementSignalKostetNieDasErgebnis",
         edit(ELEMENT, " || e.signalAbgelehnt == r.Key()", "")),
    case("signal-faellt-mit-dem-aufbau", C, "TestElementSignalFaelltErstNachDemAufbau",
         edit(ELEMENT, "err = e.API.ReportMitOberflaeche(ctx, r, p.roh)",
              "err = e.nachSignal(r, e.API.ReportMitOberflaeche(ctx, r, p.roh))")),
    case("signal-faellt-still", C, "TestElementSignalFaelltErstNachDemAufbau",
         edit(ELEMENT, "e.logCode(LogElementSignal, 1)", "_ = LogElementSignal")),
    case("signal-ohne-merker-nach-frage", C, "TestElementSignalNachNeinDesKerns",
         edit(ELEMENT, "		err = e.nachSignal(r, e.API.Report(ctx, r))", "		err = e.API.Report(ctx, r)")),
    case("signal-weg-nach-serverfehler", C, "TestElementSignalBeiJedemVersuch",
         edit(ELEMENT, "he.Status == 400", "he.Status >= 400")),
    case("signal-bleibt-fuer-alle-weg", C, "TestElementSignalKostetNieDasErgebnis",
         edit(ELEMENT, "e.signalAbgelehnt == r.Key()", 'e.signalAbgelehnt != ""')),
    case("signal-nicht-am-marker", C, "TestElementSignalUeberlebtDenAbsturz",
         edit(ELEMENT, "_ = h.engine.State.MerkeFehlgriff(h.stand.lauf.Key(), h.stand.fehlt)", "")),
    case("signal-an-fremdem-marker", C, "TestElementSignalNurAmEigenenMarker",
         edit(STATE, "j.Marker == nil || j.Marker.Result.Key() != key", "j.Marker == nil")),
    case("signal-header-ueberall", C, "TestElementHeaderNurAnDerKonfiguration",
         edit(HTTP, 'if endpoint == "config" {\n			req.Header.Set(ElementHeader', 'if true {\n			req.Header.Set(ElementHeader')),
    case("signal-am-server", C, "TestConfigElementFehltOptionalUndStreng", edit(HTTP, " && !c.ElementFehlt", "")),
    case("aufbau-bei-jedem-ende", C, "TestAufbauNurBeiEndeError", edit(ELEMENT, ' && r.End == "error"', "")),
    case("aufbau-fuer-fremden-lauf", C, "TestAufbauNaechsterLaufErsetztDenPlatz|TestAufbauAbweisungTrifftNurDenEigenen",
         edit(ELEMENT, " && p.key == r.Key()", "")),
    case("aufbau-ohne-ablauf", C, "TestAufbauHaeltHoechstensZehnMinuten",
         edit(ELEMENT, "!e.now().Before(e.aufbau.bis)", "e.aufbau.bis.IsZero()")),
    case("aufbau-elf-minuten", C, "TestAufbauHaeltHoechstensZehnMinuten",
         edit(ELEMENT, "10 * time.Minute", "11 * time.Minute")),
    case("aufbau-bleibt-nach-abweisung", C, "TestAufbauNachAbweisungWeg",
         edit(ELEMENT, "err == nil || !isNetworkFailure(err)", "err == nil")),
    case("aufbau-weg-bei-netzfehler", C, "TestAufbauNieAufDerPlatte",
         edit(ELEMENT, "err == nil || !isNetworkFailure(err)", "true || err == nil")),
    case("abweisung-trifft-neueren", C, "TestAufbauAbweisungTrifftNurDenEigenen",
         edit(ELEMENT, "if e.aufbau.nr == nr {", "if nr > 0 {")),
    case("naechster-lauf-laesst-alten", C, "TestAufbauNaechsterLaufOhneFehlgriffErsetztDenPlatz",
         edit(ENGINE, "e.leereAufbauLocked() // der neue Lauf", "// der neue Lauf")),
    case("widerruf-laesst-aufbau", C, "TestAufbauWiderrufRaeumtDenPlatz",
         edit(ENGINE, "e.folge = nil\n\te.leereAufbauLocked()", "e.folge = nil")),
]


def command(args, timeout=400):
    r = subprocess.run(args, cwd=ROOT, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=timeout)
    return r.returncode, r.stdout.decode(errors="replace")


def run(mutant):
    label, package, tests, edits = mutant
    originals = {}
    try:
        for name, old, new, expected in edits:
            path = ROOT / name
            originals.setdefault(path, path.read_bytes())
            source = path.read_text(encoding="utf-8")
            if source.count(old) != expected:
                raise RuntimeError(f"{label}: anchor count {source.count(old)} != {expected}: {old}")
            path.write_bytes(source.replace(old, new).encode("utf-8"))
        code, out = command(["go", "vet", "./" + package])
        if code and "declared and not used" in out or code and "undefined" in out:
            raise RuntimeError(f"{label}: compile failure is NOT rejection\n{out}")
        code, out = command(["go", "test", "-count=1", "-timeout=120s", "-run=^(" + tests + ")$", "./" + package])
        failed = [t for t in tests.split("|") if "--- FAIL: " + t in out]
        if code == 0 or not failed or "[build failed]" in out:
            raise RuntimeError(f"{label}: survived or infrastructure failed\n{out}")
        print(f"{label}: RED ({', '.join(failed)})", flush=True)
    finally:
        for path, original in originals.items():
            path.write_bytes(original)
            if path.read_bytes() != original:
                raise RuntimeError("restoration failed")


def main():
    selected = set(sys.argv[1:])
    known = {c[0] for c in CASES}
    if selected - known:
        raise RuntimeError(f"unknown cases: {selected - known}")
    count, bad = 0, []
    for mutant in CASES:
        if not selected or mutant[0] in selected:
            try:
                run(mutant)
                count += 1
            except RuntimeError as e:
                if "restoration failed" in str(e):
                    raise
                bad.append(str(e).splitlines()[0])
                print("FAILED: " + bad[-1], flush=True)
    print(f"{count} mutants rejected, {len(bad)} survived or failed; source bytes restored.", flush=True)
    if bad:
        sys.exit(1)


if __name__ == "__main__":
    main()
