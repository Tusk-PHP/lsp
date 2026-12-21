package symbols

import (
	"slices"
	"sync"
)

const (
	// wordFilterBitsPerWord and wordFilterHashes keep about 1% of the
	// files that don't hold a word as false positives.
	wordFilterBitsPerWord = 10
	wordFilterHashes      = 5
	fnvOffset             = uint64(14695981039346656037)
	fnvPrime              = uint64(1099511628211)
)

// wordFilter is a Bloom filter of the words of a vendor file, ignoring
// case, sized by how many distinct words the file has: a small file's
// filter is a few bytes, a large one's a few kilobytes, and both answer
// with the same rate of false positives. Its bytes are a string so that it
// is immutable and costs no more than a string header when empty.
type wordFilter string

var wordFold = func() (fold [256]byte) {
	for c := range 256 {
		switch {
		case 'A' <= c && c <= 'Z':
			fold[c] = byte(c) + 'a' - 'A'
		case c == '_' || c >= 0x80 || '0' <= c && c <= '9' || 'a' <= c && c <= 'z':
			fold[c] = byte(c)
		}
	}
	return fold
}()

// filterScratch holds a file's word hashes and filter bits while its
// filter is built, reused across files by the indexing workers. Scratch
// grown past maxPooledWordHashes by an unusually large file isn't kept.
type filterScratch struct {
	hashes []uint64
	bits   []byte
	// seen is the open-addressing set distinctHashes drops repeats with.
	seen []uint64
}

const maxPooledWordHashes = 1 << 16

var filterScratches = sync.Pool{New: func() any { return new(filterScratch) }}

func newWordFilter(source string) wordFilter {
	scratch := filterScratches.Get().(*filterScratch)
	defer func() {
		if cap(scratch.hashes) <= maxPooledWordHashes && cap(scratch.seen) <= 2*maxPooledWordHashes {
			filterScratches.Put(scratch)
		}
	}()
	hashes := distinctHashes(scratch, appendWordHashes(scratch.hashes[:0], source))
	scratch.hashes = hashes
	if len(hashes) == 0 {
		return ""
	}
	n := (len(hashes)*wordFilterBitsPerWord + 7) / 8
	bits := slices.Grow(scratch.bits[:0], n)[:n]
	clear(bits)
	scratch.bits = bits
	m := uint32(len(bits) * 8)
	for _, h := range hashes {
		h1, h2 := filterHashes(h)
		for i := range uint32(wordFilterHashes) {
			bit := (h1 + i*h2) % m
			bits[bit/8] |= 1 << (bit % 8)
		}
	}
	return wordFilter(bits)
}

// distinctHashes drops the repeats from hashes, in place, keeping each
// hash's first occurrence. The filter's bits don't depend on the order, so
// this replaces sorting every occurrence of every word, which cost more than
// building the filter. Its set grows with the distinct words, which a file
// has far fewer of than occurrences. The hashes aren't keyed, so a file of
// crafted words could make them collide; once the probes exceed
// maxProbesPerHash per hash it sorts the rest instead, which is never
// quadratic.
func distinctHashes(scratch *filterScratch, hashes []uint64) []uint64 {
	seen := slices.Grow(scratch.seen[:0], minSeenSlots)[:minSeenSlots]
	clear(seen)
	distinct, zero := 0, false
	budget := maxProbesPerHash * len(hashes)
	out := hashes[:0]
	for i, h := range hashes {
		if h == 0 { // 0 marks an empty slot
			if !zero {
				zero = true
				out = append(out, h)
			}
			continue
		}
		if 2*(distinct+1) > len(seen) {
			seen = rehashSeen(seen)
		}
		added, probes := insertSeen(seen, h)
		if budget -= probes; budget < 0 {
			// out holds the first occurrences so far, hashes[i:] the rest.
			out = append(out, hashes[i:]...)
			slices.Sort(out)
			scratch.seen = seen
			return slices.Compact(out)
		}
		if added {
			distinct++
			out = append(out, h)
		}
	}
	scratch.seen = seen
	return out
}

const (
	minSeenSlots = 256
	// maxProbesPerHash bounds distinctHashes' slot probes, on average per
	// hash; a half-full table of well-spread hashes needs about two.
	maxProbesPerHash = 8
)

// insertSeen adds h to the set seen, a power-of-two table of nonzero
// hashes, and reports whether it was missing and how many slots it probed.
func insertSeen(seen []uint64, h uint64) (added bool, probes int) {
	mask := uint64(len(seen) - 1)
	for i := (h * 0x9E3779B97F4A7C15 >> 32) & mask; ; i = (i + 1) & mask {
		probes++
		switch seen[i] {
		case 0:
			seen[i] = h
			return true, probes
		case h:
			return false, probes
		}
	}
}

func rehashSeen(seen []uint64) []uint64 {
	grown := make([]uint64, 2*len(seen))
	for _, h := range seen {
		if h != 0 {
			insertSeen(grown, h)
		}
	}
	return grown
}

// appendWordHashes appends the hash of each word of source, as many times
// as it occurs.
func appendWordHashes(hashes []uint64, source string) []uint64 {
	h, inWord := fnvOffset, false
	for i := 0; i < len(source); i++ {
		if c := wordFold[source[i]]; c != 0 {
			h = (h ^ uint64(c)) * fnvPrime
			inWord = true
			continue
		}
		if inWord {
			hashes = append(hashes, h)
			h, inWord = fnvOffset, false
		}
	}
	if inWord {
		hashes = append(hashes, h)
	}
	return hashes
}

// filterHashes derives the two hashes a word's bits are picked from (double
// hashing), after mixing the FNV hash so that its high bits are as good as
// its low ones.
func filterHashes(h uint64) (uint32, uint32) {
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 33
	return uint32(h), uint32(h>>32) | 1
}

func (f wordFilter) mayContain(word string) bool {
	if len(f) == 0 {
		return false
	}
	h := fnvOffset
	for i := 0; i < len(word); i++ {
		h = (h ^ uint64(wordFold[word[i]])) * fnvPrime
	}
	h1, h2 := filterHashes(h)
	m := uint32(len(f) * 8)
	for i := range uint32(wordFilterHashes) {
		bit := (h1 + i*h2) % m
		if f[bit/8]&(1<<(bit%8)) == 0 {
			return false
		}
	}
	return true
}
