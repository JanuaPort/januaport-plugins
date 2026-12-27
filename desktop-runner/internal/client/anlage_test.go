package client

import "testing"

// Die Adresse der Anlage (#2136, A12b): nur HTTPS ohne Zusätze, und die Vorgabe der IT geht vor.
func TestPruefeAnlage(t *testing.T) {
	for in, want := range map[string]string{
		"https://anlage.example":          "https://anlage.example",
		"https://Anlage.Example:443/":     "https://anlage.example",
		"  https://anlage.example:8443  ": "https://anlage.example:8443",
		"https://[::1]:8443":              "https://[::1]:8443",
		"https://192.0.2.4":               "https://192.0.2.4",
	} {
		got, err := PruefeAnlage(in)
		if err != nil || got != want {
			t.Fatal(in, got, err)
		}
	}
	for _, in := range []string{"", "anlage.example", "http://anlage.example", "http://127.0.0.1:1", "https://", "https://u:p@anlage.example.com",
		"https://anlage.example/pfad", "https://anlage.example?a=1", "https://anlage.example#x", "https://anlage.example:0", "https://anlage.example:70000",
		"https://anl age.example", "ftp://anlage.example", "https://anlage.example/%2e", "https:anlage.example", "https://anlage.example\n.boese.example"} {
		if got, err := PruefeAnlage(in); err == nil {
			t.Fatal("angenommen", in, got)
		}
	}
}

func TestWaehleAnlage(t *testing.T) {
	for _, tc := range []struct {
		vorgabe, angefragt, want string
		ok                       bool
	}{
		{"", "https://a.example", "https://a.example", true},
		{"https://it.example", "https://IT.example/", "https://it.example", true},
		{"https://it.example", "https://a.example", "", false},
		{"http://it.example", "https://it.example", "", false},
		{"kaputt", "https://a.example", "", false},
		{"", "http://a.example", "", false},
	} {
		got, err := WaehleAnlage(tc.vorgabe, tc.angefragt)
		if (err == nil) != tc.ok || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
}
