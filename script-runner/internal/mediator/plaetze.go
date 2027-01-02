package mediator

import (
	"bytes"
	"log/slog"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// Plätze für gleichzeitige Läufe (JanuaPort/januaport#2321). Jeder Platz hat
// einen eigenen Halter mit eigenem Socket; V1 gilt je Platz. Vergeben wird
// unter EINER Sperre, damit Zählen und Belegen ein Schritt sind (A7).

// Eine zweite Zählung hält, was ein Lauf im vermittler noch belegt (R1): Er
// zählt, bis sein Ergebnis ausgeliefert ist, damit nie mehr Ergebnisse im
// Speicher liegen als es Plätze gibt.

const (
	// speicherJeLauf ist das mem_limit einer Sandbox, speicherReserve bleibt
	// dem Rest des Rechners.
	speicherJeLauf  = 512 << 20
	speicherReserve = 256 << 20
	// speicherTakt: So oft prüft ein Wartender den Speicher erneut; alles
	// andere (Platz frei, neue Anmeldung) weckt ihn sofort.
	speicherTakt = 100 * time.Millisecond
)

type vergabe int

const (
	vergabeOK vergabe = iota
	vergabeBusy
	// vergabeGesperrt: Die Gesamtsicht der Isolation ist invalid (A2).
	vergabeGesperrt
)

type platzPool struct {
	halter []*sandboxes
	frei   func() (int64, bool)
	melde  func(isolation string)
	// jeLauf ist der Speicher einer Sandbox in Bytes.
	jeLauf int64

	mu sync.Mutex
	// stand ist die letzte Meldung je Platz; leer heißt: nie gemeldet. Sie
	// bleibt über das Ende der Verbindung hinaus bestehen: Ein schlechter Platz
	// sperrt, bis er sich richtig meldet.
	stand []string
	// laeufe zählt je belegter Verbindung den Skriptnamen. Ein Eintrag fällt
	// erst mit dem EOF der Instanz, also wenn ihr Prozessbaum tot ist.
	laeufe map[*sbConn]string
	// offen sind die Läufe, deren Ergebnis noch nicht ausgeliefert ist.
	offen   map[*sbConn]struct{}
	wechsel chan struct{}
}

func newPlatzPool(n int, frei func() (int64, bool), melde func(string), log *slog.Logger) *platzPool {
	p := &platzPool{frei: frei, melde: melde, stand: make([]string, n), laeufe: map[*sbConn]string{}, offen: map[*sbConn]struct{}{}, wechsel: make(chan struct{})}
	for i := range n {
		hello := func(isolation string, seccomp int, profile string) bool {
			return p.hello(i, isolation, seccomp, profile)
		}
		p.halter = append(p.halter, newSandboxes(hello, p.geaendert, log.With("platz", i+1)))
	}
	return p
}

// hello übernimmt die Selbstauskunft einer frischen Instanz am Platz i. Nutzbar
// ist sie nur mit Seccomp-Modus 2 UND unserem Profil (S2, Fassung 3 B2,
// fail-closed). Gemeldet wird die Gesamtsicht aller Plätze (A2).
func (p *platzPool) hello(i int, isolation string, seccomp int, profile string) bool {
	ok := seccomp == 2 && profile == contract.ProfileJnpt &&
		(isolation == contract.IsolationGVisor || isolation == contract.IsolationStandard)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stand[i] = contract.IsolationInvalid
	if ok {
		p.stand[i] = isolation
	}
	p.melde(p.gesamtLocked())
	return ok
}

// gesamtLocked ist invalid, sobald EIN gemeldeter Platz schlecht ist oder
// abweicht; sonst die gemeinsame Isolation. Ohne Meldung ebenfalls invalid.
func (p *platzPool) gesamtLocked() string {
	gesamt := ""
	for _, s := range p.stand {
		switch {
		case s == "":
		case s == contract.IsolationInvalid || (gesamt != "" && s != gesamt):
			return contract.IsolationInvalid
		default:
			gesamt = s
		}
	}
	if gesamt == "" {
		return contract.IsolationInvalid
	}
	return gesamt
}

// geaendert weckt alle Wartenden: Ein Platz ist frei oder neu belegbar.
func (p *platzPool) geaendert() {
	p.mu.Lock()
	defer p.mu.Unlock()
	close(p.wechsel)
	p.wechsel = make(chan struct{})
}

// acquire wartet höchstens wait auf einen Platz für das Skript name. Ohne
// parallel läuft dasselbe Skript nicht neben sich selbst.
func (p *platzPool) acquire(done <-chan struct{}, name string, parallel bool, wait time.Duration) (*sbConn, vergabe) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	takt := time.NewTicker(speicherTakt)
	defer takt.Stop()
	for {
		sc, v, warten := p.versuche(name, parallel)
		if warten == nil {
			return sc, v
		}
		select {
		case <-warten:
		case <-takt.C:
		case <-timer.C:
			return nil, vergabeBusy
		case <-done:
			return nil, vergabeBusy
		}
	}
}

