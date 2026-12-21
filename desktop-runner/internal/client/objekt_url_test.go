package client

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

func objektGolden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../contract/golden-v7/objekt_url_" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var leseAuftrag = frame.ObjektOpen{Type: "objekt_open", ID: 1, Ablage: "lager", Schluessel: "eingang/a.csv", Richtung: "lesen"}

func objektKern(t *testing.T, h http.HandlerFunc) *API {
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer jnpt_synthetic" ||
			!slices.Equal(r.Header.Values("X-Jnpt-Run-Token"), []string{"RUN_SECRET"}) ||
			r.Header.Get("X-Jnpt-Desktop-Contract") != "7" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get(appTokenHeader) != "" {
			t.Error("Tokenrollen")
		}
		h(w, r)
	})
	if err := a.Server("rootless"); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestObjektRouten(t *testing.T) {
	req, res, end := objektGolden(t, "anfrage"), objektGolden(t, "antwort"), objektGolden(t, "ergebnis")
	res = strings.Replace(res, "2026-12-21T15:02:00Z", time.Now().UTC().Add(time.Minute).Format(time.RFC3339), 1)
	for i, tc := range []struct {
		code             int
		from, to, status string
	}{
		{200, "", "", "ok"}, {200, "GET", "PUT", "vertrag"}, {200, "Range", "range", "vertrag"},
		{200, `,"kopf"`, `,"URL":"https://fremd.invalid","kopf"`, "vertrag"},
		{200, "0011", "ABCD", "vertrag"}, {200, "0011", "11", "vertrag"},
		{200, `"Range"`, `"Cookie":"x","Range"`, "vertrag"}, {200, `"Range"`, `"Range":"x","Range"`, "vertrag"},
		{200, `"gueltig_bis":"`, `"gueltig_bis":"2000-01-01T00:00:00Z","x":"`, "vertrag"},
		{200, "Z\"}", ".000Z\"}", "vertrag"}, {200, res, strings.Replace(objektGolden(t, "antwort"), "2026", "2000", 1), "vertrag"},
		{400, "", "", "abgewiesen"}, {401, "", "", "abgewiesen"}, {403, "", "", "abgewiesen"}, {413, "", "", "zu_gross"}, {429, "", "", "fehler"}, {503, "", "", "fehler"}, {409, "", "", "vertrag"},
	} {
		t.Run(fmt.Sprintf("%d-%d", tc.code, i), func(t *testing.T) {
			a := objektKern(t, func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				switch r.URL.RequestURI() {
				case "/api/device/v1/objekt-url":
					if string(b) != req {
						t.Error("Auftrag")
					}
					w.WriteHeader(tc.code)
					if tc.code == 200 {
						io.WriteString(w, strings.Replace(res, tc.from, tc.to, 1))
					} else {
						io.WriteString(w, `{"error":{"class":"test","message":"fest"}}`)
					}
				case "/api/device/v1/objekt-url/ergebnis":
					if string(b) != end {
						t.Error("Ergebnis")
					}
					w.WriteHeader(204)
				default:
					t.Error("Route")
				}
			})
			d := objektDienst{api: a, token: "RUN_SECRET"}
			v, status := d.anfordern(t.Context(), leseAuftrag)
			if status != tc.status {
				t.Error(status)
			}
			if status == "ok" {
				d.melden(objektErgebnis{v.ID, "ok", 5, "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"})
			}
		})
	}
}

func TestObjektOhneAusweis(t *testing.T) {
	for _, mode := range []string{"alt", "geraet", "lauf", "widerruf", "injektion"} {
		a := objektKern(t, func(http.ResponseWriter, *http.Request) { t.Error(mode) })
		d := objektDienst{api: a, token: "RUN_SECRET"}
		switch mode {
		case "alt":
			a.contract = 6
		case "geraet":
			a.token = ""
		case "lauf":
			d.token = ""
		case "widerruf":
			a.revoked.Store(true)
		case "injektion":
			d.token += "\r\nX: y"
		}
		if _, status := d.anfordern(t.Context(), leseAuftrag); status != "abgewiesen" {
			t.Error(mode, status)
		}
	}
}
