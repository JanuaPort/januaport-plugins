package laufkern_test

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"testing"
)

func TestObjektScopeKeinWerkzeug(t *testing.T) {
	for _, name := range []string{"etl_objekt_url", "etl-objekt-url", "etl-objekt_url"} {
		tc := tool
		tc.Name = name
		r, b := run(t, wire(t, tc, ok), call(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`"https://privat"`), nil
		}), name)
		p, err := frame.Read(b, 4096)
		if r.End != "ok" || err != nil || !bytes.Contains(p, []byte(`"isError":true`)) || bytes.Contains(p, []byte("https:")) {
			t.Error(name)
		}
	}
}
