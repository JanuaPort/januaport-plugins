package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	panel "github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

const (
	persToken   = "jnpt_synthetisch-persoenlich"
	persKennung = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	persKlick   = "ABCDEFGHIJKLMNOPQRSTUVWXY2"
)

type anfrage struct {
	at     time.Time
	method string
	path   string
	auth   string
	body   string
}

// kern ist die Attrappe der Anlage mit den Routen der PC-Anmeldung und der persönlichen Geräteroutine.
type kern struct {
	t       *testing.T
	s       *httptest.Server
	mu      sync.Mutex
	log     []anfrage
	signed  SignedManifest
	pubkey  []byte
	ablauf  time.Time
	antwort func(path string, w http.ResponseWriter) bool // true: selbst beantwortet
}

func neuerKern(t *testing.T) *kern {
	t.Helper()
	m := l1Manifest()
	m.Pins[0].Schedules = []Schedule{{Name: "jede-minute", Cron: "* * * * *", TZ: "UTC", Input: json.RawMessage(`{}`)}}
	signed, cred := l1Sign(t, encode(m), m.DeviceID)
	k := &kern{t: t, signed: signed, pubkey: cred.Pubkey, ablauf: time.Now().Add(12 * time.Hour).UTC().Truncate(time.Second)}
	k.s = httptest.NewTLSServer(http.HandlerFunc(k.serve))
	t.Cleanup(k.s.Close)
	return k
}

func (k *kern) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/api/device/v1/")
	k.mu.Lock()
	k.log = append(k.log, anfrage{time.Now(), r.Method, path, r.Header.Get("Authorization"), string(body)})
	antwort := k.antwort
	k.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if antwort != nil && antwort(path, w) {
		return
	}
	switch path {
	case "anmeldung/laeufer":
		json.NewEncoder(w).Encode(map[string]any{"device_id": "aaaaaaaaaaaaaaaa", "token": persToken, "expires_at": k.ablauf.Format(time.RFC3339), "anlage_pubkey": base64.StdEncoding.EncodeToString(k.pubkey)})
	case "config":
		io.WriteString(w, `{"contract":5,"device":{"id":"aaaaaaaaaaaaaaaa","name":"pc-aaaaaaaaaaaaaaaa","kind":"workstation"},"start_policy":{"mode":"always","idle_minutes":10},"heartbeat_s":60,"poll_hold_s":25}`)
	case "manifest":
		json.NewEncoder(w).Encode(k.signed)
	case "heartbeat":
		io.WriteString(w, `{"cancel":[],"manifest_seq_current":0}`) // kein Nachhol-Abgleich
	case "jobs/claim":
		w.WriteHeader(204)
	default:
		w.WriteHeader(404)
		io.WriteString(w, `{"error":{"class":"not_found","message":"x"}}`)
	}
}

func (k *kern) anfragen(path string) []anfrage {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []anfrage
	for _, a := range k.log {
		if path == "" || a.path == path {
			out = append(out, a)
		}
	}
	return out
}

func (k *kern) setze(f func(path string, w http.ResponseWriter) bool) {
	k.mu.Lock()
	k.antwort = f
	k.mu.Unlock()
}

func (k *kern) ca() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: k.s.Certificate().Raw})
}

type persBed struct {
	t       *testing.T
	p       *Persoenlich
	kern    *kern
	root    string
	vorgabe string
	stop    func()
	// schreibfehler lässt das Schreiben jedes Inhalts scheitern, für den er wahr ist.
	schreibfehler atomic.Pointer[func([]byte) bool]
}

// fehlerChiffre ist testCipher mit einem Schreibfehler zur Wahl.
type fehlerChiffre struct {
	testCipher
	bed *persBed
}

func (c fehlerChiffre) Seal(b []byte) ([]byte, error) {
	if f := c.bed.schreibfehler.Load(); f != nil && (*f)(b) {
		return nil, errors.New("Platte voll")
	}
	return c.testCipher.Seal(b)
}

func neuesPersBed(t *testing.T) *persBed {
	t.Helper()
	b := &persBed{t: t, kern: neuerKern(t), root: t.TempDir()}
	b.p = b.neu()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = b.p.Run(ctx) }()
	b.stop = func() { cancel(); <-done }
	t.Cleanup(b.stop)
	return b
}

