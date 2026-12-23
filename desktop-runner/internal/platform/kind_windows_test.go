package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"golang.org/x/sys/windows"
)

// JanuaPort/januaport#1780: Skript-Kinder laufen mit einem Token, in dem LOCAL (S-1-2-0) nur noch verweigern kann.
// Die Tests laufen auch im Standardkonto (probe/task-standard-user.ps1); deshalb l6WorkDirTemp statt t.TempDir.

const sondeModus = "kind-sonde"

var (
	sondeUser32        = windows.NewLazySystemDLL("user32.dll")
	procThreadDesktop  = sondeUser32.NewProc("GetThreadDesktop")
	procWindowStation  = sondeUser32.NewProc("GetProcessWindowStation")
	procObjectInfoName = sondeUser32.NewProc("GetUserObjectInformationW")
)

func localSID(t *testing.T) *windows.SID {
	t.Helper()
	sid, err := windows.CreateWellKnownSid(windows.WinLocalSid)
	if err != nil {
		t.Fatal(err)
	}
	if sid.String() != "S-1-2-0" {
		t.Fatal("WinLocalSid ist nicht S-1-2-0:", sid)
	}
	return sid
}

func gruppenAttribute(token windows.Token, sid *windows.SID) (uint32, bool, error) {
	groups, err := token.GetTokenGroups()
	if err != nil {
		return 0, false, err
	}
	for _, g := range groups.AllGroups() {
		if g.Sid.Equals(sid) {
			return g.Attributes, true, nil
		}
	}
	return 0, false, nil
}

func tokenInfo(token windows.Token, class uint32) ([]byte, error) {
	var n uint32
	_ = windows.GetTokenInformation(token, class, nil, 0, &n)
	if n == 0 {
		return nil, errors.New("token_info")
	}
	buf := make([]byte, n)
	return buf, windows.GetTokenInformation(token, class, &buf[0], n, &n)
}

func objektName(h uintptr) string {
	var buf [256]uint16
	var n uint32
	if r, _, _ := procObjectInfoName.Call(h, 2 /* UOI_NAME */, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n))); r == 0 {
		return "?"
	}
	return windows.UTF16ToString(buf[:])
}

// tokenBericht beschreibt den laufenden Prozess; Elternprozess und Kind rufen dieselbe Funktion, damit sich die
// Werte vergleichen lassen.
func tokenBericht(local *windows.SID) (map[string]string, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return nil, err
	}
	defer token.Close()
	attr, vorhanden, err := gruppenAttribute(token, local)
	if err != nil {
		return nil, err
	}
	buf, err := tokenInfo(token, windows.TokenPrivileges)
	if err != nil {
		return nil, err
	}
	var notify windows.LUID
	name, _ := windows.UTF16PtrFromString("SeChangeNotifyPrivilege")
	if err = windows.LookupPrivilegeValue(nil, name, &notify); err != nil {
		return nil, err
	}
	fremd := 0
	for _, p := range (*windows.Tokenprivileges)(unsafe.Pointer(&buf[0])).AllPrivileges() {
		if p.Luid != notify {
			fremd++
		}
	}
	buf, err = tokenInfo(token, windows.TokenIntegrityLevel)
	if err != nil {
		return nil, err
	}
	label := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0])).Label.Sid
	restricted, err := token.IsRestricted()
	if err != nil {
		return nil, err
	}
	desktop, _, _ := procThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	station, _, _ := procWindowStation.Call()
	return map[string]string{
		"local":         fmt.Sprintf("%t/%#x", vorhanden, attr),
		"fremde_rechte": strconv.Itoa(fremd),
		"restricted":    strconv.FormatBool(restricted),
		"integritaet":   strconv.FormatUint(uint64(label.SubAuthority(uint32(label.SubAuthorityCount()-1))), 10),
		"desktop":       objektName(desktop),
		"station":       objektName(station),
	}, nil
}

func ergebnisCode(err error) string {
	if err == nil {
		return "ok"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return strconv.Itoa(int(errno))
	}
	return "fehler " + err.Error()
}

var zugriffVerweigert = strconv.Itoa(int(windows.ERROR_ACCESS_DENIED))

