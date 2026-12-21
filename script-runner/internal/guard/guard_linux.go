//go:build linux

package guard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/laufkern/runlog"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// ignoreTermination fängt die Beendigungssignale ab und verwirft sie. Als
// PID 1 wirft der Kernel Signale ohne Handler aus dem eigenen Namespace weg;
// Go installiert aber einen Handler und beendete den Wächter bei SIGTERM, den
// ein Skript per kill(1, 15) selbst schicken kann. signal.Notify statt
// signal.Ignore: SIG_IGN erbte das Skript über exec, ein abgefangenes Signal
// fällt dort auf den Standard zurück (#1785, Ilka A1). Beenden tut den
// Container danach nur noch der Wächter selbst (Exit nach dem Lauf) oder SIGKILL.
func ignoreTermination() {
	c := make(chan os.Signal, 8)
	signal.Notify(c, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		for range c {
		}
	}()
}

// Run ist der Wächter als PID 1. Rückgabe ist der Exit-Code des Containers.
func Run(cfg Config) int {
	start := time.Now()
	ignoreTermination()
	// M2: vor allem anderen — das Skript läuft mit derselben UID und darf
	// weder /proc/1/environ noch /proc/1/fd noch /proc/1/mem öffnen.
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0); errno != 0 {
		fmt.Fprintln(os.Stderr, "guard: PR_SET_DUMPABLE fehlgeschlagen")
		return 1
	}
	// kill(-1) trifft nur als Init des eigenen PID-Namespace genau das
	// Richtige. Läuft der Wächter nicht als PID 1, bedient er nicht.
	if os.Getpid() != 1 {
		fmt.Fprintln(os.Stderr, "guard: nicht PID 1")
		return 1
	}
	hello := selfHello()
	if cfg.Stdio {
		r := &runState{}
		r.runStdio(cfg, hello, os.Stdin, os.Stdout)
		immediate := finish(r, start, 0)
		if r.aborted {
			fmt.Fprintln(os.Stderr, "guard: sandbox_lost")
			return 1
		}
		if immediate {
			return 2
		}
		return 0
	}
	conn, job := waitForJob(cfg.SocketPath, hello)
	r := &runState{conn: conn}
	r.run(cfg, job)
	if finish(r, start, MinLifetime) {
		return 2
	}
	return 0
}

func selfHello() frame.Hello {
	return frame.Hello{Type: frame.TypeHello, Instance: newInstanceID(), Isolation: unameIsolation(), Seccomp: selfSeccomp(), Profile: selfProfile()}
}

func unameIsolation() string {
	var u syscall.Utsname
	if err := syscall.Uname(&u); err != nil {
		return "standard"
	}
	return isolation(utsString(u.Release[:]))
}

func utsString(b []int8) string {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c == 0 {
			break
		}
		out = append(out, byte(c))
	}
	return string(out)
}

// selfProfile ist der Profil-Selbsttest (Vertrag Fassung 3, B2):
// process_vm_readv ist der eine Syscall, den unser Profil über den
// Docker-Standard hinaus sperrt. Unter dem Standardprofil erreicht er den
// Kernel (EINVAL), ohne Filter ebenso; nur unser Profil antwortet mit EPERM.
func selfProfile() string {
	_, _, errno := syscall.RawSyscall6(unix.SYS_PROCESS_VM_READV, 0, 0, 0, 0, 0, 0)
	return profileFromErrno(errno)
}

func profileFromErrno(errno syscall.Errno) string {
	if errno == syscall.EPERM {
		return contract.ProfileJnpt
	}
	return contract.ProfileOther
}

func selfSeccomp() int {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return -1
	}
	return parseSeccomp(string(b))
}

// waitForJob verbindet sich, meldet hello und wartet auf den job. Schließt
// der vermittler vor dem job (Neustart, V1-Regel „erst nach EOF“), versucht
// der Wächter es erneut — in dieser Instanz lief noch kein Skript.
func waitForJob(sock string, hello frame.Hello) (net.Conn, frame.Job) {
	for {
		conn, err := net.Dial("unix", sock)
		if err != nil {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if err := frame.Write(conn, hello); err == nil {
			if payload, err := frame.Read(conn, MaxJobFrame); err == nil {
				var job frame.Job
				if json.Unmarshal(payload, &job) == nil && job.Type == frame.TypeJob {
					return conn, job
				}
			}
		}
		_ = conn.Close()
		time.Sleep(200 * time.Millisecond)
	}
}

// runState hält einen Lauf und setzt die finishOps um.
type runState struct {
	conn     io.ReadWriteCloser
	writeMu  sync.Mutex
	aborted  bool
	exited   *frame.Exited
	errMu    sync.Mutex
	scriptEr *frame.ScriptError
	log      runlog.Buffer
}

func (r *runState) send(v any) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	return frame.Write(r.conn, v)
}

