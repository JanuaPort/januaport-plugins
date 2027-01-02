package runner

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/januaport/januaport-plugins/agent-runner/internal/anthropic"
)

// Werkzeuge bei Bedarf (JanuaPort/januaport#2382). Die Werkzeugliste der Anfrage bleibt den
// ganzen Lauf gleich: Neue Claude-Modelle binden ihre Denkschritte an sie und weisen eine
// geänderte Liste mit 400 ab. Beschreibungen kommen deshalb als Werkzeugergebnis, und ein
// fester Name ruft das echte Werkzeug.
const (
	// MaxDirectTools ist die größte Auswahl, die vollständig in jeder Anfrage steht, ohne die
	// Basis-Werkzeuge. Der Kern lässt die zwei Namen unten erst über derselben Zahl
	// deklarierter Werkzeuge zu (internal/modelgate/laeufer_werkzeuge.go im Kern-Repo).
	MaxDirectTools = 200
	// MaxTools ist die Meldung max_tools an den Kern.
	MaxTools = 1000

	suchenName   = "werkzeuge_suchen"
	aufrufenName = "werkzeug_aufrufen"

	// maxGruppen hält die Beschreibung der Suche klein.
	maxGruppen = 100
)

const (
	textSucheEingabe    = `Bitte "suche" als Text angeben, oder weglassen für die Liste aller Namen.`
	textAufrufEingabe   = `Bitte "name" als Text und "argumente" als JSON-Objekt angeben.`
	textNichtImLauf     = "Dieses Werkzeug gibt es in diesem Lauf nicht. Bitte mit werkzeuge_suchen ein passendes suchen."
	textErstLesen       = "Nicht ausgeführt: Die Beschreibung dieses Werkzeugs war noch nicht bekannt. Hier ist sie. Bitte den Aufruf danach neu stellen."
	textKeinTreffer     = "Kein Werkzeug gefunden. Bitte andere Wörter versuchen, auch englische, oder ohne Suchwort alle Namen ansehen. Gruppen: "
	textAlleNamen       = "Alle Namen, ohne Beschreibung. Die Beschreibung liefert eine Suche mit dem genauen Namen."
	textSchonBekannt    = "Beschreibung steht schon weiter oben."
	textAufrufAnleitung = "Aufruf mit werkzeug_aufrufen, name und argumente."
)

// nachlader entscheidet je Aufruf, ob er ein echtes Werkzeug trifft. Rechte prüft weiter
// allein der Kern; hier kommt nur an, was er für den Lauf genannt hat.
type nachlader struct {
	katalog *katalog
	direkt  map[string]bool
	gezeigt map[string]bool
	// neu sammelt, was das Modell erst mit der nächsten Anfrage liest.
	neu []string
}

// brauchtSuche zählt ohne Basis-Werkzeuge, denn sie blieben auch danach in der Anfrage. Die
// Zahl liegt damit nie über der, an der der Kern die zwei Namen zulässt.
func brauchtSuche(tools []anthropic.Tool) bool {
	n := 0
	for _, t := range tools {
		if !basisWerkzeuge[t.Name] {
			n++
		}
	}
	return n > MaxDirectTools
}

// newNachlader teilt die Liste. ok ist falsch, wenn ein Werkzeug des Kerns wie eines des
// Läufers heißt.
func newNachlader(tools []anthropic.Tool) (*nachlader, []anthropic.Tool, bool) {
	n := &nachlader{katalog: newKatalog(tools), direkt: map[string]bool{}, gezeigt: map[string]bool{}}
	visible := []anthropic.Tool{}
	for _, t := range tools {
		if t.Name == suchenName || t.Name == aufrufenName {
			return nil, nil, false
		}
		if basisWerkzeuge[t.Name] {
			n.direkt[t.Name] = true
			visible = append(visible, t)
		}
	}
	return n, append(visible, n.eigene()...), true
}

