package client

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/etl"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/laufkern/kanal"
	"github.com/januaport/januaport-plugins/laufkern/runlog"
)

const sandboxRepository = "ghcr.io/januaport/script-runner"

//go:embed mount_check.py
var mountCheck string

type wheelMount struct{ dir, hash string }

func sandboxArguments(key, profile, ref string, l LocalLimits, podman bool, mount wheelMount) []string {
	owner := "uid=65532,gid=65532"
	if podman {
		// Podman 4.9.3 lehnt uid/gid für tmpfs ab. U übernimmt den Containerbenutzer.
		owner = "U"
	}
	memory := strconv.FormatInt(l.Memory+l.Disk, 10)
	args := []string{
		"run", "-i", "--read-only", "--cap-drop", "ALL",
		"--security-opt", "no-new-privileges", "--security-opt", "seccomp=" + profile,
		"--user", "65532:65532", "--network", "none", "--pids-limit", "128",
		"--cpus", fmt.Sprintf("%d.%03d", l.CPU/1000, l.CPU%1000),
		"--memory", memory, "--memory-swap", memory,
		"--tmpfs", fmt.Sprintf("/work:size=%d,noexec,nosuid,nodev,mode=0700,%s", l.Disk, owner),
		"--label", "ai.januaport.run=" + key, "--log-driver", "none", "--name", containerName(key),
		"--pull", "never",
	}
	if mount.hash == "" {
		return append(args, ref, "guard", "--kanal", "stdio")
	}
	src, dst := filepath.Join(mount.dir, mount.hash), "/libs/"+mount.hash
	if podman {
		args = append(args, "-v", src+":"+dst+":ro,nosuid,nodev")
	} else {
		args = append(args, "--mount", "type=bind,src="+src+",dst="+dst+",readonly")
	}
	return append(args, "--entrypoint", "/usr/local/bin/python3", ref, "-I", "-S", "-B", "-c", mountCheck, dst)
}

func (d *DockerExecutor) runSandbox(ctx context.Context, state *State, key, digest string, job frame.Job, mount wheelMount, l LocalLimits, calls int, tools *sandboxTools, podman bool) (out laufkern.Ergebnis) {
	fail := laufkern.Ergebnis{End: "refused", Detail: "runtime"}
	cli, ok := d.CLI.(ExecDocker)
	if !ok || !sandboxDigest.MatchString(digest) || !l.Valid() || d.blocked.Load() {
		return fail
	}
	ref := sandboxRepository + "@" + digest
	if _, err := cli.Call(ctx, nil, "pull", ref); err != nil {
		return fail
	}
	raw, err := cli.Call(ctx, nil, "image", "inspect", "--format", "{{index .RepoDigests}}", ref)
	if err != nil || !repoDigestMatches(raw, strings.TrimPrefix(digest, "sha256:")) {
		return fail
	}
	const profile = "jnpt-seccomp.json"
	if state.Use(func() error { return state.write(profile, []byte(laufkern.JNPT())) }) != nil {
		return fail
	}
	args := sandboxArguments(key, filepath.Join(state.Root, profile), ref, l, podman, mount)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli.Path, append(slices.Clone(cli.prefix), args...)...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail
	}
	defer func() { _ = stdin.Close() }()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail
	}
	defer func() { _ = stdout.Close() }()
	// Stderr bleibt nil (/dev/null), auch bei Stromfehlern.
	if cmd.Start() != nil {
		return fail
	}
	name := containerName(key)
	defer func() {
		// Auch nach Abbruch oder fehlgeschlagenem inspect muss rm noch laufen.
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if d.removeContainer(cleanup, name, "-f") != nil {
			out = fail
		}
	}()
	// Auch blockierte Writes und der Handshake unterliegen der Wandzeit.
	stop := context.AfterFunc(ctx, func() { _ = stdin.Close(); _ = stdout.Close() })
	defer stop()
	spec := laufkern.Spec{Tools: tools.declared, OutputBytes: l.Output, ToolCalls: calls}
	out = stdioRun(ctx, stdout, stdin, job, spec, tools)

	// EOF kann vor dem endgültigen Containerstatus eintreffen. Die CLI bei
	// Kanalverlust nicht vorzeitig töten, aber auch nicht unbegrenzt warten.
	_ = stdin.Close()
	_ = stdout.Close()
	if out.End == "refused" || (out.End == "limit" && out.Detail != "sandbox_lost" && out.Detail != "memory") {
		cancel()
	}
	grace := time.AfterFunc(2*time.Second, cancel)
	waitErr := cmd.Wait()
	grace.Stop()
	if d.sandboxOOM(name, ctx.Err() != nil) && out.Detail == "sandbox_lost" {
		out.Detail = "memory"
	}
	var exit *exec.ExitError
	if mount.hash != "" && out.Detail == "sandbox_lost" && errors.As(waitErr, &exit) && exit.ExitCode() == 78 {
		fail.Log = "Mount /libs erfordert ro,nosuid,nodev und ausführbare Bibliotheken."
		return fail
	}
	return out
}

