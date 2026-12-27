package client

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ErrAdresse: Die Adresse der Anlage ist nicht zulässig (#2136, A12b). Wer sie liefert, liefert Code, der auf dem PC
// läuft: nur HTTPS ohne Zusätze, und die Vorgabe der IT geht vor.
var ErrAdresse = errors.New("adresse")

// PruefeAnlage liefert die Adresse in Normalform (Kleinschreibung, ohne Schrägstrich und ohne Standard-Port).
func PruefeAnlage(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 253+len("https://:65535") || strings.ContainsAny(raw, " \t\r\n\\%#?") {
		return "", ErrAdresse
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", ErrAdresse
	}
	host := strings.ToLower(u.Hostname())
	if !anlagenHost(host) {
		return "", ErrAdresse
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if port == "" {
		if strings.HasSuffix(u.Host, ":") {
			return "", ErrAdresse
		}
		return "https://" + host, nil
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", ErrAdresse
	}
	if n != 443 {
		host += ":" + strconv.Itoa(n)
	}
	return "https://" + host, nil
}

func anlagenHost(h string) bool {
	if net.ParseIP(h) != nil {
		return true
	}
	if h == "" || len(h) > 253 {
		return false
	}
	for _, c := range h {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

// WaehleAnlage wendet die Vorgabe der IT an: Ist sie gesetzt, gilt genau sie, eine kaputte Vorgabe öffnet nichts.
func WaehleAnlage(vorgabe, angefragt string) (string, error) {
	want, err := PruefeAnlage(angefragt)
	if err != nil {
		return "", err
	}
	if vorgabe == "" {
		return want, nil
	}
	fest, err := PruefeAnlage(vorgabe)
	if err != nil || fest != want {
		return "", ErrAdresse
	}
	return fest, nil
}
