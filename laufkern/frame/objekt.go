package frame

import (
	"encoding/base64"
	"io/fs"
	"regexp"
	"strings"
	"unicode"
)

const (
	TypeObjektOpen   = "objekt_open"
	TypeObjektNext   = "objekt_next"
	TypeObjektBereit = "objekt_bereit"
	TypeObjektChunk  = "objekt_chunk"
	TypeObjektEnd    = "objekt_end"
	MaxObjektChunk   = 256 << 10
	MaxObjektBytes   = 5 << 30

	ObjektOK              = "ok"
	ObjektAbgewiesen      = "abgewiesen"
	ObjektZuGross         = "zu_gross"
	ObjektAbgebrochen     = "abgebrochen"
	ObjektFehler          = "fehler"
	ObjektVertrag         = "vertrag"
	ObjektNichtVerfuegbar = "nicht_verfuegbar"
)

type ObjektOpen struct {
	Type       string `json:"type"`
	ID         int64  `json:"id"`
	Ablage     string `json:"ablage"`
	Schluessel string `json:"schluessel"`
	Richtung   string `json:"richtung"`
}
type ObjektNext struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
}
type ObjektBereit struct {
	Type   string `json:"type"`
	ID     int64  `json:"id"`
	Laenge int64  `json:"laenge"`
}
type ObjektChunk struct {
	Type    string `json:"type"`
	ID      int64  `json:"id"`
	DataB64 string `json:"data_b64"`
}
type ObjektEnd struct {
	Type   string `json:"type"`
	ID     int64  `json:"id"`
	Status string `json:"status"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type objektRahmen interface{ gueltig() bool }

var ablageName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,127}$`)
var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (o *ObjektOpen) gueltig() bool {
	k := o.Schluessel
	return o.ID > 0 && o.Richtung == "lesen" && ablageName.MatchString(o.Ablage) &&
		len(k) <= 256 && k != "." && fs.ValidPath(k) && !strings.ContainsAny(k, `:\`) && strings.IndexFunc(k, unicode.IsControl) < 0
}
func (o *ObjektNext) gueltig() bool   { return o.ID > 0 }
func (o *ObjektBereit) gueltig() bool { return o.ID > 0 && o.Laenge >= 0 && o.Laenge <= MaxObjektBytes }
func (o *ObjektChunk) gueltig() bool {
	if o.ID <= 0 || len(o.DataB64) > base64.StdEncoding.EncodedLen(MaxObjektChunk) || strings.ContainsAny(o.DataB64, "\r\n") {
		return false
	}
	b, err := base64.StdEncoding.Strict().DecodeString(o.DataB64)
	return err == nil && len(b) > 0 && len(b) <= MaxObjektChunk
}
func (o *ObjektEnd) gueltig() bool {
	if o.ID <= 0 || o.Bytes < 0 || o.Bytes > MaxObjektBytes {
		return false
	}
	switch o.Status {
	case ObjektOK:
		return digest.MatchString(o.SHA256)
	case ObjektAbgewiesen, ObjektZuGross, ObjektAbgebrochen, ObjektFehler, ObjektVertrag, ObjektNichtVerfuegbar:
		return o.SHA256 == ""
	}
	return false
}