func (b *persBed) neu() *Persoenlich {
	b.t.Helper()
	p, err := NewPersoenlich(PersoenlichConfig{
		Oeffnen:  func() (*State, error) { return OpenState(b.root, fehlerChiffre{bed: b}) },
		Behalten: "instance.lock",
		Vorgabe:  func() (string, error) { return b.vorgabe, nil },
		Konto:    func() (string, error) { return "own", nil },
		Bau: func(st *State, c Credential) *Engine {
			return &Engine{Session: func() (Session, error) { return Session{Active: true, Account: "own"}, nil }}
		},
		Version: "test",
		CA:      b.kern.ca(),
	})
	if err != nil {
		b.t.Fatal(err)
	}
	return p
}

// sage schickt eine Nachricht über die Pipe und liefert die erste Antwort samt ihren Bytes.
func (b *persBed) sage(m any) (panel.Message, string) {
	b.t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		b.t.Fatal(err)
	}
	var in, out bytes.Buffer
	var head [4]byte
	binary.BigEndian.PutUint32(head[:], uint32(len(raw)))
	in.Write(head[:])
	in.Write(raw)
	b.p.HandlePanel(context.Background(), &in, &out)
	reply, err := panel.ReadFrame(&out)
	if err != nil {
		b.t.Fatal("keine Antwort", err)
	}
	got, err := panel.DecodeServer(reply)
	if err != nil {
		b.t.Fatal(err, string(reply))
	}
	return got, string(reply)
}

func (b *persBed) status() panel.Message {
	m, _ := b.sage(panel.Message{Type: "status"})
	return m
}

func (b *persBed) anmelden() panel.Message {
	b.t.Helper()
	bereit, _ := b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: b.kern.s.URL})
	if bereit.Type != "anmeldung_bereit" {
		b.t.Fatal("nicht bereit", bereit.Type, bereit.Code)
	}
	m, _ := b.sage(panel.Message{Type: "anmeldung_fertig", Kennung: persKennung})
	if m.Type != "zustand" || m.Modus != panel.ModusPersoenlich {
		b.t.Fatal("Anmeldung", m.Type, m.Code, m.Modus)
	}
	return m
}

func (b *persBed) warte(was string, ok func() bool) {
	b.t.Helper()
	bis := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(bis) {
			b.t.Fatal("Zeitüberschreitung:", was)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (b *persBed) dateien() []string {
	b.t.Helper()
	entries, err := os.ReadDir(b.root)
	if err != nil {
		b.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestPersoenlichWartetOhneKopplung(t *testing.T) {
	b := neuesPersBed(t)
	m := b.status()
	if m.Type != "zustand" || m.Modus != panel.ModusWartet || m.Zustand != "arbeitet" || m.Beschaeftigt || m.Netz || len(m.Setups) != 0 || m.Adresse != "" || m.AdresseFest || m.Frueher {
		t.Fatalf("%+v", m)
	}
	time.Sleep(1200 * time.Millisecond)
	if n := len(b.kern.anfragen("")); n != 0 {
		t.Fatal("ohne Anmeldung gefragt", n)
	}
	for _, c := range []panel.Message{{Type: "lauf_abholen", Einmalschluessel: persKlick}, {Type: "anmeldung_fertig", Kennung: persKennung}, {Type: "setup_start", Pin: "p", Setup: "s"}} {
		if m, _ := b.sage(c); m.Type != "fehler" || m.Code != "abgewiesen" {
			t.Fatal(c.Type, m.Type, m.Code)
		}
	}
}

// A12b: Der Läufer prüft die Adresse selbst und nimmt die der IT.
func TestPersoenlichAdresse(t *testing.T) {
	b := neuesPersBed(t)
	for _, adresse := range []string{"http://anlage.example", "anlage.example", "https://u@anlage.example.com"} {
		if m, _ := b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: adresse}); m.Type != "fehler" || m.Code != "adresse" {
			t.Fatal(adresse, m.Type, m.Code)
		}
	}
	m, _ := b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: "https://Anlage.Example/"})
	if m.Type != "anmeldung_bereit" || m.Adresse != "https://anlage.example" || len(m.Pruefwert) != 43 {
		t.Fatal(m.Type, m.Code, m.Adresse)
	}
	b.vorgabe = "https://it.example"
	if s := b.status(); s.Adresse != "https://it.example" || !s.AdresseFest || s.Frueher {
		t.Fatalf("Vorgabe nicht gemeldet: %+v", s)
	}
	if m, _ = b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: "https://boese.example"}); m.Type != "fehler" || m.Code != "adresse" {
		t.Fatal("Vorgabe umgangen", m.Type, m.Code)
	}
	if m, _ = b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: "https://it.example"}); m.Type != "anmeldung_bereit" {
		t.Fatal(m.Type, m.Code)
	}
	b.vorgabe = "http://it.example"
	if m, _ = b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: "https://it.example"}); m.Type != "fehler" || m.Code != "adresse" {
		t.Fatal("kaputte Vorgabe geöffnet", m.Type, m.Code)
	}
	if n := len(b.kern.anfragen("")); n != 0 {
		t.Fatal("Vorbereiten fragt das Netz", n)
	}
}

