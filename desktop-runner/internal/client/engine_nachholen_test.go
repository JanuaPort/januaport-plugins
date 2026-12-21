package client

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// #1343: Ist das lokale Manifest älter als der Auftrag, holt der Läufer es genau einmal nach, liest den Stand neu
// und prüft dann mit denselben Regeln. Der Lauf selbst wird hier nicht ausgeführt: Der Start-Aufruf an den Kern
// beweist, dass die Prüfung bestanden ist; er antwortet 500 und endet als `internal`.

const nachholenJob = "11111111-1111-4111-8111-111111111111"

type nachholenFall struct {
	name        string
	localSeq    uint64
	localPin    bool
	jobSeq      uint64
	serverSeq   uint64 // 0: Der Manifest-Weg antwortet 500
	serverPin   bool
	ablaufBeim  bool // StartBy läuft während des Nachholens ab
	plan        bool
	status      int
	fehler      string
	wantOffline bool
	wantRefuse  bool // refused/manifest
	wantSyncs   int32
	wantStarts  int32
}

func nachholenBed(t *testing.T, tc nachholenFall) (*Engine, *atomic.Int32, *atomic.Int32, Job) {
	t.Helper()
	pub, key, _ := ed25519.GenerateKey(nil)
	p := Pin{Pin: "demo", Algo: "sha256", Commit: strings.Repeat("a", 64), Path: "demo", DeclaredTools: []string{}, Schedules: []Schedule{}}
	if tc.plan {
		p.DeclaredTools = []string{"demo"}
		p.Schedules = []Schedule{{Name: "minute", Cron: "* * * * *", TZ: "UTC", Input: json.RawMessage(`{}`)}}
	}
	manifest := func(seq uint64, withPin bool) SignedManifest {
		m := Manifest{Apps: &[]App{}, Contract: WindowsContract, DeviceID: "own", Seq: seq, IssuedAt: time.Now().UTC().Format(time.RFC3339), GraceHours: 24, Pins: []Pin{}}
		if withPin {
			m.Pins = []Pin{p}
		}
		raw := encode(m)
		can, _ := canonical(raw)
		return SignedManifest{Manifest: raw, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, can))}
	}
	st, err := OpenState(t.TempDir(), testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	dir := envKey(p)
	if err = os.MkdirAll(filepath.Join(st.Root, "envs", dir), 0o700); err != nil {
		t.Fatal(err)
	}
	env := Environment{Origin: p, Dir: dir, Files: []FileSeal{}, Tools: p.DeclaredTools}
	cfg := Config{Contract: WindowsContract, ExpectedAccount: "own", HeartbeatS: 60, PollHoldS: 25}
	cfg.Device.ID, cfg.Device.Kind = "own", "workstation"
	cfg.StartPolicy.Mode = "always"
	job := Job{JobID: nachholenJob, Pin: p.Pin, Commit: p.Commit, Path: p.Path, Algo: p.Algo, ManifestSeq: tc.jobSeq, Input: json.RawMessage(`{}`),
		StartBy: time.Now().Add(1500 * time.Millisecond).UTC().Format(time.RFC3339)}
	deadline, _ := time.Parse(time.RFC3339, job.StartBy)
	var syncs, starts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/device/v1/config":
			syncs.Add(1)
			_ = json.NewEncoder(w).Encode(cfg)
		case "/api/device/v1/manifest":
			const geheim = "https://intern/?token=GEHEIM"
			if tc.fehler == "Netz" {
				// Verbindung vor dem Antwortkopf abbrechen.
				panic(http.ErrAbortHandler)
			}
			if tc.fehler != "" {
				w.Header().Set("X-Test-Fehler", geheim)
			}
			if tc.status == http.StatusUnauthorized {
				// Der strikte Widerruf erlaubt kein zusätzliches message-Feld.
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":{"class":"revoked"}}`))
				return
			}
			if tc.ablaufBeim {
				for time.Now().Before(deadline.Add(50 * time.Millisecond)) {
					time.Sleep(20 * time.Millisecond)
				}
			}
			if tc.serverSeq == 0 {
				if tc.status != 0 {
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(`{"error":{"class":"rate_limited","message":"https://intern/?token=GEHEIM"}}`))
					return
				}
				w.WriteHeader(500)
				_, _ = w.Write([]byte(`{"error":{"class":"internal","message":"Interner Fehler."}}`))
				return
			}
			signed := manifest(tc.serverSeq, tc.serverPin)
			switch tc.fehler {
			case "Signatur":
				signed.Sig = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
			case "Parse":
				// Gültige Signatur über JSON, das kein Manifest ist.
				signed.Manifest = encode(map[string]string{"message": geheim})
				signed.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(key, signed.Manifest))
			}
			_ = json.NewEncoder(w).Encode(signed)
		case "/api/device/v1/runs/start":
			starts.Add(1)
			w.WriteHeader(409)
			_, _ = w.Write([]byte(`{"error":{"class":"manifest","message":"GEHEIM"}}`))
		case "/api/device/v1/jobs/" + nachholenJob + "/start":
			starts.Add(1)
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"error":{"class":"internal","message":"Interner Fehler."}}`))
		default:
			t.Error("unerwarteter Weg", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(srv.Close)
	api, err := NewAPI(Trust{URL: srv.URL}, "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	e := &Engine{State: st, API: api, Credential: Credential{DeviceID: "own", Pubkey: pub}, Config: cfg,
		bundle: Bundle{ManifestState{manifest(tc.localSeq, tc.localPin), time.Now().UTC()}, cfg, map[string]Environment{dir: env}}}
	return e, &syncs, &starts, job
}

func TestAdhocHoltVeraltetesManifestEinmalNach(t *testing.T) {
	for _, tc := range []nachholenFall{
		{name: "Sequenz zu alt, Nachholen bringt das Manifest", localSeq: 1, localPin: true, jobSeq: 2, serverSeq: 2, serverPin: true, wantSyncs: 1, wantStarts: 1},
		{name: "Pin steht erst im nachgeholten Manifest", localSeq: 1, localPin: false, jobSeq: 2, serverSeq: 2, serverPin: true, wantSyncs: 1, wantStarts: 1},
		{name: "Nachholen scheitert", localSeq: 1, localPin: true, jobSeq: 2, serverSeq: 0, wantOffline: true, wantSyncs: 1},
		{name: "Nachholen liefert keine neuere Sequenz", localSeq: 1, localPin: true, jobSeq: 2, serverSeq: 1, serverPin: true, wantRefuse: true, wantSyncs: 1},
		{name: "Nachholen bringt noch immer eine zu alte Sequenz, kein zweiter Versuch", localSeq: 1, localPin: true, jobSeq: 3, serverSeq: 2, serverPin: true, wantRefuse: true, wantSyncs: 1},
		{name: "Sequenz neu genug, Pin fehlt: kein Nachholen", localSeq: 2, localPin: false, jobSeq: 2, serverSeq: 3, serverPin: true, wantRefuse: true, wantSyncs: 0},
		{name: "Sequenz neu genug, Pin da: kein Nachholen", localSeq: 2, localPin: true, jobSeq: 2, serverSeq: 3, serverPin: true, wantSyncs: 0, wantStarts: 1},
		{name: "Lokal neuer als der Auftrag: kein Nachholen", localSeq: 5, localPin: true, jobSeq: 2, serverSeq: 6, serverPin: true, wantSyncs: 0, wantStarts: 1},
		{name: "StartBy läuft beim Nachholen ab", localSeq: 1, localPin: true, jobSeq: 2, serverSeq: 2, serverPin: true, ablaufBeim: true, wantSyncs: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, syncs, starts, job := nachholenBed(t, tc)
			if err := e.adhoc(t.Context(), job); err != nil {
				t.Fatal(err)
			}
			if got := syncs.Load(); got != tc.wantSyncs {
				t.Fatalf("Sync-Aufrufe: %d, erwartet %d", got, tc.wantSyncs)
			}
			if got := starts.Load(); got != tc.wantStarts {
				t.Fatalf("Start-Aufrufe: %d, erwartet %d", got, tc.wantStarts)
			}
			results := e.State.Journal().Results
			if len(results) != 1 {
				t.Fatalf("Ergebnisse: %+v", results)
			}
			if tc.wantOffline {
				if results[0].End != "refused" || results[0].Detail != "offline" {
					t.Fatalf("erwartet refused/offline, erhalten %s/%s", results[0].End, results[0].Detail)
				}
				return
			}
			refused := results[0].End == "refused" && results[0].Detail == "manifest"
			if refused != tc.wantRefuse {
				t.Fatalf("Ergebnis %s/%s, refused/manifest erwartet: %v", results[0].End, results[0].Detail, tc.wantRefuse)
			}
			if !tc.wantRefuse && results[0].End == "refused" {
				t.Fatalf("unerwartet abgelehnt: %+v", results[0])
			}
		})
	}
}

func TestNachholenDrossel(t *testing.T) {
	e, syncs, starts, j := nachholenBed(t, nachholenFall{localSeq: 1, localPin: true, jobSeq: 2, status: 429})
	var journal strings.Builder
	alt := log.Writer()
	log.SetOutput(&journal)
	defer log.SetOutput(alt)
	if err := e.adhoc(t.Context(), j); err != nil {
		t.Fatal(err)
	}
	r := e.State.Journal().Results
	if syncs.Load() != 1 || starts.Load() != 0 || len(r) != 1 || r[0].End != "refused" || r[0].Detail != "offline" {
		t.Errorf("Sync=%d Starts=%d Ergebnis=%+v Fehler=%v", syncs.Load(), starts.Load(), r, e.syncErr)
	}
	if !strings.HasSuffix(journal.String(), "Nachhol-Sync: Drosselung\n") || strings.Contains(journal.String(), "GEHEIM") || strings.Contains(journal.String(), "token") || strings.Contains(journal.String(), "intern") {
		t.Errorf("Journal %q", journal.String())
	}
}

// Exakter Vergleich erfasst fehlende und doppelte Zeilen sowie fremde Inhalte.
func pruefeJournal(t *testing.T, want string) func() {
	t.Helper()
	var buf strings.Builder
	writer, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(writer); log.SetFlags(flags) })
	return func() {
		t.Helper()
		if want != "" {
			want += "\n"
		}
		if buf.String() != want {
			t.Errorf("Journal %q statt %q", buf.String(), want)
		}
	}
}

func TestManifestJournalLauf(t *testing.T) {
	for _, tc := range []struct{ mode, line string }{
		{"abgleich", "Ad-hoc nach Abgleich"}, {"lokal", "Ad-hoc Bestand"}, {"pin", "Ad-hoc Pin"}, {"sequenz", "Ad-hoc Sequenz"},
		{"plan", "Zeitplan Bestand"}, {"sync", "Zeitplan Sync"}, {"umgebung", "Umgebung"}, {"paket", "Paketmanifest"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			check := pruefeJournal(t, "Manifest: "+tc.line)
			defer check()
			if tc.mode == "umgebung" || tc.mode == "paket" {
				b := newBed(t)
				if tc.mode == "paket" {
					b.env.Origin.DeclaredTools = []string{"GEHEIM"}
				} else {
					b.env.Entry = "GEHEIM"
				}
				if r := b.execute(); r.Detail != "manifest" {
					t.Fatalf("%s/%s", r.End, r.Detail)
				}
				return
			}
			e, _, starts, j := nachholenBed(t, nachholenFall{localSeq: 1, localPin: true, jobSeq: 1, serverSeq: 2, serverPin: true})
			var err error
			switch tc.mode {
			case "plan", "sync":
				m, _ := ParseManifest(e.bundle.Manifest.Envelope.Manifest)
				if tc.mode == "plan" {
					e.bundle.Manifest.Envelope.Manifest = nil
				} else {
					e.syncErr = ErrManifest
				}
				err = e.scheduled(t.Context(), m.Pins[0], Schedule{Name: "demo"}, time.Now().UTC().Truncate(time.Minute))
				if tc.mode == "plan" {
					if err != ErrManifest {
						t.Fatal(err)
					}
					return
				}
			default:
				switch tc.mode {
				case "abgleich":
					j.ManifestSeq = 2
					// Der Test verändert den Speicherstand nach der erfolgreichen Signaturprüfung.
					e.pruneHook = func() { e.bundle.Manifest.Envelope.Manifest = nil }
				case "lokal":
					e.bundle.Manifest.Envelope.Manifest = nil
				case "pin":
					j.Pin = "GEHEIM"
				case "sequenz":
					j.ManifestSeq = 3
				}
				err = e.adhoc(t.Context(), j)
			}
			results := e.State.Journal().Results
			if err != nil || starts.Load() != 0 || len(results) != 1 || results[0].Detail != "manifest" {
				t.Fatal(err, results)
			}
		})
	}
}

func TestManifestJournalPlan(t *testing.T) {
	for _, tc := range []struct {
		name, line, detail string
		status             int
		pin                bool
		starts             int32
	}{
		{"drossel", "Zeitplan-Abgleich: Drosselung", "offline", 429, false, 1},
		{"fehler", "Zeitplan-Abgleich: Prüfung fehlgeschlagen", "manifest", 400, false, 1},
		{"abgleich", "Manifest: Zeitplan nach Abgleich", "manifest", 0, true, 1},
		{"entzug", "Manifest: Zeitplan Slot", "manifest", 0, false, 1},
		{"konflikt", "Manifest: Zeitplan Start", "manifest", 0, true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer pruefeJournal(t, tc.line)()
			seq := uint64(2)
			if tc.status != 0 {
				seq = 0
			}
			e, syncs, starts, _ := nachholenBed(t, nachholenFall{plan: true, localSeq: 1, localPin: true, serverSeq: seq, serverPin: tc.pin, status: tc.status})
			if tc.name == "abgleich" {
				e.pruneHook = func() { e.bundle.Manifest.Envelope.Manifest = nil }
			}
			m, _ := ParseManifest(e.bundle.Manifest.Envelope.Manifest)
			p := m.Pins[0]
			// Der zweite Start ist nur im selben Minutenslot zulässig.
			if rest := time.Until(time.Now().Truncate(time.Minute).Add(time.Minute)); tc.name == "konflikt" && rest < time.Second {
				time.Sleep(rest)
			}
			if err := e.scheduled(t.Context(), p, p.Schedules[0], time.Now().UTC().Truncate(time.Minute)); err != nil {
				t.Fatal(err)
			}
			results := e.State.Journal().Results
			if syncs.Load() != 1 || starts.Load() != tc.starts || len(results) != 1 || results[0].Detail != tc.detail {
				t.Fatal(syncs.Load(), starts.Load(), results)
			}
		})
	}
}

func TestManifestJournalDienststart(t *testing.T) {
	for _, tc := range []struct{ name, line string }{
		{"signatur", "Dienststart Signatur oder Inhalt"}, {"vertrag", "Dienststart Vertrag"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _, _, _ := nachholenBed(t, nachholenFall{localSeq: 1, localPin: true})
			if tc.name == "signatur" {
				e.bundle.Manifest.Envelope.Sig = "GEHEIM"
			} else {
				// Ein Server darf das gültig signierte Desktop-Manifest nicht verwenden.
				e.Container, _ = fakeExecutor()
				if err := e.API.Server("rootless"); err != nil {
					t.Fatal(err)
				}
			}
			if err := e.State.Save("manifest", e.bundle); err != nil {
				t.Fatal(err)
			}
			defer pruefeJournal(t, "Manifest: "+tc.line)()
			if err := e.Run(t.Context()); err != ErrManifest {
				t.Fatalf("Dienststart: %v", err)
			}
		})
	}
}

// #2076 G1: Der echte HTTP-Adapter liefert die Fehler an Sync. Der exakte
// Journalvergleich schließt auch URL, Token und zusätzliche Zeilen aus.
func TestManifestJournalNachholen(t *testing.T) {
	const (
		drosselung = "Nachhol-Sync: Drosselung"
		netz       = "Nachhol-Sync: Netz- oder Serverfehler"
		pruefung   = "Nachhol-Sync: Prüfung fehlgeschlagen"
	)
	for _, tc := range []struct {
		name         string
		status       int
		seq          uint64
		line, detail string
	}{
		{"HTTP400", 400, 0, pruefung, "manifest"},
		{"HTTP429", 429, 0, drosselung, "offline"},
		{"HTTP503", 503, 0, netz, "offline"},
		{"Netz", 0, 0, netz, "offline"},
		{"Signatur", 0, 3, pruefung, "manifest"},
		{"Parse", 0, 3, pruefung, "manifest"},
		{"Sequenz", 0, 1, pruefung, "manifest"},
		{"Widerruf", 401, 0, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fall := nachholenFall{localSeq: 2, localPin: true, jobSeq: 3, serverPin: true, fehler: tc.name, status: tc.status, serverSeq: tc.seq}
			e, syncs, starts, j := nachholenBed(t, fall)
			defer pruefeJournal(t, tc.line)()
			err := e.adhocWith(t.Context(), j, nil, nil)
			results := e.State.Journal().Results
			if syncs.Load() != 1 || starts.Load() != 0 {
				t.Fatalf("Syncs %d, Starts %d", syncs.Load(), starts.Load())
			}
			if tc.status == 401 {
				if err != ErrRevoked || e.syncErr != ErrRevoked || len(results) != 0 {
					t.Fatalf("Widerruf: Rückgabe %v, Sync %v, Ergebnisse %d", err, e.syncErr, len(results))
				}
				return
			}
			switch {
			case tc.status != 0:
				if he, ok := e.syncErr.(*HTTPError); !ok || he.Status != tc.status {
					t.Fatalf("Sync: %v statt HTTP %d", e.syncErr, tc.status)
				}
			case tc.name == "Netz":
				if !isNetworkFailure(e.syncErr) {
					t.Fatalf("Kein Netzfehler: %v", e.syncErr)
				}
			default:
				if e.syncErr != ErrManifest {
					t.Fatalf("Keine Manifestprüfung: %v", e.syncErr)
				}
			}
			if err != nil || len(results) != 1 || results[0].End != "refused" || results[0].Detail != tc.detail {
				t.Fatalf("Erwartet refused/%s, erhalten %v, Fehler %v", tc.detail, results, err)
			}
		})
	}
}
