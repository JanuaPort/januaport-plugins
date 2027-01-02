package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/agent-runner/internal/anthropic"
)

func katalogAus(names ...string) *katalog {
	tools := []anthropic.Tool{}
	for _, n := range names {
		name, description, _ := strings.Cut(n, "|")
		tools = append(tools, anthropic.Tool{Name: name, Description: description, InputSchema: json.RawMessage(`{"type":"object"}`)})
	}
	return newKatalog(tools)
}

func TestKatalogSuche(t *testing.T) {
	k := katalogAus(
		"anlage_admin_list_users|Lists all users of the installation.",
		"anlage_admin_create_user|Creates a user.",
		"anlage_admin_audit_list|Reads the audit log, newest first.",
		"wawi_storno_buchung|Storniert eine Buchung.",
		"wawi_list_rechnungen|Listet Rechnungen für ein Konto.",
	)
	for _, tc := range []struct{ suche, erster string }{
		{"wawi_storno_buchung", "wawi_storno_buchung"},
		{"create user", "anlage_admin_create_user"},
		{"users list", "anlage_admin_list_users"},
		{"AUDIT", "anlage_admin_audit_list"},
		{"Rechnung", "wawi_list_rechnungen"},
		{"Buchungen stornieren", "wawi_storno_buchung"},
	} {
		got := k.suche(tc.suche)
		if len(got) == 0 || got[0].Name != tc.erster {
			t.Errorf("%q: %v", tc.suche, got)
		}
	}
	for _, leer := range []string{"zzz", "!?", "a"} {
		if got := k.suche(leer); len(got) != 0 {
			t.Errorf("%q: %v", leer, got)
		}
	}
}

func TestKatalogHoechstensZehnTreffer(t *testing.T) {
	names := []string{}
	for i := range 40 {
		names = append(names, fmt.Sprintf("crm_thing_%02d|Thing.", i))
	}
	k := katalogAus(names...)
	got := k.suche("thing")
	if len(got) != maxTreffer || got[0].Name != "crm_thing_00" || got[9].Name != "crm_thing_09" {
		t.Fatal(got)
	}
}

func TestKatalogGruppen(t *testing.T) {
	k := katalogAus("graph_mail_send", "graph_mail_list", "crm_a_get", "crm_b_get", "ping", "memory_read", "solo_tool")
	if got := strings.Join(k.gruppen(), ", "); got != "crm (2), graph_mail (2), solo_tool (1)" {
		t.Fatal(got)
	}
}
