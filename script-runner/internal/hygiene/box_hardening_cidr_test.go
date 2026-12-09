package hygiene

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// --lan-cidr öffnet 443 und 8443 der Box für ein ganzes Netz
// (JanuaPort/januaport#1785). Ein Tippfehler wie 0.0.0.0/0 machte die Box und
// die Betreiber-Fläche für jeden erreichbar. Der Test fährt cidr_pruefen() aus
// dem echten Skript und das ganze Skript mit einer id-Attrappe (kein root, also
// nie eine Änderung am Host).

func fahreCidrPruefen(t *testing.T, cidr string) (int, string) {
	t.Helper()
	quelle := readFile(t, hardeningSkript)
	skript := "set -euo pipefail\n" +
		skriptZeilen(t, quelle, "fehler()") + "\n" +
		skriptZeilen(t, quelle, "cidr_pruefen()") + "\n" +
		"cidr_pruefen \"$CIDR\"\necho OK\n"
	cmd := exec.Command("bash", "-s")
	cmd.Stdin = strings.NewReader(skript)
	cmd.Env = append(os.Environ(), "CIDR="+cidr)
	var aus, fehl bytes.Buffer
	cmd.Stdout, cmd.Stderr = &aus, &fehl
	code := 0
	if err := cmd.Run(); err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Skipf("bash nicht startbar: %v", err)
		}
		code = ee.ExitCode()
	}
	return code, aus.String() + fehl.String()
}

func TestLanCidrPruefungWeistAb(t *testing.T) {
	for _, cidr := range []string{
		"", "abc", "192.168.1.0", "192.168.1.0/", "192.168.1.0/24,10.0.0.0/24", "192.168.1.0/24 ",
		"192.168.1/24", "300.1.1.1/24", "192.168.1.256/24", "192.168.1.0/33", "192.168.1.0/024",
		"010.0.0.0/24", "-1.0.0.0/24",
		"0.0.0.0/0", "10.0.0.0/8", "10.0.0.0/15", "192.168.0.0/15", "172.16.0.0/12",
		"8.8.8.8/24", "1.2.3.0/24", "100.64.0.0/16", "169.254.1.0/24", "127.0.0.0/24", "224.0.0.0/24",
		"172.15.0.0/24", "172.32.0.0/24", "192.167.1.0/24", "192.169.1.0/24", "11.0.0.0/24",
	} {
		t.Run(cidr, func(t *testing.T) {
			code, aus := fahreCidrPruefen(t, cidr)
			if code == 0 || strings.Contains(aus, "OK") {
				t.Errorf("%q angenommen: Exit %d, %s", cidr, code, aus)
			}
			if !strings.Contains(aus, "FEHLER") || !strings.Contains(aus, "--lan-cidr") {
				t.Errorf("%q: Meldung nennt --lan-cidr nicht: %s", cidr, aus)
			}
		})
	}
}

func TestLanCidrPruefungNimmtPrivateNetzeAn(t *testing.T) {
	for _, cidr := range []string{
		"192.168.1.0/24", "192.168.0.0/16", "10.0.0.0/16", "10.1.2.0/24", "10.255.255.254/32",
		"172.16.0.0/16", "172.20.4.0/24", "172.31.255.0/24", "192.168.1.5/32",
	} {
		t.Run(cidr, func(t *testing.T) {
			if code, aus := fahreCidrPruefen(t, cidr); code != 0 || !strings.Contains(aus, "OK") {
				t.Errorf("%q abgewiesen: Exit %d, %s", cidr, code, aus)
			}
		})
	}
}

// Das ganze Skript, mit id-Attrappe (1000): Es darf nie bis zum Härten kommen.
func fahreHardening(t *testing.T, args ...string) (int, string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "id"), []byte("#!/bin/sh\necho 1000\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", append([]string{hardeningSkript}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	ee, ok := err.(*exec.ExitError)
	if !ok {
		t.Skipf("bash nicht startbar: %v", err)
	}
	return ee.ExitCode(), string(out)
}

func TestHardeningWeistWeitesLanNetzVorDemRootCheckAb(t *testing.T) {
	code, aus := fahreHardening(t, "--https", "lan", "--lan-cidr", "0.0.0.0/0")
	if code == 0 {
		t.Fatalf("0.0.0.0/0 angenommen: %s", aus)
	}
	if !strings.Contains(aus, "--lan-cidr") || strings.Contains(aus, "root") {
		t.Errorf("Ablehnung muss vor der Root-Prüfung stehen und --lan-cidr nennen: %s", aus)
	}
}

func TestHardeningLaesstPrivatesLanNetzBisZurRootPruefung(t *testing.T) {
	code, aus := fahreHardening(t, "--https", "lan", "--lan-cidr", "192.168.1.0/24")
	if code == 0 || !strings.Contains(aus, "root") {
		t.Errorf("gültiges Netz muss bis zur Root-Prüfung kommen: Exit %d, %s", code, aus)
	}
}
