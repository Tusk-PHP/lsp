package symbols

import (
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"sync"

	"github.com/Tusk-PHP/lsp/internal/types"
)

// A vendor file's prepared declarations can be stored and read back, so that
// a persistent cache can skip parsing files that haven't changed since. The
// encoding walks the values by reflection, as detach does, so a field added
// to Symbol or diskSource is stored without changing this file. It is only
// read back by the same build of the server: the cache that holds it is keyed
// by the executable.
//
// The payload is the file's strings and then the text of its shared types, each
// written once, followed by the values, which refer to both by number. Decoding
// puts every string in one block, as detach leaves a freshly parsed vendor
// file, so a decoded file keeps the same memory as a parsed one. Types are
// shared again (types.Share), which keeps its own copy of their text.

// vendorFile is what a payload holds: everything CommitFile reads from a
// vendor file's PreparedFile.
type vendorFile struct {
	Disk    diskSource
	Decls   []*Symbol
	Aliases []ClassAlias
}

var vendorFileType = reflect.TypeFor[vendorFile]()

// EncodePrepared returns p as bytes DecodePrepared reads back, or false when
// p isn't a vendor file or holds something that can't be stored.
func EncodePrepared(p *PreparedFile) ([]byte, bool) {
	if p == nil || p.indexed.from != SourceVendor {
		return nil, false
	}
	e := encoders.Get().(*encoder)
	defer e.release()
	file := vendorFile{Disk: p.disk, Decls: p.decls, Aliases: p.aliases}
	if !e.value(reflect.ValueOf(&file).Elem()) {
		return nil, false
	}
	out := make([]byte, 0, 4*binary.MaxVarintLen64+e.strings.size()+e.types.size()+len(e.body))
	out = e.types.appendTo(e.strings.appendTo(out))
	return append(out, e.body...), true
}

// DecodePrepared reads a vendor file EncodePrepared stored, for CommitFile.
// It fails on bytes that aren't such a file, and never panics on them.
func DecodePrepared(uri string, data []byte) (p *PreparedFile, err error) {
	defer func() {
		if r := recover(); r != nil {
			p, err = nil, fmt.Errorf("decoding %s: %v", uri, r)
		}
	}()
	d := decoder{data: data}
	d.strings = d.table()
	texts := d.table()
	d.types = make([]*types.Shared, len(texts))
	for i, text := range texts {
		d.types[i] = types.Share(text)
	}
	var file vendorFile
	d.value(reflect.ValueOf(&file).Elem())
	if len(d.data) != 0 {
		return nil, errCorrupt
	}
	indexed := indexedText{from: SourceVendor, grammar: file.Disk.grammar, clean: file.Disk.clean}
	return &PreparedFile{uri: uri, indexed: indexed, disk: file.Disk, decls: file.Decls, aliases: file.Aliases}, nil
}

var errCorrupt = errors.New("corrupt prepared file")

var encoders = sync.Pool{New: func() any {
	return &encoder{strings: newStringTable(), types: newStringTable(), refs: map[ref]uint64{}}
}}

// sharedType is stored as its text, by number in the table of types.
var sharedType = reflect.TypeFor[*types.Shared]()

// stringTable collects strings, each once, and numbers them.
type stringTable struct {
	numbers map[string]uint64
	lens    []byte
	block   []byte
}

func newStringTable() stringTable { return stringTable{numbers: map[string]uint64{}} }

func (t *stringTable) number(s string) uint64 {
	n, ok := t.numbers[s]
	if !ok {
		n = uint64(len(t.numbers))
		t.numbers[s] = n
		t.lens = binary.AppendUvarint(t.lens, uint64(len(s)))
		t.block = append(t.block, s...)
	}
	return n
}

func (t *stringTable) size() int { return len(t.lens) + len(t.block) }

func (t *stringTable) appendTo(out []byte) []byte {
	out = binary.AppendUvarint(out, uint64(len(t.numbers)))
	out = binary.AppendUvarint(out, uint64(len(t.block)))
	out = append(out, t.lens...)
	return append(out, t.block...)
}

func (t *stringTable) reset() {
	clear(t.numbers)
	t.lens, t.block = t.lens[:0], t.block[:0]
}

type encoder struct {
	strings stringTable
	types   stringTable
	refs    map[ref]uint64
	body    []byte
}

func (e *encoder) release() {
	e.strings.reset()
	e.types.reset()
	clear(e.refs)
	e.body = e.body[:0]
	encoders.Put(e)
}

func (e *encoder) uvarint(n uint64) { e.body = binary.AppendUvarint(e.body, n) }

// ref is a pointer or map by address and type: a struct and its first field
// share an address.
type ref struct {
	ptr uintptr
	t   reflect.Type
}

