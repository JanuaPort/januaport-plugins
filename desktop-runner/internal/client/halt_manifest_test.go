package client

import (
	"slices"
	"testing"
	"time"
)

// #1792 (Variante M, Noa 09.12.): Der Not-Aus des Kerns (#1563 P2) hält Pin oder Gerät über das signierte Manifest an.
// Ein angehaltener Pin fehlt im Manifest, ein angehaltenes Gerät bekommt ein Manifest ohne Pins und Apps. Der Läufer
// braucht dafür keinen neuen Draht; diese Tests halten fest, dass er nach so einem Abgleich auch offline und über einen
// Neustart hinweg nichts mehr startet, dass eine alte Hülle den Halt nicht aufhebt und dass `cancel` im Heartbeat
// einen laufenden Lauf beendet. Die Quittung ist die Seq im Heartbeat (`manifest_seq` >= Halt-Seq).

// neustart lädt den gespeicherten Stand wie ein frisch gestarteter Läufer.
func (b *syncBed) neustart() {
	b.t.Helper()
	var cached Bundle
	if err := b.st.Load("manifest", &cached); err != nil {
		b.t.Fatal(err)
	}
	b.e.mu.Lock()
	b.e.bundle = cached
	b.e.mu.Unlock()
}

func (b *syncBed) pinNamen() []string {
	b.t.Helper()
	m, err := ParseManifest(b.e.view().Manifest.Envelope.Manifest)
	if err != nil {
		b.t.Fatal(err)
	}
	namen := []string{}
	for _, p := range m.Pins {
		namen = append(namen, p.Pin)
	}
	return namen
}

func TestNotAusPinFehltStartetOfflineUndNachNeustartNicht(t *testing.T) {
	b := newSyncBed(t)
	b.serve(b.manifest(1, nil, b.gut))
	if err := b.sync(); err != nil {
		t.Fatal(err)
	}
	b.serve(b.manifest(2, nil)) // Halt des Pins: der Kern lässt ihn aus dem Manifest
	if err := b.sync(); err != nil {
		t.Fatal(err)
	}
	if b.persistedSeq() != 2 {
		t.Fatalf("gespeicherte Seq %d, erwartet 2 (Quittung)", b.persistedSeq())
	}
	b.neustart()
	b.e.syncErr = &HTTPError{Status: 503} // danach offline, innerhalb der Kulanz
	if slices.Contains(b.pinNamen(), b.gut.Pin) {
		t.Fatal("angehaltener Pin steht nach Neustart wieder im Stand")
	}
	m, _ := ParseManifest(b.e.view().Manifest.Envelope.Manifest)
	if _, _, err := resolveSlot(m, b.gut.Pin, b.gut.Schedules[0].Name, time.Now().UTC().Truncate(time.Minute)); err == nil {
		t.Fatal("Slot des angehaltenen Pins löst sich noch auf")
	}
	if b.hatUmgebung(b.gut) {
		t.Fatal("Umgebung des angehaltenen Pins blieb im Stand")
	}
	if b.spawns.Load() != 0 {
		t.Fatalf("%d Starts, erwartet 0", b.spawns.Load())
	}
}

func TestNotAusAlteHuelleHebtDenHaltNichtAuf(t *testing.T) {
	b := newSyncBed(t)
	alt := b.manifest(1, nil, b.gut)
	b.serve(alt)
	if err := b.sync(); err != nil {
		t.Fatal(err)
	}
	b.serve(b.manifest(2, nil))
	if err := b.sync(); err != nil {
		t.Fatal(err)
	}
	b.serve(alt) // Wiedereinspielen der alten, gültig signierten Hülle mit dem Pin
	if err := b.sync(); err == nil {
		t.Fatal("alte Hülle wurde angenommen")
	}
	if b.storedSeq() != 2 || b.persistedSeq() != 2 {
		t.Fatalf("Seq %d/%d, erwartet 2", b.storedSeq(), b.persistedSeq())
	}
	if slices.Contains(b.pinNamen(), b.gut.Pin) {
		t.Fatal("alte Hülle hat den Pin zurückgebracht")
	}
}

func TestNotAusGeraetLeeresManifestNimmtPinsUndApps(t *testing.T) {
	b := newSyncBed(t)
	b.serve(b.manifest(1, []App{b.demo}, b.gut))
	if err := b.sync(); err != nil {
		t.Fatal(err)
	}
	if !b.exists("apps", b.demo.Name) {
		t.Fatal("Vorbedingung: App liegt nicht ab")
	}
	b.serve(b.manifest(2, nil)) // Halt des Geräts: keine Pins, keine Apps
	if err := b.sync(); err != nil {
		t.Fatal(err)
	}
	b.neustart()
	if n := b.pinNamen(); len(n) != 0 {
		t.Fatalf("Pins nach Gerätehalt: %v", n)
	}
	m, _ := ParseManifest(b.e.view().Manifest.Envelope.Manifest)
	if m.Apps == nil || len(*m.Apps) != 0 {
		t.Fatal("Apps nach Gerätehalt nicht leer")
	}
	if b.exists("apps", b.demo.Name) {
		t.Fatal("App-Ablage blieb nach Gerätehalt liegen")
	}
}

type haltProc struct {
	fakeProc
	killed bool
}

func (p *haltProc) Kill() error { p.killed = true; return nil }

func TestNotAusHeartbeatCancelBeendetDenLaufendenLauf(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel []string
		killt  bool
	}{
		{"eigener Lauf", []string{"job-1"}, true},
		{"fremder Lauf", []string{"job-2"}, false},
		{"leer", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newSyncBed(t)
			p := &haltProc{}
			ctxAbbruch := false
			b.e.mu.Lock()
			b.e.active, b.e.activeKey, b.e.activeCancel = p, "job-1", func() { ctxAbbruch = true }
			b.e.mu.Unlock()
			b.e.applyCancellations(HeartbeatReply{Cancel: tc.cancel, ManifestSeqCurrent: 2})
			if p.killed != tc.killt || ctxAbbruch != tc.killt {
				t.Fatalf("killed=%v abbruch=%v, erwartet %v", p.killed, ctxAbbruch, tc.killt)
			}
		})
	}
}

// Ilka c-7556483242 Bedingung 3: Vor jedem Start prüft der Läufer den Pin gegen das aktuelle Manifest, auch wenn der
// Aufrufer noch einen älteren Pin in der Hand hält (Zeitplan-Weg).
func TestNotAusZeitplanPrueftDenPinGegenDasAktuelleManifest(t *testing.T) {
	b := newSyncBed(t)
	b.serve(b.manifest(1, nil, b.gut))
	if err := b.sync(); err != nil {
		t.Fatal(err)
	}
	b.serve(b.manifest(2, nil))
	if err := b.sync(); err != nil {
		t.Fatal(err)
	}
	b.e.syncErr = &HTTPError{Status: 503}
	r := b.slot(b.gut) // alter Pin aus Seq 1
	if r.End != "refused" || r.Detail != "manifest" || r.ManifestSeq != 2 {
		t.Fatalf("Ergebnis %+v, erwartet refused/manifest mit Seq 2", r)
	}
	if b.spawns.Load() != 0 {
		t.Fatal("angehaltener Pin wurde gestartet")
	}
}