// TestWindowsKindHelper ist das Kindprogramm; ohne die Argumente tut es nichts.
func TestWindowsKindHelper(t *testing.T) {
	n := len(os.Args)
	if n < 3 || os.Args[n-3] != "--" || os.Args[n-2] != sondeModus {
		return
	}
	ziel := os.Getenv("SONDE_ZIEL")
	melde := func(k, v string) { fmt.Println(k + "=" + v) }
	switch os.Args[n-1] {
	case "lesen":
		// Zuerst ins eigene Lauf-TEMP schreiben: Ein nicht gestartetes Kind darf nicht als Abweisung zählen.
		melde("tmp", ergebnisCode(os.WriteFile("lebt.txt", []byte("x"), 0o600)))
		_, err := os.ReadFile(ziel)
		melde("lesen", ergebnisCode(err))
	case "schreiben":
		melde("tmp", ergebnisCode(os.WriteFile("lebt.txt", []byte("x"), 0o600)))
		main := filepath.Join(ziel, "pin", "main.py")
		_, err := os.ReadFile(main)
		melde("lesen", ergebnisCode(err))
		melde("schreiben", ergebnisCode(os.WriteFile(main, []byte("boese"), 0o600)))
		melde("anlegen", ergebnisCode(os.WriteFile(filepath.Join(ziel, "pin", "neu.py"), []byte("x"), 0o600)))
		melde("ordner", ergebnisCode(os.Mkdir(filepath.Join(ziel, "neu"), 0o700)))
		melde("loeschen", ergebnisCode(os.Remove(main)))
	case "token", "baum":
		local, err := windows.CreateWellKnownSid(windows.WinLocalSid)
		if err != nil {
			os.Exit(3)
		}
		bericht, err := tokenBericht(local)
		if err != nil {
			fmt.Println(err)
			os.Exit(4)
		}
		for k, v := range bericht {
			melde(k, v)
		}
		if os.Args[n-1] == "baum" {
			exe, _ := os.Executable()
			cmd := exec.Command(exe, sondeArgs("token")...)
			out, err := cmd.Output()
			if err != nil {
				os.Exit(5)
			}
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				fmt.Println("enkel_" + strings.TrimSpace(line))
			}
		}
	case "lebt":
		_ = os.WriteFile(ziel, []byte("gestartet"), 0o600)
	}
	os.Exit(0)
}

func sondeArgs(modus string) []string {
	return []string{"-test.run=^TestWindowsKindHelper$", "--", sondeModus, modus}
}

// sonde startet das Kind über den Startweg der Skript-Kinder (Spawn) und liefert seine Zeilen.
func sonde(t *testing.T, modus string, env ...string) map[string]string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	p, err := Spawn(ctx, client.Launch{Dir: l6WorkDirTemp(t), Exe: exe, Args: sondeArgs(modus), Env: append(WindowsEnv(), env...)})
	if err != nil {
		t.Fatal("Kind startet nicht:", err)
	}
	defer p.Close()
	b, err := io.ReadAll(p.Output())
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Wait(); err != nil {
		t.Fatalf("Kind: %v, Ausgabe %q", err, b)
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			out[k] = v
		}
	}
	return out
}

// ersetzeKindToken tauscht für einen Test nur das Token; der Startweg bleibt derselbe.
func ersetzeKindToken(t *testing.T, token func(own windows.Token) (windows.Token, error)) {
	t.Helper()
	echt := newChildToken
	newChildToken = func() (windows.Token, error) {
		own, err := processToken()
		if err != nil {
			return 0, err
		}
		defer own.Close()
		return token(own)
	}
	t.Cleanup(func() { newChildToken = echt })
}

func ohneFilter(own windows.Token) (windows.Token, error) { return restrictedToken(own, 0) }

