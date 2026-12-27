package symbols

import (
	"github.com/Tusk-PHP/lsp/internal/types"
	"reflect"
	"testing"
	"unsafe"
)

func preparedVendorSample(t *testing.T) *PreparedFile {
	t.Helper()
	p := NewIndex().PrepareFile("file:///vendor/shop.php", detachSampleSource, SourceVendor)
	if p == nil || len(p.decls) == 0 {
		t.Fatal("the sample declares symbols")
	}
	return p
}

// symbolsUnder counts the distinct symbols reachable from decls.
func symbolsUnder(decls []*Symbol) int {
	seen := map[*Symbol]bool{}
	var walk func(*Symbol)
	walk = func(s *Symbol) {
		if s == nil || seen[s] {
			return
		}
		seen[s] = true
		for _, c := range s.Children {
			walk(c)
		}
		walk(s.AliasOf())
	}
	for _, s := range decls {
		walk(s)
	}
	return len(seen)
}

func TestPreparedVendorFileReadsBackAsItWasParsed(t *testing.T) {
	p := preparedVendorSample(t)
	data, ok := EncodePrepared(p)
	if !ok {
		t.Fatal("a vendor file can be stored")
	}
	got, err := DecodePrepared(p.uri, data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.decls, p.decls) {
		t.Error("the declarations read back are those parsed")
	}
	if got.disk != p.disk {
		t.Errorf("disk = %+v, want %+v", got.disk, p.disk)
	}
	if got.uri != p.uri || got.indexed.from != SourceVendor || got.indexed.grammar != p.indexed.grammar || got.indexed.clean != p.indexed.clean {
		t.Errorf("read back as %+v", got.indexed)
	}
	if got.decls[0].Children[0].Type != p.decls[0].Children[0].Type || got.decls[0].Children[0].Type.Text() != "int" {
		t.Errorf("a type read back isn't the one everybody has: %q", got.decls[0].Children[0].Type.Text())
	}
	if a, b := symbolsUnder(got.decls), symbolsUnder(p.decls); a != b {
		t.Errorf("symbols shared between declarations are shared again: %d distinct, parsed %d", a, b)
	}

	// Its strings are copied out of the payload, which can then be freed.
	var found []string
	lo := uintptr(unsafe.Pointer(unsafe.SliceData(data)))
	pointsInto(reflect.ValueOf(got.decls), lo, lo+uintptr(len(data)), "decls", map[uintptr]bool{}, &found)
	if len(found) > 0 {
		t.Errorf("strings point into the payload: %v", found)
	}

	idx := NewIndex()
	idx.CommitFile(got)
	if idx.Lookup(`App\Shop`) == nil || idx.Lookup(`App\Shop::lines`) == nil {
		t.Error("a file read back is committed like a parsed one")
	}
	if !idx.MayMention(p.uri, "lines") {
		t.Error("its word filter is read back")
	}
	// The same text again is already indexed: its digest is the same in
	// every run.
	if again := idx.PrepareFile(p.uri, detachSampleSource, SourceVendor); again != nil {
		t.Error("a file read back is known to hold the text it was parsed from")
	}
}

func TestEncodePreparedStoresVendorFilesOnly(t *testing.T) {
	if _, ok := EncodePrepared(nil); ok {
		t.Error("nothing to store")
	}
	project := NewIndex().PrepareFile("file:///app/shop.php", detachSampleSource, SourceProject)
	if _, ok := EncodePrepared(project); ok {
		t.Error("a project file isn't stored: the index keeps its text")
	}
	e := encoders.Get().(*encoder)
	defer e.release()
	for _, v := range []any{struct{ F func() }{}, struct{ S []any }{S: []any{1}}, [1]any{1}, struct{ M map[string]any }{M: map[string]any{"a": 1}}, struct{ P *any }{P: new(any)}} {
		if e.value(reflect.ValueOf(v)) {
			t.Errorf("%T can't be stored", v)
		}
	}
}

func TestDecodePreparedRejectsDamagedPayloads(t *testing.T) {
	data, _ := EncodePrepared(preparedVendorSample(t))
	for n := range len(data) {
		if _, err := DecodePrepared("file:///x.php", data[:n]); err == nil {
			t.Fatalf("the first %d of %d bytes read back", n, len(data))
		}
	}
	if _, err := DecodePrepared("file:///x.php", append(data, 0)); err == nil {
		t.Error("trailing bytes are an error")
	}
	for i := range data {
		damaged := append([]byte(nil), data...)
		damaged[i] ^= 0xff
		DecodePrepared("file:///x.php", damaged) // must not panic
	}
	for name, payload := range map[string][]byte{
		"too many strings": {200, 1},
		"lengths too long": {1, 0, 5},
		"block too long":   {1, 9, 9},
	} {
		if _, err := DecodePrepared("file:///x.php", payload); err == nil {
			t.Errorf("%s: read back", name)
		}
	}
}

func TestDecoderRejectsKindsItCannotHold(t *testing.T) {
	var v struct{ F func() }
	d := decoder{data: []byte{0}}
	defer func() {
		if recover() == nil {
			t.Error("a function field panics with errCorrupt, which DecodePrepared turns into an error")
		}
	}()
	d.value(reflect.ValueOf(&v).Elem())
}

func TestTextDigestIsTheSameInEveryRun(t *testing.T) {
	if got := textDigest(""); got != 14695981039346656037 {
		t.Errorf("textDigest(\"\") = %d, want FNV-1a's offset basis", got)
	}
	if got := textDigest("a"); got != 0xaf63dc4c8601ec8c {
		t.Errorf("textDigest(\"a\") = %#x, want FNV-1a's", got)
	}
}

func TestPreparedVendorFileKeepsSharedValuesShared(t *testing.T) {
	member := &Symbol{Name: "run", FQN: `A::run`, Kind: KindMethod}
	alias := &Symbol{Name: "walk", FQN: `A::walk`, Kind: KindMethod}
	alias.SetAliasOf(member)
	aliases := map[string]TypeAlias{"Row": {Name: "Row", Type: types.Share("array")}}
	class := &Symbol{Name: "A", FQN: "A", Kind: KindClass, Children: []*Symbol{member, alias}}
	class.SetTypeAliases(aliases)
	other := &Symbol{Name: "B", FQN: "B", Kind: KindClass}
	other.SetTypeAliases(aliases)
	p := &PreparedFile{uri: "file:///a.php", indexed: indexedText{from: SourceVendor}, decls: []*Symbol{class, member, alias, other}}
	data, ok := EncodePrepared(p)
	if !ok {
		t.Fatal("stored")
	}
	got, err := DecodePrepared(p.uri, data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.decls, p.decls) {
		t.Fatal("read back as stored")
	}
	if got.decls[0].Children[0] != got.decls[1] || got.decls[2].AliasOf() != got.decls[1] {
		t.Error("a symbol reached twice is one symbol once read back")
	}
	if reflect.ValueOf(got.decls[0].TypeAliases()).Pointer() != reflect.ValueOf(got.decls[3].TypeAliases()).Pointer() {
		t.Error("a map reached twice is one map once read back")
	}
}
