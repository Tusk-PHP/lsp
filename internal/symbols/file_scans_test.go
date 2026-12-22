package symbols

import (
	"maps"
	"sync"
	"testing"
)

// kept is a minimal owner of a FileScans: it keeps each file's text.
type kept struct {
	mu    sync.Mutex
	scans FileScans
	files map[string]string
}

func (k *kept) update(uri, source string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.scans.Updated(uri, source)
	if source == "" {
		delete(k.files, uri)
	} else {
		k.files[uri] = source
	}
}

func (k *kept) finish(scan *FileScan, found map[string]string, reading func(uri string)) {
	defer k.scans.End(&k.mu, scan)
	k.scans.Finish(&k.mu, scan, func(uri, source string) {
		reading(uri) // without the lock: an update here must not wait
		if source == "" {
			delete(found, uri)
		} else {
			found[uri] = source
		}
	}, func() { k.files = found })
}

func (k *kept) want(t *testing.T, want map[string]string) {
	t.Helper()
	if !maps.Equal(k.files, want) {
		t.Errorf("kept %v, want %v", k.files, want)
	}
	if len(k.scans.running) != 0 {
		t.Errorf("%d scans still follow updates", len(k.scans.running))
	}
}

func TestFileScansKeepUpdatesMadeDuringAScan(t *testing.T) {
	k := &kept{files: map[string]string{"gone": "old"}}
	k.update("before", "older than the scan")
	scan := k.scans.Begin(&k.mu)
	found := map[string]string{"before": "scanned", "edited": "scanned", "deleted": "scanned"}
	k.update("edited", "v2")
	k.update("deleted", "")
	k.update("new", "v1")
	// An update made while the scan reads the updated files again counts too.
	again := false
	k.finish(scan, found, func(uri string) {
		if uri == "edited" && !again {
			again = true
			k.update("edited", "v3")
		}
	})
	k.want(t, map[string]string{"before": "scanned", "edited": "v3", "new": "v1"})
}

// Of two scans at once, the one that began last read the newer files,
// whichever ends first. Both follow the updates.
func TestFileScansKeepTheScanThatBeganLast(t *testing.T) {
	none := func(string) {}
	for name, olderFirst := range map[string]bool{"older ends first": true, "older ends last": false} {
		t.Run(name, func(t *testing.T) {
			k := &kept{files: map[string]string{}}
			older := k.scans.Begin(&k.mu)
			newer := k.scans.Begin(&k.mu)
			k.update("edited", "v2")
			finishOlder := func() { k.finish(older, map[string]string{"a": "older", "edited": "v1"}, none) }
			if olderFirst {
				finishOlder()
			}
			k.finish(newer, map[string]string{"a": "newer", "edited": "v1"}, none)
			if !olderFirst {
				finishOlder()
			}
			k.want(t, map[string]string{"a": "newer", "edited": "v2"})
		})
	}
}

// A server recovers a scan's panic and goes on. The scan must not follow the
// updates for ever then, nor leave the owner locked.
func TestFileScansEndAScanThatPanics(t *testing.T) {
	boom := func(string, string) { panic("boom") }
	for name, run := range map[string]func(k *kept, scan *FileScan){
		"while reading": func(*kept, *FileScan) { panic("boom") },
		"while reading an updated file again": func(k *kept, scan *FileScan) {
			k.update("edited", "v2")
			k.scans.Finish(&k.mu, scan, boom, func() {})
		},
		"while replacing": func(k *kept, scan *FileScan) {
			k.scans.Finish(&k.mu, scan, boom, func() { panic("boom") })
		},
	} {
		t.Run(name, func(t *testing.T) {
			k := &kept{files: map[string]string{}}
			func() {
				defer func() {
					if recover() == nil {
						t.Error("the panic was swallowed")
					}
				}()
				scan := k.scans.Begin(&k.mu)
				defer k.scans.End(&k.mu, scan)
				run(k, scan)
			}()
			if !k.mu.TryLock() {
				t.Fatal("the owner is still locked")
			}
			k.mu.Unlock()
			k.update("later", "v1")
			if len(k.scans.running) != 0 {
				t.Errorf("%d scans still follow updates", len(k.scans.running))
			}
		})
	}
}