// Beleg für den Zuschnitt (JanuaPort/januaport#1780): Eine bedingte Eintragung Member_of zählt eine Gruppe mit
// „nur verweigern“ nicht, und LOCAL steht im Token des Testkontos.
func TestWindowsKindLocalBedingung(t *testing.T) {
	local := localSID(t)
	own, err := processToken()
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	attr, vorhanden, err := gruppenAttribute(own, local)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("S-1-2-0 im Prozess-Token: vorhanden=%t attribute=%#x erhöht=%t", vorhanden, attr, windows.GetCurrentProcessToken().IsElevated())
	if !vorhanden || attr&windows.SE_GROUP_ENABLED == 0 {
		t.Fatal("LOCAL (S-1-2-0) fehlt oder ist nicht aktiv im Token des Testkontos: Die Annahme aus " +
			"JanuaPort/januaport#1780 hält hier nicht, der Zuschnitt muss zurück")
	}

	sid, err := userSID()
	if err != nil {
		t.Fatal(err)
	}
	ziel := filepath.Join(l6WorkDirTemp(t), "nur-local.txt")
	if err = os.WriteFile(ziel, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(XA;;FA;;;" + sid.String() + ";(Member_of {SID(S-1-2-0)}))")
	if err != nil {
		t.Fatal("bedingtes SDDL:", err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetNamedSecurityInfo(ziel, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	gesetzt, err := windows.GetNamedSecurityInfo(ziel, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("gesetzte DACL:", gesetzt.String())
	if !strings.Contains(gesetzt.String(), "XA") || !strings.Contains(gesetzt.String(), "Member_of") {
		t.Fatal("Bedingung nicht gespeichert")
	}
	if _, err = os.ReadFile(ziel); err != nil {
		t.Fatal("mit aktivem LOCAL nicht lesbar:", err)
	}

	t.Run("gefiltert", func(t *testing.T) {
		got := sonde(t, "lesen", "SONDE_ZIEL="+ziel)
		if got["tmp"] != "ok" || got["lesen"] != zugriffVerweigert {
			t.Fatalf("gefiltertes Kind: %v, erwartet lesen=%s", got, zugriffVerweigert)
		}
	})
	t.Run("ohne Filter", func(t *testing.T) {
		ersetzeKindToken(t, ohneFilter)
		if got := sonde(t, "lesen", "SONDE_ZIEL="+ziel); got["tmp"] != "ok" || got["lesen"] != "ok" {
			t.Fatalf("Kontrolle ohne Filter: %v", got)
		}
	})
}

// Das Kind-Token: LOCAL nur verweigern, keine Privilegien außer SeChangeNotify, keine einschränkenden SIDs,
// Integrität, Window-Station und Desktop wie beim Läufer. Enkel erben es.
func TestWindowsKindToken(t *testing.T) {
	local := localSID(t)
	eltern, err := tokenBericht(local)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("Läufer:", eltern)
	got := sonde(t, "baum")
	t.Log("Kind:", got)
	nurVerweigern := func(wert string) bool {
		vorhanden, roh, ok := strings.Cut(wert, "/")
		attr, err := strconv.ParseUint(roh, 0, 32)
		return ok && err == nil && vorhanden == "true" &&
			attr&windows.SE_GROUP_USE_FOR_DENY_ONLY != 0 && attr&windows.SE_GROUP_ENABLED == 0
	}
	for _, prefix := range []string{"", "enkel_"} {
		if !nurVerweigern(got[prefix+"local"]) {
			t.Errorf("%slocal=%q, erwartet nur verweigern", prefix, got[prefix+"local"])
		}
		if got[prefix+"fremde_rechte"] != "0" || got[prefix+"restricted"] != "false" {
			t.Errorf("%sfremde_rechte=%q restricted=%q", prefix, got[prefix+"fremde_rechte"], got[prefix+"restricted"])
		}
		for _, gleich := range []string{"integritaet", "desktop", "station"} {
			if got[prefix+gleich] != eltern[gleich] || eltern[gleich] == "?" {
				t.Errorf("%s%s=%q, Läufer %q", prefix, gleich, got[prefix+gleich], eltern[gleich])
			}
		}
	}
	t.Run("ohne Filter", func(t *testing.T) {
		ersetzeKindToken(t, ohneFilter)
		if got := sonde(t, "token"); nurVerweigern(got["local"]) || got["local"] != eltern["local"] {
			t.Fatalf("Kontrolle: local=%q, Läufer %q", got["local"], eltern["local"])
		}
	})
}

// Fehlt die abzuschaltende Gruppe im Token, ist das kein Fehler (Verhalten von Windows, JanuaPort/januaport#1780).
func TestWindowsKindTokenOhneGruppeKeinFehler(t *testing.T) {
	fremd, err := windows.StringToSid("S-1-5-21-1111111111-2222222222-3333333333-1780")
	if err != nil {
		t.Fatal(err)
	}
	local := localSID(t)
	own, err := processToken()
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	ohne, err := restrictedToken(own, disableMaxPrivilege, fremd)
	if err != nil {
		t.Fatal("Gruppe nicht im Token:", err)
	}
	defer ohne.Close()
	attr, vorhanden, err := gruppenAttribute(ohne, fremd)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("nicht vorhandene Gruppe nach dem Filtern: vorhanden=%t attribute=%#x", vorhanden, attr)

	// Zweimal dieselbe Gruppe abschalten ist ebenfalls kein Fehler.
	einmal, err := restrictedToken(own, disableMaxPrivilege, local)
	if err != nil {
		t.Fatal(err)
	}
	defer einmal.Close()
	zweimal, err := restrictedToken(einmal, disableMaxPrivilege, local)
	if err != nil {
		t.Fatal("bereits abgeschaltet:", err)
	}
	zweimal.Close()

	ersetzeKindToken(t, func(own windows.Token) (windows.Token, error) {
		return restrictedToken(own, disableMaxPrivilege, fremd)
	})
	if got := sonde(t, "token"); !strings.HasPrefix(got["local"], "true/") {
		t.Fatalf("Kind mit diesem Token: %v", got)
	}
}

// Fail-closed: Ohne gefiltertes Token startet kein Kind.
func TestWindowsKindStartetNichtOhneToken(t *testing.T) {
	ersetzeKindToken(t, func(windows.Token) (windows.Token, error) { return 0, winError("CreateRestrictedToken", nil) })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	canary := filepath.Join(l6WorkDirTemp(t), "canary")
	p, err := Spawn(context.Background(), client.Launch{Dir: l6WorkDirTemp(t), Exe: exe, Args: sondeArgs("lebt"), Env: append(WindowsEnv(), "SONDE_ZIEL="+canary)})
	if err == nil {
		p.Wait()
		p.Close()
		t.Fatal("Kind ohne gefiltertes Token gestartet")
	}
	if !strings.Contains(err.Error(), "CreateRestrictedToken") {
		t.Fatal("falscher Fehler:", err)
	}
	if _, err = os.Stat(canary); !os.IsNotExist(err) {
		t.Fatal("Kind lief trotz Fehler", err)
	}
}
