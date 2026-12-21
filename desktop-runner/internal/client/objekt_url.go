package client

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

type objektDienst struct {
	api        *API
	token      string
	bucket     bucketFactory
	idle       time.Duration
	cancel     context.CancelFunc
	widerrufen bool
}

type objektAnfrage struct {
	Ablage     string `json:"ablage"`
	Schluessel string `json:"schluessel"`
	Richtung   string `json:"richtung"`
}
type objektURL struct {
	ID      string            `json:"transfer_id"`
	Laenge  int64             `json:"laenge"`
	Methode string            `json:"methode"`
	URL     string            `json:"url"`
	Kopf    map[string]string `json:"kopf"`
	Bis     string            `json:"gueltig_bis"`
}
type objektErgebnis struct {
	ID     string `json:"transfer_id"`
	Status string `json:"status"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

var transferID = regexp.MustCompile("^[0-9a-f]{32}$")

// Genau ein starker Entity-Tag, weder Wildcard noch Liste. Der Wert
// einschließlich der Anführungszeichen gehört zur Signatur.
var objektETag = regexp.MustCompile(`^"[!#-~]*"$`)

// Engine.Revoke wartet auf activeDone. Erst abbrechen, nach release aufräumen.
func (d *objektDienst) widerruf() error {
	d.widerrufen = true
	if d.cancel != nil {
		d.cancel()
	}
	return nil
}

func (d *objektDienst) anfordern(ctx context.Context, o frame.ObjektOpen) (objektURL, string) {
	var v objektURL
	a := d.api
	if a.Contract() != ServerContract || a.revoked.Load() || a.token == "" || d.token == "" || strings.ContainsAny(d.token, "\r\n") {
		return v, frame.ObjektAbgewiesen
	}
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	b, code, _, err := a.exchangeWithRevoke(ctx, "POST", "objekt-url", objektAnfrage{o.Ablage, o.Schluessel, o.Richtung}, 0, d.token, "", 64<<10, d.widerruf)
	if err != nil || code != 200 {
		switch code {
		case 400, 401, 403:
			return v, frame.ObjektAbgewiesen
		case 413:
			return v, frame.ObjektZuGross
		case 429, 503:
			return v, frame.ObjektFehler
		case 0:
			if errors.Is(err, ErrRevoked) {
				return v, frame.ObjektAbgewiesen
			}
			if !errors.Is(err, ErrProtocol) {
				return v, frame.ObjektFehler
			}
		}
		return v, frame.ObjektVertrag
	}
	// strict verlangt die exakten Pflichtfelder. Die Feldzahl verhindert,
	// dass encoding/json zusätzlich etwa "URL" neben "url" akzeptiert.
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil {
		return v, frame.ObjektVertrag
	}
	if len(fields) == 2 {
		var leer struct {
			ID     string `json:"transfer_id"`
			Laenge int64  `json:"laenge"`
		}
		err := strict(b, &leer)
		v.ID = leer.ID
		if err != nil || !transferID.MatchString(leer.ID) || leer.Laenge != 0 {
			return v, frame.ObjektVertrag
		}
		return v, frame.ObjektOK
	}
	if strict(b, &v) != nil || len(fields) != 6 ||
		!transferID.MatchString(v.ID) || v.Laenge <= 0 || v.Laenge > frame.MaxObjektBytes ||
		v.Methode != "GET" || len(v.Kopf) != 2 || v.Kopf["Range"] == "" || !objektETag.MatchString(v.Kopf["If-Match"]) {
		return v, frame.ObjektVertrag
	}
	bis, e := time.Parse(time.RFC3339, v.Bis)
	if e != nil || bis.UTC().Format(time.RFC3339) != v.Bis || !bis.After(time.Now()) {
		return v, frame.ObjektVertrag
	}
	return v, frame.ObjektOK
}

func (d *objektDienst) melden(e objektErgebnis) {
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	_, _, _, _ = d.api.exchangeWithRevoke(ctx, "POST", "objekt-url/ergebnis", e, 0, d.token, "", 1024, d.widerruf)
}
