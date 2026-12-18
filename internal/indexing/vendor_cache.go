package indexing

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// VendorCache keeps what indexing each Composer dependency file produced on
// disk between runs, so that a file that hasn't changed since is read back
// instead of parsed. There is one cache file per workspace in a directory the
// caller chooses (UserCacheDir for the server).
//
// A stored file is used only when its Stamp is the one it was stored with,
// and the whole cache only when its key matches: the cache format, the
// executable that wrote it (so a new build of the parser or the index never
// reads an older one's output), on systems without change times the Composer
// lock and installed packages, and whatever the caller adds, such as the PHP
// grammars the files are parsed with. So after composer update only the files
// of the packages it installed or updated are parsed. Anything unreadable, from a truncated file to a
// payload whose checksum doesn't match, counts as not stored.
//
// The cache is written to a temporary file renamed over the old one once
// complete, and only when what was indexed differs from what it holds.
// Lookup may be called from several goroutines; Hit and Add are called from
// one, in the order the files are committed, and Close once at the end.
type VendorCache struct {
	path string
	key  [sha256.Size]byte

	old     *os.File
	entries map[string]cacheEntry

	items chan cacheItem
	done  chan error
}

// Stamp is a file's size, modification time and, where the system has one,
// inode change time, which say whether it changed since it was stored.
// Composer extracts packages with the archive's modification times, so the
// change time is what tells an updated package's file from the old one.
type Stamp struct {
	Size    int64
	ModTime int64
	Change  int64
}

// CachedFile is a file the cache holds with the stamp asked for.
type CachedFile struct {
	Payload []byte
	Flags   byte
}

type cacheEntry struct {
	stamp  Stamp
	flags  byte
	offset int64
	length int64
	sum    uint32
}

// cacheItem is a file to write: its payload, or nil to copy the one the old
// cache holds.
type cacheItem struct {
	path    string
	entry   cacheEntry
	payload []byte
}

// vendorCacheFormat names the layout of the cache file; change it when the
// layout changes.
const vendorCacheFormat = "tusk-php vendor cache 2\n"

// vendorCacheMaxAge is how long a cache file nobody used stays: one for a
// workspace no longer opened is removed when another one is written.
const vendorCacheMaxAge = 30 * 24 * time.Hour

// recentlyModified is how recent a modification time is too recent to trust:
// a file changed again within the file system's timestamp resolution keeps
// its time.
const recentlyModified = 2 * time.Second

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// OpenVendorCache opens the cache of the workspace at root in dir, keyed by
// key as well. It returns nil, which caches nothing, when dir is empty or the
// executable can't be told apart from another build.
func OpenVendorCache(dir, root string, key ...string) *VendorCache {
	if dir == "" {
		return nil
	}
	h := sha256.New()
	write := func(s string) {
		h.Write(binary.AppendUvarint(nil, uint64(len(s))))
		h.Write([]byte(s))
	}
	write(vendorCacheFormat)
	exe, ok := executableStamp()
	if !ok {
		return nil
	}
	write(exe)
	write(root)
	for _, k := range composerStateKey(root) {
		write(k)
	}
	for _, k := range key {
		write(k)
	}
	rootSum := sha256.Sum256([]byte(root))
	c := &VendorCache{path: filepath.Join(dir, hex.EncodeToString(rootSum[:12])+".cache")}
	h.Sum(c.key[:0])
	c.old, c.entries = readVendorCache(c.path, c.key)
	if c.old != nil {
		// A cache in use isn't pruned: its time says when it was last used.
		now := time.Now()
		os.Chtimes(c.path, now, now)
	}
	c.items, c.done = make(chan cacheItem, 64), make(chan error, 1)
	go func() { c.done <- c.write() }()
	return c
}

func executableStamp() (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	info, err := os.Stat(exe)
	if err != nil {
		return "", false
	}
	return exe + "\x00" + strconv.FormatInt(info.Size(), 10) + "\x00" + strconv.FormatInt(info.ModTime().UnixNano(), 10), true
}

// StampOf returns path's stamp, or false when the file can't be stored: it
// can't be read, or it changed too recently for its time to tell a later
// change apart. Take it before reading the file, so that a change while it
// is read shows as a newer stamp next time.
func StampOf(path string) (Stamp, bool) {
	info, err := os.Stat(path)
	if err != nil || time.Since(info.ModTime()) < recentlyModified {
		return Stamp{}, false
	}
	return Stamp{Size: info.Size(), ModTime: info.ModTime().UnixNano(), Change: changeTime(info)}, true
}

