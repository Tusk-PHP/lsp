package symbols

import (
	"encoding/binary"
	"hash/maphash"
	"slices"
)

// FileSurface returns a fingerprint of what other files can read from uri's
// declarations: its classes, interfaces, traits and enums with their parents,
// its functions, constants and class aliases, and every member the index holds for it, with
// signatures, types, visibility, flags, attributes and PHPDoc, including the
// members framework analysis adds (a model's columns, relations and
// accessors). Positions are left out, so an edit inside a function body, or
// one that only moves declarations, keeps the fingerprint. Two fingerprints
// of the same file differ when its surface changed; 0 means the index has no
// declarations from uri.
func (idx *Index) FileSurface(uri string) uint64 {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var w surfaceWriter
	w.h.SetSeed(surfaceSeed)
	var sum uint64
	for _, sym := range idx.fileSymbols[uri] {
		w.h.Reset()
		writeSurface(&w, sym)
		// A sum doesn't depend on the order the symbols were added in.
		sum += w.h.Sum64()
	}
	for _, alias := range idx.classAliases.byFile[uri] {
		w.h.Reset()
		w.str(alias.Name, alias.Target)
		sum += w.h.Sum64()
	}
	return sum
}

// surfaceSeed seeds every FileSurface hash, so that fingerprints of one run
// compare equal. It is never changed.
var surfaceSeed = maphash.MakeSeed()

func writeSurface(w *surfaceWriter, sym *Symbol) {
	w.str(sym.FQN, sym.Name, sym.ParentFQN, sym.Type.Text(), sym.ReturnType.Text(), sym.DocComment)
	w.num(uint64(sym.Kind), uint64(sym.Visibility), uint64(sym.SetVisibility), uint64(sym.Flags), uint64(len(sym.Params)))
	for _, p := range sym.Params {
		w.str(p.Name, p.Type.Text(), p.DefaultValue, p.DefaultType.Text())
		w.flag(p.IsVariadic, p.IsReference)
	}
	if sym.more == nil {
		return
	}
	m := sym.more
	w.str(m.Extends, m.BackedType, m.Value, m.ValueType.Text())
	w.list(m.Implements)
	w.list(m.Traits)
	w.num(uint64(len(m.Templates)))
	for _, t := range m.Templates {
		w.str(t.Name, t.Bound.Text(), t.Default.Text())
	}
	w.num(uint64(len(m.Supertypes)))
	for _, s := range m.Supertypes {
		w.str(s.FQN)
		w.num(uint64(len(s.Args)))
		for _, arg := range s.Args {
			w.str(arg.Text())
		}
	}
	w.num(uint64(len(m.Hooks)))
	for _, hook := range m.Hooks {
		w.str(hook.Kind)
	}
	w.num(uint64(len(m.Attributes)))
	for _, a := range m.Attributes {
		w.str(a.FQN)
		w.num(uint64(len(a.Args)))
		for _, arg := range a.Args {
			w.str(arg.Name, arg.Value)
		}
	}
	names := make([]string, 0, len(m.TypeAliases))
	for name := range m.TypeAliases {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		alias := m.TypeAliases[name]
		w.str(name, alias.Name, alias.Type.Text())
		if alias.Import != nil {
			w.str(alias.Import.FromFQN, alias.Import.ImportedAs)
		}
	}
	if f := m.Forward; f != nil {
		w.str(f.Class, f.Default)
		w.num(uint64(f.Param), uint64(len(f.Steps)))
		w.flag(f.Nullable, f.DefaultClass)
		for _, step := range f.Steps {
			w.str(step.Name)
			w.flag(step.Property)
		}
	}
	if r := m.traitRules; r != nil {
		excluded := make([]string, 0, len(r.excluded))
		for key, ok := range r.excluded {
			if ok {
				excluded = append(excluded, key)
			}
		}
		slices.Sort(excluded)
		w.list(excluded)
		for _, a := range r.aliases {
			w.str(a.trait, a.method, a.alias)
			w.num(uint64(a.visibility))
			w.flag(a.final)
		}
	}
}

// surfaceWriter writes fields to a hash, each one delimited so that moving
// text from one field to the next changes the hash.
type surfaceWriter struct{ h maphash.Hash }

func (w *surfaceWriter) str(values ...string) {
	for _, v := range values {
		w.num(uint64(len(v)))
		w.h.WriteString(v)
	}
}

func (w *surfaceWriter) list(values []string) {
	w.num(uint64(len(values)))
	w.str(values...)
}

func (w *surfaceWriter) num(values ...uint64) {
	var buf [8]byte
	for _, v := range values {
		binary.LittleEndian.PutUint64(buf[:], v)
		w.h.Write(buf[:])
	}
}

func (w *surfaceWriter) flag(values ...bool) {
	for _, v := range values {
		if v {
			w.num(1)
		} else {
			w.num(0)
		}
	}
}
