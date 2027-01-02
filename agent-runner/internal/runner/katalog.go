package runner

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/januaport/januaport-plugins/agent-runner/internal/anthropic"
)

// maxTreffer begrenzt eine Suche: mehr Beschreibungen auf einmal helfen dem Modell nicht.
const maxTreffer = 10

// basisWerkzeuge sieht das Modell immer. Der Kern kennzeichnet sie nicht in tools/list;
// fehlt hier eines, findet es die Suche.
var basisWerkzeuge = map[string]bool{
	"ping": true, "catalog": true, "report_problem": true,
	"memory_read": true, "memory_list": true, "memory_search": true, "memory_append": true, "memory_delete": true,
	"wissen_search": true, "wissen_get": true,
	"teamdoc_list": true, "teamdoc_read": true, "teamdoc_history": true, "teamdoc_diff": true,
}

// katalog hält die Werkzeuge des Laufs, die nicht in der Anfrage stehen. Er enthält nur, was
// der Kern für diesen Lauf in tools/list genannt hat.
type katalog struct {
	tools   map[string]anthropic.Tool
	names   []string
	woerter map[string]eintrag
	haeufig map[string]int
}

type eintrag struct{ name, text map[string]bool }

func newKatalog(tools []anthropic.Tool) *katalog {
	k := &katalog{tools: map[string]anthropic.Tool{}, woerter: map[string]eintrag{}, haeufig: map[string]int{}}
	for _, t := range tools {
		k.tools[t.Name] = t
		k.names = append(k.names, t.Name)
		e := eintrag{name: menge(zerlege(t.Name)), text: menge(zerlege(t.Description))}
		k.woerter[t.Name] = e
		for w := range menge(append(zerlege(t.Name), zerlege(t.Description)...)) {
			k.haeufig[w]++
		}
	}
	slices.Sort(k.names)
	return k
}

func menge(words []string) map[string]bool {
	m := map[string]bool{}
	for _, w := range words {
		m[w] = true
	}
	return m
}

// zerlege liefert die Wörter klein und ohne Umlaute; einzelne Zeichen tragen nichts bei.
func zerlege(s string) []string {
	s = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss").Replace(strings.ToLower(s))
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return slices.DeleteFunc(words, func(w string) bool { return len(w) < 2 })
}

// passt misst, wie gut ein Suchwort zu einer Wortmenge passt: 1 genau, 0,6 bei gleichem
// Wortstamm („rechnung“ und „rechnungen“), sonst 0.
func passt(wort string, woerter map[string]bool) float64 {
	if woerter[wort] {
		return 1
	}
	for w := range woerter {
		if gleicherStamm(wort, w) {
			return 0.6
		}
	}
	return 0
}

func gleicherStamm(a, b string) bool {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n >= 4 && max(len(a), len(b))-n <= 3
}

// suche nennt die besten Treffer, seltene Wörter zählen mehr, der Name mehr als der Text.
func (k *katalog) suche(text string) []anthropic.Tool {
	if t, ok := k.tools[strings.TrimSpace(text)]; ok {
		return []anthropic.Tool{t}
	}
	words := menge(zerlege(text))
	type treffer struct {
		name  string
		punkt float64
	}
	found := []treffer{}
	for _, name := range k.names {
		e, punkt := k.woerter[name], 0.0
		for w := range words {
			selten := math.Log(1 + float64(len(k.names))/float64(1+k.haeufig[w]))
			punkt += selten * max(2*passt(w, e.name), passt(w, e.text))
		}
		if punkt > 0 {
			// Die Summe läuft über eine Map; gerundet hängt die Reihenfolge nicht davon ab.
			found = append(found, treffer{name, math.Round(punkt*1e6) / 1e6})
		}
	}
	slices.SortStableFunc(found, func(a, b treffer) int {
		switch {
		case a.punkt > b.punkt:
			return -1
		case a.punkt < b.punkt:
			return 1
		}
		return 0
	})
	out := []anthropic.Tool{}
	for _, f := range found[:min(len(found), maxTreffer)] {
		out = append(out, k.tools[f.name])
	}
	return out
}

// gruppen nennt je erstem Namensteil den längsten gemeinsamen Anfang und die Anzahl. Der
// Kern trennt Integration und Werkzeug mit „_“, und beide dürfen selbst „_“ enthalten.
func (k *katalog) gruppen() []string {
	order, common, count := []string{}, map[string][]string{}, map[string]int{}
	for _, name := range k.names {
		if basisWerkzeuge[name] {
			continue
		}
		parts := strings.Split(name, "_")
		first := parts[0]
		if count[first] == 0 {
			order = append(order, first)
			common[first] = parts
		}
		count[first]++
		n := 0
		for n < len(parts) && n < len(common[first]) && parts[n] == common[first][n] {
			n++
		}
		common[first] = common[first][:n]
	}
	out := []string{}
	for _, first := range order {
		out = append(out, fmt.Sprintf("%s (%d)", strings.Join(common[first], "_"), count[first]))
	}
	return out
}
