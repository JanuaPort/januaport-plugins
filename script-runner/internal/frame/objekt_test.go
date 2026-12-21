package frame_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"testing"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

func TestObjektGolden(t *testing.T) {
	for typ, v := range map[string]any{
		"open":   frame.ObjektOpen{Type: "objekt_open", ID: 1, Ablage: "box", Schluessel: "a/b", Richtung: "lesen"},
		"bereit": frame.ObjektBereit{Type: "objekt_bereit", ID: 1, Laenge: 1},
		"close":  frame.ObjektClose{Type: "objekt_close", ID: 1},
		"next":   frame.ObjektNext{Type: "objekt_next", ID: 1},
		"chunk":  frame.ObjektChunk{Type: "objekt_chunk", ID: 1, DataB64: "YQ=="},
		"end":    frame.ObjektEnd{Type: "objekt_end", ID: 1, Status: "ok", Bytes: 1, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("a")))},
	} {
		t.Run(typ, func(t *testing.T) { goldenFrame(t, "frame_objekt_"+typ+".json", v) })
	}
}

func TestETLBestandBytegleich(t *testing.T) {
	if contract.Version != 3 || contract.LegacyVersion != 2 {
		t.Fatal("Fassung")
	}
	for typ, want := range map[string]string{
		"chunk": "3821fa9d7836f0bbcafe63eb051094ada5222b4d5505201153f40b35aa1b06b8",
		"end":   "a7168d6d6be5dbfbd2ca10bb1401d8187a9a87301beede91b9b4d807deb30125",
		"next":  "ae93926702d345596afdd548a060c648c21c6723a49110dce0aa5d366f290ac4",
		"open":  "2afaf4cff82f02987c56aefc162a88b7ecccad3fa0534cf546804a12ae2ebdef",
	} {
		p, err := os.ReadFile(goldenDir + "/frame_etl_" + typ + ".json")
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(p)) != want {
			t.Fatal(typ, err)
		}
	}
}
