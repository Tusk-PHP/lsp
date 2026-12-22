package symbols

import (
	"slices"
	"sync"
)

// FileScans orders the scans of a whole project against the updates of single
// files, for something that keeps what it reads from each file: a Laravel
// app's Gate abilities, a Symfony project's console commands. A scan takes a
// while and runs in the background. A file edited or deleted meanwhile is
// newer than what the scan read of it, so the scan reads the file again
// before its result replaces what is kept.
//
// The zero value is ready to use. The owner's lock, the one that guards what
// it keeps, guards it too. No scan holds that lock while it reads.
type FileScans struct {
	running  []*FileScan
	begun    uint64
	finished uint64 // the last begun of the scans that finished
}

// FileScan is one scan, from Begin to End.
type FileScan struct {
	number uint64
	// updated holds the files updated since the scan began, or since it last
	// read them again, with their text.
	updated map[string]string
}

// Begin starts a scan: every file updated from now on is read again before
// the scan's result is kept. The caller defers End.
func (s *FileScans) Begin(lock sync.Locker) *FileScan {
	lock.Lock()
	defer lock.Unlock()
	s.begun++
	scan := &FileScan{number: s.begun, updated: make(map[string]string)}
	s.running = append(s.running, scan)
	return scan
}

// Updated tells the running scans that uri was updated to source, "" when it
// was removed. The caller holds the owner's lock and updates what is kept
// under the same hold, also when the update changes nothing kept.
func (s *FileScans) Updated(uri, source string) {
	for _, scan := range s.running {
		scan.updated[uri] = source
	}
}

// End stops scan from following updates, whether it finished or panicked.
func (s *FileScans) End(lock sync.Locker, scan *FileScan) {
	lock.Lock()
	defer lock.Unlock()
	s.running = slices.DeleteFunc(s.running, func(other *FileScan) bool { return other == scan })
}

// Finish keeps the result of scan. It calls again, without the lock, for each
// file updated while the scan ran, to read it into the scan's result, until
// none is left. Then it calls replace, with the lock, to keep the result. A
// result older than the one kept, from a scan that began later, is dropped.
func (s *FileScans) Finish(lock sync.Locker, scan *FileScan, again func(uri, source string), replace func()) {
	for {
		updated := s.keep(lock, scan, replace)
		if len(updated) == 0 {
			return
		}
		for uri, source := range updated {
			again(uri, source)
		}
	}
}

// keep calls replace, unless a later scan's result is kept or files were
// updated since scan last read them, which it returns.
func (s *FileScans) keep(lock sync.Locker, scan *FileScan, replace func()) (updated map[string]string) {
	lock.Lock()
	defer lock.Unlock()
	if s.finished > scan.number {
		return nil
	}
	if updated = scan.updated; len(updated) > 0 {
		scan.updated = make(map[string]string)
		return updated
	}
	replace()
	s.finished = scan.number
	return nil
}
