package mediator

import (
	"io"
	"log/slog"
	"net"
	"regexp"
	"sync"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

// sandboxes ist der Halter eines Platzes: HÖCHSTENS EINE Verbindung zum Wächter
// (Fassung 2, V1). Eine neue nimmt er erst an, nachdem er von der vorigen EOF
// gelesen hat; jede weitere schließt er sofort, und ein laufender Lauf endet dann
// als limit/sandbox_lost. Jeder Platz hat seinen eigenen Socket (#2321).
type sandboxes struct {
	mu      sync.Mutex
	current *sbConn
	idle    chan *sbConn
	onHello func(isolation string, seccomp int, profile string) bool
	// geaendert meldet: eine Instanz ist belegbar oder ihr Platz frei.
	geaendert func()
	log       *slog.Logger
}

func newSandboxes(onHello func(string, int, string) bool, geaendert func(), log *slog.Logger) *sandboxes {
	return &sandboxes{idle: make(chan *sbConn, 1), onHello: onHello, geaendert: geaendert, log: log}
}

// beendet sagt, ob der Halter von dieser Instanz EOF gelesen hat: Dann ist sie
// nachweislich leer.
func (sc *sbConn) beendet() bool {
	select {
	case <-sc.eof:
		return true
	default:
		return false
	}
}

// nimm übergibt die registrierte, unbenutzte Instanz, ohne zu warten.
func (s *sandboxes) nimm() (*sbConn, bool) {
	for {
		select {
		case sc := <-s.idle:
			if !sc.beendet() {
				return sc, true
			}
		default:
			return nil, false
		}
	}
}

// sbConn ist eine Verbindung = eine Instanz = höchstens ein Lauf (M4).
type sbConn struct {
	c         *net.UnixConn
	isolation string
	eof       chan struct{}

	mu       sync.Mutex
	att      *socketAttachment
	lost     chan struct{}
	lostOnce sync.Once
}

// socketAttachment verbindet einen Lauf mit dem Lesestrom. Ist done geschlossen,
// verwirft der Leser jeden weiteren Rahmen.
type socketAttachment struct {
	frames chan frame.Input
	done   chan struct{}
}

type unixKanal struct {
	sc *sbConn
	a  *socketAttachment
}

func (k unixKanal) Frames() <-chan frame.Input     { return k.a.frames }
func (k unixKanal) Lost() <-chan struct{}          { return k.sc.lost }
func (k unixKanal) Write(v frame.ToolResult) error { return frame.Write(k.sc.c, v) }

func (s *sandboxes) accept(ln *net.UnixListener) error {
	for {
		c, err := ln.AcceptUnix()
		if err != nil {
			return nil
		}
		s.mu.Lock()
		cur := s.current
		if cur == nil {
			sc := &sbConn{c: c, eof: make(chan struct{}), lost: make(chan struct{})}
			s.current = sc
			s.mu.Unlock()
			go s.serve(sc)
			continue
		}
		s.mu.Unlock()
		_ = c.Close()
		cur.markLost()
		s.log.Warn("zweite Sandbox-Verbindung geschlossen")
	}
}

var instanceRe = regexp.MustCompile(`^[0-9a-f]{1,64}$`)

func (s *sandboxes) serve(sc *sbConn) {
	defer func() {
		close(sc.eof)
		s.mu.Lock()
		if s.current == sc {
			s.current = nil
		}
		s.mu.Unlock()
		s.geaendert()
	}()
	if !s.handshake(sc) {
		_ = sc.c.CloseWrite()
		_, _ = io.Copy(io.Discard, sc.c)
		return
	}
	for {
		payload, err := frame.Read(sc.c, frame.MaxFromSandbox)
		sc.deliver(frame.Input{Payload: payload, Err: err})
		if err != nil {
			// Nach einem zu großen Rahmen ist der Strom nicht mehr synchron:
			// bis EOF verwerfen. Erst dann ist die Instanz nachweislich leer.
			_, _ = io.Copy(io.Discard, sc.c)
			return
		}
	}
}

// handshake liest hello. Nur eine Instanz mit Seccomp 2 kommt in den Platz.
func (s *sandboxes) handshake(sc *sbConn) bool {
	_ = sc.c.SetReadDeadline(time.Now().Add(10 * time.Second))
	payload, err := frame.Read(sc.c, frame.MaxFromSandbox)
	_ = sc.c.SetReadDeadline(time.Time{})
	if err != nil {
		return false
	}
	msg, err := frame.Decode(payload)
	h, ok := msg.(*frame.Hello)
	if err != nil || !ok {
		return false
	}
	usable := s.onHello(h.Isolation, h.Seccomp, h.Profile)
	instance := h.Instance
	if !instanceRe.MatchString(instance) {
		instance = "unlesbar"
	}
	profile := h.Profile
	if profile != "jnpt" {
		profile = "other"
	}
	s.log.Info("sandbox registered", "instance", instance, "isolation", h.Isolation, "seccomp", h.Seccomp,
		"profile", profile, "usable", usable)
	if !usable {
		// Die Instanz bleibt verbunden, bekommt aber nie einen job (S2).
		return true
	}
	sc.isolation = h.Isolation
	// Eine Instanz, die im Leerlauf starb (docker stop ohne Lauf), steckt
	// noch im Leerlauf-Platz. Nach V1 ist jeder Eintrag dort jetzt tot: Diese
	// Verbindung wurde erst nach dem EOF der vorigen angenommen. Ohne das
	// Leeren fiele die neue Instanz weg und jeder Aufruf bliebe busy (#1923).
	select {
	case <-s.idle:
	default:
	}
	select {
	case s.idle <- sc:
	default:
	}
	s.geaendert()
	return true
}

func (sc *sbConn) attach() *socketAttachment {
	a := &socketAttachment{frames: make(chan frame.Input, 16), done: make(chan struct{})}
	sc.mu.Lock()
	sc.att = a
	sc.mu.Unlock()
	return a
}

// detach beendet den Lauf auf dieser Verbindung: alle weiteren Rahmen
// werden verworfen, der Wächter bekommt EOF und räumt ab.
func (sc *sbConn) detach(a *socketAttachment) {
	sc.mu.Lock()
	sc.att = nil
	sc.mu.Unlock()
	close(a.done)
	// Ein Schreiber, der an einem nie lesenden Skript hängt (Strom-Stück),
	// endet sofort; danach bekommt der Wächter EOF.
	_ = sc.c.SetWriteDeadline(time.Now())
	_ = sc.c.CloseWrite()
}

func (sc *sbConn) deliver(f frame.Input) {
	sc.mu.Lock()
	a := sc.att
	sc.mu.Unlock()
	if a == nil {
		return
	}
	select {
	case a.frames <- f:
	case <-a.done:
	}
}

// markLost beendet einen laufenden Lauf als limit/sandbox_lost. Ohne Lauf
// bleibt die Verbindung unberührt: dann lebt in der Instanz kein Skript.
func (sc *sbConn) markLost() {
	sc.mu.Lock()
	attached := sc.att != nil
	sc.mu.Unlock()
	if attached {
		sc.lostOnce.Do(func() { close(sc.lost) })
	}
}
