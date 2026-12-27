package gitobjects

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
)

// Object is an immutable view into a fully verified package's bytes.
type Object struct {
	Type string
	Data []byte
}

// Objects exposes the graph only after the checked contract verifier succeeds.
func Objects(b []byte, commit, path string) (map[string]Object, error) {
	if e := Verify(b, commit, path); e != nil {
		return nil, e
	}
	b = b[4+int(binary.BigEndian.Uint32(b)):]
	objects := map[string]Object{}
	for len(b) > 0 {
		n := int(binary.BigEndian.Uint32(b))
		o := Object{Type: map[byte]string{'c': "commit", 't': "tree", 'b': "blob"}[b[4]], Data: b[5 : 4+n]}
		objects[hashInPlace(o)] = o
		b = b[4+n:]
	}
	return objects, nil
}

// hashInPlace ergibt dieselbe ID wie objectID, ohne die Daten zu kopieren: Bei Paketen
// bis 128 MiB entscheidet das über den Spitzenspeicher (JanuaPort/januaport#2179).
func hashInPlace(o Object) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s %d\x00", o.Type, len(o.Data))
	h.Write(o.Data)
	return hex.EncodeToString(h.Sum(nil))
}
