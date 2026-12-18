package indexing

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func agedFile(t *testing.T, dir, name, content string) (string, Stamp) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	stamp, ok := StampOf(path)
	if !ok {
		t.Fatalf("an hour-old file has a stamp")
	}
	return path, stamp
}

func writeCache(t *testing.T, dir, root string, add func(c *VendorCache)) {
	t.Helper()
	c := OpenVendorCache(dir, root, "key")
	add(c)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestVendorCacheHoldsWhatWasAdded(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	a, stampA := agedFile(t, root, "a.php", "<?php class A {}")
	b, stampB := agedFile(t, root, "b.php", "<?php class B {}")
	writeCache(t, dir, root, func(c *VendorCache) {
		c.Add(a, stampA, 1, []byte("payload a"))
		c.Add(b, stampB, 0, []byte("payload b"))
		c.Add(a, stampA, 1, []byte("again"))
	})

	c := OpenVendorCache(dir, root, "key")
	defer c.Close()
	got := c.Lookup(a, stampA)
	if got == nil || string(got.Payload) != "payload a" || got.Flags != 1 {
		t.Fatalf("Lookup(a) = %+v, want the first payload stored for it", got)
	}
	if got := c.Lookup(b, Stamp{Size: stampB.Size, ModTime: stampB.ModTime + 1}); got != nil {
		t.Error("a file with another modification time is not held")
	}
	if got := c.Lookup(b, Stamp{Size: stampB.Size + 1, ModTime: stampB.ModTime}); got != nil {
		t.Error("a file with another size is not held")
	}
	if got := c.Lookup(filepath.Join(root, "c.php"), stampA); got != nil {
		t.Error("a file never stored is not held")
	}
	if other := OpenVendorCache(dir, root, "other key"); other.Lookup(a, stampA) != nil {
		t.Error("a cache written under another key holds nothing")
	} else {
		other.Close()
	}
}

func TestVendorCacheIsRewrittenOnlyWhenItsFilesChange(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	a, stampA := agedFile(t, root, "a.php", "a")
	b, stampB := agedFile(t, root, "b.php", "b")
	writeCache(t, dir, root, func(c *VendorCache) {
		c.Add(a, stampA, 0, []byte("payload a"))
		c.Add(b, stampB, 0, []byte("payload b"))
	})
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	before, _ := os.Stat(files[0])

	writeCache(t, dir, root, func(c *VendorCache) {
		c.Lookup(a, stampA)
		c.Hit(a)
		c.Hit(b)
	})
	if after, _ := os.Stat(files[0]); !os.SameFile(before, after) {
		t.Error("a cache whose every file was a hit is left as it is")
	}

	// a changed: b's payload is copied from the old cache.
	writeCache(t, dir, root, func(c *VendorCache) {
		c.Hit(b)
		c.Add(a, Stamp{Size: 1, ModTime: 2}, 0, []byte("new a"))
	})
	c := OpenVendorCache(dir, root, "key")
	if got := c.Lookup(b, stampB); got == nil || string(got.Payload) != "payload b" {
		t.Errorf("a hit is copied into the rewritten cache, got %+v", got)
	}
	if got := c.Lookup(a, Stamp{Size: 1, ModTime: 2}); got == nil || string(got.Payload) != "new a" {
		t.Errorf("a new payload is in the rewritten cache, got %+v", got)
	}
	c.Hit(a)
	c.Hit(b)
	c.Close()

	// a is gone: the cache is written without it.
	writeCache(t, dir, root, func(c *VendorCache) { c.Hit(b) })
	c = OpenVendorCache(dir, root, "key")
	defer c.Close()
	if c.Lookup(a, Stamp{Size: 1, ModTime: 2}) != nil || c.Lookup(b, stampB) == nil {
		t.Error("a file no longer kept leaves the cache")
	}
}

func TestVendorCacheIgnoresDamage(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	a, stampA := agedFile(t, root, "a.php", "a")
	writeCache(t, dir, root, func(c *VendorCache) { c.Add(a, stampA, 0, []byte("payload a")) })
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	good, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	payloadAt := bytes.Index(good, []byte("payload a"))
	header := len(vendorCacheFormat) + 32
	indexAt := payloadAt + len("payload a")
	for name, damage := range map[string]func(b []byte) []byte{
		"payload":         func(b []byte) []byte { b[payloadAt] ^= 1; return b },
		"index":           func(b []byte) []byte { b[indexAt] ^= 1; return b },
		"key":             func(b []byte) []byte { b[header-1] ^= 1; return b },
		"format":          func(b []byte) []byte { b[0] ^= 1; return b },
		"trailer format":  func(b []byte) []byte { b[len(b)-1] ^= 1; return b },
		"index start":     func(b []byte) []byte { b[len(b)-len(vendorCacheFormat)-trailerSize] = 0xff; return b },
		"truncated":       func(b []byte) []byte { return b[:len(b)-1] },
		"header only":     func(b []byte) []byte { return b[:header] },
		"payload missing": func(b []byte) []byte { return append(b[:payloadAt], b[indexAt:]...) },
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(files[0], damage(bytes.Clone(good)), 0o600); err != nil {
				t.Fatal(err)
			}
			c := OpenVendorCache(dir, root, "key")
			defer c.Close()
			if got := c.Lookup(a, stampA); got != nil {
				t.Errorf("a damaged cache holds nothing, got %q", got.Payload)
			}
		})
	}
}

