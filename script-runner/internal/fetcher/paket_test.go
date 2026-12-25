//go:build linux

package fetcher

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/huelle"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle/huelletest"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

// #2224 (A2): der Abholer gibt eine Hülle nur frei, wenn Verweis und zweites
// Bündel zusammenpassen.
func TestStorageApprovesOnlyMatchingEnvelopes(t *testing.T) {
	r := huelletest.New(huelletest.DemoFiles())
	script, pkg := r.Bundle(huelletest.DemoPath), r.Bundle(huelletest.DemoPackage)
	files := huelletest.DemoFiles()
	files["x"] = "x"
	o := huelletest.New(files)
	own := huelletest.DemoFiles()
	own[huelletest.DemoPath+"/jnpt-script.yaml"] = huelletest.DemoManifest("")
	n := huelletest.New(own)
	for name, tc := range map[string]struct {
		bytes  []byte
		commit string
		ok     bool
	}{
		"passende Hülle":              {huelle.Write(script, pkg), r.Commit, true},
		"ohne Verweis nackt":          {n.Bundle(huelletest.DemoPath), n.Commit, true},
		"Verweis ohne zweites Bündel": {script, r.Commit, false},
		"zweites Bündel ohne Verweis": {huelle.Write(n.Bundle(huelletest.DemoPath), n.Bundle(huelletest.DemoPackage)), n.Commit, false},
		"anderer Commit":              {huelle.Write(script, o.Bundle(huelletest.DemoPackage)), r.Commit, false},
		"anderer Pfad":                {huelle.Write(script, script), r.Commit, false},
		"Restbyte":                    {append(huelle.Write(script, pkg), 'x'), r.Commit, false},
	} {
		t.Run(name, func(t *testing.T) {
			x := newStorageFixture(t)
			x.manifest.Pins = []storagepins.Pin{{Name: huelletest.DemoName, Commit: tc.commit, Path: huelletest.DemoPath, Algo: "sha256"}}
			x.pkg = tc.bytes
			x.publish()
			x.f.StorageOnce()
			x.advance(12*time.Minute + time.Second)
			x.publish()
			x.f.StorageOnce()
			if !tc.ok {
				x.failed("hash_mismatch")
				return
			}
			s := x.state()
			sum := sha256.Sum256(tc.bytes)
			if len(s.Approved) != 1 || s.Approved[0].PackageSHA256 != hex.EncodeToString(sum[:]) {
				t.Fatalf("keine Freigabe: %+v", s)
			}
		})
	}
}
