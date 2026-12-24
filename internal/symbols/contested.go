package symbols

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"github.com/Tusk-PHP/parser/token"
)

// ClassPaths says where a project's classes are loaded from. A name declared
// in several files is the declaration Composer's autoloader would load.
type ClassPaths struct {
	Root string
	// PSR4 holds the directories of each namespace, in the order they are
	// tried.
	PSR4 map[string][]string
	// Dirs and Files are what a class map or PSR-0 covers.
	Dirs, Files []string
}

type classPaths struct {
	root  string
	psr4  map[string][]string
	dirs  []string
	files map[string]bool
}

// SetClassPaths sets where the project's classes are loaded from and chooses
// again between the declarations of each name that has several.
func (idx *Index) SetClassPaths(paths ClassPaths) {
	next := classPaths{psr4: make(map[string][]string, len(paths.PSR4)), files: make(map[string]bool, len(paths.Files))}
	slashed := func(p string) string {
		p, err := slashPath(p, hostWindows)
		if err != nil {
			return ""
		}
		return p
	}
	if paths.Root != "" {
		next.root = slashed(paths.Root)
	}
	for ns, dirs := range paths.PSR4 {
		for _, dir := range dirs {
			next.psr4[token.FoldName(ns)] = append(next.psr4[token.FoldName(ns)], slashed(dir))
		}
	}
	for _, dir := range paths.Dirs {
		next.dirs = append(next.dirs, slashed(dir))
	}
	for _, file := range paths.Files {
		next.files[slashed(file)] = true
	}

	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.paths = next
	for fqn, defs := range idx.shadowed {
		chosen := idx.symbols[fqn]
		all := append(slices.Clone(defs), chosen)
		slices.SortFunc(all, idx.paths.compare)
		best := len(all) - 1
		idx.shadowed[fqn] = all[:best:best]
		if all[best] != chosen {
			idx.unlinkTypeLocked(chosen)
			idx.retireMembersLocked(chosen, nil)
			idx.dropGeneratedFromLocked(fqn)
			idx.chooseLocked(all[best], chosen, pendingRemovals{})
		}
	}
	idx.generation.Add(1)
}

