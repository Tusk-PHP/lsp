package symbols

import (
	"fmt"
	"strings"
	"testing"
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
