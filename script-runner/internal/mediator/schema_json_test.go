package mediator

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// JanuaPort/januaport#2165: Ein Pin, dessen Eingabeschema keine JSON-Form hat,
// ist invalid wie bei jedem anderen ungültigen Manifest.
func TestSchemaOhneJSONFormIstInvalid(t *testing.T) {
	for _, c := range []struct{ name, extra string }{
		{"nan", "  default: .nan\n"},
		{"bool_schluessel", "  properties: {true: {type: string}}\n"},
		{"zu_tief", "  default: " + strings.Repeat("[", 9996) + strings.Repeat("]", 9996) + "\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx := newFixtureWith(t, func(f *fixture) {
				man := strings.Replace(quickManifest, "name: quick", "name: schema", 1)
				man = strings.Replace(man, "  type: object\n", "  type: object\n"+c.extra, 1)
				f.write("schema/jnpt-script.yaml", man)
				f.write("schema/main.py", "x\n")
			})
			e := newEnvFx(t, fx, []pinRow{
				{Name: "quick", Path: "quick", Commit: fx.commit},
				{Name: "schema", Path: "schema", Commit: fx.commit},
			})
			dialGuard(t, e.sock, "i1", 2)

			meta, tools := e.listeMitFrist("quick")
			if len(tools) != 1 || tools[0] != "quick" {
				t.Fatalf("Werkzeuge = %v, erwartet nur quick", tools)
			}
			for _, p := range meta.Pins {
				if p.Name == "schema" && (p.State != contract.StateInvalid || p.Reason != contract.ReasonManifestInvalid) {
					t.Fatalf("Pin schema = %s/%s, erwartet invalid/%s", p.State, p.Reason, contract.ReasonManifestInvalid)
				}
			}
			if len(meta.Pins) != 2 {
				t.Fatalf("Pins = %+v", meta.Pins)
			}
		})
	}
}

// listeMitFrist wartet mit kurzer Frist je Anfrage, bis want als Werkzeug
// erscheint.
func (e *env) listeMitFrist(want string) (contract.RunnerMeta, []string) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h := http.Header{}
	h.Set("Authorization", "Bearer "+testKey)
	s, err := e.session(h)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for {
		res, err := s.ListTools(ctx, nil)
		if err != nil {
			e.t.Fatalf("Werkzeugliste ohne Antwort: %v", err)
		}
		var names []string
		for _, tool := range res.Tools {
			names = append(names, tool.Name)
		}
		for _, n := range names {
			if n == want {
				b, _ := json.Marshal(res.Meta[contract.MetaRunner])
				var meta contract.RunnerMeta
				if err := json.Unmarshal(b, &meta); err != nil {
					e.t.Fatal(err)
				}
				return meta, names
			}
		}
		select {
		case <-ctx.Done():
			e.t.Fatalf("%s wird nicht ready: %v", want, names)
		case <-time.After(20 * time.Millisecond):
		}
	}
}
