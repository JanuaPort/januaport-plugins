package client

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

var errBucketZiel = errors.New("Speicherziel gesperrt")

// Control sieht nach der Auflösung jeden einzelnen Verbindungsversuch.
func bucketControl(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	ip := a.Addr().Unmap().WithZone("")
	if err != nil || ip.IsLoopback() || ip.IsUnspecified() ||
		netip.MustParsePrefix("0.0.0.0/8").Contains(ip) ||
		netip.MustParsePrefix("169.254.0.0/16").Contains(ip) ||
		ip == netip.MustParseAddr("fd00:ec2::254") || ip == netip.MustParseAddr("100.100.100.200") {
		return errBucketZiel
	}
	return nil
}

type bucketFactory func(string) *http.Client

// *url.Error enthält die Signatur. Den Text schon an der HTTP-Grenze
// ersetzen und die Ursache nur für errors.Is/As erhalten.
func bucketDo(client *http.Client, req *http.Request) (*http.Response, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, &netzFehler{err}
	}
	return resp, nil
}

func bucketClient(target string) *http.Client {
	d := net.Dialer{Timeout: 10 * time.Second, Control: bucketControl}
	tr := &http.Transport{
		DisableKeepAlives: true, DisableCompression: true,
		TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 15 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != target {
				return nil, errBucketZiel
			}
			return d.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

var signedRange = regexp.MustCompile(`^bytes=0-([0-9]+)$`)
var contentRange = regexp.MustCompile(`^bytes 0-([0-9]+)/([0-9]+)$`)

func bucketLength(r *http.Response, last int64) (int64, string) {
	if r.StatusCode != http.StatusPartialContent || len(r.Header.Values("Content-Range")) != 1 {
		return 0, frame.ObjektAbgebrochen
	}
	m := contentRange.FindStringSubmatch(r.Header.Get("Content-Range"))
	if m == nil {
		return 0, frame.ObjektAbgebrochen
	}
	end, e := strconv.ParseInt(m[1], 10, 64)
	size, s := strconv.ParseInt(m[2], 10, 64)
	if e != nil || s != nil || size <= 0 {
		return 0, frame.ObjektAbgebrochen
	}
	if size-1 > last || size > frame.MaxObjektBytes {
		return 0, frame.ObjektZuGross
	}
	if end != size-1 || r.ContentLength >= 0 && r.ContentLength != size {
		return 0, frame.ObjektAbgebrochen
	}
	return size, frame.ObjektOK
}

func hostKey(h string) string {
	if ip, e := netip.ParseAddr(h); e == nil {
		return ip.Unmap().String()
	}
	return strings.ToLower(strings.TrimRight(h, "."))
}

func (f bucketFactory) get(ctx context.Context, gateway, raw, rng string, idle time.Duration) (io.ReadCloser, int64, string) {
	u, err := url.Parse(raw)
	m := signedRange.FindStringSubmatch(rng)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || hostKey(u.Hostname()) == hostKey(gateway) || m == nil {
		return nil, 0, frame.ObjektVertrag
	}
	last, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return nil, 0, frame.ObjektVertrag
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	ctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		cancel()
		return nil, 0, frame.ObjektVertrag
	}
	req.Header.Set("Range", rng)
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := bucketDo(f(net.JoinHostPort(u.Hostname(), port)), req)
	if err != nil {
		cancel()
		return nil, 0, frame.ObjektAbgebrochen
	}
	n, status := bucketLength(resp, last)
	if status != frame.ObjektOK {
		cancel()
		resp.Body.Close()
		return nil, 0, status
	}
	return &bucketBody{resp.Body, ctx, cancel, time.AfterFunc(idle, cancel), idle}, n, status
}

// Die Pause bis zum nächsten objekt_next zählt ebenfalls als Stillstand.
type bucketBody struct {
	body   io.ReadCloser
	ctx    context.Context
	cancel context.CancelFunc
	timer  *time.Timer
	idle   time.Duration
}

func (b *bucketBody) Read(p []byte) (int, error) {
	if b.ctx.Err() != nil {
		return 0, io.ErrClosedPipe
	}
	n, err := b.body.Read(p)
	if b.ctx.Err() != nil || err != nil && err != io.EOF {
		return 0, io.ErrClosedPipe
	}
	if n > 0 {
		b.timer.Reset(b.idle)
	}
	return n, err
}

func (b *bucketBody) Close() error {
	b.timer.Stop()
	b.cancel()
	return b.body.Close()
}
