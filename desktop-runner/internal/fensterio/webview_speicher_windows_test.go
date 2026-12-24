//go:build windows

package fensterio

// Sonde zu #2136 Schritt 0: Das Hauptfenster bekommt seine Seite nur aus dem Arbeitsspeicher (WebResourceRequested,
// eigener Host, kein Ordner). Belegt: die Seite lädt und spricht, CSP und Nachrichtenprüfung wirken, jede andere
// Anfrage bleibt gesperrt. Opt-in wie alle nativen Sonden (JNPT_NATIVE_WEBVIEW_PROBE=1); die Windows-CI führt sie in
// einem eigenen Schritt aus und verlangt dort einen PASS ohne SKIP.

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/dpi"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/hauptfenster"
)

// speicherPost sammelt, was die Seite dem Programm schickt.
type speicherPost struct {
	mu   sync.Mutex
	msgs []string
}

func (p *speicherPost) empfang(m string) { p.mu.Lock(); p.msgs = append(p.msgs, m); p.mu.Unlock() }
func (p *speicherPost) alle() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.msgs...)
}
func (p *speicherPost) hat(sub string) bool {
	for _, m := range p.alle() {
		if strings.Contains(m, sub) {
			return true
		}
	}
	return false
}

const speicherJS = `
window.send = function(m) { window.chrome.webview.postMessage(m); };
document.addEventListener("securitypolicyviolation", function(e) { send("csp:" + e.effectiveDirective + " " + e.blockedURI); });
send("js_ok:" + location.href);
send("sichtbar:" + document.visibilityState);
`

func speicherSeite(head, body string) fenster.Speicher {
	return fenster.Speicher{
		"index.html": []byte(`<!doctype html><html><head><meta charset="utf-8">` + head + `<link rel="stylesheet" href="app.css"><script src="app.js"></script></head><body>` + body + `</body></html>`),
		"app.js":     []byte(speicherJS),
		"app.css":    []byte("body { background: rgb(1, 2, 3); }"),
	}
}

// oeffneSpeicher öffnet ein echtes Fenster ohne jeden Ordner für die Seite und liefert Fenster, Post und Spur.
func (b *probeBed) oeffneSpeicher(dateien fenster.Speicher, mutate func(*SurfaceConfig), ausgang ...func() [][]byte) (*Surface, *speicherPost, func() string) {
	t := b.t
	dataRoot, err := os.MkdirTemp("", "speicher-")
	if err != nil {
		t.Fatal(err)
	}
	b.closers = append(b.closers, func() { removeWhenFree(t, dataRoot) })
	post := &speicherPost{}
	var mu sync.Mutex
	var trace []string
	spur := func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(trace, "\n")
	}
	cfg := SurfaceConfig{Probe: func(ev, detail string) { mu.Lock(); trace = append(trace, ev+" "+detail); mu.Unlock() }}
	if mutate != nil {
		mutate(&cfg)
	}
	b.mu.Lock()
	b.snapshots = append(b.snapshots, func() []string {
		return append(strings.Split(spur(), "\n"), post.alle()...)
	})
	b.mu.Unlock()
	f := Speicherfenster{Titel: "JanuaPort", Datenordner: dataRoot + `\fenster`, Dateien: dateien, Empfang: post.empfang, Nachvorn: len(ausgang) > 0}
	if len(ausgang) > 0 {
		f.Ausgang = ausgang[0]
	}
	s, err := NewSpeicherSurface(f, cfg)
	if err != nil {
		t.Fatalf("NewSpeicherSurface: %v\n%s", err, spur())
	}
	b.closers = append(b.closers, s.Close)
	return s, post, spur
}

// angriffe versucht jeden Weg nach draußen und auf Nachbaradressen.
func angriffe(x, o string) string {
	return `
var ziele = ["` + x + `", "` + o + `", "https://` + fenster.SpeicherHost + `/fehlt", "https://app-demo-pc.jnpt.invalid", "https://example.com"];
ziele.forEach(function(z, i) {
  // Auf der eigenen Herkunft erfüllt fetch auch mit unserer 403-Antwort; geladen ist nur, was nicht 403 ist.
  fetch(z + "/fetch" + i).then(function(r) { send((r.status === 403 ? "gesperrt:" : "erreicht:") + "fetch " + z); }).catch(function() { send("gesperrt:fetch " + z); });
  var img = new Image(); img.onload = function() { send("erreicht:img " + z); }; img.onerror = function() { send("gesperrt:img " + z); }; img.src = z + "/bild" + i + ".png";
  var s = document.createElement("script"); s.src = z + "/skript" + i + ".js"; document.head.appendChild(s);
  var l = document.createElement("link"); l.rel = "stylesheet"; l.href = z + "/stil" + i + ".css"; document.head.appendChild(l);
  var p = document.createElement("link"); p.rel = "prefetch"; p.href = z + "/vorab" + i; document.head.appendChild(p);
});
setTimeout(function() { send("angriffe_fertig"); }, 3000);
`
}

