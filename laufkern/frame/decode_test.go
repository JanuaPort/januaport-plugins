package frame

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func FuzzDecode(f *testing.F) {
	f.Fuzz(func(t *testing.T, data []byte) {
		b := bytes.NewReader(data)
		p, err := Read(b, MaxFromSandbox)
		if len(data) >= 4 && binary.BigEndian.Uint32(data) > MaxFromSandbox && (!errors.Is(err, ErrTooLarge) || b.Len() != len(data)-4) {
			t.Fatal("Präfix überlesen")
		}
		if err == nil {
			if len(p) > MaxFromSandbox {
				t.Fatal("Grenze")
			}
			_, _ = Decode(p)
		}
	})
}