// Lookup returns the file at path as stored with stamp, or nil.
func (c *VendorCache) Lookup(path string, stamp Stamp) *CachedFile {
	if c == nil {
		return nil
	}
	e, ok := c.entries[path]
	if !ok || e.stamp != stamp {
		return nil
	}
	payload := make([]byte, e.length)
	if _, err := c.old.ReadAt(payload, e.offset); err != nil || crc32.Checksum(payload, castagnoli) != e.sum {
		return nil
	}
	return &CachedFile{Payload: payload, Flags: e.flags}
}

// Hit keeps the file at path as the cache holds it, after Lookup found it.
func (c *VendorCache) Hit(path string) {
	if c == nil {
		return
	}
	if entry, ok := c.entries[path]; ok {
		c.items <- cacheItem{path: path, entry: entry}
	}
}

// Add stores payload, with flags, for the file at path with stamp.
func (c *VendorCache) Add(path string, stamp Stamp, flags byte, payload []byte) {
	if c == nil {
		return
	}
	c.items <- cacheItem{path: path, entry: cacheEntry{stamp: stamp, flags: flags}, payload: payload}
}

// Close writes the cache if what was kept differs from what it held, and
// releases it. Nothing is written if the writing failed part way.
func (c *VendorCache) Close() error {
	if c == nil {
		return nil
	}
	close(c.items)
	return <-c.done
}

// write receives the files kept, in order. While they are all files the old
// cache holds, it only notes them; once one isn't, or at the end if some of
// the old cache's files weren't kept, it writes the new cache, copying the
// old one's payloads.
func (c *VendorCache) write() (err error) {
	var kept []cacheItem
	seen := map[string]bool{}
	var out *cacheWriter
	defer func() {
		for range c.items {
		}
		if c.old != nil {
			c.old.Close()
		}
		if out != nil {
			err = errors.Join(err, out.finish(c.path, err == nil))
		}
	}()
	for item := range c.items {
		if seen[item.path] {
			continue
		}
		seen[item.path] = true
		if out == nil && item.payload == nil {
			kept = append(kept, item)
			continue
		}
		if out == nil {
			if out, err = c.startWriting(kept); err != nil {
				return err
			}
			kept = nil
		}
		if err := out.add(c, item); err != nil {
			return err
		}
	}
	if out == nil && len(kept) != len(c.entries) {
		out, err = c.startWriting(kept)
	}
	return err
}

func (c *VendorCache) startWriting(kept []cacheItem) (*cacheWriter, error) {
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	pruneVendorCaches(dir, c.path)
	f, err := os.CreateTemp(dir, filepath.Base(c.path)+".*.tmp")
	if err != nil {
		return nil, err
	}
	out := &cacheWriter{f: f, w: bufio.NewWriterSize(f, 1<<20)}
	out.w.WriteString(vendorCacheFormat)
	out.w.Write(c.key[:])
	out.offset = int64(len(vendorCacheFormat) + len(c.key))
	for _, item := range kept {
		if err := out.add(c, item); err != nil {
			out.finish(c.path, false)
			return nil, err
		}
	}
	return out, nil
}

// pruneVendorCaches removes the files in dir, other than keep, that nobody
// used for vendorCacheMaxAge: other workspaces' caches, and temporary files
// a writer that stopped left behind.
func pruneVendorCaches(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := entry.Info()
		if err != nil || path == keep || time.Since(info.ModTime()) < vendorCacheMaxAge {
			continue
		}
		os.Remove(path)
	}
}

type cacheWriter struct {
	f      *os.File
	w      *bufio.Writer
	offset int64
	index  []byte
}

func (out *cacheWriter) add(c *VendorCache, item cacheItem) error {
	payload, e := item.payload, item.entry
	if payload == nil {
		payload = make([]byte, e.length)
		if _, err := c.old.ReadAt(payload, e.offset); err != nil {
			return err
		}
	} else {
		e.sum = crc32.Checksum(payload, castagnoli)
	}
	if _, err := out.w.Write(payload); err != nil {
		return err
	}
	out.index = binary.AppendUvarint(out.index, uint64(len(item.path)))
	out.index = append(out.index, item.path...)
	out.index = binary.AppendVarint(out.index, e.stamp.Size)
	out.index = binary.AppendVarint(out.index, e.stamp.ModTime)
	out.index = binary.AppendVarint(out.index, e.stamp.Change)
	out.index = append(out.index, e.flags)
	out.index = binary.AppendVarint(out.index, out.offset)
	out.index = binary.AppendVarint(out.index, int64(len(payload)))
	out.index = binary.LittleEndian.AppendUint32(out.index, e.sum)
	out.offset += int64(len(payload))
	return nil
}