func TestVendorCacheIndexRejectsBadEntries(t *testing.T) {
	for name, index := range map[string][]byte{
		"path past end":   {9, 'a'},
		"no varint":       {0x80},
		"short entry":     {1, 'a', 2},
		"no checksum":     {1, 'a', 2, 2, 2, 0, 2, 2, 1},
		"payload too far": {1, 'a', 2, 2, 2, 0, 2, 0xfe, 0x7f, 0, 0, 0, 0},
	} {
		if _, err := parseCacheIndex(index, 10); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
	if entries, err := parseCacheIndex([]byte{1, 'a', 2, 4, 6, 3, 2, 4, 1, 2, 3, 4}, 10); err != nil || entries["a"] != (cacheEntry{stamp: Stamp{Size: 1, ModTime: 2, Change: 3}, flags: 3, offset: 1, length: 2, sum: 0x04030201}) {
		t.Errorf("a good entry: %+v, %v", entries, err)
	}
}

func TestVendorCachePrunesCachesNobodyUsed(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	stale := filepath.Join(dir, "stale.cache")
	fresh := filepath.Join(dir, "fresh.cache")
	for _, path := range []string{stale, fresh} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-vendorCacheMaxAge - time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	a, stampA := agedFile(t, root, "a.php", "a")
	writeCache(t, dir, root, func(c *VendorCache) { c.Add(a, stampA, 0, []byte("payload")) })
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("a cache unused for longer than the maximum age is removed")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("a cache in use stays")
	}

	// Reading a cache marks it used.
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, path := range files {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	c := OpenVendorCache(dir, root, "key")
	c.Hit(a)
	c.Close()
	for _, path := range files {
		info, err := os.Stat(path)
		if err == nil && path != fresh && info.ModTime().Before(time.Now().Add(-time.Hour)) {
			t.Error("opening a cache marks it used")
		}
	}
}

func TestVendorCacheWithoutADirectoryHoldsNothing(t *testing.T) {
	var c *VendorCache = OpenVendorCache("", t.TempDir())
	if c != nil {
		t.Fatal("no directory, no cache")
	}
	c.Add("a", Stamp{}, 0, nil)
	c.Hit("a")
	if c.Lookup("a", Stamp{}) != nil || c.Close() != nil {
		t.Error("a nil cache holds nothing and closes cleanly")
	}
}

func TestVendorCacheReportsAnUnwritableDirectory(t *testing.T) {
	parent, root := t.TempDir(), t.TempDir()
	dir := filepath.Join(parent, "file")
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c := OpenVendorCache(dir, root, "key")
	c.Add(filepath.Join(root, "a.php"), Stamp{Size: 1, ModTime: 1}, 0, []byte("x"))
	c.Add(filepath.Join(root, "b.php"), Stamp{Size: 1, ModTime: 1}, 0, []byte("y"))
	if err := c.Close(); err == nil {
		t.Error("a cache directory that can't be made is an error")
	}
}

func TestStampOfDistrustsRecentChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.php")
	if err := os.WriteFile(path, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := StampOf(path); ok {
		t.Error("a file changed just now can't be stored")
	}
	if _, ok := StampOf(filepath.Join(dir, "missing.php")); ok {
		t.Error("a missing file can't be stored")
	}
}

func TestUserCacheDirIsUnderTheUserCacheDirectory(t *testing.T) {
	base, err := os.UserCacheDir()
	if err != nil {
		t.Skip("no user cache directory")
	}
	if got, want := UserCacheDir(), filepath.Join(base, "tusk-php", "vendor"); got != want {
		t.Errorf("UserCacheDir() = %q, want %q", got, want)
	}
}

func TestVendorCacheReportsWhatItCannotWrite(t *testing.T) {
	root := t.TempDir()
	a, stampA := agedFile(t, root, "a.php", "a")

	t.Run("read-only directory", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("the directory's permissions don't stop this user")
		}
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
		c := OpenVendorCache(dir, root, "key")
		c.Add(a, stampA, 0, []byte("payload"))
		if err := c.Close(); err == nil {
			t.Error("a cache that can't be created is an error")
		}
	})

	t.Run("cache path taken", func(t *testing.T) {
		dir := t.TempDir()
		c := OpenVendorCache(dir, root, "key")
		if err := os.MkdirAll(filepath.Join(c.path, "taken"), 0o755); err != nil {
			t.Fatal(err)
		}
		c.Add(a, stampA, 0, []byte("payload"))
		if err := c.Close(); err == nil {
			t.Error("a cache that can't be put in place is an error")
		}
		if tmp, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(tmp) != 0 {
			t.Errorf("the temporary file is removed, found %v", tmp)
		}
	})
}

func TestUserCacheDirIsEmptyWithoutOne(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		t.Skip("the user cache directory comes from elsewhere")
	}
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	if got := UserCacheDir(); got != "" {
		t.Errorf("UserCacheDir() = %q without a home directory, want none", got)
	}
}