func TestWindowsWebViewSpeicher(t *testing.T) {
	if os.Getenv("JNPT_NATIVE_WEBVIEW_REQUIRED") == "1" && !probeOptIn {
		t.Fatal("JNPT_NATIVE_WEBVIEW_REQUIRED ohne JNPT_NATIVE_WEBVIEW_PROBE=1")
	}
	b := newProbeBed(t)

	t.Run("seite_aus_dem_speicher", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, func(t *testing.T) {
			dateien := speicherSeite(fenster.CSPMeta(), `<script src="stil.js"></script>`)
			dateien["stil.js"] = []byte(`requestAnimationFrame(function(){ send("farbe:" + getComputedStyle(document.body).backgroundColor); });`)
			s, post, spur := b.oeffneSpeicher(dateien, nil)
			if !pump(t, s, 30*time.Second, func() bool { return post.hat("farbe:") }) {
				t.Fatalf("Seite aus dem Speicher lädt nicht:\n%s\n%v", spur(), post.alle())
			}
			for _, want := range []string{"js_ok:" + fenster.SpeicherStartURL(), "farbe:rgb(1, 2, 3)", "sichtbar:visible"} {
				if !post.hat(want) {
					t.Errorf("fehlt %q in %v", want, post.alle())
				}
			}
		})
	})

	t.Run("csp_wirkt", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, func(t *testing.T) {
			// Ohne Meta-Element: Die Richtlinie kommt allein aus der Kopfzeile der Antwort aus dem Speicher.
			dateien := speicherSeite("", `<script>window.chrome.webview.postMessage("inline lief");</script><script src="c.js"></script>`)
			dateien["c.js"] = []byte(`try { eval("1"); send("eval lief"); } catch (e) { send("eval:gesperrt"); }
fetch("index.html").then(function(){ send("fetch lief"); }).catch(function(){ send("fetch:gesperrt"); });
setTimeout(function(){ send("csp_fertig"); }, 1500);`)
			s, post, spur := b.oeffneSpeicher(dateien, nil)
			if !pump(t, s, 30*time.Second, func() bool { return post.hat("csp_fertig") }) {
				t.Fatalf("Seite lädt nicht:\n%s\n%v", spur(), post.alle())
			}
			for _, want := range []string{"eval:gesperrt", "fetch:gesperrt", "csp:script-src", "csp:connect-src"} {
				if !post.hat(want) {
					t.Errorf("fehlt %q in %v", want, post.alle())
				}
			}
			for _, verboten := range []string{"inline lief", "eval lief", "fetch lief"} {
				if post.hat(verboten) {
					t.Errorf("CSP wirkt nicht: %q", verboten)
				}
			}
		})
	})

	// Schicht 1 und 2 allein, ohne CSP: nichts verlässt den Browser, nichts anderes wird geladen.
	t.Run("jede_andere_anfrage_gesperrt", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, func(t *testing.T) {
			dateien := speicherSeite("", `<script src="x.js"></script>`)
			dateien["x.js"] = []byte(angriffe(b.srv.URL, b.ext.URL))
			hits, conns := b.hits.Load(), b.conns.Load()
			s, post, spur := b.oeffneSpeicher(dateien, func(c *SurfaceConfig) { c.ohneKopfCSP = true })
			if !pump(t, s, 30*time.Second, func() bool { return post.hat("angriffe_fertig") }) {
				t.Fatalf("Angriffe laufen nicht:\n%s\n%v", spur(), post.alle())
			}
			pump(t, s, 2*time.Second, nil)
			if post.hat("erreicht:") {
				t.Errorf("etwas wurde geladen: %v", post.alle())
			}
			if !post.hat("gesperrt:fetch https://" + fenster.SpeicherHost + "/fehlt") {
				t.Errorf("eigene Herkunft nicht geprüft: %v", post.alle())
			}
			if h, c := b.hits.Load()-hits, b.conns.Load()-conns; h != 0 || c != 0 {
				t.Errorf("Fremdserver: %d Anfragen, %d Verbindungen", h, c)
			}
			if !strings.Contains(spur(), "WebResourceBlockiert") {
				t.Error("Schicht 1 hat nichts blockiert (blind?)")
			}
		})
	})

	// Sehende Kontrolle: Ohne CSP, Filter und Netzsperre erreicht dieselbe Seite den Fremdserver.
	t.Run("kontrolle_ohne_sperren", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, func(t *testing.T) {
			dateien := speicherSeite("", `<script src="x.js"></script>`)
			dateien["x.js"] = []byte(angriffe(b.srv.URL, b.ext.URL))
			hits := b.hits.Load()
			s, post, spur := b.oeffneSpeicher(dateien, func(c *SurfaceConfig) { c.ohneKopfCSP, c.noNetLock, c.filterDurchlaessig = true, true, true })
			if !pump(t, s, 30*time.Second, func() bool { return b.hits.Load() > hits }) {
				t.Fatalf("die Kontrolle sieht nichts, die Sonde wäre blind:\n%s\n%v", spur(), post.alle())
			}
		})
	})

	t.Run("nachricht_nur_aus_der_einen_seite", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, func(t *testing.T) {
			dateien := speicherSeite(fenster.CSPMeta(), `<script src="weiter.js"></script>`)
			dateien["weiter.js"] = []byte(`setTimeout(function(){ location.href = "fremd.html"; }, 500);`)
			dateien["fremd.html"] = []byte(`<!doctype html><meta charset="utf-8"><script src="fremd.js"></script>`)
			dateien["fremd.js"] = []byte(`window.chrome.webview.postMessage("aus fremder Seite");`)
			// Die Navigationssperre ist hier aus, damit die zweite Seite überhaupt entsteht: Belegt wird die Quellprüfung.
			s, post, spur := b.oeffneSpeicher(dateien, func(c *SurfaceConfig) { c.ohneNavigationssperre = true })
			if !pump(t, s, 30*time.Second, func() bool { return strings.Contains(spur(), "WebMessageVerworfen") }) {
				t.Fatalf("keine verworfene Nachricht:\n%s\n%v", spur(), post.alle())
			}
			if !post.hat("js_ok:") {
				t.Error("Kontrolle: die eigene Seite kam nicht an")
			}
			if post.hat("aus fremder Seite") {
				t.Error("Nachricht einer fremden Seite angenommen")
			}
		})
	})

	t.Run("navigation_gesperrt", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, func(t *testing.T) {
			dateien := speicherSeite(fenster.CSPMeta(), `<script src="weg.js"></script>`)
			dateien["weg.js"] = []byte(`setTimeout(function(){ location.href = "` + b.srv.URL + `/weg.html"; }, 200);
setTimeout(function(){ window.open("` + b.srv.URL + `/neu.html"); location.href = "fremd.html"; }, 700);
setTimeout(function(){ send("noch_da:" + location.href); }, 2500);`)
			dateien["fremd.html"] = []byte(`<!doctype html>`)
			hits := b.hits.Load()
			s, post, spur := b.oeffneSpeicher(dateien, nil)
			if !pump(t, s, 30*time.Second, func() bool { return post.hat("noch_da:") }) {
				t.Fatalf("Seite ist weg:\n%s\n%v", spur(), post.alle())
			}
			if !post.hat("noch_da:"+fenster.SpeicherStartURL()) || b.hits.Load() != hits {
				t.Errorf("Navigation nicht gesperrt: %v, %d Treffer", post.alle(), b.hits.Load()-hits)
			}
		})
	})

	// Ilka F3 an der echten Oberfläche: Nach „vorn“ hält kein Knopf den Fokus, echte Enter- und Leertasten starten
	// nichts. Die sehende Kontrolle davor belegt, dass dieselben Tasten den fokussierten Knopf sonst auslösen.
	t.Run("nach_vorn_kein_versehentliches_ja", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, pruefeKeinVersehentlichesJa(b))
	})

	// Solange ein Skript läuft, kommt jede Sekunde eine neue Ansicht. Sie darf weder Knöpfe ersetzen noch den
	// Bildlauf verschieben; nur ein Knopf mit neuer Bedeutung ist ein neuer Knopf.
	t.Run("aktualisieren_ohne_neuaufbau", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, pruefeAktualisierung(b))
	})

	// Nele A4: Das Fenster liegt ganz im Arbeitsbereich seines Bildschirms und hat sonst die Entwurfsgröße.
	t.Run("fenster_im_arbeitsbereich", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, pruefeArbeitsbereich(b))
	})

	// Zeitpläne und Fernstart (#2136 A2): Häkchen und Regler senden nur ihren Befehl und bleiben beim Stand des
	// Programms; neue Ansichten legen den Fokus nie auf etwas, das startet oder erlaubt.
	t.Run("zeitplaene_und_fernstart", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, pruefeZeitplaene(b))
	})

	// Nele B1, B2, B5: kein Rollbalken durch Unsichtbares, kein Fokus hinter der Fußzeile, Häkchen mit Skriptname,
	// der Zeilenknopf oben neben dem Namen.
	t.Run("lage_und_namen", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, pruefeLage(b))
	})

	// Ilka T3, Nele: Die Rückfrage oben im Fenster nimmt keinen Fokus, wird einmal angesagt, und Enter oder Leertaste
	// ohne Tab lösen nichts aus.
	t.Run("rueckfrage_im_fenster", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, pruefeKasten(b))
	})

	// Nele A5 mit Ilka F1: Vorlesen und Tastatur, ohne dass der Fokus in der Seite das Fenster nach vorn holt.
	t.Run("vorlesen_und_tastatur", func(t *testing.T) {
		b.t = t
		b.run(t, probeFrist, pruefeVorlesen(b))
	})
}

