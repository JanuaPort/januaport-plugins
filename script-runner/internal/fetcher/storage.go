package fetcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/huelle"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

const storageInterval = 5 * time.Second

func (f *Fetcher) runStorage(ctx context.Context) {
	tick := time.NewTicker(storageInterval)
	defer tick.Stop()
	for {
		f.StorageOnce()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// StorageOnce is independent of Once: no Git call, deploy-key copy or network
// client can be reached from the hostile inbox. The key is reloaded each time.
func (f *Fetcher) StorageOnce() { f.storageOnce(storagepins.MaxTotalBytes) }

func (f *Fetcher) storageOnce(budget int64) {
	f.storageMu.Lock()
	defer f.storageMu.Unlock()
	root := filepath.Join(f.cfg.StoreDir, "speicher")
	if storagepins.EnsureDirectory(root) != nil {
		f.cfg.Logger.Warn("storage_io_failed")
		return
	}
	public, e := storagepins.LoadKey(filepath.Join(filepath.Dir(f.cfg.KeyPath), "runner-pins.pub"))
	if e != nil {
		public = nil
	}
	if f.storage.SetKey(public) != nil {
		f.cfg.Logger.Warn("storage_io_failed")
		return
	}
	if len(public) == 0 {
		return
	}
	raw, e := storagepins.ReadFile(filepath.Join(root, "inbox", "list.json"), storagepins.MaxListBytes)
	if e != nil {
		if storageListAbsent(root) {
			f.logStorageListPresence(false)
			f.invalidateStorage()
		} else {
			f.storageFailed()
		}
		return
	}
	f.logStorageListPresence(true)
	signed, list, e := f.storage.Check(raw)
	if e != nil {
		f.storageFailed()
		return
	}
	approved := []storagepins.Approval{}
	failed := []storagepins.Failure{}
	for i, p := range list.Pins {
		if budget <= 0 {
			failed = append(failed, storagepins.Failure{Index: i, State: "invalid", Reason: "fetch_failed"})
			continue
		}
		limit := min(storagepins.MaxPackageBytes, budget)
		b, e := storagepins.ReadFile(filepath.Join(root, "inbox", "pkg", p.Name+"-"+p.Commit+".pkg"), limit)
		if e != nil {
			// A rejected read may have consumed the whole allowance. Charge it
			// conservatively so many oversized files cannot bypass the total cap.
			budget -= limit
			failed = append(failed, storagepins.Failure{Index: i, State: "invalid", Reason: "fetch_failed"})
			continue
		}
		budget -= int64(len(b))
		// Nacktes Bündel oder Hülle, passend zum Verweis im Manifest (#2224).
		if _, e := huelle.Open(b, p.Name, p.Commit, p.Path); e != nil {
			failed = append(failed, storagepins.Failure{Index: i, State: "invalid", Reason: "hash_mismatch"})
			continue
		}
		h := sha256.Sum256(b)
		approved = append(approved, storagepins.Approval{Name: p.Name, Commit: p.Commit, Path: p.Path, PackageSHA256: hex.EncodeToString(h[:])})
	}
	// Check freshness again after all IO. Publish writes only canonical verified
	// metadata and locally computed hashes, never raw bodies or error messages.
	if len(failed) > 0 {
		f.cfg.Logger.Warn("storage_fetch_failed")
	}
	if f.storage.Publish(signed, list, approved, failed) != nil {
		f.storageFailed()
	}
}

// ReadFile intentionally masks OS errors. This probe only selects the log level;
// the hardened read and journal invalidation remain the authorization path.
// Lstat keeps dangling inbox/list links distinguishable from an absent list.
func storageListAbsent(root string) bool {
	for _, dir := range []string{root, filepath.Join(root, "inbox")} {
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			return true
		}
		if err != nil || !info.IsDir() {
			return false
		}
	}
	_, err := os.Lstat(filepath.Join(root, "inbox", "list.json"))
	return os.IsNotExist(err)
}

func (f *Fetcher) logStorageListPresence(present bool) {
	missing := !present
	if f.storageListMissing == missing {
		return
	}
	f.storageListMissing = missing
	if missing {
		f.cfg.Logger.Info("storage_list_missing")
	} else {
		f.cfg.Logger.Info("storage_list_present")
	}
}

// storageFailed revokes. In quarantine every list is refused anyway and the
// journal has said so once; the per-tick warning would only repeat it.
func (f *Fetcher) storageFailed() {
	if !f.storage.Quarantined() {
		f.cfg.Logger.Warn("storage_fetch_failed")
	}
	f.invalidateStorage()
}

func (f *Fetcher) invalidateStorage() {
	if f.storage.Fail() != nil {
		f.cfg.Logger.Warn("storage_io_failed")
	}
}
