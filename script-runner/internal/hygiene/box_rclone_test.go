package hygiene

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Abschottung des SharePoint-Abgleichs (JanuaPort/januaport#1784). rclone
// verarbeitet alle fünf Minuten fremde Inhalte und läuft als uid 65532 — die
// uid, der auch die Wurzelgeheimnisse der Box gehören (Master-Key, EBICS-Zugang,
// Plugin-Schlüssel). Eine rclone-Lücke ohne Abschottung läse sie. Die Wächter
// halten die Unit-Optionen fest, die gepinnte Prüfsumme des Installers und das
// 0700 des Secret-Ordners; sie prüfen statisch und gegen den echten Installer,
// nicht gegen systemd am Gerät.

const (
	abgleichUnit     = sharepointDir + "jnpt-ablage-abgleich.service"
	abgleichSkript   = sharepointDir + "jnpt-ablage-abgleich.sh"
	systemdPruefung  = sharepointDir + "jnpt-abgleich-pruefe-systemd.sh"
	sicherungSkript  = sharepointDir + "jnpt-sicherung-sharepoint.sh"
	smbSicherung     = "../../../box/smb/jnpt-backup.sh"
	installRclone    = sharepointDir + "install-rclone.sh"
	secretsOrdnerBox = "/opt/jnpt/box/secrets"
)

// unitWerte liefert je Schlüssel alle Werte der [Service]-Zeilen in Reihenfolge.
// Ein leerer Wert (`CapabilityBoundingSet=`) bleibt als "" erhalten.
func unitWerte(t *testing.T, pfad string) map[string][]string {
	t.Helper()
	aus := map[string][]string{}
	for _, z := range strings.Split(readFile(t, pfad), "\n") {
		z = strings.TrimSpace(z)
		if z == "" || strings.HasPrefix(z, "#") || strings.HasPrefix(z, "[") {
			continue
		}
		k, v, ok := strings.Cut(z, "=")
		if ok {
			aus[k] = append(aus[k], v)
		}
	}
	return aus
}

func istAn(v string) bool { return v == "yes" || v == "true" || v == "1" }

// ohneMinus nimmt das optionale `-` (Pfad darf fehlen) vom Pfad.
func ohneMinus(p string) string { return strings.TrimPrefix(p, "-") }

func inaccessiblePfade(t *testing.T) []string {
	t.Helper()
	var aus []string
	for _, v := range unitWerte(t, abgleichUnit)["InaccessiblePaths"] {
		for _, p := range strings.Fields(v) {
			aus = append(aus, ohneMinus(p))
		}
	}
	return aus
}

func TestAbgleichUnitSchottetRcloneAb(t *testing.T) {
	werte := unitWerte(t, abgleichUnit)
	for _, schluessel := range []string{
		"PrivateDevices", "ProtectKernelTunables", "ProtectKernelModules",
		"ProtectKernelLogs", "ProtectControlGroups", "NoNewPrivileges", "PrivatePIDs",
	} {
		t.Run(schluessel, func(t *testing.T) {
			vs := werte[schluessel]
			if len(vs) != 1 || !istAn(vs[0]) {
				t.Errorf("%s = %q, erwartet yes — rclone verarbeitet fremde Inhalte (#1784)", schluessel, vs)
			}
		})
	}

	t.Run("CapabilityBoundingSet", func(t *testing.T) {
		if vs := werte["CapabilityBoundingSet"]; len(vs) != 1 || vs[0] != "" {
			t.Errorf("CapabilityBoundingSet = %q, erwartet leer (keine Capability)", vs)
		}
	})

	// AF_UNIX fehlt mit Absicht: rclone ist ein statisches Go-Binary mit eigenem
	// Resolver (liest /etc/resolv.conf, UDP/TCP), das Journal hängt systemd vor
	// dem Start als Datei-Deskriptor an. Wer AF_UNIX ergänzt, öffnet lokale
	// Sockets (D-Bus, Docker) und braucht dafür eine Begründung im Runbook.
	t.Run("RestrictAddressFamilies", func(t *testing.T) {
		vs := werte["RestrictAddressFamilies"]
		if len(vs) != 1 {
			t.Fatalf("RestrictAddressFamilies = %q, erwartet genau eine Zeile", vs)
		}
		if got := strings.Join(strings.Fields(vs[0]), " "); got != "AF_INET AF_INET6" {
			t.Errorf("RestrictAddressFamilies = %q, erwartet \"AF_INET AF_INET6\"", got)
		}
	})

	t.Run("InaccessiblePaths", func(t *testing.T) {
		have := map[string]bool{}
		for _, p := range inaccessiblePfade(t) {
			have[p] = true
		}
		for _, will := range []string{"/opt/jnpt", "/etc/jnpt/ebics", "/run/jnpt"} {
			if !have[will] {
				t.Errorf("InaccessiblePaths ohne %s — dort liegen Wurzelgeheimnisse", will)
			}
		}
	})

	t.Run("bisherige Härtung bleibt", func(t *testing.T) {
		for k, will := range map[string]string{"ProtectSystem": "strict", "User": "65532", "Group": "65532"} {
			if vs := werte[k]; len(vs) != 1 || vs[0] != will {
				t.Errorf("%s = %q, erwartet %s", k, vs, will)
			}
		}
	})
}

// Nichts darf brechen: Was der Abgleich liest oder schreibt, liegt außerhalb der
// gesperrten Pfade. Fehlt der Eintrag im Skript, prüft der Wächter ins Leere.
func TestAbgleichUnitSperrtKeinenPfadDenDerAbgleichBraucht(t *testing.T) {
	skript := readFile(t, abgleichSkript)
	var braucht []string
	for _, var_ := range []string{"CONF", "SECRET", "WORK", "LOKAL", "PAPIERKORB_LOKAL"} {
		m := regexp.MustCompile(`(?m)^` + var_ + `=(\S+)`).FindStringSubmatch(skript)
		if m == nil {
			t.Fatalf("jnpt-ablage-abgleich.sh: keine Zeile %s=… — der Wächter prüft sonst ins Leere", var_)
		}
		braucht = append(braucht, strings.Trim(m[1], `"`))
	}
	werte := unitWerte(t, abgleichUnit)
	for _, v := range werte["ExecStart"] {
		braucht = append(braucht, strings.Fields(v)[0])
	}
	for _, v := range werte["ReadWritePaths"] {
		braucht = append(braucht, strings.Fields(v)...)
	}
	braucht = append(braucht, "/usr/local/bin/rclone") // PATH des Skripts, install-rclone.sh

	for _, gesperrt := range inaccessiblePfade(t) {
		for _, b := range braucht {
			if b == gesperrt || strings.HasPrefix(b, gesperrt+"/") {
				t.Errorf("%s liegt unter dem gesperrten %s — der Abgleich bräche", b, gesperrt)
			}
		}
	}
}

// systemd-analyze security rechnet die Unit offline durch. Es läuft nur, wo es
// das Werkzeug gibt; die statischen Prüfungen oben gelten überall.
func TestAbgleichUnitSystemdAnalyzeBewertetDieOptionenAlsGesetzt(t *testing.T) {
	if _, err := exec.LookPath("systemd-analyze"); err != nil {
		t.Skip("systemd-analyze nicht installiert")
	}
	unit, err := filepath.Abs(abgleichUnit)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("systemd-analyze", "security", "--offline=true", "--no-pager", unit).CombinedOutput()
	if err != nil {
		t.Skipf("systemd-analyze security --offline nicht nutzbar: %v\n%s", err, out)
	}
	for _, name := range []string{
		"PrivateDevices=", "ProtectKernelTunables=", "ProtectKernelModules=", "ProtectKernelLogs=",
		"ProtectControlGroups=", "RestrictAddressFamilies=~AF_UNIX", "CapabilityBoundingSet=~CAP_SYS_ADMIN",
		"NoNewPrivileges=", "InaccessiblePaths=",
	} {
		zeile := ""
		for _, z := range strings.Split(string(out), "\n") {
			if strings.Contains(z, name) {
				zeile = z
				break
			}
		}
		if zeile == "" {
			continue // Werkzeug kennt die Prüfung in dieser Fassung nicht
		}
		if !strings.Contains(zeile, "✓") {
			t.Errorf("systemd-analyze bewertet %s als offen: %s", name, strings.TrimSpace(zeile))
		}
	}
}

// --- Secret-Ordner und Probe-Rezept im Runbook -------------------------------

func TestRunbookSchliesstSecretOrdnerNachDemKopierenAuf0700(t *testing.T) {
	zeilen := runbookZeilen(t)
	kopie, master := -1, -1
	for i, z := range zeilen {
		if strings.HasPrefix(z, "cp -r /tmp/jp/box /opt/jnpt/box") {
			kopie = i
		}
		if strings.Contains(z, "secrets/jnpt_master_key") && strings.HasPrefix(z, "install ") {
			master = i
		}
	}
	if kopie < 0 || master < 0 {
		t.Fatalf("RUNBOOK.md: cp -r (Zeile %d) oder install des Master-Keys (Zeile %d) fehlt", kopie+1, master+1)
	}
	zu := regexp.MustCompile(`^(chmod 0?700 |install -d (-o root -g root )?-m 0?700 (-o root -g root )?)` + regexp.QuoteMeta(secretsOrdnerBox) + `\s*$`)
	for i := kopie + 1; i < master; i++ {
		if zu.MatchString(zeilen[i]) {
			return
		}
	}
	t.Errorf("RUNBOOK.md: zwischen cp -r (Zeile %d) und dem Master-Key (Zeile %d) fehlt "+
		"`chmod 0700 %s` — cp -r legt den Ordner 0755 an", kopie+1, master+1, secretsOrdnerBox)
}

func TestRunbookNenntDieAbschottungsprobeMitDenOptionenDerUnit(t *testing.T) {
	runbook := readFile(t, runbookPfad)
	i := strings.Index(runbook, "systemd-run")
	if i < 0 {
		t.Fatal("RUNBOOK.md: Probe mit systemd-run fehlt (Abnahme aus #1784)")
	}
	ende := strings.Index(runbook[i:], "```")
	if ende < 0 {
		t.Fatal("RUNBOOK.md: Probe-Block ohne Ende")
	}
	probe := runbook[i : i+ende]
	werte := unitWerte(t, abgleichUnit)
	for _, k := range []string{
		"InaccessiblePaths", "PrivateDevices", "ProtectKernelTunables", "ProtectKernelModules",
		"ProtectKernelLogs", "ProtectControlGroups", "RestrictAddressFamilies",
		"CapabilityBoundingSet", "NoNewPrivileges", "PrivatePIDs",
	} {
		for _, v := range werte[k] {
			if !strings.Contains(probe, k+"="+v) {
				t.Errorf("Probe ohne %s=%s — sie prüfte eine andere Abschottung als die Unit", k, v)
			}
		}
	}
	if !strings.Contains(probe, "jnpt_master_key") {
		t.Error("Probe liest nicht den Master-Key-Pfad")
	}
	if regexp.MustCompile(`(?m)^\s*(cat|head|tail|less)\s+\S*jnpt_master_key\s*$`).MatchString(probe) {
		t.Error("Probe gibt den Master-Key bei offener Abschottung auf dem Terminal aus — ins Leere umleiten")
	}
}

// --- install-rclone.sh -------------------------------------------------------

func standardVersion(t *testing.T, skript string) string {
	t.Helper()
	m := regexp.MustCompile(`V=\$\{1:-(v[0-9.]+)\}`).FindStringSubmatch(skript)
	if m == nil {
		t.Fatal("install-rclone.sh: keine Zeile V=${1:-v…}")
	}
	return m[1]
}

func gepinnteSumme(t *testing.T, skript, version string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(version) + `\)\s+SOLL=([0-9a-f]{64})\s*;;`).FindStringSubmatch(skript)
	if m == nil {
		t.Fatalf("install-rclone.sh: keine gepinnte SHA-256 für %s (Zeile `%s) SOLL=<64 Hex> ;;`)", version, version)
	}
	return m[1]
}