// E10: Der Läufer holt das Token selbst, mit dem Geheimnis, dessen Prüfwert das Fenster an den Kern gab.
func TestPersoenlichHoltTokenSelbst(t *testing.T) {
	b := neuesPersBed(t)
	bereit, _ := b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: b.kern.s.URL})
	antwort, raw := b.sage(panel.Message{Type: "anmeldung_fertig", Kennung: persKennung})
	if antwort.Type != "zustand" || antwort.Modus != panel.ModusPersoenlich || antwort.Adresse != b.kern.s.URL {
		t.Fatal(antwort.Type, antwort.Code, antwort.Modus)
	}
	calls := b.kern.anfragen("anmeldung/laeufer")
	if len(calls) != 1 || calls[0].method != "POST" || calls[0].auth != "" {
		t.Fatalf("%+v", calls)
	}
	var body map[string]string
	if json.Unmarshal([]byte(calls[0].body), &body) != nil || len(body) != 2 || body["kennung"] != persKennung || len(body["geheimnis"]) != 43 {
		t.Fatal("Körper", calls[0].body)
	}
	sum := sha256.Sum256([]byte(body["geheimnis"]))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != bereit.Pruefwert {
		t.Fatal("Prüfwert passt nicht zum Geheimnis")
	}
	for _, geheim := range []string{persToken, body["geheimnis"]} {
		if strings.Contains(raw, geheim) {
			t.Fatal("Geheimnis in der Pipe")
		}
	}
	var c Credential
	st, err := OpenState(b.root, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Load("credential", &c); err != nil || !c.Personal || c.Token != persToken || c.DeviceID != "aaaaaaaaaaaaaaaa" || c.Trust.URL != b.kern.s.URL || c.ExpiresAt != b.kern.ablauf.Format(time.RFC3339) {
		t.Fatal("Ablage wie bei der Kopplung", err)
	}
	// Das Geheimnis ist verbraucht.
	if m, _ := b.sage(panel.Message{Type: "anmeldung_fertig", Kennung: persKennung}); m.Type != "fehler" || m.Code != "abgewiesen" {
		t.Fatal(m.Type, m.Code)
	}
	if len(b.kern.anfragen("anmeldung/laeufer")) != 1 {
		t.Fatal("zweite Abholung")
	}
	// A12b: Während einer Sitzung nimmt der Läufer keine Adresse an.
	if m, _ := b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: "https://boese.example"}); m.Type != "fehler" || m.Code != "abgewiesen" {
		t.Fatal(m.Type, m.Code)
	}
	if b.status().Adresse != b.kern.s.URL {
		t.Fatal("Adresse während der Sitzung geändert")
	}
}

func TestPersoenlichAbholungAbgewiesen(t *testing.T) {
	b := neuesPersBed(t)
	b.kern.setze(func(path string, w http.ResponseWriter) bool {
		if path != "anmeldung/laeufer" {
			return false
		}
		w.WriteHeader(403)
		io.WriteString(w, `{"error":{"class":"kein_zugriff","message":"x"}}`)
		return true
	})
	b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: b.kern.s.URL})
	if m, _ := b.sage(panel.Message{Type: "anmeldung_fertig", Kennung: persKennung}); m.Type != "fehler" || m.Code != "abgewiesen" {
		t.Fatal(m.Type, m.Code)
	}
	if b.status().Modus != panel.ModusWartet {
		t.Fatal("trotzdem angemeldet")
	}
	if slices.Contains(b.dateien(), "credential") {
		t.Fatal("Zugangsdaten abgelegt")
	}
}