// position is how early the autoloader finds the class sym at the file it is
// declared in, the first place being 0. ok is false when it doesn't.
func (p *classPaths) position(sym *Symbol, path string) (position int, ok bool) {
	if !sym.IsClassLike() {
		return 0, false
	}
	for ns := namespaceForFQN(sym.FQN); ns != ""; ns = namespaceForFQN(ns) {
		dirs := p.psr4[token.FoldName(ns)]
		if len(dirs) == 0 {
			continue
		}
		file := "/" + strings.ReplaceAll(sym.FQN[len(ns)+1:], `\`, "/") + ".php"
		if i := slices.IndexFunc(dirs, func(dir string) bool { return path == dir+file }); i >= 0 {
			return position + i, true
		}
		position += len(dirs)
	}
	return position, p.files[path] || slices.ContainsFunc(p.dirs, func(dir string) bool { return strings.HasPrefix(path, dir+"/") })
}

// inTestFolder reports whether a folder below the project's root that path is
// in is named for tests, stubs or fixtures, as tests/, __fixtures__/ and
// php-stubs/ are.
func (p *classPaths) inTestFolder(path string) bool {
	if rest, ok := strings.CutPrefix(path, p.root+"/"); ok && p.root != "" {
		path = rest
	}
	for word := range strings.FieldsFuncSeq(slashDir(path), func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch token.FoldName(word) {
		case "test", "tests", "stub", "stubs", "fixture", "fixtures":
			return true
		}
	}
	return false
}

func isIDEHelper(path string) bool {
	return strings.HasSuffix(path, "/_ide_helper.php") || strings.HasSuffix(path, "/_ide_helper_models.php")
}

// standing is what tells two declarations of a name apart.
type standing struct {
	kind     int
	position int
	builtin  bool
	loaded   bool
	// standIn is a declaration that only describes a class: one in a folder
	// for tests, stubs or fixtures, or in Laravel IDE Helper's files.
	standIn bool
}

func (p *classPaths) standingOf(sym *Symbol) standing {
	s := standing{builtin: sym.Source == SourceBuiltin}
	switch {
	case sym.IsClassLike():
		s.kind = 2
	case sym.Kind == KindFunction:
		s.kind = 1
	}
	if path, err := uriSlashPath(sym.URI, hostWindows); err == nil {
		s.position, s.loaded = p.position(sym, path)
		s.standIn = p.inTestFolder(path) || isIDEHelper(path)
	}
	if !s.loaded {
		s.position = 0
	}
	return s
}

func (s standing) compare(other standing) int {
	return cmp.Or(
		first(other.builtin, s.builtin),
		cmp.Compare(s.kind, other.kind),
		first(s.loaded, other.loaded),
		cmp.Compare(other.position, s.position),
		first(other.standIn, s.standIn),
	)
}

func first(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// compare orders the declarations of one name, the one it stands for last.
// PHP's builtins come first; a class goes over a function or constant, which
// PHP names apart; then the declaration the autoloader finds first wins, and
// then any over a stand-in. What is left
// says nothing of which one code runs with (see Rivals), and only keeps the
// choice the same in whatever order the files are indexed.
func (p *classPaths) compare(a, b *Symbol) int {
	return cmp.Or(
		p.standingOf(a).compare(p.standingOf(b)),
		first(a.Source == SourceVendor, b.Source == SourceVendor),
		strings.Compare(a.URI, b.URI),
		cmp.Compare(a.Range.Start.Line, b.Range.Start.Line),
		cmp.Compare(a.Range.Start.Character, b.Range.Start.Character),
	)
}

// contested reports whether sym declares the name chosen has a second time. A
// builtin's later layer replaces the earlier one, and a generated class gives
// way to any other.
func contested(chosen, sym *Symbol) bool {
	return chosen != nil && chosen != sym && chosen.isGlobal() && sym.isGlobal() &&
		chosen.Source != SourceGenerated && sym.Source != SourceGenerated &&
		(chosen.Source != SourceBuiltin || sym.Source != SourceBuiltin)
}

// contestLocked keeps chosen or puts sym, which isn't indexed yet, in its
// place. The caller adds sym's members when it is chosen.
func (idx *Index) contestLocked(chosen, sym *Symbol) {
	if idx.paths.compare(chosen, sym) > 0 {
		idx.shadowLocked(sym)
		return
	}
	idx.unlinkTypeLocked(chosen)
	idx.retireMembersLocked(chosen, sym)
	idx.dropGeneratedFromLocked(chosen.FQN)
	idx.shadowLocked(chosen)
	idx.symbols[sym.FQN] = sym
}

func (idx *Index) shadowLocked(sym *Symbol) {
	if idx.shadowed == nil {
		idx.shadowed = make(map[string][]*Symbol)
	}
	defs := idx.shadowed[sym.FQN]
	at, _ := slices.BinarySearchFunc(defs, sym, idx.paths.compare)
	idx.shadowed[sym.FQN] = slices.Insert(defs, at, sym)
}

func (idx *Index) unshadowLocked(sym *Symbol) {
	defs, ok := idx.shadowed[sym.FQN]
	if !ok {
		return
	}
	if defs = withoutSymbol(defs, sym); len(defs) > 0 {
		idx.shadowed[sym.FQN] = defs
	} else {
		delete(idx.shadowed, sym.FQN)
	}
}

func (idx *Index) promoteShadowedLocked(removed *Symbol, pending pendingRemovals) bool {
	defs := idx.shadowed[removed.FQN]
	if len(defs) == 0 {
		return false
	}
	promoted := defs[len(defs)-1]
	idx.unshadowLocked(promoted)
	idx.unlinkTypeLocked(removed)
	idx.chooseLocked(promoted, removed, pending)
	return true
}

// chooseLocked gives sym, a declaration that was shadowed, the name that
// previous had.
func (idx *Index) chooseLocked(sym, previous *Symbol, pending pendingRemovals) {
	idx.symbols[sym.FQN] = sym
	for _, child := range sym.Children {
		idx.storeSymbolLocked(child, pending)
	}
	idx.linkTypeLocked(sym)
	idx.adoptMembersLocked(sym, previous)
}

// retireMembersLocked takes the names of chosen's members from them, but for
// those other files added, and those by, the declaration to replace it,
// declares and takes over.
func (idx *Index) retireMembersLocked(chosen, by *Symbol) {
	var taken map[string]bool
	if by != nil {
		taken = make(map[string]bool, len(by.Children))
		for _, child := range by.Children {
			if !child.IsVirtual() {
				taken[child.FQN] = true
			}
		}
	}
	var pending pendingRemovals
	for _, child := range chosen.Children {
		if idx.symbols[child.FQN] != child || taken[child.FQN] || addedTo(chosen, child) {
			continue
		}
		delete(idx.symbols, child.FQN)
		pending.byName.add(child.Name, child.FQN)
	}
	idx.forgetNamesLocked(pending)
}

// addedTo reports whether another file than class's gave it member, as an IDE
// helper does.
func addedTo(class, member *Symbol) bool {
	return member.URI != class.URI && member.Source != SourceBuiltin
}

// adoptMembersLocked moves the members other files added to previous to sym,
// which has its name now.
func (idx *Index) adoptMembersLocked(sym, previous *Symbol) {
	var added, adopted []*Symbol
	for _, child := range previous.Children {
		if addedTo(previous, child) {
			added = append(added, child)
			if !slices.ContainsFunc(sym.Children, func(c *Symbol) bool { return c.Kind == child.Kind && c.Name == child.Name }) {
				adopted = append(adopted, child)
			}
		}
	}
	if len(added) == 0 {
		return
	}
	idx.republishLocked(previous, func(class *Symbol) {
		class.Children = slices.DeleteFunc(slices.Clone(class.Children), func(c *Symbol) bool { return slices.Contains(added, c) })
	})
	idx.republishLocked(sym, func(class *Symbol) { class.Children = append(slices.Clip(class.Children), adopted...) })
}

func declares(members []*Symbol, member *Symbol) bool {
	return slices.ContainsFunc(members, func(m *Symbol) bool { return m.FQN == member.FQN })
}

// Rivals returns the declarations of the class fqn that code may run with
// just as well as with the one chosen for its name: nothing the index knows
// tells them apart.
func (idx *Index) Rivals(fqn string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	defs := idx.shadowed[fqn]
	if len(defs) == 0 || idx.own[fqn] != nil {
		return nil
	}
	chosen := idx.paths.standingOf(idx.symbols[fqn])
	from := len(defs)
	for from > 0 && idx.paths.standingOf(defs[from-1]) == chosen {
		from--
	}
	if from == len(defs) {
		return nil
	}
	return slices.Clone(defs[from:])
}
