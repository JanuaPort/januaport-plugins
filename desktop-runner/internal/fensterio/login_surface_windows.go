//go:build windows

package fensterio

import (
	"time"
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/anmeldung"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/dpi"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"golang.org/x/sys/windows"
)

const (
	loginControlID  = 3101
	logoutControlID = 3102
	wmLoginReady    = 0x8000 + 104
	wmLoginTimeout  = 0x8000 + 105
	wmActivateMsg   = 0x0006 // WM_ACTIVATE: Aktivierung des Fensters (Geste des Folgelaufs, #1649 A)
	loginBarHeight  = 56
)

func (s *Surface) createLoginControls(instance uintptr) error {
	if !s.o.ShowLoginBar() {
		return nil
	}
	create := func(class, text string, id uintptr, style uintptr) uintptr {
		h, _, _ := pCreate.Call(0, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(class))), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(text))), 0x40000000|0x10000000|style, 0, 0, 0, 0, s.hwnd, id, instance, 0)
		return h
	}
	s.loginButton = create("BUTTON", "Anmelden", loginControlID, 0x10000)
	s.logoutButton = create("BUTTON", "Abmelden", logoutControlID, 0x10000)
	s.accountLabel = create("STATIC", "", 0, 0x80) // SS_NOPREFIX: Anzeigenamen sind wörtlicher Text
	if s.loginButton == 0 || s.logoutButton == 0 || s.accountLabel == 0 {
		return ErrWebView
	}
	for _, h := range []uintptr{s.loginButton, s.logoutButton, s.accountLabel} {
		s.setFont(h)
	}
	s.Account("", anmeldung.Message("start"), false, false)
	return nil
}
func (s *Surface) bounds(w, h int) (fenster.Rect, fenster.Rect) {
	view, bar := fenster.LayoutBar(w, h, dpi.Scale(fenster.BarHeight, s.dpi), s.o != nil && s.o.TestDevice)
	if s.o != nil && s.o.login != nil && s.o.ShowLoginBar() {
		n := min(dpi.Scale(loginBarHeight, s.dpi), view.H)
		view.Y += n
		view.H -= n
	}
	return view, bar
}
func (s *Surface) layoutLogin(w, y int) {
	if s.loginButton == 0 {
		return
	}
	sc := func(px int) uintptr { return uintptr(dpi.Scale(px, s.dpi)) }
	pMove.Call(s.loginButton, sc(4), uintptr(y)+sc(4), sc(100), sc(24), 1)
	pMove.Call(s.logoutButton, sc(108), uintptr(y)+sc(4), sc(100), sc(24), 1)
	pMove.Call(s.accountLabel, sc(216), uintptr(y)+sc(4), uintptr(max(0, w-int(sc(220)))), sc(48), 1)
}
func (s *Surface) Account(name, message string, busy, signed bool) {
	if s.closed || !s.o.ShowLoginBar() || s.accountLabel == 0 {
		return
	}
	text := message
	if name != "" {
		text = name + "\r\n" + message
	}
	pSetText.Call(s.accountLabel, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(text))))
	enabled := uintptr(1)
	if busy {
		enabled = 0
	}
	pEnable.Call(s.loginButton, enabled)
	enabled = 0
	if signed && !busy {
		enabled = 1
	}
	pEnable.Call(s.logoutButton, enabled)
}

// UpdateApps läuft auf dem UI-Thread nach dem nächsten geprüften Manifest.
// Nur die Anzeige wechselt; Login, Gateway, Rechte und Browserdaten bleiben unberührt.
func (s *Surface) UpdateApps(l AppList) {
	if s.closed || l.ManifestSeq < s.o.ManifestSeq {
		return
	}
	mode, ok := l.Modes[s.o.Name]
	if !ok {
		return // CloseMissing behandelt verschwundene Apps.
	}
	wasPersonal := s.o.ShowLoginBar()
	s.o.Mode, s.o.ManifestSeq = mode, l.ManifestSeq
	if s.o.ShowLoginBar() && s.o.login != nil {
		if s.loginButton == 0 {
			instance, err := moduleHandle()
			if err != nil || s.createLoginControls(instance) != nil {
				s.requestClose()
				return
			}
		}
		s.o.login.Pump(s)
	} else {
		for _, h := range []uintptr{s.loginButton, s.logoutButton, s.accountLabel} {
			if h != 0 {
				pDestroy.Call(h)
			}
		}
		s.loginButton, s.logoutButton, s.accountLabel = 0, 0, 0
		if wasPersonal && s.o.login != nil {
			// b -> a: Die persönliche Sitzung und die Daten der Person bleiben nicht im Fenster (#1537).
			s.o.login.ToDeviceMode(s)
		}
	}
	s.layout()
}

// Quiesce wartet asynchron auf das leere Dokument. Alte Skripte dürfen die
// gerade gelöschten Daten nicht wieder anlegen. Nachrichten und Navigation sind gesperrt.
func (s *Surface) Quiesce(done func(bool)) error {
	if s.closed || s.view == nil {
		return ErrWebView
	}
	s.resetting = true
	s.quietDone = done
	s.authEpoch++
	epoch := s.authEpoch
	if s.authTimer != nil {
		s.authTimer.Stop()
	}
	s.authTimer = time.AfterFunc(20*time.Second, func() { pPost.Call(s.hwnd, wmLoginTimeout, epoch, 0) })
	if e := s.chromium.SetVisible(false); e != nil {
		return ErrWebView
	}
	return s.view.Navigate("about:blank")
}
func (s *Surface) Reload() error {
	if s.closed || s.view == nil {
		return ErrWebView
	}
	s.resetting = false
	if s.authTimer != nil {
		s.authTimer.Stop()
	}
	if e := s.view.Navigate(fenster.StartURL(s.o.Name)); e != nil {
		return ErrWebView
	}
	return s.chromium.SetVisible(true)
}
func (s *Surface) FailLogin() {
	if s.o.login != nil {
		s.o.login.Close()
	}
	s.o.Host.Fail()
	s.requestClose()
}
