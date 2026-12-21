package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBucketFehlertext(t *testing.T) {
	req, _ := http.NewRequestWithContext(t.Context(), "GET", signiert, nil)
	_, err := bucketDo(bucketClient("anderes.ziel:443"), req)
	var cause *url.Error
	if !errors.As(err, &cause) || !errors.Is(err, errBucketZiel) || err == cause || strings.Contains(err.Error(), "example.com") || strings.Contains(err.Error(), "X-Amz-") {
		t.Fatal("ungeschützter Transportfehler")
	}
}

// net/http entkoppelt den Verbindungsaufbau vom Request-Kontext. Der
// Einmaltransport muss auch einen hängenden TLS-Handshake abbrechen.
func TestBucketAbbruchBeimAufbau(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	stopped := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	f := bucketFactory(func(target string) *http.Client {
		c := bucketClient(target)
		c.Transport.(*http.Transport).DialContext = func(dial context.Context, _, _ string) (net.Conn, error) {
			close(started)
			select {
			case <-dial.Done():
			case <-release:
			}
			close(stopped)
			return nil, io.ErrClosedPipe
		}
		return c
	})
	done := make(chan string, 1)
	go func() {
		_, _, status := f.get(ctx, "gateway", bucketAuftrag(signiert, "bytes=0-4"), time.Second)
		done <- status
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("kein Aufbau")
	}
	cancel()
	if <-done != "abgebrochen" {
		t.Fatal("Status")
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Aufbau lebt nach Abbruch weiter")
	}
}

func TestBucketProduktiv(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "127.0.0.2", "::ffff:127.0.0.1", "::1"} {
		addr := net.JoinHostPort(host, "443")
		dial := bucketClient(addr).Transport.(*http.Transport).DialContext
		for range 2 {
			c, err := dial(t.Context(), "tcp", addr)
			if c != nil {
				c.Close()
			}
			if !errors.Is(err, errBucketZiel) {
				t.Fatal(host, err)
			}
		}
	}
}