func (n *nachlader) eigene() []anthropic.Tool {
	return []anthropic.Tool{
		{
			Name: suchenName,
			Description: fmt.Sprintf("Findet unter %d weiteren Werkzeugen dieses Laufs die passenden, höchstens %d je Suche, mit Beschreibung und Eingabeschema. "+
				"Die Namen sind englisch, die Beschreibungen oft auch, deshalb Suchwörter in beiden Sprachen nennen, etwa \"Benutzer anlegen create user\". "+
				"Passt kein Treffer, ohne Suchwort aufrufen: Das nennt alle Namen. Passt auch dort keiner, gibt es das Werkzeug in diesem Lauf nicht. Gruppen nach Namensanfang: %s.",
				len(n.katalog.names)-len(n.direkt), maxTreffer, n.gruppenText()),
			InputSchema: json.RawMessage(`{"type":"object","properties":{"suche":{"type":"string","description":"Suchwörter oder ein genauer Werkzeugname; weglassen für alle Namen"}},"additionalProperties":false}`),
		},
		{
			Name:        aufrufenName,
			Description: "Ruft ein mit werkzeuge_suchen gefundenes Werkzeug auf. Die Argumente folgen dem Eingabeschema aus der Suche.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","description":"genauer Name aus der Suche"},"argumente":{"type":"object","description":"Eingabe des Werkzeugs nach seinem Schema"}},"required":["name","argumente"],"additionalProperties":false}`),
		},
	}
}

func (n *nachlader) gruppenText() string {
	groups := n.katalog.gruppen()
	if len(groups) > maxGruppen {
		return strings.Join(groups[:maxGruppen], ", ") + " und weitere"
	}
	return strings.Join(groups, ", ")
}

// antwort ist ein Ergebnis, das der Läufer selbst gibt, ohne den Kern.
type antwort struct {
	raw    json.RawMessage
	fehler bool
}

func eigeneAntwort(text string, fehler bool) *antwort {
	raw, _ := json.Marshal(map[string]any{"isError": fehler, "content": []any{map[string]string{"type": "text", "text": text}}})
	return &antwort{raw: raw, fehler: fehler}
}

// zulaessig prüft einen Namen auf oberster Ebene, vor jeder Ausführung der Antwort.
func (n *nachlader) zulaessig(name string) bool {
	if name == suchenName || name == aufrufenName {
		return true
	}
	_, ok := n.katalog.tools[name]
	return ok
}

// loese liefert den Aufruf für den Kern oder eine eigene Antwort.
func (n *nachlader) loese(c toolCall) (toolCall, *antwort) {
	switch c.Name {
	case suchenName:
		return c, n.sucheFuer(c.Input)
	case aufrufenName:
		var in struct {
			Name      string                     `json:"name"`
			Argumente map[string]json.RawMessage `json:"argumente"`
		}
		if json.Unmarshal(c.Input, &in) != nil || in.Name == "" {
			return c, eigeneAntwort(textAufrufEingabe, true)
		}
		if in.Argumente == nil {
			in.Argumente = map[string]json.RawMessage{}
		}
		args, err := json.Marshal(in.Argumente)
		if err != nil {
			return c, eigeneAntwort(textAufrufEingabe, true)
		}
		c.Name, c.Input = in.Name, args
	}
	t, ok := n.katalog.tools[c.Name]
	if !ok {
		return c, eigeneAntwort(textNichtImLauf, true)
	}
	if !n.direkt[c.Name] && !n.gezeigt[c.Name] {
		n.neu = append(n.neu, c.Name)
		return c, eigeneAntwort(textErstLesen+"\n"+beschreibung(t)+"\n"+textAufrufAnleitung, true)
	}
	return c, nil
}

func (n *nachlader) sucheFuer(input json.RawMessage) *antwort {
	var in struct {
		Suche string `json:"suche"`
	}
	if json.Unmarshal(input, &in) != nil {
		return eigeneAntwort(textSucheEingabe, true)
	}
	if strings.TrimSpace(in.Suche) == "" {
		return eigeneAntwort(textAlleNamen+"\n"+strings.Join(n.alleNamen(), "\n"), false)
	}
	hits := n.katalog.suche(in.Suche)
	if len(hits) == 0 {
		return eigeneAntwort(textKeinTreffer+n.gruppenText(), false)
	}
	lines := []string{textAufrufAnleitung}
	for _, t := range hits {
		if n.gezeigt[t.Name] {
			lines = append(lines, t.Name+": "+textSchonBekannt)
			continue
		}
		n.neu = append(n.neu, t.Name)
		lines = append(lines, beschreibung(t))
	}
	return eigeneAntwort(strings.Join(lines, "\n"), false)
}

// alleNamen macht ein Werkzeug auffindbar, das keine Suche trifft. Bekannt wird es dadurch
// nicht: Vor dem ersten Aufruf liest das Modell weiter die Beschreibung.
func (n *nachlader) alleNamen() []string {
	out := []string{}
	for _, name := range n.katalog.names {
		if !n.direkt[name] {
			out = append(out, name)
		}
	}
	return out
}

func beschreibung(t anthropic.Tool) string {
	b, _ := json.Marshal(struct {
		Name         string          `json:"name"`
		Beschreibung string          `json:"beschreibung,omitempty"`
		Schema       json.RawMessage `json:"eingabeschema"`
	}{t.Name, t.Description, t.InputSchema})
	return string(b)
}

// schrittFertig gibt frei, was das Modell mit der nächsten Anfrage liest. Ein Aufruf in
// derselben Antwort wie die Suche kannte die Beschreibung noch nicht.
func (n *nachlader) schrittFertig() {
	for _, name := range n.neu {
		n.gezeigt[name] = true
	}
	n.neu = nil
}
