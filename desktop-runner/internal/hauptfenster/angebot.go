package hauptfenster

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Zeitpläne und Fernstart (#2136 A2, Kern #2191). Der Kern taktet und bietet an; hier wird entschieden:
//   - nur bei bekannter Funktion, Verbindung, arbeitendem Läufer und gültiger Sitzung gefragt,
//   - ein Termin läuft nur, wenn die Person zugestimmt hat und der Prüfwert des Angebots gleich dem gespeicherten ist;
//     sonst bleibt er liegen (Ablehnen gälte für alle PCs der Person),
//   - freier Rechner: sofort, sonst eine Rückfrage; ein Fernstart nach dem Regler des Kerns,
//   - Ja gilt genau einmal und nur für die gezeigte Frage.

const (
	meldungsFrist = 8 * time.Second
	// annahmeWartezeit: Der Kern bremst Annahmen je Gerät; nach einer Abweisung wartet der nächste Versuch.
	annahmeWartezeit = 15 * time.Second
)

// Rueckfrage ist ein offenes Angebot in Worten. Das Fenster dafür ist nativ und aktiviert nichts (cmd/bedienfeld).
type Rueckfrage struct {
	ID, Titel, Text, Ja, Nein string
	// Kuerzer sind dieselben Worte mit sichtbar gekürzten Angaben, für ein Fenster, in das Text nicht passt.
	Kuerzer []string
}

// personMarke erkennt die Person am Zustand des Läufers wieder, ohne ihren Namen abzulegen. Der Prüfwert des Kerns
// enthält die Person; die Marke dient nur dazu, fremde Zustimmungen zu löschen.
func personMarke(adresse, anzeigename string) string {
	sum := sha256.Sum256([]byte("jnpt-zustimmung\x00" + adresse + "\x00" + anzeigename))
	return hex.EncodeToString(sum[:])
}

func planKey(skript, plan string) string { return skript + "/" + plan }

func (s *sitzung) plan(skript, name string) (Plan, bool) {
	for _, sk := range s.liste.Skripte {
		if sk.Name == skript {
			for _, p := range sk.Plaene {
				if p.Name == name {
					return p, true
				}
			}
		}
	}
	return Plan{}, false
}

func (s *sitzung) zugestimmt(key, pruefwert string) bool {
	z := s.zust[key]
	return z.Pruefwert != "" && z.Pruefwert == pruefwert
}

// abfragbar: Die Anlage kennt Angebote, ist erreichbar und der Läufer arbeitet. Läuft unter der Sperre.
func (s *Steuerung) abfragbar(sitz *sitzung) bool {
	return s.sitz == sitz && sitz.da && !sitz.offline && !sitz.keinAngebot && sitz.liste.Fernstart != nil && s.laeufer.Zustand == "arbeitet"
}

// angebote fragt im festen Takt, auch wenn das Hauptfenster zu ist.
func (s *Steuerung) angebote(sitz *sitzung) {
	takt := time.NewTicker(s.cfg.angebotTakt())
	defer takt.Stop()
	for {
		select {
		case <-sitz.ctx.Done():
			return
		case <-takt.C:
		}
		s.mu.Lock()
		fragen := s.abfragbar(sitz)
		s.mu.Unlock()
		if !fragen || s.abgelaufen(sitz) {
			continue
		}
		ctx, cancel := context.WithTimeout(sitz.ctx, aufrufFrist)
		a, err := sitz.zugang.Sitzung.Angebot(ctx)
		cancel()
		s.tu(func() []func() { return s.angebotDa(sitz, a, err) })
	}
}

// angebotDa entscheidet über die Antwort eines Takts. Läuft unter der Sperre.
func (s *Steuerung) angebotDa(sitz *sitzung, a *Angebot, err error) []func() {
	if s.sitz != sitz {
		return nil
	}
	switch Klasse(err) {
	case "":
	case "abgemeldet":
		return s.endeVonAussen(sitz)
	case "nicht_unterstuetzt":
		sitz.keinAngebot = true
		return s.ohneFrage(sitz)
	case "unerreichbar":
		return append(s.ohneFrage(sitz), func() { go s.lade(sitz) })
	default:
		return nil
	}
	// Ohne Angebot, nach seiner Frist oder schon beantwortet: Die Frage schließt ohne Meldung.
	if !s.abfragbar(sitz) || a == nil || sitz.erledigt[a.ID] || !s.cfg.jetzt().Before(a.GueltigBis) || sitz.aktiv() != nil {
		return s.ohneFrage(sitz)
	}
	key := planKey(a.Skript, a.Zeitplan)
	zeitplan := a.Herkunft == "zeitplan"
	if sitz.gezeigt != nil && sitz.gezeigt.ID == a.ID {
		if zeitplan && !sitz.zugestimmt(key, a.Pruefwert) {
			return s.ohneFrage(sitz)
		}
		return nil // Die Frage steht; nur eine Antwort zählt.
	}
	if s.laeufer.Beschaeftigt {
		return s.ohneFrage(sitz) // Läuft ein Skript, wartet der Termin beim Kern.
	}
	ohne := a.OhneRueckfrage
	if zeitplan {
		if !sitz.zugestimmt(key, a.Pruefwert) {
			return append(s.ohneFrage(sitz), s.frageZustimmung(sitz, a.Skript, a.Zeitplan)...)
		}
		ohne = s.laeufer.Frei
	}
	if ohne && !sitz.fragen[a.ID] {
		if s.cfg.jetzt().Before(sitz.warteBis[a.ID]) {
			return s.ohneFrage(sitz)
		}
		return s.nimmAn(sitz, a, true)
	}
	sitz.gezeigt, sitz.worte = a, s.rueckfrage(sitz, a) // ein Text für beide Anzeigen
	return []func(){s.abgleichFrage(), func() {
		time.AfterFunc(a.GueltigBis.Sub(s.cfg.jetzt()), func() {
			s.tu(func() []func() {
				if s.sitz != sitz || sitz.gezeigt != a {
					return nil
				}
				return s.ohneFrage(sitz)
			})
		})
	}}
}

// ohneFrage schließt eine offene Rückfrage ohne Antwort. Läuft unter der Sperre.
func (s *Steuerung) ohneFrage(sitz *sitzung) []func() {
	if sitz.gezeigt == nil {
		return nil
	}
	sitz.gezeigt = nil
	return []func(){s.abgleichFrage()}
}

// abgleichFrage bringt die native Rückfrage auf den jetzigen Stand; nacheinander, damit ein spätes Öffnen kein
// Schließen überholt.
func (s *Steuerung) abgleichFrage() func() {
	return func() {
		s.zeigeMu.Lock()
		defer s.zeigeMu.Unlock()
		s.mu.Lock()
		var r *Rueckfrage
		id := ""
		if s.sitz != nil && s.sitz.gezeigt != nil {
			id = s.sitz.gezeigt.ID
			if id != s.gemeldet {
				r = s.sitz.worte
			}
		}
		neu := id != s.gemeldet
		s.gemeldet = id
		s.mu.Unlock()
		if neu && s.cfg.Rueckfrage != nil {
			s.cfg.Rueckfrage(r)
		}
	}
}

// rueckfrage sind die Worte der Rückfrage (Nele, Blätter 7d und 8b).
func (s *Steuerung) rueckfrage(sitz *sitzung, a *Angebot) *Rueckfrage {
	minuten := max(int((a.GueltigBis.Sub(s.cfg.jetzt())+time.Minute-time.Second)/time.Minute), 1)
	frist := spanne(time.Duration(minuten) * time.Minute)
	var dauer string
	for _, sk := range sitz.liste.Skripte {
		if sk.Name == a.Skript && sk.Hoechstdauer > 0 {
			dauer = " Es dauert bis zu " + spanne(sk.Hoechstdauer+time.Minute-time.Second) + "."
		}
	}
	herkunft, ende := "", "Ohne Antwort verfällt die Anfrage nach "+frist+"."
	switch a.Herkunft {
	case "verwaltung":
		herkunft = "Sie selbst haben dieses Skript über die Verwaltungsoberfläche gestartet."
	case "zeitplan":
		herkunft = "Ihr Zeitplan sieht dieses Skript jetzt vor"
		if p, ok := sitz.plan(a.Skript, a.Zeitplan); ok {
			herkunft += ", " + terminWort(p.Cron, p.Zeitzone, false)
		}
		herkunft += "."
		ende = "Ohne Antwort entfällt dieser Termin nach " + frist + ". „Ablehnen“ gilt für diesen Termin auf allen Ihren PCs."
	default:
		herkunft = "Ihre KI möchte dieses Skript auf diesem PC starten."
	}
	titel := sitz.genannt(a.Skript) + " jetzt starten?"
	if t := sitz.technisch(a.Skript); t != "" {
		dauer += "\n" + t
	}
	texte := RueckfrageTexte(titel, herkunft+dauer, a.Eingabe, ende)
	return &Rueckfrage{ID: a.ID, Titel: titel, Text: texte[0], Kuerzer: texte[1:], Ja: "Starten", Nein: "Ablehnen"}
}

// stufen sind die Fassungen der Angaben, von der vollen bis zu keiner: Zeichen je Name und Wert, Zeilen.
var stufen = [...][2]int{{maxWert, maxAngaben}, {48, maxAngaben}, {24, maxAngaben}, {12, maxAngaben}, {12, 3}, {0, 0}}

// ohneAnfuehrung nimmt der Eingabe die Zeichen, mit denen sie ihre Anführung beenden könnte.
var ohneAnfuehrung = strings.NewReplacer("„", "'", "“", "'", "”", "'", "‟", "'", "\"", "'", "＂", "'", "«", "'", "»", "'")

// RueckfrageTexte setzt die Worte einer Rückfrage zusammen, die längste Fassung zuerst. Namen und Werte der Eingabe
// bestimmt beim Fernstart die KI: Sie stehen eingerückt und in Anführungszeichen unter „Mit diesen Angaben:“.
func RueckfrageTexte(titel, kopf string, eingabe json.RawMessage, ende string) []string {
	var texte []string
	for _, st := range stufen {
		zeilen, mehr := angabenBis(eingabe, st[0], st[1])
		var block []string
		for _, z := range zeilen {
			block = append(block, "    „"+ohneAnfuehrung.Replace(strings.Join(strings.Fields(z), " "))+"“")
		}
		switch {
		case st[1] == 0 && mehr:
			block = []string{"    " + gekuerzt}
		case mehr:
			block = append(block, "    "+weitereAngaben)
		}
		teile := []string{titel, kopf}
		if len(block) > 0 {
			teile = append(teile, "Mit diesen Angaben:\n"+strings.Join(block, "\n"))
		}
		text := strings.Join(append(teile, ende), "\n\n")
		if len(texte) == 0 || len(text) < len(texte[len(texte)-1]) {
			texte = append(texte, text)
		}
	}
	return texte
}

// Antwort ist die Antwort des Menschen auf die gezeigte Rückfrage; alles andere bleibt ohne Wirkung.
func (s *Steuerung) Antwort(id string, starten bool) {
	s.tu(func() []func() { return s.antworte(id, starten) })
}

// antworte gilt für beide Anzeigen: Die erste Antwort schließt beide. Läuft unter der Sperre.
func (s *Steuerung) antworte(id string, starten bool) []func() {
	sitz := s.sitz
	if sitz == nil || sitz.gezeigt == nil || sitz.gezeigt.ID != id {
		return nil
	}
	a := sitz.gezeigt
	if !s.cfg.jetzt().Before(sitz.zugang.Ablauf) {
		return s.endeVonAussen(sitz)
	}
	if !s.cfg.jetzt().Before(a.GueltigBis) || !s.abfragbar(sitz) {
		return s.ohneFrage(sitz)
	}
	if !starten {
		sitz.erledigt[a.ID] = true
		return append(s.ohneFrage(sitz), func() { go s.lehneAb(sitz, a) })
	}
	if sitz.aktiv() != nil || a.Herkunft == "zeitplan" && !sitz.zugestimmt(planKey(a.Skript, a.Zeitplan), a.Pruefwert) {
		return s.ohneFrage(sitz)
	}
	return s.nimmAn(sitz, a, false)
}

// nimmAn nimmt genau einmal an und startet über denselben Weg wie ein Klick. Läuft unter der Sperre.
func (s *Steuerung) nimmAn(sitz *sitzung, a *Angebot, ohne bool) []func() {
	sitz.erledigt[a.ID] = true
	// Keine Rückfrage steht mehr: Ihr Fenster schließt sich beim Klick selbst. Kommt das Angebot zurück, wird neu gefragt.
	sitz.gezeigt = nil
	vorher := sitz.lauf[a.Skript]
	l := &lauf{name: a.Skript, aktiv: true, seit: s.cfg.jetzt(), herkunft: a.Herkunft}
	sitz.lauf[a.Skript] = l
	annehmen := func(ctx context.Context) (Lauf, error) { return sitz.zugang.Sitzung.Annehmen(ctx, a.ID, ohne) }
	// abgelehnt läuft unter der Sperre: Was der Kern zurückweist, verschwindet oder steht an der Zeile.
	abgelehnt := func(klasse string) []func() {
		zurueck := func() {
			if vorher == nil {
				delete(sitz.lauf, a.Skript)
			} else {
				sitz.lauf[a.Skript] = vorher
			}
		}
		switch {
		case klasse == "angebot_weg":
			zurueck()
		case klasse == "rueckfrage_noetig":
			zurueck()
			delete(sitz.erledigt, a.ID)
			sitz.fragen[a.ID] = true
		case (klasse == "belegt" || klasse == "zu_viele") && a.Herkunft == "zeitplan" || klasse == "unerreichbar":
			zurueck() // Der Kern hält den Termin; ein späterer Takt versucht es wieder.
			delete(sitz.erledigt, a.ID)
			if klasse != "unerreichbar" {
				sitz.warteBis[a.ID] = s.cfg.jetzt().Add(annahmeWartezeit)
			}
		default:
			l.aktiv, l.code = false, klasse
		}
		return []func(){func() { go s.lade(sitz) }}
	}
	return []func(){s.abgleichFrage(), func() { go s.laufe(sitz, l, annehmen, abgelehnt) }}
}

func (s *Steuerung) lehneAb(sitz *sitzung, a *Angebot) {
	ctx, cancel := context.WithTimeout(sitz.ctx, aufrufFrist)
	defer cancel()
	err := sitz.zugang.Sitzung.Ablehnen(ctx, a.ID)
	s.tu(func() []func() {
		if s.sitz != sitz {
			return nil
		}
		var fx []func()
		switch Klasse(err) {
		case "":
			was := "Start von "
			if a.Herkunft == "zeitplan" {
				was = "Termin von "
			}
			fx = s.melde(sitz, was+sitz.genannt(a.Skript)+" abgelehnt.", meldungsFrist)
		case "abgemeldet":
			return s.endeVonAussen(sitz)
		}
		return append(fx, func() { go s.lade(sitz) })
	})
}

// melde setzt den Hinweis der Fußzeile; dauer 0 lässt ihn stehen, bis der Fernstart geöffnet wird.
func (s *Steuerung) melde(sitz *sitzung, text string, dauer time.Duration) []func() {
	sitz.meldungNr++
	nr := sitz.meldungNr
	sitz.meldung = text
	if dauer == 0 {
		return nil
	}
	return []func(){func() {
		time.AfterFunc(dauer, func() {
			s.tu(func() []func() {
				if sitz.meldungNr == nr {
					sitz.meldung = ""
				}
				return nil
			})
		})
	}}
}

// neuerRegler übernimmt den Stand des Kerns und sagt einmal, wenn der Betrieb „ohne Rückfrage“ zurückgenommen hat.
func (s *Steuerung) neuerRegler(sitz *sitzung, alt, neu *Fernstart) []func() {
	if alt != nil && neu != nil && alt.Regler == "fern" && neu.Regler != "fern" && !neu.OhneRueckfrageErlaubt {
		return s.melde(sitz, "Ihre IT hat den Start ohne Rückfrage ausgeschaltet.", 0)
	}
	return nil
}

// stelle schickt eine Stellung des Reglers. Nie zwei zugleich, sonst entschiede die Laufzeit, welche gilt: Solange
// eine unterwegs ist, merkt sich das Fenster nur die letzte gewählte. unklar: Der Stand im Kern ist nicht sicher.
// Läuft unter der Sperre.
func (s *Steuerung) stelle(sitz *sitzung, regler string, unklar bool) []func() {
	f := sitz.liste.Fernstart
	switch {
	case f == nil || sitz.offline:
	case regler != "aus" && regler != "bestaetigen" && (regler != "fern" || !f.OhneRueckfrageErlaubt):
	case sitz.stellt:
		sitz.wunsch = regler
	case regler != f.Regler || unklar:
		sitz.stellt = true
		return []func(){func() { go s.setzeRegler(sitz, regler) }}
	}
	return nil
}

// setzeRegler setzt den Fernstart im Kern; der Kern führt den Stand.
func (s *Steuerung) setzeRegler(sitz *sitzung, regler string) {
	ctx, cancel := context.WithTimeout(sitz.ctx, aufrufFrist)
	defer cancel()
	f, err := sitz.zugang.Sitzung.Regler(ctx, regler)
	s.tu(func() []func() {
		if s.sitz != sitz {
			return nil
		}
		wunsch := sitz.wunsch
		sitz.stellt, sitz.wunsch = false, ""
		var fx []func()
		switch Klasse(err) {
		case "":
			fx = s.neuerRegler(sitz, sitz.liste.Fernstart, &f)
			sitz.liste.Fernstart = &f
		case "abgemeldet":
			return s.endeVonAussen(sitz)
		default:
			fx = []func(){func() { go s.lade(sitz) }}
		}
		if wunsch != "" {
			fx = append(fx, s.stelle(sitz, wunsch, err != nil)...)
		}
		return fx
	})
}

// frageZustimmung fragt den Läufer einmal je Zeitplan; ohne Zeitplan prüft er nur die Person. Läuft unter der Sperre.
func (s *Steuerung) frageZustimmung(sitz *sitzung, skript, plan string) []func() {
	key := ""
	m := pipe.Message{Type: "zustimmung_lesen", Person: sitz.person}
	if plan != "" {
		key = planKey(skript, plan)
		m.Zustimmung = &pipe.Zustimmung{Skript: skript, Zeitplan: plan}
	}
	if sitz.angefragt[key] {
		return nil
	}
	sitz.angefragt[key] = true
	return []func(){func() {
		if !s.cfg.Laeufer(m) {
			s.tu(func() []func() {
				delete(sitz.angefragt, key)
				return nil
			})
		}
	}}
}

// nachListe zieht Zustimmungen, Einwilligungsansicht und Regler nach einer neuen Liste nach. Läuft unter der Sperre.
func (s *Steuerung) nachListe(sitz *sitzung, alt *Fernstart) []func() {
	fx := s.neuerRegler(sitz, alt, sitz.liste.Fernstart)
	if f := sitz.form; f != nil {
		if sk, ok := sitz.skript(f.skript); !ok || f.lauf == nil && (sk.NichtStartbar || len(sk.Felder) == 0) {
			schliesseFormular(sitz)
		}
	}
	if sitz.liste.Fernstart == nil {
		if sitz.blick != "eingabe" {
			sitz.blick = ""
		}
		return append(fx, s.ohneFrage(sitz)...)
	}
	for _, sk := range sitz.liste.Skripte {
		for _, p := range sk.Plaene {
			fx = append(fx, s.frageZustimmung(sitz, sk.Name, p.Name)...)
		}
	}
	if w := sitz.wahl; sitz.blick == "einwilligung" && w != nil {
		p, ok := sitz.plan(w.skript, w.plan.Name)
		if !ok {
			sitz.blick, sitz.wahl = "", nil
		} else if p.Pruefwert != w.plan.Pruefwert {
			sitz.wahl = &einwilligung{w.skript, p, true}
		}
	}
	return fx
}

// einwilligung ist der Stand, den die Ansicht zeigt; gespeichert wird genau er.
type einwilligung struct {
	skript string
	plan   Plan
	neu    bool // der Zeitplan hat sich geändert, während die Ansicht offen war
}

// stand ist der Name, den „Einschalten“ trägt: Zeitplan samt Prüfwert.
func (w *einwilligung) stand() string { return planKey(w.skript, w.plan.Name) + "/" + w.plan.Pruefwert }

// automatik schaltet „Automatisch ausführen“: aus sofort, an erst nach der Ansicht. Läuft unter der Sperre.
func (s *Steuerung) automatik(sitz *sitzung, name string) []func() {
	skript, plan, ok := strings.Cut(name, "/")
	p, da := sitz.plan(skript, plan)
	stand, geladen := sitz.zust[name]
	switch {
	case !ok || !da || !geladen:
	case sitz.zugestimmt(name, p.Pruefwert):
		return []func(){s.sende(pipe.Message{Type: "zustimmung_setzen", Person: sitz.person, Zustimmung: &pipe.Zustimmung{Skript: skript, Zeitplan: plan}})}
	case stand.Pruefwert == "":
		sitz.blick, sitz.wahl = "einwilligung", &einwilligung{skript: skript, plan: p}
	}
	return nil
}

// bestaetige ist „Einschalten“ in der Ansicht: nur für den Stand, den der Knopf trug. Hat sich der Zeitplan seither
// geändert, bleibt die Ansicht offen und sagt es.
func (s *Steuerung) bestaetige(sitz *sitzung, stand string) []func() {
	w := sitz.wahl
	if w == nil {
		sitz.blick = ""
		return nil
	}
	if stand != w.stand() {
		w.neu = true
		return nil
	}
	// Kam der neue Stand eben erst auf die Seite, galt der Klick womöglich noch dem alten.
	if w.neu && s.einwStand == stand && s.cfg.jetzt().Sub(s.einwSeit) < s.cfg.klickSperre() {
		return nil
	}
	sitz.blick, sitz.wahl = "", nil
	if p, ok := sitz.plan(w.skript, w.plan.Name); !ok || p.Pruefwert != w.plan.Pruefwert {
		return nil
	}
	m := merkmale(w.skript, w.plan)
	return []func(){s.sende(pipe.Message{Type: "zustimmung_setzen", Person: sitz.person, Zustimmung: &m})}
}

// entscheide beantwortet „Weiter automatisch“ und „Nicht mehr“ bei einem geänderten Zeitplan.
func (s *Steuerung) entscheide(sitz *sitzung, name string, weiter bool) []func() {
	teile := strings.Split(name, "/")
	if len(teile) != 3 {
		return nil
	}
	p, ok := sitz.plan(teile[0], teile[1])
	key := planKey(teile[0], teile[1])
	if !ok || p.Pruefwert != teile[2] || sitz.zust[key].Pruefwert == "" || sitz.zugestimmt(key, p.Pruefwert) {
		return nil
	}
	m := pipe.Zustimmung{Skript: teile[0], Zeitplan: teile[1]}
	if weiter {
		m = merkmale(teile[0], p)
	}
	return []func(){s.sende(pipe.Message{Type: "zustimmung_setzen", Person: sitz.person, Zustimmung: &m})}
}

// ZeitplanPruefen sagt, ob sich ein eingeschalteter Zeitplan geändert hat und die Person entscheiden muss.
func (s *Steuerung) ZeitplanPruefen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sitz := s.sitz
	return sitz != nil && sitz.liste.Fernstart != nil &&
		slices.ContainsFunc(sitz.liste.Skripte, func(sk Skript) bool { return len(sitz.geaendert(sk)) > 0 })
}

// geaendert sind die Zeitpläne eines Skripts, deren Angaben von der Zustimmung abweichen.
func (s *sitzung) geaendert(sk Skript) []Plan {
	return slices.DeleteFunc(slices.Clone(sk.Plaene), func(p Plan) bool {
		key := planKey(sk.Name, p.Name)
		return s.zust[key].Pruefwert == "" || s.zugestimmt(key, p.Pruefwert)
	})
}
