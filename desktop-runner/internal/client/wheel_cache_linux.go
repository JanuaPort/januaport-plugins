package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/januaport/januaport-plugins/laufkern/libs"
	"golang.org/x/sys/unix"
)

var lockName = regexp.MustCompile("^[0-9a-f]{64}$")

// ValidLibsDir schließt Trennzeichen beider CLI-Grammatiken aus.
func ValidLibsDir(dir string) bool {
	return filepath.IsAbs(dir) && dir != "/" && dir == filepath.Clean(dir) && !strings.ContainsAny(dir, ",:\"\r\n")
}

type wheelCache struct {
	dir     string
	cipher  Cipher
	binding string
}

type writableCacheParent string

func (p writableCacheParent) Error() string {
	return "Elternordner " + string(p) + " ist für die Gruppe oder andere beschreibbar"
}

// Das Verzeichnis selbst ist die Sperrdatei, auch über Prozessgrenzen.
func (c wheelCache) lock(mode int) (*os.File, error) {
	if !ValidLibsDir(c.dir) {
		return nil, ErrManifest
	}
	// Austausch durch eine Sub-UID auch über den Elternpfad ausschließen.
	for parent := filepath.Dir(c.dir); ; parent = filepath.Dir(parent) {
		info, err := os.Lstat(parent)
		if err != nil || !info.IsDir() {
			return nil, ErrManifest
		}
		uid := int(info.Sys().(*syscall.Stat_t).Uid)
		if info.Mode().Perm()&0022 != 0 && info.Mode()&os.ModeSticky == 0 {
			return nil, writableCacheParent(parent)
		}
		if uid != 0 && uid != os.Geteuid() {
			return nil, ErrManifest
		}
		if parent == "/" {
			break
		}
	}
	if err := os.Mkdir(c.dir, 0700); err != nil && !os.IsExist(err) {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(c.dir)
	if err != nil || real != c.dir {
		return nil, ErrManifest
	}
	f, err := os.Open(c.dir)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !ownedMode(info, os.ModeDir|0700) || unix.Flock(int(f.Fd()), mode|unix.LOCK_NB) != nil {
		_ = f.Close()
		return nil, ErrManifest
	}
	return f, nil
}

func ownedMode(info os.FileInfo, mode os.FileMode) bool {
	return info.Mode() == mode && int(info.Sys().(*syscall.Stat_t).Uid) == os.Geteuid()
}

// Baum einschließlich des P1a-Manifests, gebunden an Lock und tatsächlich
// gewählte Wheels (ein Lock-Eintrag kann mehrere erlaubte Hashes enthalten).
func (c wheelCache) digest(root, hash string) ([]byte, error) {
	h := sha256.New()
	_, _ = fmt.Fprintln(h, "jnpt-libs-v1", hash, c.binding)
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path, root)
		if ownedMode(info, os.ModeDir|0755) {
			_, _ = fmt.Fprintf(h, "d%q\n", rel)
			return nil
		}
		if !ownedMode(info, 0644) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
			return ErrManifest
		}
		_, _ = fmt.Fprintf(h, "f%q %d\n", rel, info.Size())
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		_, err = io.Copy(h, f)
		return err
	})
	return h.Sum(nil), err
}

func (c wheelCache) Acquire(hash string) (func(), error) {
	if !lockName.MatchString(hash) {
		return nil, ErrManifest
	}
	lock, err := c.lock(unix.LOCK_SH)
	if err != nil {
		return nil, err
	}
	if err = c.verify(hash); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return func() { _ = lock.Close() }, nil
}

func (c wheelCache) verify(hash string) error {
	seal := filepath.Join(c.dir, hash+".seal")
	info, err := os.Lstat(seal)
	if err != nil || !ownedMode(info, 0600) || info.Size() > 1024 {
		return ErrManifest
	}
	raw, err := os.ReadFile(seal)
	if err != nil {
		return err
	}
	want, err := c.cipher.Open(raw)
	if err != nil {
		return err
	}
	got, err := c.digest(filepath.Join(c.dir, hash), hash)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return ErrManifest
	}
	return nil
}

func (c wheelCache) Ensure(ctx context.Context, plan libs.Plan, src libs.Source) error {
	lock, err := c.lock(unix.LOCK_EX)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	hash := plan.Lock.Hash
	if !lockName.MatchString(hash) {
		return ErrManifest
	}
	tmp, err := os.MkdirTemp(c.dir, ".build-")
	if err != nil {
		return err
	}
	defer func() { _ = removeBuild(tmp) }()
	tree, err := unpackWheels(ctx, tmp, plan, src)
	if err != nil {
		return err
	}
	if err = filepath.Walk(tree, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return os.Chmod(path, 0755)
		}
		return os.Chmod(path, 0644)
	}); err != nil {
		return err
	}
	digest, err := c.digest(tree, hash)
	if err != nil {
		return err
	}
	raw, err := c.cipher.Seal(digest)
	if err != nil {
		return err
	}
	seal := filepath.Join(tmp, "seal")
	if err = os.WriteFile(seal, raw, 0600); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	dest := filepath.Join(c.dir, hash)
	if err = os.RemoveAll(dest); err != nil {
		return err
	}
	if err = os.Rename(tree, dest); err != nil {
		return err
	}
	if err = os.Rename(seal, dest+".seal"); err != nil {
		return err
	}
	return lock.Sync()
}

// Bei einem Abbruch können noch schreibgeschützte P1a-Verzeichnisse vorliegen.
func removeBuild(path string) error {
	err := filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.IsDir() {
			return os.Chmod(p, 0700)
		}
		return err
	})
	if err != nil {
		return err
	}
	return os.RemoveAll(path)
}

func (d *DockerExecutor) PruneLibs() error {
	if _, err := os.Lstat(d.LibsDir); d.LibsDir == "" || os.IsNotExist(err) {
		return nil
	}
	return (wheelCache{dir: d.LibsDir}).Prune()
}

func (c wheelCache) Prune() error {
	lock, err := c.lock(unix.LOCK_EX)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	names, err := lock.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, name := range names {
		path := filepath.Join(c.dir, name)
		switch {
		case strings.HasPrefix(name, ".build-"):
			err = removeBuild(path)
		case lockName.MatchString(strings.TrimSuffix(name, ".seal")):
			err = os.RemoveAll(path)
		}
		if err != nil {
			return err
		}
	}
	return lock.Sync()
}
