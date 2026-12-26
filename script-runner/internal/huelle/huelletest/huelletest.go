// Package huelletest baut für Tests sha256-Commits und Speicherbündel ohne
// git, in genau der Form, in der der Kern sie schreibt: Kopf, Vorfahren und
// Pin-Unterbaum, Objekte nach ID sortiert. Alle Eingaben sind fest, die Bytes
// damit wiederholbar (Golden).
package huelletest

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type object struct {
	kind byte
	data []byte
}

type node struct {
	files map[string]string
	dirs  map[string]*node
}

func newNode() *node { return &node{files: map[string]string{}, dirs: map[string]*node{}} }

// Repo ist ein Commit mit allen Objekten.
type Repo struct {
	objects map[string]object
	root    string
	Commit  string
}

var types = map[byte]string{'c': "commit", 't': "tree", 'b': "blob"}

func (r *Repo) put(kind byte, data []byte) string {
	h := sha256.Sum256(append(fmt.Appendf(nil, "%s %d\x00", types[kind], len(data)), data...))
	id := hex.EncodeToString(h[:])
	r.objects[id] = object{kind, data}
	return id
}

// New baut einen Commit aus Pfad → Inhalt.
func New(files map[string]string) *Repo {
	top := newNode()
	for p, content := range files {
		parts := strings.Split(p, "/")
		n := top
		for _, seg := range parts[:len(parts)-1] {
			if n.dirs[seg] == nil {
				n.dirs[seg] = newNode()
			}
			n = n.dirs[seg]
		}
		n.files[parts[len(parts)-1]] = content
	}
	r := &Repo{objects: map[string]object{}}
	r.root = r.tree(top)
	r.Commit = r.put('c', []byte("tree "+r.root+
		"\nauthor Test <test@example.invalid> 1793620800 +0000"+
		"\ncommitter Test <test@example.invalid> 1793620800 +0000\n\nFixture\n"))
	return r
}

// tree sortiert wie git: Ordner zählen mit angehängtem Schrägstrich.
func (r *Repo) tree(n *node) string {
	type entry struct{ key, mode, name, id string }
	var entries []entry
	for name, content := range n.files {
		entries = append(entries, entry{name, "100644", name, r.put('b', []byte(content))})
	}
	for name, child := range n.dirs {
		entries = append(entries, entry{name + "/", "40000", name, r.tree(child)})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	var data []byte
	for _, e := range entries {
		id, _ := hex.DecodeString(e.id)
		data = append(append(data, e.mode+" "+e.name+"\x00"...), id...)
	}
	return r.put('t', data)
}

// child liefert die ID des Ordners name im Baum id.
func (r *Repo) child(id, name string) (string, bool) {
	data := r.objects[id].data
	for len(data) > 0 {
		zero := strings.IndexByte(string(data), 0)
		_, entry, _ := strings.Cut(string(data[:zero]), " ")
		child := hex.EncodeToString(data[zero+1 : zero+33])
		data = data[zero+33:]
		if entry == name {
			return child, true
		}
	}
	return "", false
}

func (r *Repo) subtree(id string, keep map[string]bool) {
	keep[id] = true
	o := r.objects[id]
	if o.kind != 't' {
		return
	}
	data := o.data
	for len(data) > 0 {
		zero := strings.IndexByte(string(data), 0)
		r.subtree(hex.EncodeToString(data[zero+1:zero+33]), keep)
		data = data[zero+33:]
	}
}

// Bundle ist das Speicherbündel zum Ordner path. Ein fehlender Ordner bricht
// ab: Er ist ein Fehler im Test.
func (r *Repo) Bundle(path string) []byte {
	keep := map[string]bool{r.Commit: true}
	cur := r.root
	for _, seg := range strings.Split(path, "/") {
		keep[cur] = true
		next, ok := r.child(cur, seg)
		if !ok {
			panic("huelletest: Ordner fehlt: " + path)
		}
		cur = next
	}
	r.subtree(cur, keep)
	ids := make([]string, 0, len(keep))
	for id := range keep {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	head, _ := json.Marshal(struct {
		Format  string `json:"format"`
		Version int    `json:"version"`
		Algo    string `json:"algo"`
		Commit  string `json:"commit"`
		Path    string `json:"path"`
		Objects int    `json:"objects"`
	}{"gitobjects", 1, "sha256", r.Commit, path, len(ids)})
	out := binary.BigEndian.AppendUint32(nil, uint32(len(head))) //nolint:gosec // Testdaten
	out = append(out, head...)
	for _, id := range ids {
		o := r.objects[id]
		out = binary.BigEndian.AppendUint32(out, uint32(1+len(o.data))) //nolint:gosec // Testdaten
		out = append(out, o.kind)
		out = append(out, o.data...)
	}
	return out
}