// vorleseSonde meldet Fokus, Namen der Zeilenknöpfe, Beschreibung des Adressfelds und die Ansagen.
const vorleseSonde = `
var ansagen = 0;
var bereich = document.getElementById("ansage");
if (bereich) { new MutationObserver(function () { if (bereich.textContent) { ansagen++; } }).observe(bereich, { childList: true, characterData: true, subtree: true }); }
window.chrome.webview.addEventListener("message", function (e) {
  var m = JSON.parse(e.data);
  if (m.typ !== "probe") { return; }
  if (m.tun) { document.querySelector('[data-befehl="' + m.tun + '"]').focus(); }
  setTimeout(function () {
    var a = document.activeElement, feld = document.getElementById("adresse");
    var namen = Array.from(document.querySelectorAll("li button")).map(function (k) { return k.getAttribute("aria-label"); }).join("|");
    var beschrieben = feld && document.getElementById(feld.getAttribute("aria-describedby"));
    window.chrome.webview.postMessage("vorlesen:" + m.nr + ":" + a.tagName + ";" + (a.id || (a.tagName === "BODY" ? "" : a.textContent)) + ";" +
      namen + ";" + (beschrieben ? beschrieben.textContent : "") + ";" + (bereich ? bereich.textContent : "") + ";" + ansagen);
  }, 0);
});
`

func pruefeVorlesen(b *probeBed) func(t *testing.T) {
	return func(t *testing.T) {
		dateien := fenster.Speicher(hauptfenster.Seite())
		index := string(dateien["index.html"])
		mitSonde := strings.Replace(index, `<script src="app.js" defer></script>`, `<script src="app.js" defer></script><script src="vorlesen.js" defer></script>`, 1)
		if mitSonde == index {
			t.Fatal("Einhängepunkt der Sonde fehlt in index.html")
		}
		dateien["index.html"], dateien["vorlesen.js"] = []byte(mitSonde), []byte(vorleseSonde)
		var wartend [][]byte
		s, post, spur := b.oeffneSpeicher(dateien, nil, func() [][]byte { out := wartend; wartend = nil; return out })
		warte := func(sub string) {
			t.Helper()
			if !pump(t, s, 20*time.Second, func() bool { return post.hat(sub) }) {
				t.Fatalf("fehlt %q:\n%s\n%v", sub, spur(), post.alle())
			}
		}
		nr := 0
		// nach fokussiert auf Wunsch erst einen Knopf, schickt dann die Ansicht und liefert
		// „Tag;Ziel;Namen;Beschreibung;Ansage;Anzahl“.
		nach := func(tun string, ansicht map[string]any) string {
			t.Helper()
			nr++
			folge := []any{ansicht, map[string]any{"typ": "probe", "nr": nr}}
			if tun != "" {
				folge = append([]any{map[string]any{"typ": "probe", "nr": 0, "tun": tun}}, folge...)
			}
			for _, v := range folge {
				raw, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				wartend = append(wartend, raw)
			}
			kopf := "vorlesen:" + strconv.Itoa(nr) + ":"
			warte(kopf)
			for _, m := range post.alle() {
				if _, rest, ok := strings.Cut(m, kopf); ok {
					return strings.TrimSuffix(rest, `"`)
				}
			}
			return ""
		}
		erwarte := func(was, got, want string) {
			t.Helper()
			if got != want {
				t.Errorf("%s: %q statt %q", was, got, want)
			}
		}
		k := func(befehl, name, text string) map[string]any {
			return map[string]any{"befehl": befehl, "name": name, "text": text}
		}
		ansicht := func(stand, bild string, mehr map[string]any) map[string]any {
			a := map[string]any{"typ": "ansicht", "stand": stand, "bild": bild}
			for k, v := range mehr {
				a[k] = v
			}
			return a
		}
		erststart := map[string]any{"titel": "Apps und Skripte", "adresse_titel": "Adresse", "adresse_hinweis": "Von Ihrer IT.",
			"knoepfe": []any{k("anmelden", "", "Anmelden")}}

		warte(`"befehl":"bereit"`)
		erwarte("erstes Bild: Überschrift", nach("", ansicht("erststart", "erststart", erststart)), "H1;Apps und Skripte;;Von Ihrer IT.;;0")
		erststart["adresse_hinweis"], erststart["adresse_fehler"] = "Bitte prüfen Sie die Adresse.", true
		erwarte("Fehler zur Adresse: zurück ins Feld", nach("anmelden", ansicht("erststart", "erststart", erststart)),
			"INPUT;adresse;;Bitte prüfen Sie die Adresse.;;0")
		erwarte("Bildwechsel: Überschrift, kein Knopf", nach("", ansicht("kein_zugriff", "meldung", map[string]any{"titel": "Nicht freigegeben",
			"knoepfe": []any{k("erneut", "", "Erneut anmelden")}})), "H1;Nicht freigegeben;;;;0")
		erwarte("ohne Überschrift: der Text", nach("", ansicht("abschluss", "laden", map[string]any{"text": "Einen Moment …"})), "P;Einen Moment …;;;;0")

		lauf := func(seit string, zeile map[string]any) map[string]any {
			return ansicht("angemeldet", "startseite", map[string]any{"person": "Testperson", "seit": seit,
				"apps_titel": "Apps", "apps": []any{map[string]any{"name": "kasse", "knopf": k("app_oeffnen", "kasse", "Öffnen")}},
				"skripte_titel": "Skripte", "skripte": []any{zeile}})
		}
		bereit := map[string]any{"name": "bericht", "knopf": k("starten", "bericht", "Starten")}
		erwarte("Startseite: Name der Person, Knöpfe mit Namen", nach("", lauf("1", bereit)), "STRONG;Testperson;kasse: Öffnen|bericht: Starten;;;0")
		erwarte("Aktualisierung lässt den Fokus, wo er ist", nach("starten", lauf("2", bereit)), "BUTTON;Starten;kasse: Öffnen|bericht: Starten;;;0")
		laeuft := func(seit string) map[string]any {
			return map[string]any{"name": "bericht", "info": "Läuft seit " + seit, "knopf": k("lauf_abbrechen", "bericht", "Abbrechen")}
		}
		nach("", lauf("3", laeuft("0:01")))
		erwarte("der Sekundenzähler wird nicht angesagt", nach("", lauf("4", laeuft("0:02"))), "BODY;;kasse: Öffnen|bericht: Abbrechen;;;0")
		fertig := map[string]any{"name": "bericht", "info": "Fertig um 10:00 Uhr", "ergebnis": true, "knopf": k("starten", "bericht", "Starten")}
		nach("", lauf("5", fertig))
		erwarte("Ergebnis genau einmal", nach("", lauf("6", fertig)),
			"BODY;;kasse: Öffnen|bericht: Starten;;bericht: Fertig um 10:00 Uhr;1")

		// Ilka F3: Nach „vorn“ bleibt der Fokus leer, auch im Adressfeld, denn Enter startet dort die Anmeldung.
		fehler := ansicht("erststart", "erststart", erststart)
		erwarte("Kontrolle: Fehler führt ins Feld", nach("", fehler), "INPUT;adresse;;Bitte prüfen Sie die Adresse.;bericht: Fertig um 10:00 Uhr;1")
		wartend = append(wartend, []byte(`{"typ":"vorn"}`))
		erwarte("nach „vorn“ leer, auch nach der nächsten Ansicht", nach("", fehler), "BODY;;;Bitte prüfen Sie die Adresse.;bericht: Fertig um 10:00 Uhr;1")

		// Ein anderes Programm hat die Eingabe: Ein Bildwechsel setzt den Fokus nur in der Seite.
		user := windows.NewLazySystemDLL("user32.dll")
		vordergrund, fokus, setzeFokus := user.NewProc("GetForegroundWindow"), user.NewProc("GetFocus"), user.NewProc("SetFocus")
		instance, err := moduleHandle()
		if err != nil {
			t.Fatal(err)
		}
		anderes, _, _ := pCreate.Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("STATIC"))), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("anderes Programm"))),
			0x00CF0000|0x10000000, 40, 40, 300, 200, 0, 0, instance, 0)
		if anderes == 0 {
			t.Fatal("kein zweites Fenster")
		}
		defer pDestroy.Call(anderes)
		forceForeground(t, anderes)
		setzeFokus.Call(anderes)
		pump(t, s, 500*time.Millisecond, nil)
		if v, _, _ := vordergrund.Call(); v != anderes {
			t.Fatal("Kontrolle blind: das zweite Fenster ist nicht vorn")
		}
		erwarte("Fokus in der Seite", nach("", ansicht("abgelaufen", "meldung", map[string]any{"titel": "Neu anmelden",
			"knoepfe": []any{k("anmelden", "", "Anmelden")}})), "H1;Neu anmelden;;;bericht: Fertig um 10:00 Uhr;1")
		pump(t, s, time.Second, nil)
		v, _, _ := vordergrund.Call()
		f, _, _ := fokus.Call()
		if v != anderes || f != anderes {
			t.Errorf("Bildwechsel nimmt dem anderen Fenster die Eingabe: vorn=%x fokus=%x anderes=%x haupt=%x", v, f, anderes, s.hwnd)
		}
	}
}

