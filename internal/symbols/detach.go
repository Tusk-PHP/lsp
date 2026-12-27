package symbols

import (
	"reflect"
	"strings"
	"sync"
	"unsafe"
)

// detach copies every string the declarations of one file, its class aliases
// included, hold into one new
// block, each distinct string once, so they keep neither the file's source
// nor the strings built while making them. The index keeps only the
// declarations of a vendor file, so this is all of it that stays in memory.
//
// They must not be shared with another goroutine or file yet: detach
// rewrites them in place.
func detach(decls []*Symbol, aliases []ClassAlias) {
	d := detachers.Get().(*detacher)
	defer d.release()
	for _, sym := range decls {
		d.collect(reflect.ValueOf(sym))
	}
	d.collect(reflect.ValueOf(aliases))
	var block strings.Builder
	block.Grow(d.size)
	for _, s := range d.fields {
		if d.offsets[*s] == block.Len() {
			block.WriteString(*s)
		}
	}
	copied := block.String()
	for _, s := range d.fields {
		off := d.offsets[*s]
		*s = copied[off : off+len(*s)]
	}
	for _, m := range d.maps {
		m.refill()
	}
}

// detachers reuses the scratch maps and slices of detach across files.
var detachers = sync.Pool{New: func() any {
	return &detacher{seen: map[uintptr]bool{}, offsets: map[string]int{}}
}}

type detacher struct {
	seen    map[uintptr]bool
	fields  []*string
	offsets map[string]int
	size    int
	maps    []mapCopy
}

func (d *detacher) release() {
	clear(d.seen)
	clear(d.offsets)
	clear(d.fields)
	clear(d.maps)
	d.fields, d.maps, d.size = d.fields[:0], d.maps[:0], 0
	detachers.Put(d)
}

// mapCopy holds a map's entries as settable values while their strings are
// replaced, to be put back in the map afterwards: map entries can't be set
// in place.
type mapCopy struct {
	m          reflect.Value
	keys, vals []reflect.Value
}

func (c mapCopy) refill() {
	c.m.Clear()
	for i, k := range c.keys {
		c.m.SetMapIndex(k, c.vals[i])
	}
}

func (d *detacher) collect(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		s := (*string)(v.Addr().UnsafePointer())
		if *s == "" {
			// An empty string sliced from a longer one still points into it.
			*s = ""
			return
		}
		d.fields = append(d.fields, s)
		if _, ok := d.offsets[*s]; !ok {
			d.offsets[*s] = d.size
			d.size += len(*s)
		}
	case reflect.Struct:
		for _, i := range fieldsWithStrings(v.Type()) {
			d.collect(settable(v.Field(i)))
		}
	case reflect.Slice, reflect.Array:
		if !typeHoldsStrings(v.Type().Elem()) {
			return
		}
		for i := range v.Len() {
			d.collect(v.Index(i))
		}
	case reflect.Pointer:
		if v.IsNil() || d.seen[v.Pointer()] {
			return
		}
		d.seen[v.Pointer()] = true
		d.collect(v.Elem())
	case reflect.Map:
		if v.IsNil() || d.seen[v.Pointer()] {
			return
		}
		d.seen[v.Pointer()] = true
		c := mapCopy{m: v}
		for it := v.MapRange(); it.Next(); {
			k, val := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			k.Set(it.Key())
			val.Set(it.Value())
			d.collect(k)
			d.collect(val)
			c.keys, c.vals = append(c.keys, k), append(c.vals, val)
		}
		d.maps = append(d.maps, c)
	}
}

// settable returns field so that it can be set even when it is unexported,
// as a Symbol's traitRules is. field must be addressable.
func settable(field reflect.Value) reflect.Value {
	if field.CanSet() {
		return field
	}
	return reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem()
}

var (
	stringFields sync.Map
	stringTypes  sync.Map
)

func typeHoldsStrings(t reflect.Type) bool {
	if cached, ok := stringTypes.Load(t); ok {
		return cached.(bool)
	}
	holds := holdsStrings(t, map[reflect.Type]bool{})
	stringTypes.Store(t, holds)
	return holds
}

func holdsStrings(t reflect.Type, visiting map[reflect.Type]bool) bool {
	// A shared type keeps a copy of its own text.
	if visiting[t] || t == sharedType {
		return false
	}
	visiting[t] = true
	switch t.Kind() {
	case reflect.String:
		return true
	case reflect.Struct:
		for i := range t.NumField() {
			if holdsStrings(t.Field(i).Type, visiting) {
				return true
			}
		}
	case reflect.Slice, reflect.Array, reflect.Pointer:
		return holdsStrings(t.Elem(), visiting)
	case reflect.Map:
		return holdsStrings(t.Key(), visiting) || holdsStrings(t.Elem(), visiting)
	}
	return false
}

func fieldsWithStrings(t reflect.Type) []int {
	if cached, ok := stringFields.Load(t); ok {
		return cached.([]int)
	}
	var fields []int
	for i := range t.NumField() {
		if typeHoldsStrings(t.Field(i).Type) {
			fields = append(fields, i)
		}
	}
	stringFields.Store(t, fields)
	return fields
}