// falschesZip baut ein Zip mit einem Scheinprogramm an der Stelle, die der
// Installer entpackt.
func falschesZip(t *testing.T, version string) []byte {
	t.Helper()
	var puffer bytes.Buffer
	w := zip.NewWriter(&puffer)
	kopf := &zip.FileHeader{Name: "rclone-" + version + "-linux-amd64/rclone", Method: zip.Deflate}
	kopf.SetMode(0o755)
	f, err := w.CreateHeader(kopf)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("#!/bin/sh\necho \"rclone " + version + " (Attrappe)\"\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return puffer.Bytes()
}

type installLauf struct {
	exit    int
	ausgabe string
	ziel    string
}

func fahreInstaller(t *testing.T, skript string, zip []byte, args ...string) installLauf {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 fehlt — der Installer entpackt damit")
	}
	dir := t.TempDir()
	pfadSkript := filepath.Join(dir, "install-rclone.sh")
	pfadZip := filepath.Join(dir, "rclone.zip")
	ziel := filepath.Join(dir, "bin", "rclone")
	if err := os.MkdirAll(filepath.Dir(ziel), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pfadSkript, []byte(skript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pfadZip, zip, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", append([]string{pfadSkript}, args...)...)
	// Ohne Netz: die Archivdatei kommt lokal, ein curl-Versuch wäre ein Fehler.
	cmd.Env = append(os.Environ(), "JNPT_RCLONE_ZIP="+pfadZip, "JNPT_RCLONE_ZIEL="+ziel,
		"HTTPS_PROXY=http://127.0.0.1:9", "https_proxy=http://127.0.0.1:9")
	out, err := cmd.CombinedOutput()
	exit := 0
	if ee, ok := err.(*exec.ExitError); ok {
		exit = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return installLauf{exit: exit, ausgabe: string(out), ziel: ziel}
}

func TestInstallRcloneTraegtDiePruefsummeSelbstUndHoltSieNichtVomRelease(t *testing.T) {
	skript := readFile(t, installRclone)
	for i, z := range strings.Split(skript, "\n") {
		if strings.HasPrefix(strings.TrimSpace(z), "#") {
			continue
		}
		if strings.Contains(z, "SHA256SUMS") {
			t.Errorf("install-rclone.sh:%d: SHA256SUMS aus derselben Release-URL ist kein Anker (#1784): %s", i+1, z)
		}
	}
	gepinnteSumme(t, skript, standardVersion(t, skript))
}

func TestInstallRcloneBrichtBeiFalscherPruefsummeOhneInstallationAb(t *testing.T) {
	skript := readFile(t, installRclone)
	version := standardVersion(t, skript)
	tabelle := []struct {
		name    string
		zip     []byte
		version string
		meldung string
	}{
		{"verändertes Archiv", falschesZip(t, version), version, "PRUEFSUMME FALSCH"},
		{"leere Datei", nil, version, "PRUEFSUMME FALSCH"},
		{"Müll statt Zip", []byte("nicht gepinnt"), version, "PRUEFSUMME FALSCH"},
		{"Version ohne gepinnte Summe", falschesZip(t, "v9.9.9"), "v9.9.9", "keine gepinnte"},
	}
	for _, tc := range tabelle {
		t.Run(tc.name, func(t *testing.T) {
			lauf := fahreInstaller(t, skript, tc.zip, tc.version)
			if lauf.exit == 0 {
				t.Errorf("Exit 0, erwartet Abbruch:\n%s", lauf.ausgabe)
			}
			if !strings.Contains(lauf.ausgabe, tc.meldung) {
				t.Errorf("Ausgabe ohne %q:\n%s", tc.meldung, lauf.ausgabe)
			}
			if _, err := os.Stat(lauf.ziel); err == nil {
				t.Error("rclone wurde trotz Abbruch installiert")
			}
		})
	}
}

// Gegenprobe: Mit der Summe des Archivs im Skript läuft der Installer durch.
// Sonst bewiese der Abbruch-Test nur, dass der Installer nie etwas installiert.
func TestInstallRcloneInstalliertBeiPassenderPruefsumme(t *testing.T) {
	skript := readFile(t, installRclone)
	version := standardVersion(t, skript)
	archiv := falschesZip(t, version)
	summe := sha256.Sum256(archiv)
	angepasst := strings.Replace(skript, gepinnteSumme(t, skript, version), hex.EncodeToString(summe[:]), 1)

	lauf := fahreInstaller(t, angepasst, archiv, version)
	if lauf.exit != 0 {
		t.Fatalf("Exit %d:\n%s", lauf.exit, lauf.ausgabe)
	}
	info, err := os.Stat(lauf.ziel)
	if err != nil {
		t.Fatalf("rclone nicht installiert: %v\n%s", err, lauf.ausgabe)
	}
	if info.Mode().Perm() != 0o755 {
		t.Errorf("Modus %v, erwartet 0755", info.Mode().Perm())
	}
	if !strings.Contains(lauf.ausgabe, "rclone "+version) {
		t.Errorf("Ausgabe ohne Versionszeile:\n%s", lauf.ausgabe)
	}
}

// --- A1: PrivatePIDs und Versionsprüfung (JanuaPort/januaport#1784, SEC c-7551976634) ---
//
// rclone läuft als 65532 wie die Gateway-Container. Über /proc/<pid>/root eines
// Gateway-Prozesses käme es an InaccessiblePaths vorbei an den Master-Key.
// PrivatePIDs=yes (systemd >= 257) zeigt dem Dienst nur die eigenen Prozesse. Ältere
// systemd ignorieren die Option mit einer Warnung; deshalb bricht ein ExecStartPre
// dort mit festem Satz ab, statt still ungeschützt zu laufen.

func TestAbgleichUnitPrueftSystemdVorDemStart(t *testing.T) {
	werte := unitWerte(t, abgleichUnit)
	pre := werte["ExecStartPre"]
	if len(pre) != 1 {
		t.Fatalf("ExecStartPre = %q, erwartet genau die Versionsprüfung", pre)
	}
	ziel := "/usr/local/sbin/" + filepath.Base(systemdPruefung)
	if strings.Fields(pre[0])[0] != ziel {
		t.Errorf("ExecStartPre = %q, erwartet %s", pre[0], ziel)
	}
	runbook := readFile(t, runbookPfad)
	if !strings.Contains(runbook, "install -m 0755 jnpt-sicherung-sharepoint.sh jnpt-ablage-abgleich.sh "+filepath.Base(systemdPruefung)+" /usr/local/sbin/") {
		t.Errorf("RUNBOOK.md installiert %s nicht nach /usr/local/sbin", filepath.Base(systemdPruefung))
	}
}

func TestSystemdPruefungVersionstabelle(t *testing.T) {
	const satz = "systemd < 257: PrivatePIDs fehlt, Abgleich gesperrt"
	tabelle := []struct {
		name    string
		ausgabe string
		ok      bool
	}{
		{"Debian 12", "systemd 252 (252.39-1~deb12u1)\n+PAM +AUDIT", false},
		{"256", "systemd 256 (256.7-1)\n", false},
		{"Ubuntu 24.04", "systemd 255 (255.4-1ubuntu8.18)\n", false},
		{"zweistellig unter Grenze", "systemd 99 (99)\n", false},
		{"Debian 13", "systemd 257 (257.9-1~deb13u1)\n+PAM", true},
		{"258", "systemd 258 (258.1-1)\n", true},
		{"dreistellig", "systemd 1000 (1000)\n", true},
		{"Vorabfassung", "systemd 257~rc1 (257~rc1-1)\n", true},
		{"leer", "", false},
		{"fremde Ausgabe", "kein systemd\n", false},
		{"Version ohne Zahl", "systemd x (x)\n", false},
	}
	for _, tc := range tabelle {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			fake := "#!/bin/sh\nprintf '" + strings.ReplaceAll(tc.ausgabe, "'", "") + "'\n"
			if err := os.WriteFile(filepath.Join(dir, "systemctl"), []byte(fake), 0o755); err != nil {
				t.Fatal(err)
			}
			skript, err := filepath.Abs(systemdPruefung)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", skript)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
			out, err := cmd.CombinedOutput()
			if tc.ok {
				if err != nil {
					t.Errorf("erwartet Exit 0, bekam %v:\n%s", err, out)
				}
				return
			}
			if err == nil {
				t.Errorf("erwartet Abbruch, bekam Exit 0:\n%s", out)
			}
			if !strings.Contains(string(out), satz) {
				t.Errorf("Ausgabe ohne den festen Satz %q:\n%s", satz, out)
			}
		})
	}
}

func TestRunbookProbeBeginntMitSystemdVersionUndPrueftProc(t *testing.T) {
	runbook := readFile(t, runbookPfad)
	kopf := strings.Index(runbook, "**Abschottung prüfen")
	if kopf < 0 {
		t.Fatal("RUNBOOK.md: Abschnitt „Abschottung prüfen“ fehlt")
	}
	rest := runbook[kopf:]
	version := strings.Index(rest, "systemctl --version")
	probe := strings.Index(rest, "systemd-run")
	if version < 0 || probe < 0 || version > probe {
		t.Errorf("RUNBOOK.md: `systemctl --version` muss der erste Prüfschritt vor den systemd-run-Proben sein (%d, %d)", version, probe)
	}
	block := rest[probe:]
	block = block[:strings.Index(block, "```")]
	for _, will := range []string{"PrivatePIDs=yes", "/proc/[0-9]*/root/", "OFFEN", "ZU"} {
		if !strings.Contains(block, will) {
			t.Errorf("Probe ohne %q — die /proc-Probe aus A1 fehlt", will)
		}
	}
	// Die Probe darf nirgends Schlüsselinhalt ausgeben (cat ohne Umleitung, echo des Pfads zählt nicht).
	for _, z := range strings.Split(block, "\n") {
		if strings.Contains(z, "cat ") && strings.Contains(z, "jnpt_master_key") && !strings.Contains(z, ">/dev/null") {
			t.Errorf("Probe gibt den Schlüssel aus: %s", z)
		}
	}
}

// --- Staging der Sicherungs-Units (root, nicht abgeschottet) ------------------
//
// Das Backup entsteht im Container als 65532 im Volume und liegt auf dem Host unter
// /var/lib/docker/... Die Units laufen ohne Abschottung, weil dieses Staging für 65532
// auf dem Host nicht erreichbar sein muss. Beide Skripte prüfen das jetzt selbst und
// brechen sonst ab; Dateien, die sie selbst anlegen, sind nur für root lesbar.

func TestSicherungsSkripteErzwingenStagingNurFuerRoot(t *testing.T) {
	for _, pfad := range []string{sicherungSkript, smbSicherung} {
		t.Run(filepath.Base(pfad), func(t *testing.T) {
			zeilen := strings.Split(readFile(t, pfad), "\n")
			umask, quelle, pruefung := -1, -1, -1
			for i, z := range zeilen {
				switch {
				case z == "umask 077":
					umask = i
				case strings.HasPrefix(z, "QUELLE="):
					quelle = i
				case strings.Contains(z, "setpriv --reuid=65532 --regid=65532 --clear-groups test -r"):
					pruefung = i
				}
			}
			if umask < 0 {
				t.Error("kein `umask 077` — selbst angelegte Dateien wären weltlesbar")
			}
			if quelle < 0 || pruefung < 0 || pruefung < quelle {
				t.Fatalf("Prüfung `setpriv … test -r` (Zeile %d) fehlt oder steht vor QUELLE= (Zeile %d)", pruefung+1, quelle+1)
			}
			rest := strings.Join(zeilen[pruefung:min(pruefung+3, len(zeilen))], "\n")
			if !strings.Contains(rest, "exit 1") || !strings.Contains(rest, "rm -f") {
				t.Errorf("Prüfung bricht nicht ab und räumt nicht auf:\n%s", rest)
			}
		})
	}
}

func TestRunbookProbeStagingDerSicherung(t *testing.T) {
	runbook := readFile(t, runbookPfad)
	if !strings.Contains(runbook, "setpriv --reuid=65532 --regid=65532 --clear-groups test -r /var/lib/docker/volumes/jnpt_jnpt-data/_data/backups") {
		t.Error("RUNBOOK.md: Probe `setpriv … test -r …/backups` für das Staging der Sicherung fehlt")
	}
}