// E3: Kein eigener Claim und kein Zeitplan; genau der Klick holt genau einen Lauf.
func TestPersoenlichClaimNurMitEinmalschluessel(t *testing.T) {
	b := neuesPersBed(t)
	b.anmelden()
	b.warte("Sync", func() bool { return len(b.kern.anfragen("manifest")) > 0 })
	time.Sleep(1500 * time.Millisecond)
	if n := len(b.kern.anfragen("jobs/claim")); n != 0 {
		t.Fatal("eigener Claim", n)
	}
	// Der Zeitplan „jede Minute“ löste sonst den Vor-Abgleich aus (ein zweiter Konfigurationsabruf).
	if n := len(b.kern.anfragen("config")); n != 1 {
		t.Fatal("Zeitplanpfad läuft", n)
	}
	if m, _ := b.sage(panel.Message{Type: "lauf_abholen", Einmalschluessel: persKlick}); m.Type != "zustand" {
		t.Fatal(m.Type, m.Code)
	}
	b.warte("Claim", func() bool { return len(b.kern.anfragen("jobs/claim")) == 1 })
	claim := b.kern.anfragen("jobs/claim")[0]
	if claim.body != `{"einmalschluessel":"`+persKlick+`"}` || claim.auth != "Bearer "+persToken {
		t.Fatal(claim.body)
	}
	time.Sleep(1200 * time.Millisecond)
	if n := len(b.kern.anfragen("jobs/claim")); n != 1 {
		t.Fatal("zweiter Claim", n)
	}
	if len(b.kern.anfragen("runs/start")) != 0 || len(b.kern.anfragen("runs/result")) != 0 {
		t.Fatal("Zeitplanlauf")
	}
}

// „401 beendet die Sitzung sofort“: gleich welcher Klasse, und danach geht nichts mehr mit dem alten Token hinaus.
func TestPersoenlich401BeendetSitzung(t *testing.T) {
	b := neuesPersBed(t)
	var erst sync.Once
	var um time.Time
	b.kern.setze(func(path string, w http.ResponseWriter) bool {
		if path != "heartbeat" {
			return false
		}
		erst.Do(func() { um = time.Now() })
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"class":"unauthorized","message":"x"}}`)
		return true
	})
	b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: b.kern.s.URL})
	b.sage(panel.Message{Type: "anmeldung_fertig", Kennung: persKennung})
	b.warte("Sitzungsende", func() bool { return b.status().Modus == panel.ModusWartet })
	time.Sleep(1200 * time.Millisecond)
	for _, a := range b.kern.anfragen("") {
		if a.auth != "" && a.at.After(um.Add(500*time.Millisecond)) {
			t.Fatal("Anfrage nach 401", a.path)
		}
	}
	for _, name := range []string{"credential", "manifest"} {
		if slices.Contains(b.dateien(), name) {
			t.Fatal("Personendaten geblieben", name)
		}
	}
}

// E8: Abmelden löscht alles Personenbezogene; Anhalten am Gerät überlebt den Personenwechsel.
func TestPersoenlichAbmelden(t *testing.T) {
	b := neuesPersBed(t)
	if err := os.WriteFile(b.root+"/instance.lock", nil, 0600); err != nil {
		t.Fatal(err)
	}
	b.anmelden()
	b.warte("Sync", func() bool { return slices.Contains(b.dateien(), "manifest") })
	if err := os.MkdirAll(b.root+"/webview/kasse/profil", 0700); err != nil {
		t.Fatal(err)
	}
	if m, _ := b.sage(panel.Message{Type: "anhalten"}); m.Zustand != "angehalten" {
		t.Fatal(m.Zustand)
	}
	m, _ := b.sage(panel.Message{Type: "abmelden"})
	if m.Type != "zustand" || m.Modus != panel.ModusWartet || m.Zustand != "angehalten" || m.Adresse != b.kern.s.URL || m.AdresseFest || !m.Frueher {
		t.Fatalf("%+v", m)
	}
	for _, name := range b.dateien() {
		if !slices.Contains([]string{"instance.lock", "halt", "clock", "anlage", "runner.log"}, name) {
			t.Fatal("geblieben", name)
		}
	}
	if !slices.Contains(b.dateien(), "instance.lock") {
		t.Fatal("Sperrdatei gelöscht")
	}
	// Eine neue Anmeldung läuft danach wie die erste.
	b.anmelden()
}

// Scheitert nach dem Gerätetoken noch ein Schreiben, bleibt nichts von der Person liegen (E8).
func TestPersoenlichSchreibfehlerBeimAnmelden(t *testing.T) {
	for name, trifft := range map[string]func([]byte) bool{
		"Zugang":  func(b []byte) bool { return bytes.Contains(b, []byte(persToken)) },
		"Adresse": func(b []byte) bool { return bytes.HasPrefix(b, []byte(`"https://`)) },
	} {
		t.Run(name, func(t *testing.T) {
			b := neuesPersBed(t)
			if bereit, _ := b.sage(panel.Message{Type: "anmeldung_vorbereiten", Adresse: b.kern.s.URL}); bereit.Type != "anmeldung_bereit" {
				t.Fatal(bereit.Type, bereit.Code)
			}
			b.schreibfehler.Store(&trifft)
			if m, _ := b.sage(panel.Message{Type: "anmeldung_fertig", Kennung: persKennung}); m.Type != "fehler" || m.Code != "stoerung" {
				t.Fatal(m.Type, m.Code, m.Modus)
			}
			for _, datei := range b.dateien() {
				if !slices.Contains([]string{"instance.lock", "halt", "clock", "anlage", "runner.log"}, datei) {
					t.Error("geblieben", datei)
				}
			}
			if m := b.status(); m.Modus != panel.ModusWartet {
				t.Error("Sitzung trotz Schreibfehler", m.Modus)
			}
			// Danach läuft die nächste Anmeldung wie die erste.
			b.schreibfehler.Store(nil)
			b.anmelden()
		})
	}
}

