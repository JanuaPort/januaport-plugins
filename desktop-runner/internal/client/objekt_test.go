package client

import (
	"context"
	"encoding/json"
	"testing"
)

func TestObjektScopeAmAdapter(t *testing.T) {
	for _, name := range []string{"etl_objekt_url", "etl-objekt_url"} {
		w := sandboxTools{token: "test", declared: []string{name}, mcp: func(context.Context, string, int64, string, json.RawMessage) (json.RawMessage, error) {
			t.Errorf("Scope bei MCP: %s", name)
			return json.RawMessage(`{}`), nil
		}}
		if _, err := w.Call(t.Context(), name, json.RawMessage(`{}`)); err == nil {
			t.Error(name)
		}
	}
}
