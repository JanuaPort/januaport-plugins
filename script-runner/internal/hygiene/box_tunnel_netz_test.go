package hygiene

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Netztrennung des Tunnel-Clients auf der Box (JanuaPort/januaport#1781, SEC-Audit).
//
// Der Tunnel-Client ist ein Dritt-Image. Hinge er am Netz jnpt_default und
// zeigte sein Profil auf http://jnpt:8484, erreichte er jede Route des Gateways,
// auch Admin-GUI, Admin-API und Erst-Setup. Deshalb gilt: Er hängt an dem
// internen Netz jnpt_tunnel, in dem im Standard nur Caddy steht, und an einem
// eigenen Ausgangsnetz. Der Admin-Kanal ist eine bewusste Ausnahme und läuft nur
// mit dem Compose-Profil tunnel-admin über einen Filter-Caddy, der genau
// /admin/mcp durchlässt (SEC T1 bis T4).

const (
	boxCaddyAdminTunnel = "../../../box/Caddyfile.admin-tunnel"
	boxTunnelProfil     = "../../../box/tunnel/profiles/box.yaml.example"
)

type boxTunnelCompose struct {
	Services map[string]struct {
		Networks any      `yaml:"networks"`
		Profiles []string `yaml:"profiles"`
		Ports    []any    `yaml:"ports"`
	} `yaml:"services"`
	Networks map[string]map[string]any `yaml:"networks"`
}

func boxTunnelComposeLesen(t *testing.T) boxTunnelCompose {
	t.Helper()
	var c boxTunnelCompose
	if err := yaml.Unmarshal([]byte(readFile(t, boxComposePath)), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func netzeVon(roh any) []string {
	var netze []string
	switch n := roh.(type) {
	case []any:
		for _, e := range n {
			netze = append(netze, e.(string))
		}
	case map[string]any:
		for k := range n {
			netze = append(netze, k)
		}
	}
	slices.Sort(netze)
	return netze
}

func ohneKommentarZeilen(text string) string {
	var aus []string
	for _, z := range strings.Split(text, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(z), "#") {
			aus = append(aus, z)
		}
	}
	return strings.Join(aus, "\n")
}

// Das Netz jnpt_tunnel legt die Box-Compose an: intern, mit festem Bridge-Namen,
// den die forward-Kette der Firewall kennt.
func TestBoxComposeLegtDasInterneTunnelNetzAn(t *testing.T) {
	netz, ok := boxTunnelComposeLesen(t).Networks["tunnel"]
	if !ok {
		t.Fatal("networks.tunnel fehlt")
	}
	if netz["name"] != "jnpt_tunnel" || netz["internal"] != true || netz["external"] != nil {
		t.Errorf("networks.tunnel = %v, erwartet name jnpt_tunnel, internal true, nicht external", netz)
	}
	opts, _ := netz["driver_opts"].(map[string]any)
	if opts[bridgeOptKey] != "jnpt-tun0" {
		t.Errorf("Bridge-Name = %v, erwartet jnpt-tun0", opts[bridgeOptKey])
	}
}

// Im Standard hängt am Tunnel-Netz nur Caddy (mit dem Alias des Box-Namens).
// Das Gateway und das volle caddy-admin (8443) hängen nie dort; der Filter-Caddy
// gehört hinter das Profil tunnel-admin.
func TestBoxTunnelNetzMitgliederNurCaddyImStandard(t *testing.T) {
	c := boxTunnelComposeLesen(t)
	for dienst, s := range c.Services {
		if !slices.Contains(netzeVon(s.Networks), "tunnel") {
			continue
		}
		switch {
		case dienst == "caddy" && len(s.Profiles) == 0:
		case dienst == "caddy-admin-tunnel" && slices.Equal(s.Profiles, []string{"tunnel-admin"}):
		default:
			t.Errorf("%s hängt am Tunnel-Netz (Profile %v) — erlaubt: caddy und caddy-admin-tunnel hinter dem Profil tunnel-admin", dienst, s.Profiles)
		}
	}
	if !slices.Contains(netzeVon(c.Services["caddy"].Networks), "tunnel") {
		t.Error("caddy hängt nicht am Tunnel-Netz")
	}
	f := c.Services["caddy-admin-tunnel"]
	if len(f.Ports) != 0 {
		t.Errorf("der Filter-Caddy hat Host-Ports: %v", f.Ports)
	}
	if !slices.Equal(netzeVon(f.Networks), []string{"default", "tunnel"}) {
		t.Errorf("Filter-Caddy: networks = %v, erwartet [default tunnel]", netzeVon(f.Networks))
	}
	roh := ohneKommentarZeilen(readFile(t, boxComposePath))
	if !regexp.MustCompile(`(?s)tunnel:\s*\n\s*aliases:\s*\n\s*- caddy-admin\b`).MatchString(roh) {
		t.Error("im Tunnel-Netz fehlt der Alias caddy-admin am Filter-Caddy")
	}
	if !regexp.MustCompile(`(?s)tunnel:\s*\n\s*aliases:\s*\n\s*- \$\{JNPT_DOMAIN\}`).MatchString(roh) {
		t.Error("Caddy trägt im Tunnel-Netz nicht den Alias ${JNPT_DOMAIN}")
	}
	if !strings.Contains(roh, "Caddyfile.admin-tunnel:/etc/caddy/Caddyfile:ro") {
		t.Error("der Filter-Caddy mountet Caddyfile.admin-tunnel nicht read-only")
	}
}

// SEC T2: Der Filter lässt exakt /admin/mcp durch, alles andere ist 404.
func TestBoxAdminTunnelFilterLaesstNurAdminMcpDurch(t *testing.T) {
	text := ohneKommentarZeilen(readFile(t, boxCaddyAdminTunnel))
	for name, re := range map[string]string{
		"admin off":            `(?m)^\s*admin\s+off\s*$`,
		"auto_https off":       `(?m)^\s*auto_https\s+off\s*$`,
		"Site nur auf 8444":    `(?m)^http://:8444\s*\{`,
		"Standard ist 404":     `(?s)\n\thandle\s*\{\s*respond\s+"Not found"\s+404\s*\}`,
		"proxy nur im Matcher": `(?s)handle\s+@\w+\s*\{\s*reverse_proxy\s+jnpt:8484\s*\}`,
	} {
		if !regexp.MustCompile(re).MatchString(text) {
			t.Errorf("Filter-Caddyfile: %s fehlt", name)
		}
	}
	// Genau zwei Pfade: der Admin-MCP und, nur lesend, seine OAuth-Metadaten
	// (Ilka c-7551794383, für den OAuth-Weg des Admin-Plugins).
	want := []string{"/admin/mcp", "/.well-known/oauth-protected-resource/admin/mcp"}
	var pfade []string
	for _, m := range regexp.MustCompile(`(?m)\bpath(?:_regexp)?\s+(.+)$`).FindAllStringSubmatch(text, -1) {
		pfade = append(pfade, strings.Fields(m[1])...)
	}
	if strings.Join(pfade, " ") != strings.Join(want, " ") {
		t.Errorf("Pfad-Matcher = %v, erwartet genau %v", pfade, want)
	}
	if n := strings.Count(text, "reverse_proxy"); n != len(want) {
		t.Errorf("reverse_proxy kommt %d-mal vor, erwartet %d", n, len(want))
	}
	if !regexp.MustCompile(`(?s)\{\s*method\s+GET\s+HEAD\s+path\s+/\.well-known/oauth-protected-resource/admin/mcp\s*\}`).MatchString(text) {
		t.Error("die OAuth-Metadaten gehen nicht ausschließlich lesend (method GET HEAD) durch")
	}
	for _, verboten := range []string{"setup", "/api", "/admin/*", "import ", "0.0.0.0", "2019"} {
		if strings.Contains(text, verboten) {
			t.Errorf("Filter-Caddyfile enthält %q", verboten)
		}
	}
}

// Die forward-Kette (policy drop) kennt die Brücken des Tunnels: intern nur
// innerhalb der Bridge, die Ausgänge nur mit tcp/443.
func TestBoxFirewallKenntDieTunnelBruecken(t *testing.T) {
	regeln := strings.Join(firewallRegeln(t), "\n")
	for _, soll := range []string{
		`iifname "jnpt-tun0" oifname "jnpt-tun0" accept`,
		`iifname "jnpt-tunnel0" tcp dport 443 accept`,
		`iifname "jnpt-tunadm0" tcp dport 443 accept`,
	} {
		if !strings.Contains(regeln, soll) {
			t.Errorf("hardening.sh: Regel %q fehlt", soll)
		}
	}
}

// Das Profil-Beispiel nennt weder jnpt:8484 noch einen Kanal auf den Host jnpt;
// der Kanal main geht über Caddys Whitelist.
func TestBoxTunnelProfilNenntKeinJnpt8484(t *testing.T) {
	roh := readFile(t, boxTunnelProfil)
	if strings.Contains(roh, "jnpt:8484") {
		t.Error("box.yaml.example enthält jnpt:8484")
	}
	var p struct {
		MCP struct {
			ServerURLs []struct {
				Channel string `yaml:"channel"`
				URL     string `yaml:"url"`
			} `yaml:"server_urls"`
		} `yaml:"mcp"`
	}
	if err := yaml.Unmarshal([]byte(roh), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.MCP.ServerURLs) != 1 || p.MCP.ServerURLs[0].Channel != "main" ||
		!strings.HasPrefix(p.MCP.ServerURLs[0].URL, "https://") || !strings.HasSuffix(p.MCP.ServerURLs[0].URL, "/mcp") {
		t.Errorf("server_urls = %+v, erwartet genau main → https://<Name>/mcp", p.MCP.ServerURLs)
	}
}