// Ein Neustart des Läufers beendet die Sitzung; eine Kopplung rührt er nie an (A12c).
func TestPersoenlichNeustartRaeumt(t *testing.T) {
	b := neuesPersBed(t)
	b.anmelden()
	b.warte("Sync", func() bool { return slices.Contains(b.dateien(), "manifest") })
	b.stop()
	b.p = b.neu()
	if slices.Contains(b.dateien(), "credential") || slices.Contains(b.dateien(), "manifest") {
		t.Fatal("alte Sitzung liegt noch", b.dateien())
	}
	st, err := OpenState(t.TempDir(), testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Save("credential", Credential{DeviceID: "gekoppelt", Token: "jnpt_synthetic"}); err != nil {
		t.Fatal(err)
	}
	_, err = NewPersoenlich(PersoenlichConfig{Oeffnen: func() (*State, error) { return OpenState(st.Root, testCipher{}) }})
	if err == nil {
		t.Fatal("Kopplung als persönlich geöffnet")
	}
	if _, err = os.Stat(st.Root + "/credential"); err != nil {
		t.Fatal("Kopplung gelöscht", err)
	}
}

// A12c: Am gekoppelten Gerät weist der Läufer jede Anmeldung ab.
func TestGekoppeltWeistAnmeldungAb(t *testing.T) {
	b := pipeBed(t)
	for _, raw := range []string{
		`{"type":"anmeldung_vorbereiten","adresse":"https://anlage.example"}`,
		`{"type":"anmeldung_fertig","kennung":"` + persKennung + `"}`,
	} {
		if m := panelRaw(t, b.engine, raw); m.Type != "fehler" || m.Code != "gekoppelt" {
			t.Fatal(raw, m.Type, m.Code)
		}
	}
	for _, raw := range []string{`{"type":"lauf_abholen","einmalschluessel":"` + persKlick + `"}`, `{"type":"abmelden"}`, `{"type":"neu_laden"}`} {
		if m := panelRaw(t, b.engine, raw); m.Type != "fehler" || m.Code != "abgewiesen" {
			t.Fatal(raw, m.Type, m.Code)
		}
	}
	if m := panelRaw(t, b.engine, `{"type":"status"}`); m.Modus != "" || m.Adresse != "" {
		t.Fatal("gekoppelter Zustand trägt neue Felder")
	}
}

func persAPI(t *testing.T, k *kern, ablauf time.Time, ende func() error) *API {
	t.Helper()
	a, err := NewAPI(Trust{URL: k.s.URL, CA: k.ca()}, persToken, ende)
	if err != nil {
		t.Fatal(err)
	}
	a.Persoenlich(ablauf)
	t.Cleanup(a.Close)
	return a
}

// Das Ende der Sitzung: Danach geht keine Anfrage mit dem alten Token mehr hinaus.
func TestPersoenlichAPINachAblauf(t *testing.T) {
	k := neuerKern(t)
	beendet := 0
	a := persAPI(t, k, time.Now().Add(-time.Second), func() error { beendet++; return nil })
	if _, err := a.Config(context.Background()); err != ErrRevoked {
		t.Fatal(err)
	}
	if len(k.anfragen("")) != 0 || beendet == 0 {
		t.Fatal(len(k.anfragen("")), beendet)
	}
}

// „429 wartet Retry-After“: Auch die nächste, andere Anfrage wartet.
func TestPersoenlichAPI429Wartet(t *testing.T) {
	k := neuerKern(t)
	var erst sync.Once
	k.setze(func(path string, w http.ResponseWriter) bool {
		done := false
		erst.Do(func() {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"class":"rate_limited","message":"x"}}`)
			done = true
		})
		return done
	})
	a := persAPI(t, k, time.Now().Add(time.Hour), nil)
	if _, err := a.Config(context.Background()); err == nil {
		t.Fatal("429 angenommen")
	}
	if _, err := a.Manifest(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := k.anfragen("")
	if len(calls) != 2 || calls[1].at.Sub(calls[0].at) < 900*time.Millisecond {
		t.Fatal("nicht gewartet", calls[1].at.Sub(calls[0].at))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	k.setze(func(path string, w http.ResponseWriter) bool {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(429)
		io.WriteString(w, `{"error":{"class":"rate_limited","message":"x"}}`)
		return true
	})
	a.Config(context.Background())
	if _, err := a.Config(ctx); err == nil {
		t.Fatal("Abbruch beim Warten ignoriert")
	}
	if len(k.anfragen("config")) != 2 {
		t.Fatal("trotz Sperre gefragt")
	}
}

// Die Konfiguration eines persönlichen Rechners kommt ohne erwartetes Konto; mit einem ist sie ungültig.
func TestPersoenlichKonfiguration(t *testing.T) {
	k := neuerKern(t)
	a := persAPI(t, k, time.Now().Add(time.Hour), nil)
	if _, err := a.Config(context.Background()); err != nil {
		t.Fatal(err)
	}
	k.setze(func(path string, w http.ResponseWriter) bool {
		io.WriteString(w, `{"contract":5,"device":{"id":"aaaaaaaaaaaaaaaa","name":"x","kind":"workstation"},"expected_account":"own","start_policy":{"mode":"always","idle_minutes":10},"heartbeat_s":60,"poll_hold_s":25}`)
		return true
	})
	if _, err := a.Config(context.Background()); err == nil {
		t.Fatal("Konto angenommen")
	}
}

// Am persönlichen Rechner starten Skripte nur aus dem Hauptfenster: Der Zustand nennt keine Setups, denn
// „setup_start“ weist der Läufer dort ab.
func TestPersoenlichZustandOhneSetups(t *testing.T) {
	b := neuesPersBed(t)
	m := l1Manifest()
	m.Pins[0].Setups = []Setup{{Name: "taeglich", Label: "Täglich", Input: json.RawMessage(`{}`), Frei: []FreeField{}}}
	signed, cred := l1Sign(t, encode(m), m.DeviceID)
	b.kern.mu.Lock()
	b.kern.signed, b.kern.pubkey = signed, cred.Pubkey
	b.kern.mu.Unlock()
	b.anmelden()
	b.p.mu.Lock()
	engine := b.p.sitzung.engine
	b.p.mu.Unlock()
	b.warte("Setups im Manifest", func() bool { return len(engine.panelStatus().Setups) == 1 })
	if s := b.status(); s.Modus != panel.ModusPersoenlich || len(s.Setups) != 0 {
		t.Fatalf("%+v", s.Setups)
	}
}