func (r *runState) run(cfg Config, job frame.Job) {
	pinDir := filepath.Join(cfg.WorkDir, "pin")
	// Zuerst prüfen: ein ungültiges libs startet nichts.
	args, err := pythonArgs(cfg, pinDir, job)
	if err != nil {
		r.exited = &frame.Exited{Type: frame.TypeExited, Code: 1}
		return
	}
	if cfg.Stdio {
		err = writeStdioTree(pinDir, job)
	} else {
		err = writeFiles(pinDir, job.Files)
	}
	if err != nil {
		r.aborted = cfg.Stdio
		r.exited = &frame.Exited{Type: frame.TypeExited, Code: 1}
		return
	}
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		r.exited = &frame.Exited{Type: frame.TypeExited, Code: 1}
		return
	}
	ours := os.NewFile(uintptr(fds[0]), "bootstrap-guard")
	theirs := os.NewFile(uintptr(fds[1]), "bootstrap-child")
	defer func() { _ = ours.Close() }()

	cmd := exec.Command(cfg.Python, args...) //nolint:gosec // feste Argumente; libs ist als Hex geprüft
	cmd.Dir = pinDir
	cmd.Env = childEnv()
	// Nur das Kindende des CLOEXEC-Socketpaars wird zu fd 3.
	cmd.ExtraFiles = []*os.File{theirs}
	input := job.Input
	if len(input) == 0 {
		input = []byte("{}")
	}
	cmd.Stdin = bytes.NewReader(input)
	// Eigene Pipe statt StdoutPipe: cmd.Wait schließt so nicht das Leseende,
	// bevor die Ausgabe ganz gelesen ist.
	stdout, stdoutW, err := os.Pipe()
	if err != nil {
		r.exited = &frame.Exited{Type: frame.TypeExited, Code: 1}
		return
	}
	defer func() { _ = stdout.Close() }()
	cmd.Stdout = stdoutW
	if cfg.Stdio {
		cmd.WaitDelay = 200 * time.Millisecond
	}
	// M6: cmd.Stderr bleibt in beiden Betriebsarten nil (/dev/null).
	// Nur stdout teilt im stdio-Kanal das Log mit januaport.log.
	err = cmd.Start()
	_ = stdoutW.Close()
	_ = theirs.Close()
	if err != nil {
		r.exited = &frame.Exited{Type: frame.TypeExited, Code: 1}
		return
	}

	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		if cfg.Stdio {
			r.pumpLog(stdout)
		} else {
			r.pumpOutput(stdout)
		}
	}()
	bootDone := make(chan struct{})
	go func() { r.pumpBootstrap(ours); close(bootDone) }()
	connDone := make(chan struct{})
	go func() {
		defer close(connDone)
		if cfg.Stdio {
			r.pumpStdio(ours)
		} else {
			r.pumpMediator(ours)
		}
	}()
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()

	select {
	case err := <-waitDone:
		// Kurze Gnadenfrist für den Rest der Ausgabe; Enkelprozesse, die
		// stdout offen halten, sterben gleich mit kill(-1).
		grace, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		for _, done := range []chan struct{}{outDone, bootDone} {
			select {
			case <-done:
			case <-grace.Done():
			}
		}
		cancel()
		if cfg.Stdio {
			select {
			case <-connDone:
				r.aborted = true
			default:
			}
		}
		r.exited = r.exitFrame(cmd, err)
	case <-connDone:
		r.aborted = true
		if cfg.Stdio {
			_ = cmd.Process.Kill()
			r.exited = r.exitFrame(cmd, <-waitDone)
		}
	}
}

// exitFrame baut das exited aus dem Prozessstatus und der Fehlermeldung des
// Bootstraps.
func (r *runState) exitFrame(cmd *exec.Cmd, _ error) *frame.Exited {
	ex := &frame.Exited{Type: frame.TypeExited, Code: -1}
	if st, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok {
		switch {
		case st.Signaled():
			ex.Signal = int(st.Signal())
		case st.Exited():
			ex.Code = st.ExitStatus()
		}
	}
	r.errMu.Lock()
	if r.scriptEr != nil {
		ex.ErrorType, ex.ErrorAt = r.scriptEr.ErrorType, r.scriptEr.ErrorAt
	}
	r.errMu.Unlock()
	return ex
}