// ref writes a pointer or map the first time as 1, followed by what it holds,
// and afterwards as 2 plus its number, so that values shared between symbols
// are shared again once decoded. It reports whether the value follows.
func (e *encoder) ref(v reflect.Value) bool {
	key := ref{v.Pointer(), v.Type()}
	if n, ok := e.refs[key]; ok {
		e.uvarint(n + 2)
		return false
	}
	e.refs[key] = uint64(len(e.refs))
	e.uvarint(1)
	return true
}

func (e *encoder) value(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			e.uvarint(1)
		} else {
			e.uvarint(0)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		e.body = binary.AppendVarint(e.body, v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		e.uvarint(v.Uint())
	case reflect.String:
		e.uvarint(e.strings.number(v.String()))
	case reflect.Struct:
		for i := range v.NumField() {
			if !e.value(v.Field(i)) {
				return false
			}
		}
	case reflect.Array:
		for i := range v.Len() {
			if !e.value(v.Index(i)) {
				return false
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			e.uvarint(0)
			return true
		}
		e.uvarint(uint64(v.Len()) + 1)
		for i := range v.Len() {
			if !e.value(v.Index(i)) {
				return false
			}
		}
	case reflect.Pointer:
		if v.IsNil() {
			e.uvarint(0)
			return true
		}
		if v.Type() == sharedType {
			e.uvarint(e.types.number((*types.Shared)(v.UnsafePointer()).Text()) + 1)
			return true
		}
		if e.ref(v) {
			return e.value(v.Elem())
		}
	case reflect.Map:
		if v.IsNil() {
			e.uvarint(0)
			return true
		}
		if !e.ref(v) {
			return true
		}
		e.uvarint(uint64(v.Len()))
		for it := v.MapRange(); it.Next(); {
			if !e.value(it.Key()) || !e.value(it.Value()) {
				return false
			}
		}
	default:
		// Interfaces, functions and channels can't be stored.
		return false
	}
	return true
}

type decoder struct {
	data    []byte
	strings []string
	types   []*types.Shared
	refs    []reflect.Value
}

// table reads what stringTable.appendTo wrote, with every string in one block.
func (d *decoder) table() []string {
	count, size := d.uvarint(), d.uvarint()
	if count > uint64(len(d.data)) || size > uint64(len(d.data)) {
		panic(errCorrupt)
	}
	lens := make([]int, count)
	var total uint64
	for i := range lens {
		n := d.uvarint()
		total += n
		lens[i] = int(n)
	}
	if total != size || size > uint64(len(d.data)) {
		panic(errCorrupt)
	}
	block := string(d.data[:size])
	d.data = d.data[size:]
	out := make([]string, count)
	off := 0
	for i, n := range lens {
		out[i] = block[off : off+n]
		off += n
	}
	return out
}

func (d *decoder) uvarint() uint64 {
	n, size := binary.Uvarint(d.data)
	if size <= 0 {
		panic(errCorrupt)
	}
	d.data = d.data[size:]
	return n
}

// length reads a count of values that each take at least one byte, so a
// corrupt count can't ask for more memory than the payload's size.
func (d *decoder) length(n uint64) int {
	if n > uint64(len(d.data)) {
		panic(errCorrupt)
	}
	return int(n)
}

// ref reads what encoder.ref wrote: a value seen before is set again, and
// false says v is nil or was set. True says a new value follows.
func (d *decoder) ref(v reflect.Value) bool {
	switch n := d.uvarint(); n {
	case 0:
		return false
	case 1:
		return true
	default:
		v.Set(d.refs[n-2])
		return false
	}
}

func (d *decoder) value(v reflect.Value) {
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(d.uvarint() != 0)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, size := binary.Varint(d.data)
		if size <= 0 {
			panic(errCorrupt)
		}
		d.data = d.data[size:]
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		v.SetUint(d.uvarint())
	case reflect.String:
		v.SetString(d.strings[d.uvarint()])
	case reflect.Struct:
		for i := range v.NumField() {
			d.value(settable(v.Field(i)))
		}
	case reflect.Array:
		for i := range v.Len() {
			d.value(v.Index(i))
		}
	case reflect.Slice:
		n := d.uvarint()
		if n == 0 {
			return
		}
		count := d.length(n - 1)
		s := reflect.MakeSlice(v.Type(), count, count)
		for i := range count {
			d.value(s.Index(i))
		}
		v.Set(s)
	case reflect.Pointer:
		if v.Type() == sharedType {
			if n := d.uvarint(); n > 0 {
				v.Set(reflect.ValueOf(d.types[n-1]))
			}
			return
		}
		if !d.ref(v) {
			return
		}
		p := reflect.New(v.Type().Elem())
		d.refs = append(d.refs, p)
		d.value(p.Elem())
		v.Set(p)
	case reflect.Map:
		if !d.ref(v) {
			return
		}
		m := reflect.MakeMap(v.Type())
		d.refs = append(d.refs, m)
		count := d.length(d.uvarint())
		for range count {
			key, val := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			d.value(key)
			d.value(val)
			m.SetMapIndex(key, val)
		}
		v.Set(m)
	default:
		panic(errCorrupt)
	}
}
