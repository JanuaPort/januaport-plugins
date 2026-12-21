package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime/pprof"
	"syscall"
	"time"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/etl"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/laufkern/kanal"
)

type fake struct{ body io.Reader }

func (f fake) Open(context.Context, []byte) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/x-ndjson"}}, Body: io.NopCloser(f.body)}, nil
}

// Nummerierte Zeilen mit gemeinsamem Füllbereich. Nur die letzte ist kürzer.
func source(n int) (fake, string) {
	pad := bytes.Repeat([]byte("x"), frame.MaxETLChunkRaw)
	end := []byte("{\"t\":\"end\",\"grund\":\"fertig\"}\n")
	var parts []io.Reader
	h := sha256.New()
	add := func(b []byte) { h.Write(b); parts = append(parts, bytes.NewReader(b)) }
	for i := 0; i < n; i++ {
		head := []byte(fmt.Sprintf(`{"i":"%04d","data":"`, i))
		tail := []byte("\"}\n")
		if i == n-1 {
			tail = append(tail, end...)
		}
		add(head)
		add(pad[:len(pad)-len(head)-len(tail)])
		add(tail)
	}
	return fake{io.MultiReader(parts...)}, fmt.Sprintf("%x", h.Sum(nil))
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func cpu() float64 {
	var u syscall.Rusage
	must(syscall.Getrusage(syscall.RUSAGE_SELF, &u))
	return float64(u.Utime.Nano()+u.Stime.Nano()) / 1e9
}

type receipt struct {
	Bytes, Chunks       int
	SHA                 string
	Decode, Hash, Parse float64
}

func main() {
	mode := os.Args[1]
	n := 1 << 30 / frame.MaxETLChunkRaw
	if mode == "short" || mode == "flip" {
		n = 2
	}
	f, want := source(n)
	size := n * frame.MaxETLChunkRaw
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python", "-IB", "/probe/job.py", "/probe", mode)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	must(err)
	out, err := cmd.StdoutPipe()
	must(err)
	tools := []string{laufkern.ETLScope}
	s := etl.New(f, in.(*os.File), true, tools)
	defer s.Shutdown()
	if mode == "profile" {
		file, err := os.Create("/probe/cpu.pprof")
		must(err)
		defer file.Close()
		must(pprof.StartCPUProfile(file))
		defer pprof.StopCPUProfile()
	}
	c := cpu()
	start := time.Now()
	must(cmd.Start())
	result := laufkern.Run(ctx, kanal.New(ctx, out, in), laufkern.Spec{Tools: tools, OutputBytes: 4096}, nil, s)
	in.Close()
	must(cmd.Wait())
	wall := time.Since(start).Seconds()
	runner := cpu() - c
	job := (cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()).Seconds()
	report := s.Report(true)
	if result.End != "ok" || report == nil || report.Status != laufkern.StreamFertig || report.Bytes != int64(size) {
		panic(fmt.Sprint(result, report))
	}
	var r receipt
	must(json.Unmarshal(result.Output, &r))
	if r.Chunks != n {
		panic("Stückzahl")
	}
	verify(r, size, want)

	fmt.Printf("%s %+v wall=%.4f MiB/s=%.2f Go=%.4f Python=%.4f CPU=%.2f%%\n", mode, r, wall, float64(size)/(1<<20)/wall, runner, job, 100*(runner+job)/wall)
}

func verify(r receipt, size int, want string) {
	if r.Bytes != size {
		panic("Länge")
	}
	if r.SHA != want {
		panic("SHA")
	}
}