// Je Bereich die Ränder innen und außen, dazu die IPv4-Adressen in IPv6-Schreibweise.
func TestBucketSperrtabelle(t *testing.T) {
	for _, tc := range []struct {
		bereich, ip string
		gesperrt    bool
	}{
		{"Link-Local", "fe80::1", true},
		{"Link-Local mit Zone", "fe80::1%eth0", true},
		{"Link-Local Ende", "febf:ffff:ffff:ffff:ffff:ffff:ffff:ffff", true},
		{"vor Link-Local", "fe7f:ffff:ffff:ffff:ffff:ffff:ffff:ffff", false},
		{"nach Link-Local", "fec0::1", false},
		{"Multicast v4 Anfang", "224.0.0.0", true},
		{"Multicast v4 Ende", "239.255.255.255", true},
		{"vor Multicast v4", "223.255.255.255", false},
		{"nach Multicast v4", "240.0.0.0", false},
		{"Multicast v6", "ff02::1", true},
		{"Multicast v6 Ende", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", true},
		{"vor Multicast v6", "feff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", false},
		{"unspezifiziert", "::", true},
		{"unspezifiziert ausgeschrieben", "0:0:0:0:0:0:0:0", true},
		{"IPv4-kompatibel Loopback", "::127.0.0.1", true},
		{"IPv4-kompatibel Metadaten", "::169.254.169.254", true},
		{"nach dem Bereich ::", "::1:0:0", false},
		{"mapped 0.0.0.0", "::ffff:0.0.0.0", true},
		{"mapped 0.0.0.0/8", "::ffff:0.9.8.7", true},
		{"mapped Loopback", "::ffff:127.0.0.1", true},
		{"mapped Loopback hex", "::ffff:7f00:1", true},
		{"mapped Metadaten", "::ffff:169.254.169.254", true},
		{"mapped Metadaten hex", "::ffff:a9fe:a9fe", true},
		{"mapped Alibaba", "::ffff:100.100.100.200", true},
		{"mapped Multicast", "::ffff:224.0.0.1", true},
		{"mapped privat", "::ffff:10.0.0.1", false},
		{"Metadaten v6 mit Zone", "fd00:ec2::254%eth0", true},
		{"öffentlich v4", "52.219.0.1", false},
		{"öffentlich v6", "2a05:d050::1", false},
	} {
		if err := bucketControl("tcp", net.JoinHostPort(tc.ip, "443"), nil); (err != nil) != tc.gesperrt {
			t.Errorf("%s %s: gesperrt=%t, erwartet %t", tc.bereich, tc.ip, err != nil, tc.gesperrt)
		}
	}
}

func TestBucketWahl(t *testing.T) {
	for _, ip := range []string{"127.7.8.9", "::ffff:127.0.0.1", "::", "::1", "0.0.0.0", "0.9.8.7", "169.254.9.8", "fd00:ec2::254", "100.100.100.200", "::ffff:169.254.169.254", "fehler"} {
		if bucketControl("tcp", net.JoinHostPort(ip, "443"), nil) == nil {
			t.Error(ip)
		}
	}
	for _, ip := range []string{"10.0.0.1", "192.168.3.8", "172.16.0.1", "fd00::1"} {
		if bucketControl("tcp", net.JoinHostPort(ip, "443"), nil) != nil {
			t.Error(ip)
		}
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:42")
	c := bucketClient("localhost:443")
	tr := c.Transport.(*http.Transport)
	if tr.Proxy != nil || c.Jar != nil || !tr.DisableCompression || !tr.DisableKeepAlives || tr.ResponseHeaderTimeout <= 0 || tr.TLSHandshakeTimeout <= 0 {
		t.Fatal("Transport")
	}
	for range 2 {
		for _, addr := range []string{"localhost:443", "fremd.invalid:443"} {
			conn, err := tr.DialContext(t.Context(), "tcp", addr)
			if conn != nil {
				conn.Close()
			}
			if !errors.Is(err, errBucketZiel) {
				t.Fatalf("%s: %v", addr, err)
			}
		}
	}
}

// Nur im Test wird example.com auf den lokalen TLS-Server umgebogen.
func testBucket(t *testing.T, h http.HandlerFunc) bucketFactory {
	s := httptest.NewTLSServer(h)
	t.Cleanup(s.Close)
	return func(addr string) *http.Client {
		if addr != "example.com:443" {
			t.Errorf("Ziel %s", addr)
		}
		c := bucketClient(addr)
		tr := c.Transport.(*http.Transport)
		tr.TLSClientConfig = s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != addr {
				return nil, errBucketZiel
			}
			return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
		}
		return c
	}
}

const signiert = "https://example.com/a?X-Amz-Signature=GEHEIM"

func bucketAuftrag(raw, rng string) objektURL {
	return objektURL{URL: raw, Laenge: 5, Kopf: map[string]string{"Range": rng, "If-Match": `"etag-2"`}}
}

func TestBucketGET(t *testing.T) {
	for _, tc := range []struct {
		code       int
		cr, status string
	}{
		{206, "bytes 0-4/5", "ok"}, {200, "bytes 0-4/5", "abgebrochen"}, {416, "bytes */0", "abgebrochen"},
		{400, "", "abgebrochen"}, {307, "", "abgebrochen"}, {206, "", "abgebrochen"}, {206, "items 0-4/5", "abgebrochen"},
		{206, "bytes 1-5/6", "abgebrochen"}, {206, "bytes 0-3/5", "abgebrochen"}, {206, "bytes 0-4/*", "abgebrochen"},
		{206, "bytes 0-4/4", "abgebrochen"}, {206, "bytes 0-4/6", "abgebrochen"}, {206, "bytes 0-4/5 extra", "abgebrochen"},
		{206, "bytes 0-04/5", "abgebrochen"}, {206, "bytes 0-4/05", "abgebrochen"}, {412, "bytes 0-4/5", "abgebrochen"},
		{206, "bytes 0-3/4", "abgebrochen"}, {206, "doppelt", "abgebrochen"},
		{206, "falscheLaenge", "abgebrochen"},
	} {
		t.Run(fmt.Sprint(tc.code, tc.cr), func(t *testing.T) {
			var calls atomic.Int32
			f := testBucket(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("If-Match") != `"etag-2"` {
					t.Error("If-Match")
				}
				if calls.Add(1) != 1 || r.Host != "example.com" || r.Method != "GET" || r.URL.RequestURI() != "/a?X-Amz-Signature=GEHEIM" || r.Header.Get("Range") != "bytes=0-4" || r.Header.Get("Accept-Encoding") != "identity" {
					t.Error("GET")
				}
				for k := range r.Header {
					if strings.HasPrefix(k, "X-Jnpt-") || k == "Authorization" || k == "Cookie" {
						t.Error(k)
					}
				}
				// Eine verbotene Weiterleitung zählt oben als zweiter GET.
				// Der Fake soll auch beim Mutanten keine Endlosschleife bilden.
				if calls.Load() == 1 {
					w.Header().Set("Location", signiert)
				}
				w.Header().Set("Set-Cookie", "a=b")
				if tc.cr == "falscheLaenge" {
					w.Header().Set("Content-Range", "bytes 0-4/5")
					w.Header().Set("Content-Length", "4")
					w.WriteHeader(206)
					io.WriteString(w, "hell")
					return
				}
				if tc.cr == "doppelt" {
					w.Header()["Content-Range"] = []string{"bytes 0-4/5", "bytes 0-4/5"}
				} else {
					w.Header().Set("Content-Range", tc.cr)
				}
				w.WriteHeader(tc.code)
				if tc.code == 400 {
					io.WriteString(w, "<Error><Code>RequestTimeout</Code></Error>")
				} else {
					io.WriteString(w, "hello")
				}
			})
			q, n, status := f.get(t.Context(), "gateway", bucketAuftrag(signiert, "bytes=0-4"), time.Second)
			if q != nil {
				defer q.Close()
			}
			if status != tc.status || calls.Load() != 1 || status == "ok" && (q == nil || n != 5) {
				t.Fatal(n, status, calls.Load())
			}
		})
	}
}

func TestBucketZiel(t *testing.T) {
	f := bucketFactory(func(string) *http.Client { t.Fatal("Speicher erreicht"); return nil })
	for _, s := range []string{"http://example.com/a", "https://user@example.com", "https://GATEWAY.:9000", "https://gateway", "https:///a", "https://example.com/a#x", "%"} {
		if _, _, status := f.get(t.Context(), "gateway", bucketAuftrag(s, "bytes=0-4"), time.Second); status != "vertrag" {
			t.Error(s, status)
		}
	}
	for _, r := range []string{"", "bytes=1-2", "bytes=0-2,4-5", "bytes=0-999999999999999999999", "bytes=0-3\r\nX: y", "bytes=0-5", "bytes=0-3"} {
		if _, _, status := f.get(t.Context(), "gateway", bucketAuftrag(signiert, r), time.Second); status != "vertrag" {
			t.Error(r, status)
		}
	}
}