func pruefeArbeitsbereich(b *probeBed) func(t *testing.T) {
	return func(t *testing.T) {
		user := windows.NewLazySystemDLL("user32.dll")
		monitorVon, monitorInfo := user.NewProc("MonitorFromWindow"), user.NewProc("GetMonitorInfoW")
		for _, soll := range [][2]int{{760, 640}, {5000, 5000}} {
			dataRoot, err := os.MkdirTemp("", "speicher-")
			if err != nil {
				t.Fatal(err)
			}
			b.closers = append(b.closers, func() { removeWhenFree(t, dataRoot) })
			s, err := NewSpeicherSurface(Speicherfenster{Titel: "JanuaPort", Datenordner: dataRoot + `\fenster`, Dateien: speicherSeite("", ""),
				Empfang: func(string) {}, Breite: soll[0], Hoehe: soll[1]}, SurfaceConfig{})
			if err != nil {
				t.Fatal(err)
			}
			b.closers = append(b.closers, s.Close)
			var fensterRect winRect
			info := struct {
				Size          uint32
				Monitor, Work winRect
				Flags         uint32
			}{}
			info.Size = uint32(unsafe.Sizeof(info))
			monitor, _, _ := monitorVon.Call(s.hwnd, 2) // MONITOR_DEFAULTTONEAREST
			if ok, _, _ := monitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
				t.Fatal("kein Arbeitsbereich")
			}
			if ok, _, _ := pWindowRect.Call(s.hwnd, uintptr(unsafe.Pointer(&fensterRect))); ok == 0 {
				t.Fatal("kein Fensterrechteck")
			}
			w, work := fensterRect, info.Work
			if w.Left < work.Left || w.Top < work.Top || w.Right > work.Right || w.Bottom > work.Bottom {
				t.Errorf("%v: Fenster %+v ragt aus dem Arbeitsbereich %+v", soll, w, work)
			}
			breite := min(int32(dpi.Scale(soll[0], s.dpi)), work.Right-work.Left)
			hoehe := min(int32(dpi.Scale(soll[1], s.dpi)), work.Bottom-work.Top)
			if w.Right-w.Left != breite || w.Bottom-w.Top != hoehe {
				t.Errorf("%v: %dx%d statt %dx%d", soll, w.Right-w.Left, w.Bottom-w.Top, breite, hoehe)
			}
		}
	}
}

// fokusSonde meldet nach jeder Nachricht des Programms, wo der Fokus liegt; „probe_fokus“ setzt ihn vorher.
const fokusSonde = `
window.chrome.webview.addEventListener("message", function (e) {
  var m = JSON.parse(e.data);
  if (m.typ === "probe_fokus") { var k = document.querySelector('[data-befehl="' + m.befehl + '"]'); if (k) { k.focus(); } }
  var a = document.activeElement;
  window.chrome.webview.postMessage("aktiv:" + m.typ + ":" + a.tagName + ":" + (a.dataset.befehl || ""));
});
`

func pruefeKeinVersehentlichesJa(b *probeBed) func(t *testing.T) {
	return func(t *testing.T) {
		dateien := fenster.Speicher(hauptfenster.Seite())
		index := string(dateien["index.html"])
		mitSonde := strings.Replace(index, `<script src="app.js" defer></script>`, `<script src="app.js" defer></script><script src="fokus.js" defer></script>`, 1)
		if mitSonde == index {
			t.Fatal("Einhängepunkt der Sonde fehlt in index.html")
		}
		dateien["index.html"], dateien["fokus.js"] = []byte(mitSonde), []byte(fokusSonde)
		var wartend [][]byte
		s, post, spur := b.oeffneSpeicher(dateien, nil, func() [][]byte { out := wartend; wartend = nil; return out })
		warte := func(sub string) {
			t.Helper()
			if !pump(t, s, 20*time.Second, func() bool { return post.hat(sub) }) {
				t.Fatalf("fehlt %q:\n%s\n%v", sub, spur(), post.alle())
			}
		}
		schicke := func(v any) {
			t.Helper()
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			wartend = append(wartend, raw)
		}
		anzahl := func(befehl string) (n int) {
			for _, m := range post.alle() {
				if strings.Contains(m, `"befehl":"`+befehl+`"`) {
					n++
				}
			}
			return n
		}
		tasten := func() { enterUndLeertaste(t, s) }
		warte(`"befehl":"bereit"`)
		ansicht := hauptfenster.Ansicht{Typ: "ansicht", Stand: "probe", Bild: "startseite", Person: "Testperson", SkripteTitel: "Skripte",
			Skripte: []hauptfenster.Zeile{{Name: "bericht", Knopf: hauptfenster.Knopf{Befehl: "starten", Name: "bericht", Text: "Starten"}}}}
		schicke(ansicht)
		warte("aktiv:ansicht:")

		schicke(map[string]string{"typ": "probe_fokus", "befehl": "starten"})
		warte("aktiv:probe_fokus:BUTTON:starten")
		tasten()
		if anzahl("starten") == 0 {
			t.Fatalf("Kontrolle blind: Tasten erreichen den Knopf nicht: %v", post.alle())
		}

		schicke(map[string]string{"typ": "probe_fokus", "befehl": "starten"})
		schicke(map[string]string{"typ": "vorn"})
		warte("aktiv:vorn:BODY:")
		vorher := anzahl("starten")
		tasten()
		if n := anzahl("starten"); n != vorher {
			t.Errorf("Enter oder Leertaste starten nach „vorn“: %d statt %d in %v", n, vorher, post.alle())
		}

		// Offene Rückfrage: Auch ein auf „Ja“ verschobener Fokus geht beim Nachvornholen verloren.
		ansicht.Stand = "probe-frage"
		ansicht.Frage = &hauptfenster.Frage{Titel: "Abmelden?", Text: "Ein Skript läuft.",
			Ja: hauptfenster.Knopf{Befehl: "ja", Text: "Abmelden"}, Nein: hauptfenster.Knopf{Befehl: "nein", Text: "Angemeldet bleiben", Haupt: true}}
		schicke(ansicht)
		schicke(map[string]string{"typ": "probe_fokus", "befehl": "ja"})
		warte("aktiv:probe_fokus:BUTTON:ja")
		schicke(map[string]string{"typ": "vorn"})
		if !pump(t, s, 20*time.Second, func() bool { return strings.Count(strings.Join(post.alle(), "\n"), "aktiv:vorn:BODY:") >= 2 }) {
			t.Fatalf("Fokus bleibt nach „vorn“: %v", post.alle())
		}
		tasten()
		if anzahl("ja") != 0 {
			t.Errorf("Enter oder Leertaste bestätigen nach „vorn“: %v", post.alle())
		}
	}
}

