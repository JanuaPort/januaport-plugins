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

func TestPraefixOhneKoerperpuffer(t *testing.T) {
	var r bytes.Reader
	prefixes := []struct {
		n    uint32
		want error
	}{{0, ErrEmpty}, {MaxFromSandbox + 1, ErrTooLarge}, {1 << 31, ErrTooLarge}}
	for _, tc := range prefixes {
		hdr := binary.BigEndian.AppendUint32(nil, tc.n)
		// Derselbe Kopf-Leser ohne Körper darf nur den Kopf reservieren.
		base := testing.AllocsPerRun(10, func() { r.Reset(nil); _, _ = Read(&r, MaxFromSandbox) })
		got := testing.AllocsPerRun(10, func() {
			r.Reset(hdr)
			if _, err := Read(&r, MaxFromSandbox); !errors.Is(err, tc.want) {
				t.Fatalf("Präfix %d: %v", tc.n, err)
			}
		})
		if got > base {
			t.Fatalf("Präfix %d: %v statt %v Reservierungen", tc.n, got, base)
		}
	}
}

func TestDecodeGrenze(t *testing.T) {
	if _, err := Decode(make([]byte, MaxFromSandbox+1)); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
}
