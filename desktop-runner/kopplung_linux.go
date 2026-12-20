package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
)

func uhrMeldung(delta time.Duration) serverMeldung {
	wert := delta.Round(time.Minute).String()
	if delta.Abs() < time.Minute {
		wert = delta.Round(time.Millisecond).String()
	}
	if delta > 0 {
		wert = "+" + wert
	}
	return serverMeldung("Uhr des Servers weicht ab: " + wert)
}

// Ausschließlich feste Klassen, gemessene Zeiten und der Host der geprüften
// Anlagen-URL. Weder Fehlertexte noch Antwortdaten übernehmen.
func kopplungsfehler(err error, adresse string) error {
	u, e := url.Parse(adresse)
	if e != nil {
		return client.ErrProtocol
	}
	host := u.Hostname()
	var httpErr *client.HTTPError
	var offset client.PairClockOffset
	var invalid x509.CertificateInvalidError
	var ca x509.UnknownAuthorityError
	var name x509.HostnameError
	var verify *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var op *net.OpError
	var dns *net.DNSError
	var netErr net.Error
	var klasse string
	switch {
	case errors.Is(err, client.ErrPairCode), errors.As(err, &httpErr) && httpErr.Status == 401 && httpErr.Class == "unauthorized":
		meldung := serverMeldung("Kopplungscode ungültig oder abgelaufen")
		if u.Scheme == "http" {
			meldung += "\nKlartext-HTTP nimmt der Kern nur über Loopback an; Läufer und Kern auf einem Host: HTTPS oder Host-Netz verwenden."
		}
		return meldung
	case errors.As(err, &offset):
		return uhrMeldung(time.Duration(offset))
	case errors.Is(err, client.ErrFingerprint):
		klasse = "Fingerabdruck"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired && invalid.Cert != nil:
		if delta := time.Until(invalid.Cert.NotBefore); delta > 0 {
			return uhrMeldung(delta)
		}
		klasse = "Zertifikat abgelaufen"
	case errors.As(err, &ca):
		klasse = "unbekannte Zertifizierungsstelle"
	case errors.As(err, &name):
		klasse = "Hostname"
	case errors.As(err, &verify):
		klasse = "Zertifikat"
	case errors.As(err, &record), errors.As(err, &op) && op.Op == "remote error":
		klasse = "Handshake"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &dns), errors.As(err, &op), errors.As(err, &netErr) && netErr.Timeout():
		return serverMeldung("Kern nicht erreichbar: " + host)
	default:
		return err
	}
	return serverMeldung("TLS-Prüfung fehlgeschlagen: " + klasse + ", Host " + host)
}