// standSonde führt die Probe-Aufträge aus und meldet danach: laufende Nummer, Fokus, ob es derselbe gemerkte Knopf ist
// und die Bildlaufposition.
const standSonde = `
window.chrome.webview.addEventListener("message", function (e) {
  var m = JSON.parse(e.data);
  if (m.typ !== "probe") { return; }
  if (m.tun === "fokus") { window.gemerkt = document.querySelector('[data-befehl="' + m.befehl + '"]'); window.gemerkt.focus(); }
  if (m.tun === "oben") { window.scrollTo(0, 0); }
  var a = document.activeElement;
  window.chrome.webview.postMessage("stand:" + m.nr + ":" + a.tagName + ":" + (a.dataset.befehl || "") + ":" + (a === window.gemerkt ? "derselbe" : "anderer") + ":" + Math.round(window.scrollY));
});
`

func pruefeAktualisierung(b *probeBed) func(t *testing.T) {
	return func(t *testing.T) {
		dateien := fenster.Speicher(hauptfenster.Seite())
		index := string(dateien["index.html"])
		mitSonde := strings.Replace(index, `<script src="app.js" defer></script>`, `<script src="app.js" defer></script><script src="stand.js" defer></script>`, 1)
		if mitSonde == index {
			t.Fatal("Einhängepunkt der Sonde fehlt in index.html")
		}
		dateien["index.html"], dateien["stand.js"] = []byte(mitSonde), []byte(standSonde)
		var wartend [][]byte
		s, post, spur := b.oeffneSpeicher(dateien, nil, func() [][]byte { out := wartend; wartend = nil; return out })
		warte := func(sub string) {
			t.Helper()
			if !pump(t, s, 20*time.Second, func() bool { return post.hat(sub) }) {
				t.Fatalf("fehlt %q:\n%s\n%v", sub, spur(), post.alle())
			}
		}
		schicke := func(v any) {
			t.Helper()
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			wartend = append(wartend, raw)
		}
		nr := 0
		// stand schickt einen Probe-Auftrag hinter die schon wartenden Ansichten und liefert „Tag:Befehl:welcher:Bildlauf“.
		stand := func(tun, befehl string) string {
			t.Helper()
			nr++
			schicke(map[string]any{"typ": "probe", "nr": nr, "tun": tun, "befehl": befehl})
			kopf := "stand:" + strconv.Itoa(nr) + ":"
			warte(kopf)
			for _, m := range post.alle() {
				if _, rest, ok := strings.Cut(m, kopf); ok {
					return strings.TrimSuffix(rest, `"`)
				}
			}
			return ""
		}
		gesendet := func() (out []string) {
			for _, m := range post.alle() {
				for _, befehl := range []string{"starten", "lauf_abbrechen", "ja", "nein"} {
					if strings.Contains(m, `"befehl":"`+befehl+`"`) {
						out = append(out, befehl)
					}
				}
			}
			return out
		}
		taste := func(vk, hoch uintptr) {
			pKeybd.Call(vk, 0, hoch, 0)
			pump(t, s, 300*time.Millisecond, nil)
		}

		skripte := make([]hauptfenster.Zeile, 0, 26)
		for i := 0; i < 25; i++ {
			name := "s" + strconv.Itoa(i)
			skripte = append(skripte, hauptfenster.Zeile{Name: name, Knopf: hauptfenster.Knopf{Befehl: "starten", Name: name, Text: "Starten"}})
		}
		skripte = append(skripte, hauptfenster.Zeile{Name: "lang", Knopf: hauptfenster.Knopf{Befehl: "lauf_abbrechen", Name: "lang", Text: "Abbrechen"}})
		ansicht := hauptfenster.Ansicht{Typ: "ansicht", Stand: "probe", Bild: "startseite", Person: "Testperson", SkripteTitel: "Skripte", Skripte: skripte}
		laeuft := func(seit string) {
			ansicht.Skripte[25].Info = "Läuft seit " + seit
			schicke(ansicht)
		}

		warte(`"befehl":"bereit"`)
		laeuft("0:01")
		if got := stand("fokus", "lauf_abbrechen"); !strings.HasPrefix(got, "BUTTON:lauf_abbrechen:derselbe:") || strings.HasSuffix(got, ":0") {
			t.Fatalf("Kontrolle blind: Knopf nicht am Ende der langen Liste fokussiert: %q", got)
		}
		stand("oben", "")
		laeuft("0:02")
		if got := stand("", ""); got != "BUTTON:lauf_abbrechen:derselbe:0" {
			t.Errorf("Aktualisierung ersetzt den Knopf oder verschiebt den Bildlauf: %q", got)
		}

		forceForeground(t, s.hwnd)
		s.chromium.Focus()
		pump(t, s, 300*time.Millisecond, nil)
		// Drücken, Aktualisierung, Loslassen: genau ein Abbrechen.
		stand("fokus", "lauf_abbrechen")
		taste(0x20, 0)
		laeuft("0:03")
		stand("", "")
		taste(0x20, 2)
		if got := gesendet(); !slices.Equal(got, []string{"lauf_abbrechen"}) {
			t.Errorf("Leertaste über eine Aktualisierung: %v", got)
		}

		// Während des Drückens wird aus „Abbrechen“ „Starten“: Das Loslassen löst nichts aus.
		stand("fokus", "lauf_abbrechen")
		vorher := len(gesendet())
		taste(0x20, 0)
		ansicht.Skripte[25] = hauptfenster.Zeile{Name: "lang", Info: "Fertig", Knopf: hauptfenster.Knopf{Befehl: "starten", Name: "lang", Text: "Starten"}}
		schicke(ansicht)
		if got := stand("", ""); !strings.HasPrefix(got, "BODY::") {
			t.Errorf("neuer Knopf hat den Fokus: %q", got)
		}
		taste(0x20, 2)
		taste(0x0D, 0)
		taste(0x0D, 2)
		if got := gesendet(); len(got) != vorher {
			t.Errorf("Knopf mit neuer Bedeutung ausgelöst: %v", got)
		}

		// Offene Rückfrage, deren Text sich ändert: derselbe Knopf behält den Fokus.
		ansicht.Frage = &hauptfenster.Frage{Titel: "Abmelden?", Text: "Ein Skript läuft seit 0:01.",
			Ja: hauptfenster.Knopf{Befehl: "ja", Text: "Abmelden"}, Nein: hauptfenster.Knopf{Befehl: "nein", Text: "Angemeldet bleiben", Haupt: true}}
		schicke(ansicht)
		stand("fokus", "ja")
		ansicht.Frage.Text = "Ein Skript läuft seit 0:02."
		schicke(ansicht)
		if got := stand("", ""); !strings.HasPrefix(got, "BUTTON:ja:derselbe:") {
			t.Errorf("Aktualisierung baut die Rückfrage neu: %q", got)
		}
	}
}

