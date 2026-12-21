package symbols

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWordFilterHoldsEveryWordIgnoringCase(t *testing.T) {
	f := newWordFilter("<?php\nclass PaymentGateway { public function charge_card($amount) {} }\n// see Refund2\nfinal")
	for _, word := range []string{"PaymentGateway", "paymentgateway", "charge_card", "amount", "Refund2", "final", "php"} {
		if !f.mayContain(word) {
			t.Errorf("%s is in the source", word)
		}
	}
	for _, word := range []string{"Payment", "Gateway", "refund", "Checkout"} {
		if f.mayContain(word) {
			t.Errorf("%s is not a word of the source", word)
		}
	}
}

func TestWordFilterIsSizedByDistinctWords(t *testing.T) {
	if f := newWordFilter("<?php ?>  // ()"); len(f) != 2 {
		t.Errorf("one distinct word takes %d bytes, want 2 (10 bits)", len(f))
	}
	if f := newWordFilter("  {}  "); f != "" || f.mayContain("php") {
		t.Errorf("a source with no words has the filter %q", f)
	}
	repeated := strings.Repeat("echo $value; ", 1000)
	if got, want := len(newWordFilter(repeated)), len(newWordFilter("echo $value;")); got != want {
		t.Errorf("a word repeated 1000 times takes %d bytes, want %d as once", got, want)
	}
	var src strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&src, "$word%d ", i)
	}
	if got, want := len(newWordFilter(src.String())), 1000*wordFilterBitsPerWord/8; got != want {
		t.Errorf("1000 distinct words take %d bytes, want %d", got, want)
	}
}

func TestWordFilterFalsePositivesStayNearOnePercent(t *testing.T) {
	var src strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&src, "present%d ", i)
	}
	f := newWordFilter(src.String())
	falsePositives := 0
	for i := range 10000 {
		if f.mayContain(fmt.Sprintf("absent%d", i)) {
			falsePositives++
		}
	}
	if falsePositives > 200 {
		t.Errorf("%d of 10000 absent words pass the filter, want at most 2%%", falsePositives)
	}
}

func TestWordFilterOfAnUnusuallyLargeFileIsBuiltButItsScratchIsNotKept(t *testing.T) {
	words := make([]string, maxPooledWordHashes+1000)
	for i := range words {
		words[i] = fmt.Sprintf("word%d", i)
	}
	filter := newWordFilter(strings.Join(words, " "))
	if want := (len(words)*wordFilterBitsPerWord + 7) / 8; len(filter) != want {
		t.Fatalf("filter of %d words takes %d bytes, want %d", len(words), len(filter), want)
	}
	for _, word := range []string{words[0], words[len(words)/2], words[len(words)-1]} {
		if !filter.mayContain(word) {
			t.Errorf("filter misses %q", word)
		}
	}
	for range 8 {
		scratch := filterScratches.Get().(*filterScratch)
		if cap(scratch.hashes) > maxPooledWordHashes {
			t.Fatalf("pool kept scratch of %d hashes, limit %d", cap(scratch.hashes), maxPooledWordHashes)
		}
		if cap(scratch.seen) > 2*maxPooledWordHashes {
			t.Fatalf("pool kept a dedupe table of %d slots, limit %d", cap(scratch.seen), 2*maxPooledWordHashes)
		}
	}
}

func BenchmarkNewWordFilter(b *testing.B) {
	var src strings.Builder
	src.WriteString("<?php\nnamespace Vendor\\Package;\n\nclass Service\n{\n")
	for i := range 200 {
		fmt.Fprintf(&src, "    /** @return Result%d */\n    public function method%d(Request $request, int $limit = 10): Result%d\n    {\n        return $this->repository->find%d($request->get('id'), $limit);\n    }\n\n", i%40, i, i%40, i)
	}
	src.WriteString("}\n")
	source := src.String()
	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	for b.Loop() {
		newWordFilter(source)
	}
}

// The filter is the same set of bits whichever way repeated words are
// dropped: built here from the sorted distinct hashes, as a reference.
func TestWordFilterMatchesOneBuiltFromDistinctHashes(t *testing.T) {
	var many strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&many, "word%d Word%d ", i%1700, i%300)
	}
	for _, src := range []string{
		"", "  {} ", "<?php", "<?php echo $a; echo $A; echo $b;",
		strings.Repeat("echo $value; ", 1000), many.String(),
	} {
		hashes := slices.Compact(slices.Sorted(slices.Values(appendWordHashes(nil, src))))
		var want wordFilter
		if len(hashes) > 0 {
			bits := make([]byte, (len(hashes)*wordFilterBitsPerWord+7)/8)
			m := uint32(len(bits) * 8)
			for _, h := range hashes {
				h1, h2 := filterHashes(h)
				for i := range uint32(wordFilterHashes) {
					bit := (h1 + i*h2) % m
					bits[bit/8] |= 1 << (bit % 8)
				}
			}
			want = wordFilter(bits)
		}
		if got := newWordFilter(src); got != want {
			t.Errorf("filter of %.40q differs from the one built from its distinct hashes", src)
		}
	}
}

func TestDistinctHashesKeepsEachHashOnceInFirstSeenOrder(t *testing.T) {
	var scratch filterScratch
	got := distinctHashes(&scratch, []uint64{7, 0, 6, 7, 0, 1 << 63, 6, 3})
	if want := []uint64{7, 0, 6, 1 << 63, 3}; !slices.Equal(got, want) {
		t.Errorf("distinctHashes() = %v, want %v", got, want)
	}
	if got := distinctHashes(&scratch, nil); len(got) != 0 {
		t.Errorf("distinctHashes(nil) = %v, want none", got)
	}
}

// Hashes that all land in the same slot, as a file of crafted words could
// produce, must not make dropping repeats quadratic: past a probe budget
// distinctHashes sorts instead, which leaves them in ascending order.
func TestDistinctHashesOfCollidingHashesFallsBackToSorting(t *testing.T) {
	golden, inverse := uint64(0x9E3779B97F4A7C15), uint64(0xF1DE83E19937733D) // golden⁻¹ mod 2⁶⁴
	if golden*inverse != 1 {
		t.Fatal("inverse is wrong")
	}
	n := 4000
	hashes := make([]uint64, 0, 2*n)
	for j := n; j >= 1; j-- { // descending, so a sort is visible
		h := uint64(j) << 52 * inverse // slot 0 in every table up to 2²⁰ slots
		hashes = append(hashes, h, h)
	}
	want := slices.Compact(slices.Sorted(slices.Values(hashes)))

	var scratch filterScratch
	start := time.Now()
	got := distinctHashes(&scratch, hashes)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("%d colliding hashes took %s", 2*n, elapsed)
	}
	if !slices.Equal(got, want) {
		t.Errorf("distinctHashes() kept %d hashes, want the %d distinct ones in ascending order", len(got), len(want))
	}
}
