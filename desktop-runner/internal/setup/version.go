package setup

import (
	"slices"
	"strconv"
	"strings"
)

// zahlen liest „1.2.3“, auch mit „v“ davor oder Zusatz nach „-“ oder „+“.
func zahlen(v string) ([]int, bool) {
	v, _, _ = strings.Cut(strings.TrimPrefix(v, "v"), "-")
	v, _, _ = strings.Cut(v, "+")
	teile := strings.Split(v, ".")
	if len(teile) > 4 {
		return nil, false
	}
	out := make([]int, 4)
	for i, t := range teile {
		n, err := strconv.Atoi(t)
		if err != nil || n < 0 {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

// vergleiche meldet -1, 0 oder 1 für a gegen b; ok ist falsch, wenn eine Seite keine Version ist.
func vergleiche(a, b string) (int, bool) {
	x, okX := zahlen(a)
	y, okY := zahlen(b)
	if !okX || !okY {
		return 0, false
	}
	return slices.Compare(x, y), true
}