func (d *DockerExecutor) sandboxOOM(name string, aborted bool) bool {
	// Die Wandzeit kann bereits abgelaufen sein. Ein abgebrochener CLI-Prozess
	// lässt den Container unter Umständen weiterlaufen.
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	if aborted {
		_, _ = d.CLI.Call(ctx, nil, "kill", name)
	}
	b, err := d.CLI.Call(ctx, nil, "inspect", "--format", "{{.State.OOMKilled}} {{.State.ExitCode}}", name)
	fields := strings.Fields(string(b))
	if err != nil || len(fields) != 2 {
		return false
	}
	// Exit 137 allein belegt nur SIGKILL, nicht dessen Ursache.
	_, err = strconv.Atoi(fields[1])
	return err == nil && fields[0] == "true"
}

func stdioRun(ctx context.Context, stdout io.Reader, stdin io.Writer, job frame.Job, spec laufkern.Spec, tools *sandboxTools) laufkern.Ergebnis {
	b, err := frame.Read(stdout, frame.MaxFromSandbox)
	if errors.Is(err, frame.ErrTooLarge) || errors.Is(err, frame.ErrEmpty) {
		return laufkern.Ergebnis{End: "limit", Detail: "frame"}
	}
	lost := laufkern.Ergebnis{End: "limit", Detail: "sandbox_lost"}
	if err != nil {
		return lost
	}
	msg, err := frame.Decode(b)
	hello, ok := msg.(*frame.Hello)
	if err != nil || !ok || hello.Profile != "jnpt" || hello.Seccomp != 2 {
		return laufkern.Ergebnis{End: "refused", Detail: "runtime"}
	}
	if frame.Write(stdin, job) != nil {
		return lost
	}
	k := kanal.New(ctx, stdout, stdin)
	if !slices.Contains(tools.declared, laufkern.ETLScope) {
		return tools.run(ctx, k, spec, nil)
	}
	w, ok := stdin.(etl.Writer)
	if !ok {
		return lost
	}
	session := etl.New(tools.opener, w, tools.opener != nil, tools.declared)
	defer session.Shutdown()
	result := tools.run(ctx, k, spec, session)
	if tools.opener != nil {
		tools.report = session.Report(result.End == "ok" || result.End == "error")
	}
	return result
}

type sandboxChannel struct {
	laufkern.Kanal
	frames <-chan frame.Input
}

func (k sandboxChannel) Frames() <-chan frame.Input { return k.frames }

// Der Laufkern weist fremde Namen schon vor Call ab. Nur Typ und Name
// mitlesen und die unveränderten Rahmen ohne Puffer weiterreichen.
func (w *sandboxTools) run(ctx context.Context, k laufkern.Kanal, spec laufkern.Spec, stream laufkern.Erweiterung) laufkern.Ergebnis {
	frames := make(chan frame.Input)
	stop := make(chan struct{})
	done := make(chan struct{})
	var reason string
	var calls int
	go func() {
		defer close(done)
		defer close(frames)
		for {
			select {
			case <-stop:
				return
			case f, ok := <-k.Frames():
				if !ok {
					return
				}
				if reason == "" {
					var header struct{ Type, Name string }
					if json.Unmarshal(f.Payload, &header) == nil && header.Type == frame.TypeToolCall {
						calls++
						reason = w.denial(header.Name)
					}
				}
				select {
				case frames <- f:
				case <-stop:
					return
				}
			}
		}
	}()
	res := laufkern.Run(ctx, sandboxChannel{k, frames}, spec, w, stream)
	close(stop)
	<-done
	// Vorgezogene, ungültige oder überzählige Rahmen zählt der Laufkern nicht.
	if calls > res.ToolCalls {
		reason = ""
	}
	if gateway := w.gateway.Load(); gateway != nil {
		if reason != "" {
			reason += "\n"
		}
		reason += *gateway
	}
	if reason != "" {
		var log runlog.Buffer
		log.Collect(reason)
		if res.Log != "" {
			log.Collect("\n")
			log.Collect(res.Log)
		}
		res.Log = log.String()
	}
	return res
}