// zeitplanSonde klickt auf Wunsch ein Element an und meldet danach Fokus, Häkchen und den Namen des Fußzeilenknopfs.
const zeitplanSonde = `
window.chrome.webview.addEventListener("message", function (e) {
  var m = JSON.parse(e.data);
  if (m.typ !== "probe") { return; }
  if (m.klick) { document.querySelector(m.klick).click(); }
  setTimeout(function () {
    var a = document.activeElement;
    var an = Array.from(document.querySelectorAll("input:checked")).map(function (i) { return i.value === "on" ? i.dataset.name : i.value; }).join(",");
    var fuss = document.querySelector("footer button");
    window.chrome.webview.postMessage("zp:" + m.nr + ";" + a.tagName + ";" + an + ";" + (fuss ? fuss.getAttribute("aria-label") : ""));
  }, 0);
});
`

func pruefeZeitplaene(b *probeBed) func(t *testing.T) {
	return func(t *testing.T) {
		dateien := fenster.Speicher(hauptfenster.Seite())
		index := string(dateien["index.html"])
		mitSonde := strings.Replace(index, `<script src="app.js" defer></script>`, `<script src="app.js" defer></script><script src="zp.js" defer></script>`, 1)
		if mitSonde == index {
			t.Fatal("Einhängepunkt der Sonde fehlt in index.html")
		}
		dateien["index.html"], dateien["zp.js"] = []byte(mitSonde), []byte(zeitplanSonde)
		var wartend [][]byte
		s, post, spur := b.oeffneSpeicher(dateien, nil, func() [][]byte { out := wartend; wartend = nil; return out })
		warte := func(sub string) {
			t.Helper()
			if !pump(t, s, 20*time.Second, func() bool { return post.hat(sub) }) {
				t.Fatalf("fehlt %q:\n%s\n%v", sub, spur(), post.alle())
			}
		}
		schicke := func(v any) {
			t.Helper()
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			wartend = append(wartend, raw)
		}
		nr := 0
		// zp klickt (oder nicht) und liefert „Tag;Häkchen;Name des Fußzeilenknopfs“.
		zp := func(klick string) string {
			t.Helper()
			nr++
			schicke(map[string]any{"typ": "probe", "nr": nr, "klick": klick})
			kopf := "zp:" + strconv.Itoa(nr) + ";"
			warte(kopf)
			for _, m := range post.alle() {
				if _, rest, ok := strings.Cut(m, kopf); ok {
					return strings.TrimSuffix(rest, `"`)
				}
			}
			return ""
		}
		befehle := func() (out []string) {
			for _, m := range post.alle() {
				if strings.Contains(m, `"befehl":`) && !strings.Contains(m, `"bereit"`) {
					out = append(out, strings.ReplaceAll(m, `\`, ""))
				}
			}
			return out
		}
		gesendet := func(sub string) bool {
			return slices.ContainsFunc(befehle(), func(m string) bool { return strings.Contains(m, sub) })
		}
		tasten := func() { enterUndLeertaste(t, s) }
		warte(`"befehl":"bereit"`)

		schalter := &hauptfenster.Knopf{Befehl: "automatik", Name: "bericht/morgens", Text: "Automatisch ausführen"}
		start := hauptfenster.Ansicht{Typ: "ansicht", Stand: "angemeldet", Bild: "startseite", Person: "Testperson", SkripteTitel: "Skripte",
			Skripte: []hauptfenster.Zeile{{Name: "bericht", Knopf: hauptfenster.Knopf{Befehl: "starten", Name: "bericht", Text: "Starten"},
				Plaene: []hauptfenster.PlanZeile{{Name: "bericht/morgens", Text: "Automatisch ausführen", Info: "werktags um 10:00 Uhr", Schalter: schalter}}}},
			Fern: &hauptfenster.Fern{Text: "Fernstart: mit Rückfrage", Knopf: hauptfenster.Knopf{Befehl: "fern_auf", Text: "Ändern"}}}
		schicke(start)
		if got := zp(`input[data-befehl="automatik"]`); got != "STRONG;;Fernstart ändern" {
			t.Errorf("Häkchen oder Fußzeile: %q", got)
		}
		if !gesendet(`"befehl":"automatik","name":"bericht/morgens"`) {
			t.Errorf("Häkchen meldet nichts: %v", befehle())
		}
		start.Skripte[0].Plaene[0].An = true
		schicke(start)
		if got := zp(""); !strings.Contains(got, ";bericht/morgens;") {
			t.Errorf("Stand des Programms nicht gezeigt: %q", got)
		}

		wahl := func(wert, text string, an bool) hauptfenster.Wahl {
			return hauptfenster.Wahl{Knopf: hauptfenster.Knopf{Befehl: "fern", Name: wert, Text: text}, Info: "Erklärung", An: an}
		}
		fern := hauptfenster.Ansicht{Typ: "ansicht", Stand: "fernstart", Bild: "fernstart", Titel: "Fernstart", Text: "Text",
			Wahl:    []hauptfenster.Wahl{wahl("aus", "Aus", true), wahl("bestaetigen", "Mit Rückfrage", false)},
			Knoepfe: []hauptfenster.Knopf{{Befehl: "fern_zu", Text: "Fertig", Haupt: true}}}
		schicke(fern)
		if got := zp(""); got != "H1;aus;" {
			t.Errorf("Fernstart: Fokus oder Stellung: %q", got)
		}
		vorher := len(befehle())
		tasten()
		if n := len(befehle()); n != vorher {
			t.Errorf("Enter oder Leertaste stellen den Regler: %v", befehle())
		}
		if got := zp(`input[value="bestaetigen"]`); got != "H1;aus;" && got != "INPUT;aus;" {
			t.Errorf("der Regler folgt dem Klick statt dem Programm: %q", got)
		}
		if !gesendet(`"befehl":"fern","name":"bestaetigen"`) {
			t.Errorf("Regler meldet nichts: %v", befehle())
		}
		fern.Wahl[0].An, fern.Wahl[1].An = false, true
		schicke(fern)
		if got := zp(""); !strings.Contains(got, ";bestaetigen;") {
			t.Errorf("neuer Stand nach dem Klick nicht gezeigt: %q", got)
		}

		einw := hauptfenster.Ansicht{Typ: "ansicht", Stand: "einwilligung", Bild: "einwilligung", Titel: "„bericht“ automatisch ausführen?",
			Merkmale: []hauptfenster.Merkmal{{Titel: "Termin", Wert: "werktags um 10:00 Uhr"}}, Text: "Text",
			Knoepfe: []hauptfenster.Knopf{{Befehl: "einschalten", Name: "bericht/morgens/x", Text: "Einschalten", Haupt: true}, {Befehl: "nein", Text: "Abbrechen"}}}
		schicke(einw)
		if got := zp(""); got != "H1;;" {
			t.Errorf("Einwilligung: Fokus %q", got)
		}
		tasten()
		if gesendet(`"befehl":"einschalten"`) {
			t.Errorf("Enter oder Leertaste schalten ein: %v", befehle())
		}
		zp(`button[data-befehl="einschalten"]`)
		if !gesendet(`"befehl":"einschalten","name":"bericht/morgens/x"`) {
			t.Errorf("Einschalten meldet nichts: %v", befehle())
		}
	}
}

// lageSonde misst die Seite; sie steht auch hinter der Frage, ob etwas über sie hinausragt oder verdeckt ist.
const lageSonde = `
window.chrome.webview.addEventListener("message", function (e) {
  var m = JSON.parse(e.data);
  if (m.typ !== "probe") { return; }
  setTimeout(function () {
    var de = document.documentElement, seite = document.getElementById("seite"), aus = "";
    var mitte = function (x) { var r = x.getBoundingClientRect(); return r.top + r.height / 2; };
    if (m.tun === "mass") {
      aus = String(Math.round(de.scrollHeight - Math.max(seite.offsetHeight, de.clientHeight)));
    } else if (m.tun === "fokus") {
      var verdeckt = [], alle = Array.from(seite.querySelectorAll("button, input"));
      window.scrollTo(0, 0);
      alle.forEach(function (x) {
        if (x.closest("footer")) { return; }
        x.focus();
        var fuss = seite.querySelector("footer").getBoundingClientRect();
        if (x.getBoundingClientRect().bottom > fuss.top + 0.5) { verdeckt.push(x.dataset.name); }
      });
      aus = alle.length + " " + verdeckt.join(",");
    } else if (m.tun === "namen") {
      aus = Array.from(seite.querySelectorAll('input[type="checkbox"]')).map(function (i) { return i.getAttribute("aria-label"); }).join("|");
    } else if (m.tun === "lage") {
      aus = Array.from(seite.querySelectorAll("li")).map(function (li) {
        var name = li.querySelector(".was span"), k = li.querySelector(":scope > button").getBoundingClientRect();
        return Math.round(mitte(name) - (k.top + k.height / 2)) + ":" + Math.round(k.top - li.getBoundingClientRect().top);
      }).join(" ");
    }
    window.chrome.webview.postMessage("lg:" + m.nr + ";" + aus);
  }, 0);
});
`

func pruefeLage(b *probeBed) func(t *testing.T) {
	return func(t *testing.T) {
		dateien := fenster.Speicher(hauptfenster.Seite())
		index := string(dateien["index.html"])
		mitSonde := strings.Replace(index, `<script src="app.js" defer></script>`, `<script src="app.js" defer></script><script src="lg.js" defer></script>`, 1)
		if mitSonde == index {
			t.Fatal("Einhängepunkt der Sonde fehlt in index.html")
		}
		dateien["index.html"], dateien["lg.js"] = []byte(mitSonde), []byte(lageSonde)
		var wartend [][]byte
		s, post, spur := b.oeffneSpeicher(dateien, nil, func() [][]byte { out := wartend; wartend = nil; return out })
		warte := func(sub string) {
			t.Helper()
			if !pump(t, s, 20*time.Second, func() bool { return post.hat(sub) }) {
				t.Fatalf("fehlt %q:\n%s\n%v", sub, spur(), post.alle())
			}
		}
		schicke := func(v any) {
			t.Helper()
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			wartend = append(wartend, raw)
		}
		nr := 0
		frage := func(tun string) string {
			t.Helper()
			nr++
			schicke(map[string]any{"typ": "probe", "nr": nr, "tun": tun})
			kopf := "lg:" + strconv.Itoa(nr) + ";"
			warte(kopf)
			for _, m := range post.alle() {
				if _, rest, ok := strings.Cut(m, kopf); ok {
					return rest
				}
			}
			return ""
		}
		warte(`"befehl":"bereit"`)

		haken := func(name, info string, an bool) hauptfenster.PlanZeile {
			return hauptfenster.PlanZeile{Name: name, Text: "Automatisch ausführen", Info: info, An: an,
				Schalter: &hauptfenster.Knopf{Befehl: "automatik", Name: name, Text: "Automatisch ausführen"}}
		}
		zeile := func(name string, plaene ...hauptfenster.PlanZeile) hauptfenster.Zeile {
			return hauptfenster.Zeile{Name: name, Info: "Dauert bis zu 10 Minuten", Plaene: plaene,
				Knopf: hauptfenster.Knopf{Befehl: "starten", Name: name, Text: "Starten"}}
		}
		start := hauptfenster.Ansicht{Typ: "ansicht", Stand: "angemeldet", Bild: "startseite", Person: "Testperson", SkripteTitel: "Skripte",
			AppsTitel: "Apps", Apps: []hauptfenster.Zeile{{Name: "belege", Knopf: hauptfenster.Knopf{Befehl: "app_oeffnen", Name: "belege", Text: "Öffnen"}}},
			Skripte: []hauptfenster.Zeile{zeile("bericht",
				haken("bericht/morgens", "· werktags um 10:00 Uhr, nächster Termin heute, 10:00 Uhr", true),
				haken("bericht/abends", "täglich um 18:00 Uhr", false))},
			Fern: &hauptfenster.Fern{Text: "Fernstart: mit Rückfrage", Knopf: hauptfenster.Knopf{Befehl: "fern_auf", Text: "Ändern"}}}
		schicke(start)
		want := "bericht: Automatisch ausführen · werktags um 10:00 Uhr, nächster Termin heute, 10:00 Uhr|" +
			"bericht: Automatisch ausführen täglich um 18:00 Uhr"
		if got := frage("namen"); got != want {
			t.Errorf("Namen der Häkchen beim Vorlesen: %q", got)
		}
		// Je Zeile „Abstand Namensmitte–Knopfmitte:Knopf unter dem Zeilenrand“: App-Zeile wie bisher mittig, beim
		// Skript mit Zeitplänen der Knopf oben neben dem Namen.
		lagen := strings.Fields(frage("lage"))
		if len(lagen) != 2 {
			t.Fatal(lagen)
		}
		for i, l := range lagen {
			abstand, oben, _ := strings.Cut(l, ":")
			a, err1 := strconv.Atoi(abstand)
			o, err2 := strconv.Atoi(oben)
			if err1 != nil || err2 != nil || a < -22 || a > 22 || o > 12 || i == 0 && (a < -3 || a > 3) {
				t.Errorf("Zeile %d: Knopf nicht neben dem Namen: %s", i, l)
			}
		}

		for i := range 14 {
			start.Skripte = append(start.Skripte, zeile("skript"+strconv.Itoa(i)))
		}
		schicke(start)
		if got := frage("fokus"); !strings.HasSuffix(got, " ") || strings.HasPrefix(got, "0 ") {
			t.Errorf("Fokus hinter der Fußzeile: %q", got)
		}

		einw := hauptfenster.Ansicht{Typ: "ansicht", Stand: "einwilligung", Bild: "einwilligung", Titel: "„bericht“ automatisch ausführen?",
			Merkmale: []hauptfenster.Merkmal{{Titel: "Termin", Wert: "werktags um 10:00 Uhr"}}, Text: "Text",
			Knoepfe: []hauptfenster.Knopf{{Befehl: "einschalten", Name: "x", Text: "Einschalten", Haupt: true}, {Befehl: "nein", Text: "Abbrechen"}}}
		wahl := hauptfenster.Ansicht{Typ: "ansicht", Stand: "fernstart", Bild: "fernstart", Titel: "Fernstart", Text: "Text",
			Wahl:    []hauptfenster.Wahl{{Knopf: hauptfenster.Knopf{Befehl: "fern", Name: "aus", Text: "Aus"}, Info: "Erklärung", An: true}},
			Knoepfe: []hauptfenster.Knopf{{Befehl: "fern_zu", Text: "Fertig", Haupt: true}}}
		for name, a := range map[string]hauptfenster.Ansicht{"Einwilligung": einw, "Fernstart": wahl} {
			schicke(a)
			if got := frage("mass"); got != "0" {
				t.Errorf("%s ist %s Pixel höher als nötig", name, got)
			}
		}
	}
}

// enterUndLeertaste drückt beide Tasten wirklich, mit dem Fokus des Systems in der Oberfläche.
func enterUndLeertaste(t *testing.T, s *Surface) {
	t.Helper()
	forceForeground(t, s.hwnd)
	s.chromium.Focus()
	pump(t, s, 300*time.Millisecond, nil)
	for _, vk := range []uintptr{0x0D, 0x20} { // Enter, Leertaste
		pKeybd.Call(vk, 0, 0, 0)
		pump(t, s, 50*time.Millisecond, nil)
		pKeybd.Call(vk, 0, 2, 0)
		pump(t, s, 300*time.Millisecond, nil)
	}
	pump(t, s, time.Second, nil)
}

// kastenSonde liefert „Fokus;Namen der Knöpfe im Kasten;Kasten ganz oben;Ansage“.
const kastenSonde = `
window.chrome.webview.addEventListener("message", function (e) {
  var m = JSON.parse(e.data);
  if (m.typ !== "probe") { return; }
  var seite = document.getElementById("seite"), ansage = document.getElementById("ansage");
  if (m.tun === "fokus") { seite.querySelector('[data-befehl="angebot_starten"]').focus(); }
  if (m.tun === "klick") { seite.querySelector('[data-befehl="angebot_starten"]').click(); }
  if (m.tun === "still") { ansage.textContent = ""; }
  setTimeout(function () {
    var a = document.activeElement, oben = seite.querySelector(".inhalt > :first-child");
    var namen = Array.from(seite.querySelectorAll(".rueckfrage button")).map(function (k) { return k.getAttribute("aria-label"); });
    window.chrome.webview.postMessage("rf:" + m.nr + ";" + a.tagName + ":" + (a.dataset.befehl || "") + ";" + namen.join("|") + ";" +
      !!(oben && oben.classList.contains("rueckfrage")) + ";" + ansage.textContent.replace(/\s+/g, " "));
  }, 0);
});
`

func pruefeKasten(b *probeBed) func(t *testing.T) {
	return func(t *testing.T) {
		dateien := fenster.Speicher(hauptfenster.Seite())
		index := string(dateien["index.html"])
		mitSonde := strings.Replace(index, `<script src="app.js" defer></script>`, `<script src="app.js" defer></script><script src="rf.js" defer></script>`, 1)
		if mitSonde == index {
			t.Fatal("Einhängepunkt der Sonde fehlt in index.html")
		}
		dateien["index.html"], dateien["rf.js"] = []byte(mitSonde), []byte(kastenSonde)
		var wartend [][]byte
		s, post, spur := b.oeffneSpeicher(dateien, nil, func() [][]byte { out := wartend; wartend = nil; return out })
		warte := func(sub string) {
			t.Helper()
			if !pump(t, s, 20*time.Second, func() bool { return post.hat(sub) }) {
				t.Fatalf("fehlt %q:\n%s\n%v", sub, spur(), post.alle())
			}
		}
		schicke := func(v any) {
			t.Helper()
			raw, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			wartend = append(wartend, raw)
		}
		nr := 0
		lies := func(tun string) string {
			t.Helper()
			nr++
			schicke(map[string]any{"typ": "probe", "nr": nr, "tun": tun})
			kopf := "rf:" + strconv.Itoa(nr) + ";"
			warte(kopf)
			for _, m := range post.alle() {
				if _, rest, ok := strings.Cut(m, kopf); ok {
					return rest
				}
			}
			return ""
		}
		befehle := func() (out []string) {
			for _, m := range post.alle() {
				if strings.Contains(m, `"befehl":`) && !strings.Contains(m, `"bereit"`) {
					out = append(out, m)
				}
			}
			return out
		}
		warte(`"befehl":"bereit"`)

		ansicht := func(seit, frage string) hauptfenster.Ansicht {
			a := hauptfenster.Ansicht{Typ: "ansicht", Stand: "angemeldet", Bild: "startseite", Person: "Testperson", Seit: seit, SkripteTitel: "Skripte",
				Skripte: []hauptfenster.Zeile{{Name: "abgleich", Knopf: hauptfenster.Knopf{Befehl: "starten", Name: "abgleich", Text: "Starten"}}}}
			if frage != "" {
				a.Rueckfrage = &hauptfenster.FensterFrage{Nummer: frage, Skript: "abgleich", Titel: "„abgleich“ jetzt starten?",
					Text: "Ihre KI möchte.\n\nOhne Antwort verfällt sie.",
					Ja:   hauptfenster.Knopf{Befehl: "angebot_starten", Name: frage, Text: "Starten", Haupt: true},
					Nein: hauptfenster.Knopf{Befehl: "angebot_ablehnen", Name: frage, Text: "Ablehnen"}}
			}
			return a
		}
		const namen = "abgleich: Starten|abgleich: Ablehnen"
		const ansage = "„abgleich“ jetzt starten? Ihre KI möchte. Ohne Antwort verfällt sie."
		schicke(ansicht("eins", "A1"))
		if got := lies(""); got != "STRONG:;"+namen+";true;"+ansage {
			t.Errorf("erschienen: %q", got)
		}
		enterUndLeertaste(t, s)
		lies("still")
		schicke(ansicht("zwei", "A1"))
		if got := lies(""); got != "STRONG:;"+namen+";true;" {
			t.Errorf("noch einmal angesagt: %q", got)
		}
		if got := lies("fokus"); !strings.HasPrefix(got, "BUTTON:angebot_starten;") {
			t.Fatalf("Knopf nicht erreichbar: %q", got)
		}
		schicke(ansicht("drei", ""))
		if got := lies(""); !strings.HasPrefix(got, "STRONG:;;false;") {
			t.Errorf("verschwunden mit Fokus darin: %q", got)
		}
		enterUndLeertaste(t, s)
		if n := befehle(); len(n) != 0 {
			t.Errorf("ohne Tab ausgelöst: %v", n)
		}
		schicke(ansicht("vier", "A2"))
		if got := lies(""); got != "STRONG:;"+namen+";true;"+ansage {
			t.Errorf("neues Angebot: %q", got)
		}
		lies("klick")
		if got := befehle(); len(got) != 1 || !strings.Contains(got[0], `"befehl":"angebot_starten"`) || !strings.Contains(got[0], `"name":"A2"`) {
			t.Errorf("Klick: %v", got)
		}
		lies("fokus")
		schicke(map[string]any{"typ": "vorn"})
		if got := lies(""); !strings.HasPrefix(got, "BODY:;") {
			t.Errorf("nach vorn mit Fokus: %q", got)
		}
	}
}