// geliefert nimmt den Lauf auf sc aus der Zählung der offenen Ergebnisse.
func (p *platzPool) geliefert(sc *sbConn) {
	p.mu.Lock()
	delete(p.offen, sc)
	p.mu.Unlock()
	p.geaendert()
}

// belegtLocked zählt jeden Lauf einmal, der arbeitet oder dessen Ergebnis
// noch nicht ausgeliefert ist.
func (p *platzPool) belegtLocked() int {
	n := len(p.laeufe)
	for sc := range p.offen {
		if _, arbeitet := p.laeufe[sc]; !arbeitet {
			n++
		}
	}
	return n
}

// versuche vergibt in einem Schritt. Reihenfolge: Isolation, dann Zählung,
// Name, Speicher, freier Platz. Ein nicht-nil Kanal heißt: warten.
func (p *platzPool) versuche(name string, parallel bool) (*sbConn, vergabe, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for sc := range p.laeufe {
		if sc.beendet() {
			delete(p.laeufe, sc)
		}
	}
	if p.gesamtLocked() == contract.IsolationInvalid {
		return nil, vergabeGesperrt, nil
	}
	if p.belegtLocked() < len(p.halter) && (parallel || !p.laeuftLocked(name)) && speicherReicht(len(p.laeufe), p.jeLauf, p.frei) {
		for _, h := range p.halter {
			if sc, ok := h.nimm(); ok {
				p.laeufe[sc] = name
				p.offen[sc] = struct{}{}
				return sc, vergabeOK, nil
			}
		}
	}
	return nil, vergabeBusy, p.wechsel
}

func (p *platzPool) laeuftLocked(name string) bool {
	for _, n := range p.laeufe {
		if n == name {
			return true
		}
	}
	return false
}

// speicherReicht: Läuft nichts, startet der Lauf immer. Sonst muss der freie
// Speicher für alle laufenden Skripte plus dieses reichen, ab dem neunten samt
// dem Anteil des vermittlers (SEC N2 zu #2346); ist er unlesbar, läuft eines
// nach dem anderen.
func speicherReicht(laufende int, _ int64, frei func() (int64, bool)) bool {
	if laufende <= 0 {
		return true
	}
	b, ok := frei()
	n := int64(laufende + 1)
	anteil := max(n-contract.PlaetzeImSockel, 0) * contract.VermittlerJePlatz
	return ok && b >= n*speicherJeLauf+speicherReserve+anteil
}

// memAvailable liest MemAvailable des Rechners aus /proc/meminfo.
func memAvailable() (int64, bool) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	return parseMemAvailable(b)
}

func parseMemAvailable(b []byte) (int64, bool) {
	for line := range bytes.Lines(b) {
		f := strings.Fields(string(line))
		if len(f) != 3 || f[0] != "MemAvailable:" || f[2] != "kB" {
			continue
		}
		kb, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || kb < 0 || kb > math.MaxInt64/1024 {
			return 0, false
		}
		return kb * 1024, true
	}
	return 0, false
}