// finish writes the index and the trailer (where the index starts, its
// checksum, and the format again) and puts the file in place, or removes it
// when ok is false.
func (out *cacheWriter) finish(path string, ok bool) error {
	var err error
	if ok {
		out.w.Write(out.index)
		var trailer []byte
		trailer = binary.LittleEndian.AppendUint64(trailer, uint64(out.offset))
		trailer = binary.LittleEndian.AppendUint32(trailer, crc32.Checksum(out.index, castagnoli))
		out.w.Write(trailer)
		out.w.WriteString(vendorCacheFormat)
		err = out.w.Flush()
	}
	err = errors.Join(err, out.f.Close())
	if ok && err == nil {
		if err = os.Rename(out.f.Name(), path); err == nil {
			return nil
		}
	}
	os.Remove(out.f.Name())
	return err
}

const trailerSize = 8 + 4

// readVendorCache opens the cache file at path and reads its index, or
// returns nothing when it is missing, unreadable or for another key.
func readVendorCache(path string, key [sha256.Size]byte) (*os.File, map[string]cacheEntry) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	entries, err := readCacheIndex(f, key)
	if err != nil {
		f.Close()
		return nil, nil
	}
	return f, entries
}

var errCacheCorrupt = errors.New("vendor cache: corrupt")

func readCacheIndex(f *os.File, key [sha256.Size]byte) (map[string]cacheEntry, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	header := make([]byte, len(vendorCacheFormat)+len(key))
	footer := make([]byte, trailerSize+len(vendorCacheFormat))
	size := info.Size()
	if size < int64(len(header)+len(footer)) {
		return nil, errCacheCorrupt
	}
	if _, err := f.ReadAt(header, 0); err != nil {
		return nil, err
	}
	if _, err := f.ReadAt(footer, size-int64(len(footer))); err != nil {
		return nil, err
	}
	if string(header[:len(vendorCacheFormat)]) != vendorCacheFormat || !bytes.Equal(header[len(vendorCacheFormat):], key[:]) ||
		string(footer[trailerSize:]) != vendorCacheFormat {
		return nil, errCacheCorrupt
	}
	start := int64(binary.LittleEndian.Uint64(footer))
	end := size - int64(len(footer))
	if start < int64(len(header)) || start > end {
		return nil, errCacheCorrupt
	}
	index := make([]byte, end-start)
	if _, err := f.ReadAt(index, start); err != nil && err != io.EOF {
		return nil, err
	}
	if crc32.Checksum(index, castagnoli) != binary.LittleEndian.Uint32(footer[8:]) {
		return nil, errCacheCorrupt
	}
	return parseCacheIndex(index, start)
}

func parseCacheIndex(index []byte, payloadEnd int64) (map[string]cacheEntry, error) {
	entries := map[string]cacheEntry{}
	r := cacheIndexReader{data: index}
	for len(r.data) > 0 {
		n := r.uvarint()
		if r.err != nil || n > uint64(len(r.data)) {
			return nil, errCacheCorrupt
		}
		path := string(r.data[:n])
		r.data = r.data[n:]
		var e cacheEntry
		e.stamp.Size, e.stamp.ModTime, e.stamp.Change = r.varint(), r.varint(), r.varint()
		e.flags = r.byte()
		e.offset, e.length = r.varint(), r.varint()
		e.sum = r.uint32()
		if r.err != nil || e.offset < 0 || e.length < 0 || e.offset+e.length > payloadEnd {
			return nil, errCacheCorrupt
		}
		entries[path] = e
	}
	return entries, nil
}

type cacheIndexReader struct {
	data []byte
	err  error
}

func (r *cacheIndexReader) uvarint() uint64 {
	n, size := binary.Uvarint(r.data)
	if size <= 0 {
		r.err, r.data = errCacheCorrupt, nil
		return 0
	}
	r.data = r.data[size:]
	return n
}

func (r *cacheIndexReader) varint() int64 {
	n, size := binary.Varint(r.data)
	if size <= 0 {
		r.err, r.data = errCacheCorrupt, nil
		return 0
	}
	r.data = r.data[size:]
	return n
}

func (r *cacheIndexReader) byte() byte {
	if len(r.data) < 1 {
		r.err = errCacheCorrupt
		return 0
	}
	b := r.data[0]
	r.data = r.data[1:]
	return b
}

func (r *cacheIndexReader) uint32() uint32 {
	if len(r.data) < 4 {
		r.err, r.data = errCacheCorrupt, nil
		return 0
	}
	n := binary.LittleEndian.Uint32(r.data)
	r.data = r.data[4:]
	return n
}