// pumpOutput schickt stdout in Abschnitten; ein angebrochenes UTF-8-Zeichen
// wandert in den nächsten Abschnitt.
func (r *runState) pumpOutput(stdout io.Reader) {
	buf := make([]byte, 64<<10)
	var carry []byte
	for {
		n, err := stdout.Read(buf)
		if n > 0 {
			data := append(carry, buf[:n]...)
			cut := incompleteTail(data)
			carry = append([]byte(nil), data[cut:]...)
			if cut > 0 && r.send(frame.Output{Type: frame.TypeOutput, Data: string(data[:cut])}) != nil {
				return
			}
		}
		if err != nil {
			if len(carry) > 0 {
				_ = r.send(frame.Output{Type: frame.TypeOutput, Data: string(carry)})
			}
			return
		}
	}
}

// pumpBootstrap forwards tool_call, ETL and object requests, and
// the bounded log, and retains the sanitized error metadata. The explicit log is the only extra text channel (M6).
func (r *runState) pumpBootstrap(ch io.Reader) {
	for {
		payload, err := frame.Read(ch, MaxJobFrame)
		if err != nil {
			return
		}
		typ, err := frame.TypeOf(payload)
		if err != nil {
			continue
		}
		switch typ {
		case frame.TypeLog:
			r.writeMu.Lock()
			truncated := r.log.Truncated()
			r.writeMu.Unlock()
			if truncated {
				continue
			}
			var msg frame.Log
			if json.Unmarshal(payload, &msg) == nil {
				// Cap and repair UTF-8 BEFORE retaining/forwarding (SEC B2).
				if r.sendLog(msg.Data) != nil {
					return
				}
			}
		case frame.TypeObjektOpen, frame.TypeObjektNext, frame.TypeObjektClose:
			if _, err := frame.Decode(payload); err != nil {
				continue
			}
			fallthrough
		case frame.TypeToolCall, frame.TypeETLOpen, frame.TypeETLNext:
			// ETL-Rahmen (Fassung 3) gehen unverändert durch: der Wächter liest
			// den Strom nicht und kennt keinen Inhalt, nur die Richtung.
			r.writeMu.Lock()
			err := writeRaw(r.conn, payload)
			r.writeMu.Unlock()
			if err != nil {
				return
			}
		case frame.TypeError:
			var se frame.ScriptError
			if json.Unmarshal(payload, &se) == nil {
				r.errMu.Lock()
				r.scriptEr = &se
				r.errMu.Unlock()
			}
		}
	}
}

// pumpMediator reicht tool_result und ETL- und Objektantworten an
// den Bootstrap durch (Richtung vermittler → Skript). Endet die Verbindung,
// ist der Lauf vorbei (timeout, Grenze, V1).
func (r *runState) pumpMediator(ch io.Writer) {
	for {
		payload, err := frame.Read(r.conn, MaxJobFrame)
		if err != nil {
			return
		}
		typ, err := frame.TypeOf(payload)
		if err != nil {
			continue
		}
		switch typ {
		case frame.TypeObjektBereit, frame.TypeObjektChunk, frame.TypeObjektEnd:
			if _, err := frame.DecodeToGuard(payload, 0); err != nil {
				continue
			}
			fallthrough
		case frame.TypeToolResult, frame.TypeETLChunk, frame.TypeETLEnd:
			if writeRaw(ch, payload) != nil {
				return
			}
		}
	}
}

func writeRaw(w io.Writer, payload []byte) error {
	var hdr [4]byte
	n := len(payload)
	hdr[0], hdr[1], hdr[2], hdr[3] = byte(n>>24), byte(n>>16), byte(n>>8), byte(n)
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

// incompleteTail liefert die Länge von data ohne ein angebrochenes
// UTF-8-Zeichen am Ende.
func incompleteTail(data []byte) int {
	for i := len(data) - 1; i >= 0 && i >= len(data)-utf8.UTFMax; i-- {
		if utf8.RuneStart(data[i]) {
			if utf8.FullRune(data[i:]) {
				return len(data)
			}
			return i
		}
	}
	return len(data)
}

// finishOps

func (r *runState) SendExited() {
	if r.aborted || r.exited == nil {
		return
	}
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	_ = frame.Write(r.conn, r.exited)
	if stream, ok := r.conn.(*pipes); ok {
		// Nach Ablauf der Gnadenfrist können Pumpen noch auf writeMu warten.
		stream.Writer = io.Discard
	}
}

func (r *runState) KillAll() { _ = syscall.Kill(-1, syscall.SIGKILL) }

func (r *runState) ReapAll() {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var st syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &st, syscall.WNOHANG, nil)
		if errors.Is(err, syscall.ECHILD) {
			return
		}
		if pid <= 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func (r *runState) OthersAlive() bool { return others("/proc") }

func (r *runState) Close() { _ = r.conn.Close() }

func (r *runState) SleepUntil(t time.Time) { time.Sleep(time.Until(t)) }
