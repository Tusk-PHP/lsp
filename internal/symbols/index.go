package symbols

import (
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/lsp/internal/types"
	phpparser "github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

type SymbolKind uint8

const (
	KindClass SymbolKind = iota
	KindInterface
	KindTrait
	KindEnum
	KindFunction
	KindMethod
	KindProperty
	KindConstant
	KindEnumCase
)

type SymbolSource uint8

const (
	SourceProject SymbolSource = iota
	SourceBuiltin
	SourceVendor
	// SourceGenerated marks classes a framework writes at build time, which the
	// index builds on demand from the class they're generated for.
	SourceGenerated
)

// Symbol is a declaration in the index: a class-like, function, constant or
// member. Most symbols are members, so the fields only some symbols have
// (class-like relations, constant values, generics, hooks, attributes) sit
// behind one pointer and are read and set through methods, and the flags are
// bits of Flags. The index shares its symbols with everyone who asks for them:
// what they hold, slices and maps included, is read-only.
type Symbol struct {
	Name       string
	FQN        string
	URI        string
	Type       *types.Shared
	DocComment string
	ParentFQN  string
	ReturnType *types.Shared
	Range      textpos.Range
	Params     []ParamInfo
	Children   []*Symbol
	more       *symbolMore
	Kind       SymbolKind
	Source     SymbolSource
	Visibility Visibility
	// SetVisibility is PHP 8.4's asymmetric visibility, as the private in
	// public private(set).
	SetVisibility Visibility
	Flags         SymbolFlags
}

// IsDeprecated reports whether the symbol has #[\Deprecated] or @deprecated.
// Completion asks it of every member, so only PHPDoc naming the tag is parsed.
func (s *Symbol) IsDeprecated() bool {
	return s.Attribute("Deprecated") != nil || (strings.Contains(s.DocComment, "@deprecated") && parser.ParseDocBlock(s.DocComment).Deprecated)
}

// Attribute is a PHP 8 attribute on a symbol.
type Attribute struct {
	Name string // as written
	FQN  string // what the name resolves to
	Args parser.AttributeArgs
}

// Attribute returns the attribute with this fully qualified name, if it has one.
func (s *Symbol) Attribute(fqn string) *Attribute {
	for i := range s.Attributes() {
		if token.EqualFold(s.Attributes()[i].FQN, fqn) {
			return &s.Attributes()[i]
		}
	}
	return nil
}

// TemplateParam represents a generic type parameter on a class, method or
// function: @template T of Model = User.
type TemplateParam struct {
	Name    string
	Bound   string
	Default string
}

// Supertype is a parent class, interface or trait together with the type
// arguments a class gives it in @extends, @implements or @use:
// `@extends Collection<int, User>` is {FQN: Collection, Args: [int, User]}.
// Args are PHPDoc types as written, with the declaring file's imports
// qualified; they may name the class's own templates.
type Supertype struct {
	FQN  string
	Args []string
}

// TypeAlias represents a structured PHPDoc alias declared on a symbol owner.
// Imported aliases keep Import populated and Type empty until resolved lazily.
type TypeAlias struct {
	Name   string
	Type   string
	Import *ImportedTypeAlias
}

// ImportedTypeAlias describes @phpstan-import-type/@psalm-import-type metadata.
type ImportedTypeAlias struct {
	FromFQN    string
	ImportedAs string
}

type ParamInfo struct {
	Name         string
	Type         *types.Shared
	DefaultValue string
	DefaultType  string
	IsVariadic   bool
	IsReference  bool
}

// Index is the symbols of a project, or the view of them one file has (In).
type Index struct {
	*store
	// own and file are set in a file's view: its declarations, members
	// included, of the classes another file's was chosen for.
	own  map[string]*Symbol
	file string
	// members caches member tables by class (see ClassMembersNamed).
	members *memberTables
}

type store struct {
	grammars          phpparser.GrammarRange
	grammarEpoch      uint64
	attributedSymbols atomic.Bool
	// generation counts changes to the index, so caches built from it can
	// tell when they're out of date.
	generation atomic.Uint64
	// narrowingNames counts, by lowercase name, the methods and functions
	// whose PHPDoc narrows a type (@phpstan-assert, @param-out, self-out).
	narrowingNames map[string]int
	mu             sync.RWMutex
	symbols        map[string]*Symbol
	builtinProfile *BuiltinProfile
	paths          classPaths
	// shadowed holds, by name, the declarations that weren't chosen, the
	// best of them last (see classPaths.compare).
	shadowed             map[string][]*Symbol
	nameIndex            map[string][]string
	foldIndex            map[string][]string // lowercase FQN → FQNs of class-likes and functions, whose names PHP matches case-insensitively
	fileSymbols          map[string][]*Symbol
	namespaceIndex       map[string][]string
	optionalNamespaces   []string                   // lowercase prefixes of optional packages that aren't installed; see SetOptionalNamespaces
	callForwards         map[string][]string        // class FQN → types it forwards unknown calls to; see SetCallForwards
	scopeConventions     map[string]ScopeConvention // builder class FQN → how it finds its model's scopes; see SetScopeConventions
	templateMappings     map[string]TemplateMapping
	collectionFactories  map[string]string // collection class FQN → its item class's factory method; see SetCollectionFactories
	inheritanceMap       map[string]string
	childrenMap          map[string][]string // lowercase parent FQN → direct subclass FQNs, the reverse of inheritanceMap
	implementsMap        map[string][]string // class → interfaces it implements
	reverseImplementsMap map[string][]string // interface → classes that implement it
	subInterfaceMap      map[string][]string // interface → interfaces that extend it
	traitMap             map[string][]string
	traitUsersMap        map[string][]string // lowercase trait FQN → class-likes that use it, the reverse of traitMap
	sortedNames          sortedKeys          // nameIndex's keys, for prefix search by name
	sortedFQNs           sortedKeys          // FQNs of named class-likes, functions and constants, for prefix search by FQN
	fileSource           map[string]indexedText
	diskSources          map[string]diskSource
	parses               indexedParses
	ready                atomic.Bool // true once project + vendor indexing has completed at least once
	generator            atomic.Pointer[classGeneratorHolder]
	loader               atomic.Pointer[classLoaderHolder]
	vendorDir            atomic.Pointer[VendorDir]
	generatedURIs        map[string]bool     // URIs of generated classes, which are not files on disk
	generatedFrom        map[string][]string // lowercase source FQN → URIs of the classes generated from it
	// templateFiles holds the URIs of templates (Blade views) in the
	// workspace. They declare no symbols, but references and rename read the
	// PHP in them.
	templateFiles map[string]struct{}
	files         fileTree
	classAliases  classAliases
}

// Generation changes whenever symbols are added to or removed from the index.
// A cache of answers derived from the index keeps the generation it was built
// at and starts over when it differs.
func (idx *Index) Generation() uint64 {
	return idx.generation.Load()
}

// AnswersChanged makes caches of answers derived from the index start over,
// after something else they depend on changed, such as what a framework reads
// from the project's files.
func (idx *Index) AnswersChanged() {
	idx.generation.Add(1)
}

// narrowsTypes reports whether a method or function's PHPDoc narrows the
// type of something passed to it or called on it.
func narrowsTypes(sym *Symbol) bool {
	if sym.Kind != KindMethod && sym.Kind != KindFunction || sym.DocComment == "" {
		return false
	}
	d := sym.DocComment
	return strings.Contains(d, "-assert") || strings.Contains(d, "param-out") ||
		strings.Contains(d, "self-out") || strings.Contains(d, "this-out")
}

// MayNarrow reports whether some method or function called name has PHPDoc
// that narrows types: @phpstan-assert and friends, @param-out, self-out.
// Code that narrows variables only needs to look at calls to those.
func (idx *Index) MayNarrow(name string) bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.narrowingNames[token.FoldName(name)] > 0
}

func NewIndex() *Index {
	return NewIndexFor(phpparser.AnyGrammar())
}

func NewIndexFor(grammars phpparser.GrammarRange) *Index {
	return &Index{members: &memberTables{}, store: &store{
		grammars:             grammars,
		symbols:              make(map[string]*Symbol),
		nameIndex:            make(map[string][]string),
		foldIndex:            make(map[string][]string),
		fileSymbols:          make(map[string][]*Symbol),
		namespaceIndex:       make(map[string][]string),
		inheritanceMap:       make(map[string]string),
		childrenMap:          make(map[string][]string),
		implementsMap:        make(map[string][]string),
		reverseImplementsMap: make(map[string][]string),
		subInterfaceMap:      make(map[string][]string),
		traitMap:             make(map[string][]string),
		traitUsersMap:        make(map[string][]string),
		fileSource:           make(map[string]indexedText),
		diskSources:          make(map[string]diskSource),
		generatedURIs:        make(map[string]bool),
		generatedFrom:        make(map[string][]string),
		files:                fileTree{windows: hostWindows},
	}}
}

var builtinGrammars = phpparser.OnlyGrammar(token.Latest)

func (idx *Index) Grammars() phpparser.GrammarRange {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.grammars
}

func (idx *Index) GrammarOf(uri string) phpparser.GrammarRange {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if indexed, ok := idx.fileSource[uri]; ok {
		return idx.grammarsForLocked(indexed.from).After(indexed.grammar)
	}
	if disk, ok := idx.diskSources[uri]; ok {
		return idx.grammarsForLocked(SourceVendor).After(disk.grammar)
	}
	return idx.grammars
}

func (idx *Index) grammarsForLocked(src SymbolSource) phpparser.GrammarRange {
	if src == SourceBuiltin {
		return builtinGrammars
	}
	return idx.grammars
}

func (idx *Index) IndexFile(uri string, source string) {
	idx.IndexFileWithSource(uri, source, SourceProject)
}

// IndexIDEHelperFile indexes an IDE helper file (e.g. _ide_helper_models.php) by
// merging virtual members from @property/@method docblocks into existing class symbols.
// Classes that don't already exist in the index are indexed normally.
func (idx *Index) IndexIDEHelperFile(uri string, source string) {
	file := parser.ParseFileIn(source, idx.GrammarOf(uri))
	if file == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.indexIDEHelperParsedLocked(uri, source, file)
}

func (idx *Index) indexIDEHelperParsedLocked(uri, source string, file *parser.FileNode) {
	// Remove any previously indexed symbols from this URI (for re-indexing)
	idx.removeFileSymbols(uri)
	idx.fileSource[uri] = indexedText{text: source, ideHelper: true, grammar: file.Grammar, clean: file.Clean}
	if _, ok := idx.fileSymbols[uri]; !ok {
		idx.fileSymbols[uri] = nil
		idx.files.add(uri)
	}

	for _, c := range file.Classes {
		fqn := c.FullName
		resolve, uses := namespaceResolver(c.Namespace), c.Namespace.Uses
		existing := idx.symbols[fqn]
		if existing != nil {
			// Class already exists — only inject virtual members from this file's docblock
			if c.DocComment != "" {
				doc := parser.ParseDocBlock(c.DocComment)
				templates := templateNames(existing.Templates())
				var added []*Symbol
				seen := map[string]bool{}
				for _, prop := range doc.Properties {
					if prop.Name == "" {
						continue
					}
					propName := "$" + prop.Name
					if idx.symbols[fqn+"::"+propName] != nil || seen[propName] {
						continue
					}
					seen[propName] = true
					ps := &Symbol{
						Name:       propName,
						FQN:        fqn + "::" + propName,
						Kind:       KindProperty,
						URI:        uri,
						Visibility: VisibilityPublic,
						Type:       types.Share(resolveDocTypeString(prop.Type, resolve, templates)),
						ParentFQN:  fqn,
						Flags:      FlagVirtual,
						DocComment: prop.Description,
						Range:      docMemberRange(c.DocMembers, propName),
					}
					added = append(added, ps)
				}
				for _, method := range doc.Methods {
					if idx.symbols[fqn+"::"+method.Name] != nil || seen[method.Name] {
						continue
					}
					seen[method.Name] = true
					added = append(added, docMethodSymbol(fqn, uri, method, c.DocMembers, resolve, templates))
				}
				idx.republishLocked(existing, func(class *Symbol) {
					class.SetTypeAliases(maps.Clone(class.TypeAliases()))
					indexTypeAliases(class, doc, resolve)
					class.Children = append(slices.Clip(class.Children), added...)
				})
				for _, member := range added {
					idx.addSymbolWithSource(uri, member, SourceProject)
				}
			}
		} else {
			// Class doesn't exist yet — index it normally
			sym := &Symbol{Name: c.Name, FQN: fqn, Kind: KindClass, URI: uri, DocComment: qualifyDocTypes(c.DocComment, uses),
				Flags: FlagIf(FlagAbstract, c.IsAbstract) | FlagIf(FlagFinal, c.IsFinal) | FlagIf(FlagReadonly, c.IsReadonly) | FlagIf(FlagConditional, c.Conditional),
				more:  moreOf(symbolMore{Implements: resolveNames(c.Implements, resolve), Traits: resolveNames(c.Traits, resolve), traitRules: newTraitRules(fqn, c.TraitRules, resolve)}),
				Range: symRange(c.StartLine, c.StartCol, len(c.Name))}
			if c.Extends != "" {
				sym.SetExtends(resolve(c.Extends))
			}
			addProperties(uri, sym, c.Properties, resolve, uses)
			addMethods(uri, sym, c.Methods, resolve, uses)
			addVirtualMembers(uri, sym, c.DocMembers, resolve)
			idx.addDeclarationLocked(uri, sym, SourceProject)
		}
	}
}

type indexedText struct {
	text      string
	from      SymbolSource
	ideHelper bool
	grammar   token.Version
	clean     bool
}

type diskSource struct {
	size    int
	digest  uint64
	words   wordFilter
	grammar token.Version
	clean   bool
}

// textDigest is a vendor file's FNV-1a hash. It is the same in every run, as
// the vendor cache stores it.
func textDigest(source string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(source); i++ {
		h ^= uint64(source[i])
		h *= 1099511628211
	}
	return h
}

func (d diskSource) sameText(other diskSource) bool {
	return d.size == other.size && d.digest == other.digest
}

func (idx *Index) IndexFileWithSource(uri string, source string, src SymbolSource) {
	idx.CommitFile(idx.PrepareFile(uri, source, src))
}

// PreparedFile is a file parsed and turned into declarations, ready for
// CommitFile to put in the index.
type PreparedFile struct {
	uri     string
	indexed indexedText
	disk    diskSource
	decls   []*Symbol
	aliases []ClassAlias
	// parse is kept for the files whose parse the index keeps (not
	// vendor files).
	parse indexedParse
}

// File is what the file was parsed into, its syntax tree included, or nil for
// a nil p or a vendor file, whose parse isn't kept.
func (p *PreparedFile) File() *parser.FileNode {
	if p == nil {
		return nil
	}
	return p.parse.file
}

// PrepareFile parses source and builds the declarations it holds without
// changing the index, so several goroutines may prepare files at once. It
// returns nil when uri is indexed with this text already or source can't be
// read as PHP; CommitFile does nothing with nil.
func (idx *Index) PrepareFile(uri string, source string, src SymbolSource) *PreparedFile {
	indexed, disk := idx.entryFor(source, src)
	grammars, already := idx.indexedAlready(uri, indexed, disk)
	if already {
		return nil
	}
	tree := parser.ParseTreeIn(source, grammars)
	file := parser.FileNodeOf(source, tree)
	if file == nil {
		return nil
	}
	decls, aliases := declarationsOf(uri, source, file, &indexed, &disk)
	p := &PreparedFile{uri: uri, indexed: indexed, disk: disk, decls: decls, aliases: aliases}
	if src != SourceVendor {
		p.parse = indexedParse{uri: uri, text: source, tree: tree, file: file}
	}
	return p
}

// CommitFile replaces the index's entries for a prepared file. Files
// committed in the same order as IndexFileWithSource would index them end
// up the same, duplicate declarations included: a file committed again with
// the text it is indexed with already is left as it is, as
// IndexFileWithSource leaves it, even when both were prepared before either
// was committed.
func (idx *Index) CommitFile(p *PreparedFile) {
	if p == nil {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.commitLocked(p)
}

// CommitFiles commits prepared files in order under one lock, as CommitFile
// would one at a time; nil entries are skipped. Taking the lock once per
// file stalls the indexing workers, whose PrepareFile reads under it.
func (idx *Index) CommitFiles(prepared []*PreparedFile) {
	if len(prepared) == 0 {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	for _, p := range prepared {
		if p != nil {
			idx.commitLocked(p)
		}
	}
}

func (idx *Index) commitLocked(p *PreparedFile) {
	if _, already := idx.indexedAlreadyLocked(p.uri, p.indexed, p.disk); already {
		return
	}
	idx.replaceFileLocked(p.uri, p.indexed, p.disk, p.decls, p.aliases)
	if p.indexed.from != SourceVendor {
		idx.parses.put(p.parse)
	}
}

func (idx *Index) entryFor(source string, src SymbolSource) (indexedText, diskSource) {
	indexed := indexedText{text: source, from: src}
	var disk diskSource
	if src == SourceVendor {
		disk = diskSource{size: len(source), digest: textDigest(source)}
	}
	return indexed, disk
}

func declarationsOf(uri, source string, file *parser.FileNode, indexed *indexedText, disk *diskSource) ([]*Symbol, []ClassAlias) {
	indexed.grammar, disk.grammar = file.Grammar, file.Grammar
	indexed.clean, disk.clean = file.Clean, file.Clean
	decls, aliases := fileDeclarations(uri, file), fileClassAliases(uri, file)
	if indexed.from == SourceVendor {
		detach(decls, aliases)
		disk.words = newWordFilter(source)
	}
	return decls, aliases
}

func (idx *Index) replaceFileLocked(uri string, indexed indexedText, disk diskSource, decls []*Symbol, aliases []ClassAlias) {
	foreign := idx.foreignMembersLocked(uri)
	idx.removeFileSymbols(uri)
	if indexed.from == SourceVendor {
		idx.diskSources[uri] = disk
	} else {
		idx.fileSource[uri] = indexed
	}
	idx.addDeclarationsLocked(uri, decls, indexed.from)
	idx.classAliases.add(uri, aliases)
	idx.reattachForeignMembersLocked(foreign)
}

// indexedAlready reports whether uri is indexed with this text already, and
// otherwise the grammars to parse it with: the project's range, after the
// grammar the file was read with before.
func (idx *Index) indexedAlready(uri string, indexed indexedText, disk diskSource) (phpparser.GrammarRange, bool) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.indexedAlreadyLocked(uri, indexed, disk)
}

func (idx *Index) indexedAlreadyLocked(uri string, indexed indexedText, disk diskSource) (phpparser.GrammarRange, bool) {
	grammars := idx.grammarsForLocked(indexed.from)
	if indexed.from == SourceVendor {
		previous, ok := idx.diskSources[uri]
		if !ok {
			return grammars, false
		}
		return grammars.After(previous.grammar), previous.sameText(disk)
	}
	previous, ok := idx.fileSource[uri]
	if !ok {
		return grammars, false
	}
	same := previous.text == indexed.text && previous.from == indexed.from && !previous.ideHelper
	return grammars.After(previous.grammar), same
}

// foreignMembersLocked returns, by class, the members other files added to
// the classes uri declares, such as an IDE helper file's @property columns
// on a model. Re-indexing uri replaces those classes, so the members are
// attached again to the new ones afterwards.
func (idx *Index) foreignMembersLocked(uri string) map[string][]*Symbol {
	var out map[string][]*Symbol
	for _, sym := range idx.fileSymbols[uri] {
		if sym.Kind.IsMember() {
			continue
		}
		for _, child := range sym.Children {
			if child.URI != uri && idx.symbols[child.FQN] == child {
				if out == nil {
					out = map[string][]*Symbol{}
				}
				out[sym.FQN] = append(out[sym.FQN], child)
			}
		}
	}
	return out
}

// reattachForeignMembersLocked gives each class back the members other files
// added to it, unless the class now declares a member of that name itself.
func (idx *Index) reattachForeignMembersLocked(foreign map[string][]*Symbol) {
	for fqn, members := range foreign {
		parent := idx.symbols[fqn]
		if parent == nil {
			continue
		}
		for _, m := range members {
			if idx.symbols[m.FQN] != m {
				continue
			}
			declared := false
			for _, c := range parent.Children {
				if c.Kind == m.Kind && c.Name == m.Name {
					declared = true
					break
				}
			}
			if !declared {
				parent.Children = append(parent.Children, m)
			}
		}
	}
}

// addDeclarationsLocked adds the symbols fileDeclarations built for uri. The
// caller holds the write lock and has removed the file's previous symbols.
func (idx *Index) addDeclarationsLocked(uri string, decls []*Symbol, src SymbolSource) {
	if _, ok := idx.fileSymbols[uri]; !ok {
		idx.fileSymbols[uri] = nil
		idx.files.add(uri)
	}
	for _, sym := range decls {
		idx.addDeclarationLocked(uri, sym, src)
	}
}

func (idx *Index) addDeclarationLocked(uri string, sym *Symbol, src SymbolSource) {
	var previous *Symbol
	if src == SourceBuiltin && sym.Kind.IsClassLike() {
		previous = idx.builtinLocked(sym.FQN)
	}
	replaced := idx.symbols[sym.FQN]
	idx.addSymbolWithSource(uri, sym, src)
	if !sym.Kind.IsClassLike() {
		return
	}
	chosen := idx.symbols[sym.FQN] == sym
	kept := sym.Children[:0]
	for _, member := range sym.Children {
		if member.IsVirtual() && (chosen && idx.symbols[member.FQN] != nil || !chosen && declares(kept, member)) {
			continue
		}
		member.Source = src
		if chosen {
			idx.addSymbol(uri, member)
		} else {
			idx.recordLocked(uri, member)
		}
		kept = append(kept, member)
	}
	sym.Children = kept
	mergeEarlierLayer(sym, previous)
	if chosen {
		idx.linkTypeLocked(sym)
		if contested(replaced, sym) {
			idx.adoptMembersLocked(sym, replaced)
		}
	}
}

func (idx *Index) addSymbol(uri string, sym *Symbol) {
	if idx.declaredOverBuiltinLocked(sym) {
		idx.noteLocked(sym)
		idx.shadowBuiltinLocked(sym)
		return
	}
	idx.recordLocked(uri, sym)
	if sym.Source != SourceGenerated && !sym.Kind.IsMember() {
		// A real declaration replaces a class generated under the same name.
		idx.dropGeneratedLocked(sym.FQN)
	}
	if chosen := idx.symbols[sym.FQN]; contested(chosen, sym) {
		idx.contestLocked(chosen, sym)
		return
	}
	idx.storeSymbolLocked(sym, pendingRemovals{})
}

// recordLocked files sym under uri without giving it its name.
func (idx *Index) recordLocked(uri string, sym *Symbol) {
	idx.noteLocked(sym)
	if len(sym.Attributes()) > 0 {
		idx.attributedSymbols.Store(true)
	}
	idx.fileSymbols[uri] = append(idx.fileSymbols[uri], sym)
}

func (idx *Index) noteLocked(sym *Symbol) {
	idx.generation.Add(1)
	if narrowsTypes(sym) {
		if idx.narrowingNames == nil {
			idx.narrowingNames = make(map[string]int)
		}
		idx.narrowingNames[token.FoldName(sym.Name)]++
	}
}

func (idx *Index) storeSymbolLocked(sym *Symbol, pending pendingRemovals) {
	if _, ok := idx.symbols[sym.FQN]; !ok {
		idx.indexNamesLocked(sym, pending)
	}
	idx.symbols[sym.FQN] = sym
}

func (idx *Index) indexNamesLocked(sym *Symbol, pending pendingRemovals) {
	if sym.Kind == KindClass && sym.Name == parser.AnonymousClassName {
		// Found by its FQN only: no one can write its name.
		return
	}
	if !pending.byName.take(sym.Name, sym.FQN) {
		if len(idx.nameIndex[sym.Name]) == 0 {
			idx.sortedNames.add(sym.Name)
		}
		idx.nameIndex[sym.Name] = append(idx.nameIndex[sym.Name], sym.FQN)
	}
	if sym.Kind.IsMember() {
		return
	}
	if ns := namespaceForFQN(sym.FQN); !pending.byNamespace.take(ns, sym.FQN) {
		idx.namespaceIndex[ns] = append(idx.namespaceIndex[ns], sym.FQN)
	}
	if key := token.FoldName(sym.FQN); !pending.byFold.take(key, sym.FQN) {
		idx.sortedFQNs.add(sym.FQN)
		idx.foldIndex[key] = append(idx.foldIndex[key], sym.FQN)
	}
}

// LookupFold finds a class-like or function the way PHP does, ignoring case:
// `new stdclass`, `PclZip` declared as `pclzip`, `floatVal()`. An exact match
// wins. match, when not nil, must accept the symbol (for example to want a
// class and not a function of the same name). A name that only class_alias()
// declares finds the class it stands for.
func (idx *Index) LookupFold(fqn string, match func(*Symbol) bool) *Symbol {
	idx.ensureClass(fqn)
	if sym := idx.lookupFold(fqn, match); sym != nil {
		return sym
	}
	if idx.loadBuiltinConstants(builtinConstantNamed(fqn)) {
		return idx.lookupFold(fqn, match)
	}
	return nil
}

func (idx *Index) lookupFold(fqn string, match func(*Symbol) bool) *Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if sym := idx.matchingLocked(fqn, match); sym != nil {
		return sym
	}
	for _, candidate := range idx.foldIndex[token.FoldName(fqn)] {
		if sym := idx.matchingLocked(candidate, match); sym != nil {
			return sym
		}
	}
	if class := idx.aliasedClassLocked(fqn); class != nil && (match == nil || match(class)) {
		return class
	}
	return nil
}

// matchingLocked is the declaration of fqn that match, when not nil, accepts:
// a function and a class may have the same name.
func (idx *Index) matchingLocked(fqn string, match func(*Symbol) bool) *Symbol {
	sym := idx.symbolLocked(fqn)
	if sym == nil || match == nil || match(sym) {
		return sym
	}
	for _, def := range slices.Backward(idx.shadowed[fqn]) {
		if match(def) {
			return def
		}
	}
	return nil
}

func (idx *Index) addSymbolWithSource(uri string, sym *Symbol, src SymbolSource) {
	sym.Source = src
	idx.addSymbol(uri, sym)
}

func (idx *Index) removeFileSymbols(uri string) {
	idx.generation.Add(1)
	idx.classAliases.remove(uri)
	var pending pendingRemovals
	for _, sym := range idx.fileSymbols[uri] {
		// A member this file added to a class another file declares (an IDE
		// helper's @property) leaves that class's members with it.
		if sym.Kind.IsMember() && sym.ParentFQN != "" {
			if parent := idx.symbols[sym.ParentFQN]; parent != nil && parent.URI != uri {
				idx.removeChildLocked(parent, sym)
			}
		}
		if narrowsTypes(sym) {
			key := token.FoldName(sym.Name)
			if idx.narrowingNames[key] <= 1 {
				delete(idx.narrowingNames, key)
			} else {
				idx.narrowingNames[key]--
			}
		}
		if !sym.Kind.IsMember() {
			// Classes generated from this one are rebuilt on their next lookup.
			idx.dropGeneratedFromLocked(sym.FQN)
		}
		if idx.symbols[sym.FQN] != sym {
			idx.unshadowLocked(sym)
			continue
		}
		if sym.isGlobal() && idx.promoteShadowedLocked(sym, pending) {
			continue
		}
		delete(idx.symbols, sym.FQN)
		pending.byName.add(sym.Name, sym.FQN)
		if !sym.Kind.IsMember() {
			pending.byNamespace.add(namespaceForFQN(sym.FQN), sym.FQN)
			pending.byFold.add(token.FoldName(sym.FQN), sym.FQN)
		}
		idx.unlinkTypeLocked(sym)
	}
	idx.forgetNamesLocked(pending)
	if _, ok := idx.fileSymbols[uri]; ok {
		idx.files.remove(uri)
	}
	delete(idx.fileSymbols, uri)
	delete(idx.fileSource, uri)
	delete(idx.diskSources, uri)
	idx.parses.remove(uri)
	delete(idx.generatedURIs, uri)
}

func (idx *Index) forgetNamesLocked(pending pendingRemovals) {
	pending.byName.applyTo(idx.nameIndex)
	pending.byNamespace.applyTo(idx.namespaceIndex)
	pending.byFold.applyTo(idx.foldIndex)
	for name := range pending.byName {
		if len(idx.nameIndex[name]) == 0 {
			idx.sortedNames.remove(name)
		}
	}
	for _, fqns := range pending.byFold {
		for _, fqn := range fqns {
			idx.sortedFQNs.remove(fqn)
		}
	}
}

func (idx *Index) linkTypeLocked(sym *Symbol) {
	fqn := sym.FQN
	if sym.Extends() != "" {
		idx.setParentLocked(fqn, sym.Extends())
	}
	for _, parent := range sym.Implements() {
		idx.implementsMap[fqn] = appendUnique(idx.implementsMap[fqn], parent)
		if sym.Kind == KindInterface {
			idx.subInterfaceMap[parent] = appendUnique(idx.subInterfaceMap[parent], fqn)
		} else {
			idx.reverseImplementsMap[parent] = appendUnique(idx.reverseImplementsMap[parent], fqn)
		}
	}
	for _, tr := range sym.Traits() {
		idx.traitMap[fqn] = appendUnique(idx.traitMap[fqn], tr)
		key := token.FoldName(tr)
		idx.traitUsersMap[key] = appendUnique(idx.traitUsersMap[key], fqn)
	}
}

func (idx *Index) unlinkTypeLocked(sym *Symbol) {
	fqn := sym.FQN
	for _, parent := range idx.implementsMap[fqn] {
		if sym.Kind == KindInterface {
			idx.subInterfaceMap[parent] = removeFromSlice(idx.subInterfaceMap[parent], fqn)
		} else {
			idx.reverseImplementsMap[parent] = removeFromSlice(idx.reverseImplementsMap[parent], fqn)
		}
	}
	delete(idx.implementsMap, fqn)
	idx.clearParentLocked(fqn)
	for _, tr := range idx.traitMap[fqn] {
		key := token.FoldName(tr)
		if users := removeFromSlice(idx.traitUsersMap[key], fqn); len(users) > 0 {
			idx.traitUsersMap[key] = users
		} else {
			delete(idx.traitUsersMap, key)
		}
	}
	delete(idx.traitMap, fqn)
}

func resolveNames(names []string, resolve func(string) string) []string {
	if len(names) == 0 {
		return nil
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, resolve(name))
	}
	return out
}

// enumInterfaces is what an enum implements: the interfaces it declares,
// and UnitEnum, and BackedEnum for a backed enum, which PHP has every enum
// implement without declaring them.
func enumInterfaces(declared []string, backed bool) []string {
	implicit := []string{"UnitEnum"}
	if backed {
		implicit = append(implicit, "BackedEnum")
	}
	for _, iface := range implicit {
		if !slices.ContainsFunc(declared, func(d string) bool { return token.EqualFold(d, iface) }) {
			declared = append(declared, iface)
		}
	}
	return declared
}

func (idx *Index) clearParentLocked(fqn string) {
	parent, ok := idx.inheritanceMap[fqn]
	if !ok {
		return
	}
	key := token.FoldName(parent)
	if children := removeFromSlice(idx.childrenMap[key], fqn); len(children) > 0 {
		idx.childrenMap[key] = children
	} else {
		delete(idx.childrenMap, key)
	}
	delete(idx.inheritanceMap, fqn)
}

// withoutSymbol returns a copy of syms without sym; readers may hold the
// original slice.
func withoutSymbol(syms []*Symbol, sym *Symbol) []*Symbol {
	for i, s := range syms {
		if s == sym {
			out := make([]*Symbol, 0, len(syms)-1)
			out = append(out, syms[:i]...)
			return append(out, syms[i+1:]...)
		}
	}
	return syms
}

func namespaceForFQN(fqn string) string {
	if i := strings.LastIndex(fqn, "\\"); i >= 0 {
		return fqn[:i]
	}
	return ""
}

func shortName(fqn string) string {
	return fqn[strings.LastIndex(fqn, "\\")+1:]
}

// mergeEarlierLayer keeps what an earlier stub layer declared when a later one
// only adds members to the same class, as version deltas do. A method the later
// layer redeclares without native types takes them from the earlier one, and
// any member its set visibility and deprecation.
func mergeEarlierLayer(sym, previous *Symbol) {
	if previous == nil || previous.URI == sym.URI || previous.Kind != sym.Kind {
		return
	}
	declared := make(map[string]*Symbol, len(sym.Children))
	for _, child := range sym.Children {
		declared[child.Name] = child
	}
	for _, child := range previous.Children {
		if redeclared := declared[child.Name]; redeclared != nil {
			inheritNativeTypes(redeclared, child)
			inheritMemberFlags(redeclared, child)
			continue
		}
		sym.Children = append(sym.Children, child)
	}
	if previous.URI == builtinRegistryURI {
		return
	}
	if sym.DocComment == "" {
		sym.DocComment = previous.DocComment
	}
	if len(sym.Templates()) == 0 {
		sym.SetTemplates(previous.Templates())
	}
	if len(sym.Supertypes()) == 0 {
		sym.SetSupertypes(previous.Supertypes())
	}
	if sym.Extends() == "" {
		sym.SetExtends(previous.Extends())
	}
	for _, impl := range previous.Implements() {
		sym.SetImplements(appendUnique(sym.Implements(), impl))
	}
	for _, tr := range previous.Traits() {
		sym.SetTraits(appendUnique(sym.Traits(), tr))
	}
	if sym.traitRules() == nil {
		sym.setTraitRules(previous.traitRules())
	}
}

// inheritNativeTypes fills in the native return and parameter types method
// leaves out from earlier, the same method in an earlier layer. A parameter
// takes a type only from the parameter of the same name at its position.
func inheritNativeTypes(method, earlier *Symbol) {
	if method.Kind != KindMethod || earlier.Kind != KindMethod {
		return
	}
	if method.ReturnType == nil {
		method.ReturnType = earlier.ReturnType
	}
	for i := range min(len(method.Params), len(earlier.Params)) {
		if p := &method.Params[i]; p.Type == nil && p.Name == earlier.Params[i].Name {
			p.Type = earlier.Params[i].Type
		}
	}
}

func indexAttributes(attrs []parser.AttributeDef, resolve func(string) string) []Attribute {
	if len(attrs) == 0 {
		return nil
	}
	out := make([]Attribute, 0, len(attrs))
	for _, attr := range attrs {
		out = append(out, Attribute{Name: attr.Name, FQN: resolve(attr.Name), Args: attr.Args})
	}
	return out
}

func docMethodSymbol(classFQN, uri string, method parser.DocMethod, written []parser.DocMember, resolve func(string) string, templates map[string]bool) *Symbol {
	sym := &Symbol{
		Name:       method.Name,
		FQN:        classFQN + "::" + method.Name,
		Kind:       KindMethod,
		URI:        uri,
		Visibility: VisibilityPublic,
		ReturnType: types.Share(resolveDocTypeString(method.ReturnType, resolve, templates)),
		ParentFQN:  classFQN,
		Flags:      FlagVirtual | FlagIf(FlagStatic, method.IsStatic),
		DocComment: method.Description,
		Range:      docMemberRange(written, method.Name),
	}
	if len(method.Params) > 0 {
		sym.Params = make([]ParamInfo, len(method.Params))
		for i, p := range method.Params {
			sym.Params[i] = ParamInfo{
				Name:         p.Name,
				Type:         types.Share(resolveDocTypeString(p.Type, resolve, templates)),
				DefaultValue: p.Default,
				IsVariadic:   p.IsVariadic,
				IsReference:  p.IsReference,
			}
		}
	}
	return sym
}

// Lookup finds the symbol named fqn. A class that only class_alias() gives
// that name, or a member of it, is found under its own.
func (idx *Index) Lookup(fqn string) *Symbol {
	if sym := idx.lookupExact(fqn); sym != nil {
		return sym
	}
	if idx.loadBuiltinConstants(builtinConstantNamed(fqn)) || idx.ensureClass(fqn) {
		return idx.lookupExact(fqn)
	}
	return nil
}

func (idx *Index) lookupExact(fqn string) *Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if sym := idx.symbolLocked(fqn); sym != nil {
		return sym
	}
	return idx.lookupAliasedLocked(fqn)
}

// LookupTypeAlias returns the alias declared or imported on the given owner symbol.
func (idx *Index) LookupTypeAlias(ownerFQN, aliasName string) (TypeAlias, bool) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	owner := idx.symbolLocked(idx.classNameLocked(ownerFQN))
	if owner == nil || owner.TypeAliases() == nil {
		return TypeAlias{}, false
	}
	alias, ok := owner.TypeAliases()[aliasName]
	return alias, ok
}

func (idx *Index) LookupByName(name string) []*Symbol {
	idx.loadBuiltinConstants(builtinConstantNamed(name))
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var results []*Symbol
	for _, fqn := range idx.nameIndex[name] {
		if sym := idx.symbolLocked(fqn); sym != nil {
			results = append(results, sym)
		}
	}
	return results
}

// ensureSortedNames brings the sorted name list in step with the index,
// taking the write lock only when names were added or removed since.
func (idx *Index) ensureSortedNames() {
	idx.mu.RLock()
	stale := idx.sortedNames.needsUpdate()
	idx.mu.RUnlock()
	if !stale {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.updateSortedNamesLocked()
}

func (idx *Index) updateSortedNamesLocked() {
	if !idx.sortedNames.needsUpdate() {
		return
	}
	idx.sortedNames.update(func(yield func(string)) {
		for name := range idx.nameIndex {
			yield(name)
		}
	})
}

// ensureSortedFQNs is ensureSortedNames for the sorted FQN list.
func (idx *Index) ensureSortedFQNs() {
	idx.mu.RLock()
	stale := idx.sortedFQNs.needsUpdate()
	idx.mu.RUnlock()
	if !stale {
		return
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.updateSortedFQNsLocked()
}

func (idx *Index) updateSortedFQNsLocked() {
	if !idx.sortedFQNs.needsUpdate() {
		return
	}
	idx.sortedFQNs.update(func(yield func(string)) {
		for fqn, sym := range idx.symbols {
			// Only top-level symbols are needed for FQN-prefix search, and
			// never an anonymous class, which no one can write.
			if sym.Kind.IsMember() || sym.Name == parser.AnonymousClassName {
				continue
			}
			yield(fqn)
		}
	})
}

// FirstDeclaredByName returns the declared symbols (not builtins, and with a
// file) whose kind keep accepts, in case-insensitive name order, stopping at
// the first name that brings the count to limit or beyond. Every symbol of
// that last name is included, so which ones are returned doesn't depend on
// the order they were indexed in.
func (idx *Index) FirstDeclaredByName(limit int, keep func(SymbolKind) bool) []*Symbol {
	if limit <= 0 {
		return nil
	}
	idx.ensureSortedNames()

	idx.mu.RLock()
	defer idx.mu.RUnlock()
	results := make([]*Symbol, 0, limit)
	for _, name := range idx.sortedNames.keys {
		for _, fqn := range idx.nameIndex[name] {
			sym, ok := idx.symbols[fqn]
			if !ok || IsBuiltin(sym) || sym.URI == "" || !keep(sym.Kind) {
				continue
			}
			results = append(results, sym)
		}
		if len(results) >= limit {
			break
		}
	}
	return results
}

func (idx *Index) SearchByPrefix(prefix string) []*Symbol {
	idx.loadBuiltinConstants(builtinConstantsWithPrefix(prefix))
	// Empty prefix: return all symbols without touching the sorted slice.
	if prefix == "" {
		idx.mu.RLock()
		defer idx.mu.RUnlock()
		var results []*Symbol
		for _, fqns := range idx.nameIndex {
			for _, fqn := range fqns {
				if sym, ok := idx.symbols[fqn]; ok {
					results = append(results, sym)
				}
			}
		}
		return results
	}

	idx.ensureSortedNames()

	// Binary search for the first matching prefix under a read lock.
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	lp := token.FoldName(prefix)
	names := idx.sortedNames.keys
	start := sort.Search(len(names), func(i int) bool {
		return compareFold(names[i], lp) >= 0
	})

	var results []*Symbol
	for i := start; i < len(names); i++ {
		name := names[i]
		if !hasFoldPrefix(name, lp) {
			break
		}
		for _, fqn := range idx.nameIndex[name] {
			if sym, ok := idx.symbols[fqn]; ok {
				results = append(results, sym)
			}
		}
	}
	return append(results, idx.aliasSymbolsLocked(func(fqn string) bool { return hasFoldPrefix(shortName(fqn), lp) })...)
}

// SearchByFQNPrefix returns symbols whose FQN starts with the given prefix,
// plus unique namespace segments at the next level for progressive completion.
// For example, prefix "Illuminate\" returns both direct symbols in that namespace
// and child namespace names like "Foundation", "Http", "Support", etc.
// Uses binary search over a sorted FQN slice — O(log N + K) where K is the
// number of matching symbols.
func (idx *Index) SearchByFQNPrefix(prefix string) ([]*Symbol, []string) {
	idx.ensureSortedFQNs()

	idx.mu.RLock()
	defer idx.mu.RUnlock()

	lp := token.FoldName(prefix)
	fqns := idx.sortedFQNs.keys
	// Find the first FQN >= prefix (case-insensitive)
	start := sort.Search(len(fqns), func(i int) bool {
		return compareFold(fqns[i], lp) >= 0
	})

	var syms []*Symbol
	nsSeen := make(map[string]bool)
	var nsSegments []string

	add := func(sym *Symbol) {
		// Compute the suffix after the prefix (using original case for slicing)
		// Account for case-insensitive prefix match: find actual offset
		rest := sym.FQN[len(prefix):]
		if sepIdx := strings.Index(rest, "\\"); sepIdx >= 0 {
			// This symbol is in a deeper namespace — extract the next segment
			seg := rest[:sepIdx]
			if seg != "" && !nsSeen[seg] {
				nsSeen[seg] = true
				nsSegments = append(nsSegments, seg)
			}
		} else {
			// Direct member of this namespace prefix
			syms = append(syms, sym)
		}
	}
	for i := start; i < len(fqns) && hasFoldPrefix(fqns[i], lp); i++ {
		if sym, ok := idx.symbols[fqns[i]]; ok {
			add(sym)
		}
	}
	for _, sym := range idx.aliasSymbolsLocked(func(fqn string) bool { return hasFoldPrefix(fqn, lp) }) {
		add(sym)
	}
	return syms, nsSegments
}

// SymbolsWithFQNPrefix returns every indexed class-like, function and
// constant whose FQN starts with prefix (ASCII case-insensitive), at any
// namespace depth. Unlike SearchByFQNPrefix, it does not stop at the next
// namespace segment.
func (idx *Index) SymbolsWithFQNPrefix(prefix string) []*Symbol {
	idx.ensureSortedFQNs()

	idx.mu.RLock()
	defer idx.mu.RUnlock()

	lp := token.FoldName(prefix)
	fqns := idx.sortedFQNs.keys
	start := sort.Search(len(fqns), func(i int) bool {
		return compareFold(fqns[i], lp) >= 0
	})
	var syms []*Symbol
	for i := start; i < len(fqns) && hasFoldPrefix(fqns[i], lp); i++ {
		if sym, ok := idx.symbols[fqns[i]]; ok {
			syms = append(syms, sym)
		}
	}
	return syms
}

// WarmSearchIndexes eagerly builds the sorted lookup slices used by prefix and
// FQN-prefix search so serving reads can stay on the read lock path only.
func (idx *Index) WarmSearchIndexes() {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	idx.updateSortedNamesLocked()
	idx.updateSortedFQNsLocked()
}

// IsIDEHelper reports whether uri is a file an IDE helper generated, which
// describes classes declared elsewhere (see IndexIDEHelperFile).
func (idx *Index) IsIDEHelper(uri string) bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.fileSource[uri].ideHelper
}

// GetFileSymbols returns the symbols uri declares, as a new slice.
func (idx *Index) GetFileSymbols(uri string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return slices.Clone(idx.fileSymbols[uri])
}

func (idx *Index) GetClassMembers(classFQN string) []*Symbol {
	return idx.MembersOfClasses([]string{classFQN})
}

// MembersOfClasses returns the members of each of classes, in order: those of
// a value that is one of them or all of them. A class they share, such as a
// parent, gives its members once.
func (idx *Index) MembersOfClasses(classes []string) []*Symbol {
	for _, class := range classes {
		idx.ensureClass(class)
	}
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var members []*Symbol
	visited := make(map[string]bool)
	for _, class := range classes {
		members = append(members, idx.getClassMembersRecursive(class, visited)...)
	}
	return members
}

func (idx *Index) TraitMembers(fqn string) []*Symbol {
	idx.ensureClass(fqn)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	fqn = idx.classNameLocked(fqn)
	return idx.appendTraitMembersLocked(nil, idx.traitsLocked(fqn), idx.traitRulesLocked(fqn), map[string]bool{fqn: true})
}

// DeclaredTraitMembers is TraitMembers for one declaration of a class,
// chosen for its name or not.
func (idx *Index) DeclaredTraitMembers(def *Symbol) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.appendTraitMembersLocked(nil, def.Traits(), def.traitRules(), map[string]bool{def.FQN: true})
}

func (idx *Index) appendTraitMembersLocked(members []*Symbol, traits []string, rules *traitRules, visited map[string]bool) []*Symbol {
	start := len(members)
	var aliases []*Symbol
	for _, tr := range traits {
		if rules == nil {
			members = append(members, idx.getClassMembersRecursive(tr, visited)...)
			continue
		}
		for _, member := range idx.getClassMembersRecursive(tr, visited) {
			kept, renamed := rules.adapt(tr, member)
			aliases = append(aliases, renamed...)
			if kept != nil {
				members = append(members, kept)
			}
		}
	}
	members = append(members, aliases...)
	realMembersFirst(members[start:])
	return members[:start+len(withoutAbstractsImplemented(members[start:]))]
}

// realMembersFirst puts the members of a class's traits that one of them
// declares before those only a PHPDoc tag or a framework gives: callers take
// the first of a name, and a tag only describes a member.
func realMembersFirst(members []*Symbol) {
	if slices.ContainsFunc(members, (*Symbol).IsVirtual) {
		slices.SortStableFunc(members, func(a, b *Symbol) int {
			switch {
			case a.IsVirtual() == b.IsVirtual():
				return 0
			case b.IsVirtual():
				return -1
			}
			return 1
		})
	}
}

func withoutAbstractsImplemented(members []*Symbol) []*Symbol {
	if !slices.ContainsFunc(members, isAbstractMethod) {
		return members
	}
	concrete := make(map[string]bool)
	for _, m := range members {
		if m.Kind == KindMethod && !m.IsAbstract() {
			concrete[token.FoldName(m.Name)] = true
		}
	}
	if len(concrete) == 0 {
		return members
	}
	return slices.DeleteFunc(members, func(m *Symbol) bool {
		return isAbstractMethod(m) && concrete[token.FoldName(m.Name)]
	})
}

func isAbstractMethod(m *Symbol) bool {
	return m.Kind == KindMethod && m.IsAbstract()
}

func (idx *Index) getClassMembersRecursive(fqn string, visited map[string]bool) []*Symbol {
	fqn = idx.classNameLocked(fqn)
	if visited[fqn] {
		return nil
	}
	visited[fqn] = true
	var own []*Symbol
	var rules *traitRules
	if sym := idx.symbolLocked(fqn); sym != nil {
		own, rules = sym.Children, sym.traitRules()
		if sym.Kind == KindTrait {
			defer delete(visited, fqn)
		}
	}
	return idx.membersLocked(own, idx.traitsLocked(fqn), rules, idx.parentLocked(fqn), idx.interfacesLocked(fqn), visited)
}

func (idx *Index) Definitions(fqn string) []*Symbol {
	idx.ensureClass(fqn)
	idx.loadBuiltinConstants(builtinConstantNamed(fqn))
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	current := idx.symbolLocked(fqn)
	if current == nil {
		if current = idx.lookupAliasedLocked(fqn); current == nil {
			return nil
		}
		fqn = current.FQN
	}
	shadowed := idx.shadowed[fqn]
	defs := append(make([]*Symbol, 0, 1+len(shadowed)), current)
	if chosen := idx.symbols[fqn]; current != chosen {
		return append(append(defs, chosen), withoutSymbol(shadowed, current)...)
	}
	return append(defs, shadowed...)
}

func (idx *Index) DefinitionMembers(def *Symbol) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	if idx.symbolLocked(def.FQN) == def {
		return idx.getClassMembersRecursive(def.FQN, make(map[string]bool))
	}
	return idx.membersLocked(def.Children, def.Traits(), def.traitRules(), def.Extends(), def.Implements(), map[string]bool{def.FQN: true})
}

func (idx *Index) membersLocked(own []*Symbol, traits []string, rules *traitRules, parent string, interfaces []string, visited map[string]bool) []*Symbol {
	members := append([]*Symbol(nil), own...)
	// PHP's precedence: the class's own members, then its traits', then the
	// parent's. Callers take the first match, so the order matters.
	members = idx.appendTraitMembersLocked(members, traits, rules, visited)
	if parent != "" {
		members = append(members, idx.getClassMembersRecursive(parent, visited)...)
	}
	// Interfaces come last: their constants, and the methods nothing above
	// declares, which an abstract class may leave to its subclasses. A method
	// the class or a parent declares wins over the interface's signature.
	var declared map[string]bool
	for _, iface := range interfaces {
		for _, member := range idx.getClassMembersRecursive(iface, visited) {
			switch member.Kind {
			case KindConstant:
				members = append(members, member)
			case KindMethod:
				if declared == nil {
					declared = methodNames(members)
				}
				key := token.FoldName(member.Name)
				if !declared[key] {
					declared[key] = true
					members = append(members, member)
				}
			}
		}
	}
	return members
}

// methodNames returns the lowercased names of the methods in members.
func methodNames(members []*Symbol) map[string]bool {
	names := make(map[string]bool, len(members))
	for _, m := range members {
		if m.Kind == KindMethod {
			names[token.FoldName(m.Name)] = true
		}
	}
	return names
}

// HasAttributedSymbols reports whether anything indexed so far has attributes.
func (idx *Index) HasAttributedSymbols() bool {
	return idx.attributedSymbols.Load()
}

// OverridesInherited reports whether a class-like inherits a method of this name
// from a parent, interface or trait. known is false when one of those isn't
// indexed, so the answer can't be trusted.
func (idx *Index) OverridesInherited(classFQN, method string) (overrides, known bool) {
	return idx.overridesInherited(classFQN, method, KindMethod)
}

// OverridesInheritedConstant is OverridesInherited for a class constant or
// enum case, which PHP 8.6's #[\Override] may mark: whether an ancestor
// declares a constant of that name. Constant names are case-sensitive.
func (idx *Index) OverridesInheritedConstant(classFQN, name string) (overrides, known bool) {
	return idx.overridesInherited(classFQN, name, KindConstant)
}

func (idx *Index) overridesInherited(classFQN, method string, kind SymbolKind) (overrides, known bool) {
	idx.ensureClass(classFQN)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	classFQN = idx.classNameLocked(classFQN)
	known = true
	visited := map[string]bool{classFQN: true}
	var walk func(fqn string, viaTrait bool)
	walk = func(fqn string, viaTrait bool) {
		if visited[fqn] {
			return
		}
		visited[fqn] = true
		sym := idx.symbolLocked(fqn)
		if sym == nil {
			known = false
			return
		}
		for _, child := range sym.Children {
			// Of a trait's methods, only abstract ones are overridden rather than
			// just being the same method.
			sameName := token.EqualFold(child.Name, method)
			if kind == KindConstant {
				sameName = child.Name == method
			}
			if child.Kind == kind && sameName && child.Visibility != VisibilityPrivate && (!viaTrait || child.IsAbstract()) {
				overrides = true
			}
		}
		// A parent class's traits are part of that class, so their concrete
		// methods are overridden too; only the class's own traits (and the
		// traits they use) merely provide the same method.
		idx.walkAncestors(fqn, func(next string, isTrait bool) { walk(next, viaTrait && isTrait) })
	}
	idx.walkAncestors(classFQN, func(next string, isTrait bool) { walk(next, isTrait) })
	return overrides, known
}

// walkAncestors visits what the class fqn extends, implements and uses. One
// written as an alias is visited by the name of its class.
func (idx *Index) walkAncestors(fqn string, visit func(next string, isTrait bool)) {
	if parent := idx.parentLocked(fqn); parent != "" {
		visit(idx.classNameLocked(parent), false)
	}
	for _, iface := range idx.interfacesLocked(fqn) {
		visit(idx.classNameLocked(iface), false)
	}
	for _, tr := range idx.traitsLocked(fqn) {
		visit(idx.classNameLocked(tr), true)
	}
}

// IsSubtypeOf reports whether child is parent or extends, implements or uses
// it, directly or further up. Only child's ancestors are visited.
func (idx *Index) IsSubtypeOf(child, parent string) bool {
	idx.ensureClass(child)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.isSubtypeOfLocked(child, parent)
}

// AnySubtypeOf reports whether one of classes, which a value may be, is one of
// parents or a subtype of it. Names may start with a backslash. Without an
// index only the names themselves are compared.
func (idx *Index) AnySubtypeOf(classes []string, parents ...string) bool {
	return slices.ContainsFunc(classes, func(class string) bool {
		class = strings.TrimPrefix(class, `\`)
		return class != "" && slices.ContainsFunc(parents, func(parent string) bool {
			return token.EqualFold(class, parent) || idx != nil && idx.IsSubtypeOf(class, parent)
		})
	})
}

func (idx *Index) isSubtypeOfLocked(child, parent string) bool {
	child, parent = idx.classNameLocked(child), idx.classNameLocked(parent)
	if token.EqualFold(child, parent) {
		return true
	}
	visited := map[string]bool{child: true}
	found := false
	var walk func(fqn string)
	walk = func(fqn string) {
		idx.walkAncestors(fqn, func(next string, _ bool) {
			if found || visited[next] {
				return
			}
			visited[next] = true
			if token.EqualFold(next, parent) {
				found = true
				return
			}
			walk(next)
		})
	}
	walk(child)
	return found
}

func (idx *Index) GetInheritanceChain(classFQN string) []string {
	idx.ensureClass(classFQN)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var chain []string
	visited := make(map[string]bool)
	current := idx.classNameLocked(classFQN)
	for {
		if visited[current] {
			break
		}
		visited[current] = true
		parent := idx.parentLocked(current)
		if parent == "" {
			break
		}
		parent = idx.classNameLocked(parent)
		chain = append(chain, parent)
		current = parent
	}
	return chain
}

func (idx *Index) isDescendantOf(fqn, baseFQN string, visited map[string]bool) bool {
	if visited[fqn] {
		return false
	}
	visited[fqn] = true
	parent, ok := idx.inheritanceMap[fqn]
	if !ok || parent == "" {
		return false
	}
	parent = idx.classNameLocked(parent)
	if parent == idx.classNameLocked(baseFQN) {
		return true
	}
	return idx.isDescendantOf(parent, baseFQN, visited)
}

// AddVirtualMember adds a virtual member to an existing class symbol.
// Thread-safe — acquires the write lock.
func (idx *Index) AddVirtualMember(parentFQN string, member *Symbol) {
	idx.AddVirtualMembers(parentFQN, []*Symbol{member})
}

// AddVirtualMembers adds virtual members to the existing class parentFQN,
// leaving out any whose FQN the index already has. Adding a class's members
// in one call publishes the class once rather than once per member.
// Thread-safe — acquires the write lock.
func (idx *Index) AddVirtualMembers(parentFQN string, members []*Symbol) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	parent := idx.symbols[parentFQN]
	if parent == nil {
		return
	}
	if len(idx.shadowed[parentFQN]) > 0 {
		members = idx.addToShadowedLocked(parentFQN, members)
	}
	var added []*Symbol
	for _, member := range members {
		if idx.symbols[member.FQN] != nil {
			continue // already exists
		}
		member.ParentFQN = parentFQN
		idx.addSymbol(member.URI, member)
		added = append(added, member)
	}
	if len(added) == 0 {
		return
	}
	idx.republishLocked(parent, func(class *Symbol) {
		class.Children = append(slices.Clip(class.Children), added...)
	})
}

// addToShadowedLocked gives the members a file with a declaration of its own
// of the class adds to that one, and returns the others.
func (idx *Index) addToShadowedLocked(classFQN string, members []*Symbol) []*Symbol {
	var others []*Symbol
	for _, member := range members {
		defs := idx.shadowed[classFQN]
		i := slices.IndexFunc(defs, func(def *Symbol) bool { return def.URI == member.URI })
		if i < 0 || idx.symbols[classFQN].URI == member.URI {
			others = append(others, member)
			continue
		}
		if !declares(defs[i].Children, member) {
			member.ParentFQN = classFQN
			idx.recordLocked(member.URI, member)
			idx.republishLocked(defs[i], func(class *Symbol) { class.Children = append(slices.Clip(class.Children), member) })
		}
	}
	return others
}

// DeclareClass adds a class the indexed file uri stands for but doesn't
// write, such as the one Livewire's Volt makes of a view's functions. It is
// the file's until it is indexed again with other text; one declared already
// is kept. Its members can't be renamed, as no code declares them as PHP does.
func (idx *Index) DeclareClass(uri string, class *parser.ClassNode) {
	sym := classSymbol(uri, class)
	idx.mu.Lock()
	defer idx.mu.Unlock()
	if idx.symbols[sym.FQN] == nil {
		idx.addDeclarationLocked(uri, sym, SourceGenerated)
	}
}

// RemoveVirtualMember drops the virtual member fqn, one AddVirtualMember
// added, so that an analysis run again can derive it afresh. It does nothing
// when fqn isn't a virtual member.
func (idx *Index) RemoveVirtualMember(fqn string) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	sym := idx.symbols[fqn]
	if sym == nil || !sym.IsVirtual() || !sym.Kind.IsMember() {
		return
	}
	idx.generation.Add(1)
	if narrowsTypes(sym) {
		key := token.FoldName(sym.Name)
		if idx.narrowingNames[key] <= 1 {
			delete(idx.narrowingNames, key)
		} else {
			idx.narrowingNames[key]--
		}
	}
	delete(idx.symbols, fqn)
	var byName keyedRemovals
	byName.add(sym.Name, fqn)
	byName.applyTo(idx.nameIndex)
	if len(idx.nameIndex[sym.Name]) == 0 {
		idx.sortedNames.remove(sym.Name)
	}
	idx.fileSymbols[sym.URI] = withoutSymbol(idx.fileSymbols[sym.URI], sym)
	if parent := idx.symbols[sym.ParentFQN]; parent != nil {
		idx.removeChildLocked(parent, sym)
	}
}

func (idx *Index) RefineProperty(fqn, fallbackType string, readonly bool) bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	existing := idx.symbols[fqn]
	if existing == nil {
		return false
	}
	refined := *existing
	if refined.Type == nil || refined.Type.Text() == "mixed" || strings.HasPrefix(fallbackType, refined.Type.Text()+"<") {
		refined.Type = types.Share(fallbackType)
	}
	refined.Flags.Set(FlagReadonly, refined.IsReadonly() || readonly)
	if refined.Type != existing.Type || refined.IsReadonly() != existing.IsReadonly() {
		idx.replaceSymbolLocked(existing, &refined)
	}
	return true
}

// SetPropertyType replaces the type of the property fqn.
func (idx *Index) SetPropertyType(fqn, typ string) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	existing := idx.symbols[fqn]
	if existing == nil || existing.Kind != KindProperty || existing.Type.Text() == typ {
		return
	}
	refined := *existing
	refined.Type = types.Share(typ)
	idx.replaceSymbolLocked(existing, &refined)
}

// RefineMethodReturnType sets the return type of the method fqn when it
// declares none, or when returnType's class extends the one it declares.
func (idx *Index) RefineMethodReturnType(fqn, returnType string) {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	existing := idx.symbols[fqn]
	if existing == nil || existing.Kind != KindMethod {
		return
	}
	if existing.ReturnType != nil {
		class, _, _ := strings.Cut(returnType, "<")
		if !idx.isDescendantOf(class, strings.TrimPrefix(existing.ReturnType.Text(), "\\"), map[string]bool{}) {
			return
		}
	}
	refined := *existing
	refined.ReturnType = types.Share(returnType)
	idx.replaceSymbolLocked(existing, &refined)
}

func (idx *Index) replaceSymbolLocked(old, replacement *Symbol) {
	idx.generation.Add(1)
	idx.symbols[old.FQN] = replacement
	idx.fileSymbols[old.URI] = withSymbolReplaced(idx.fileSymbols[old.URI], old, replacement)
	if parent := idx.symbols[old.ParentFQN]; parent != nil && slices.Contains(parent.Children, old) {
		idx.republishLocked(parent, func(class *Symbol) {
			class.Children = withSymbolReplaced(class.Children, old, replacement)
		})
	}
}

// removeChildLocked drops child from parent's members.
func (idx *Index) removeChildLocked(parent, child *Symbol) {
	if slices.Contains(parent.Children, child) {
		idx.republishLocked(parent, func(class *Symbol) {
			class.Children = withoutSymbol(class.Children, child)
		})
	}
}

// republishLocked puts a copy of old, changed by edit, everywhere the index
// keeps old, and returns the copy. Callers of Lookup and the other getters
// read a symbol without the lock, so a symbol the index has handed out is
// never changed in place. edit must give the copy new slices and maps rather
// than write to old's.
func (idx *Index) republishLocked(old *Symbol, edit func(*Symbol)) *Symbol {
	idx.generation.Add(1)
	updated := *old
	edit(&updated)
	if idx.symbols[old.FQN] == old {
		idx.symbols[old.FQN] = &updated
	}
	idx.fileSymbols[old.URI] = withSymbolReplaced(idx.fileSymbols[old.URI], old, &updated)
	if defs := idx.shadowed[old.FQN]; len(defs) > 0 {
		idx.shadowed[old.FQN] = withSymbolReplaced(defs, old, &updated)
	}
	return &updated
}

func withSymbolReplaced(syms []*Symbol, old, replacement *Symbol) []*Symbol {
	for i, s := range syms {
		if s == old {
			out := append([]*Symbol(nil), syms...)
			out[i] = replacement
			return out
		}
	}
	return syms
}

// GetImplementedInterfaces returns the interfaces classFQN itself implements
// (or, for an interface, extends), as a new slice.
func (idx *Index) GetImplementedInterfaces(classFQN string) []string {
	idx.ensureClass(classFQN)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return slices.Clone(idx.interfacesLocked(idx.classNameLocked(classFQN)))
}

func (idx *Index) GetNamespaceMembers(ns string) []*Symbol {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var results []*Symbol
	for _, fqn := range idx.namespaceIndex[ns] {
		if sym, ok := idx.symbols[fqn]; ok {
			results = append(results, sym)
		}
	}
	return results
}

func symRange(line, col, nameLen int) textpos.Range {
	start := textpos.Position{Line: line, Character: col}
	end := textpos.Position{Line: line, Character: col + nameLen}
	return textpos.Range{Start: start, End: end}
}

func buildFQN(namespace, name string) string {
	if namespace == "" {
		return name
	}
	return namespace + "\\" + name
}

var phpBuiltinTypes = map[string]bool{
	"string": true, "int": true, "float": true, "bool": true, "array": true,
	"object": true, "callable": true, "iterable": true, "void": true, "never": true,
	"null": true, "false": true, "true": true, "mixed": true, "self": true,
	"static": true, "parent": true, "resource": true,
}

// IsPHPBuiltinType returns true if the name is a PHP primitive/built-in type.
func IsPHPBuiltinType(name string) bool {
	return phpBuiltinTypes[token.FoldName(name)]
}

// IsBuiltin reports whether the symbol comes from the PHP builtin registry
// or embedded stubs. Built-in symbols are opaque to navigation: callers
// should not return a Location for them or scan the workspace for refs.
func IsBuiltin(sym *Symbol) bool {
	return sym != nil && sym.Source == SourceBuiltin
}

func resolveTypeName(name string, currentNs string, uses []parser.UseNode) string {
	if name == "" {
		return ""
	}
	// Strip nullable prefix for resolution, then re-add
	prefix := ""
	if strings.HasPrefix(name, "?") {
		prefix = "?"
		name = name[1:]
	}
	// Union, intersection and DNF types keep their shape: (App\A&App\B)|null.
	if strings.ContainsAny(name, "|&(") {
		var sb strings.Builder
		start := 0
		for i := 0; i <= len(name); i++ {
			if i < len(name) && !strings.ContainsRune("|&()", rune(name[i])) {
				continue
			}
			if i > start {
				sb.WriteString(resolveTypeName(name[start:i], currentNs, uses))
			}
			if i < len(name) {
				sb.WriteByte(name[i])
			}
			start = i + 1
		}
		return prefix + sb.String()
	}
	// Built-in types are never namespace-qualified, except `resource`, which
	// PHP itself doesn't reserve: a class imported under that name, such as
	// Filament's Resource, is that class.
	if folded := token.FoldName(name); phpBuiltinTypes[folded] && (folded != "resource" || !importsClass(uses, name)) {
		return prefix + name
	}
	return prefix + parser.ResolveImportedName(name, currentNs, uses, "class")
}

// importsClass reports whether uses imports a class under the alias name.
func importsClass(uses []parser.UseNode, name string) bool {
	for _, u := range uses {
		if u.Kind == "class" && token.EqualFold(u.Alias, name) {
			return true
		}
	}
	return false
}

func appendUnique(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}

type pendingRemovals struct {
	byName, byNamespace, byFold keyedRemovals
}

type keyedRemovals map[string][]string

func (r *keyedRemovals) add(key, fqn string) {
	if *r == nil {
		*r = make(keyedRemovals)
	}
	(*r)[key] = append((*r)[key], fqn)
}

func (r keyedRemovals) take(key, fqn string) bool {
	fqns := r[key]
	i := slices.Index(fqns, fqn)
	if i < 0 {
		return false
	}
	if fqns = slices.Delete(fqns, i, i+1); len(fqns) > 0 {
		r[key] = fqns
	} else {
		delete(r, key)
	}
	return true
}

func (r keyedRemovals) applyTo(index map[string][]string) {
	for key, fqns := range r {
		if kept := withoutAll(index[key], fqns); len(kept) > 0 {
			index[key] = kept
		} else {
			delete(index, key)
		}
	}
}

func withoutAll(slice, drop []string) []string {
	kept := slice[:0]
	if len(drop) == 1 {
		for _, s := range slice {
			if s != drop[0] {
				kept = append(kept, s)
			}
		}
	} else {
		dropped := make(map[string]struct{}, len(drop))
		for _, s := range drop {
			dropped[s] = struct{}{}
		}
		for _, s := range slice {
			if _, ok := dropped[s]; !ok {
				kept = append(kept, s)
			}
		}
	}
	clear(slice[len(kept):])
	return kept
}

func removeFromSlice(slice []string, item string) []string {
	result := make([]string, 0, len(slice))
	for _, s := range slice {
		if s != item {
			result = append(result, s)
		}
	}
	return result
}

// GetAllFileURIs returns all file URIs that have been indexed.
func (idx *Index) GetAllFileURIs() []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	uris := make([]string, 0, len(idx.fileSymbols))
	for uri := range idx.fileSymbols {
		if idx.generatedURIs[uri] {
			continue // not a file on disk
		}
		uris = append(uris, uri)
	}
	return uris
}

// AddTemplateFile records a template (a Blade view) in the workspace. Only its
// URI is kept.
func (idx *Index) AddTemplateFile(uri string) {
	idx.mu.Lock()
	if idx.templateFiles == nil {
		idx.templateFiles = make(map[string]struct{})
	}
	idx.templateFiles[uri] = struct{}{}
	idx.files.add(uri)
	idx.mu.Unlock()
}

// TemplateFileURIs returns the URIs recorded with AddTemplateFile, as a new
// slice.
func (idx *Index) TemplateFileURIs() []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	uris := make([]string, 0, len(idx.templateFiles))
	for uri := range idx.templateFiles {
		uris = append(uris, uri)
	}
	return uris
}

// GetFileSource returns the source of an indexed file. A vendor file's source
// isn't kept in memory, so it is read from disk on every call, and may differ
// from the text it was indexed from if the file changed since. It returns ""
// for a file that isn't indexed or can't be read.
func (idx *Index) GetFileSource(uri string) string {
	idx.mu.RLock()
	entry, stored := idx.fileSource[uri]
	_, onDisk := idx.diskSources[uri]
	idx.mu.RUnlock()
	if stored || !onDisk {
		return entry.text
	}
	text, err := ReadURIText(uri)
	if err != nil {
		return ""
	}
	return text
}

// RemoveVendorFilesExcept removes the symbols of every vendor file not in
// keep, and returns how many files it removed.
func (idx *Index) RemoveVendorFilesExcept(keep map[string]struct{}) int {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	removed := 0
	for uri := range idx.diskSources {
		if _, ok := keep[uri]; !ok {
			idx.removeFileSymbols(uri)
			removed++
		}
	}
	return removed
}

// MayMention reports whether the file at uri may contain word, ignoring
// case. It is false only when the file certainly doesn't: a vendor file
// whose words, as indexed, don't include it. Every other file may. word must
// be a single name: the filter splits the source at every character that
// can't be part of one, the backslash included, so a qualified name such as
// Foo\Bar is not found even in a file that contains it.
func (idx *Index) MayMention(uri, word string) bool {
	idx.mu.RLock()
	disk, onDisk := idx.diskSources[uri]
	idx.mu.RUnlock()
	return !onDisk || disk.words.mayContain(word)
}

// IsVendorFile reports whether uri was indexed as a Composer dependency's file.
func (idx *Index) IsVendorFile(uri string) bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	_, vendor := idx.diskSources[uri]
	return vendor
}

// SetVendorDir says which folder the project's Composer packages are in.
func (idx *Index) SetVendorDir(dir VendorDir) {
	idx.vendorDir.Store(&dir)
}

// InVendorDir reports whether uri is in the folder the project's Composer
// packages are in. A package installed elsewhere, such as one from a path
// repository, isn't, though IsVendorFile says Composer loads it.
func (idx *Index) InVendorDir(uri string) bool {
	dir := idx.vendorDir.Load()
	return dir != nil && dir.uris.contains(uri)
}

// Ready reports whether at least one full workspace + composer indexing pass
// has completed. Diagnostic rules that depend on cross-file symbol presence
// (unknown-class, unknown-function, unknown-member) should consult this and
// suppress findings during the warm-up window.
func (idx *Index) Ready() bool {
	return idx.ready.Load()
}

// MarkReady flips the index into the ready state. Called once by the LSP
// server after the async workspace + composer indexers finish. Safe to call
// multiple times.
func (idx *Index) MarkReady() {
	idx.ready.Store(true)
	idx.loader.Store(nil)
}

// TraitsOf returns a copy of the trait FQNs used by the class identified by
// fqn. Returns nil when the class uses no traits or is not indexed. The
// returned slice is safe to use after the lock is released.
func (idx *Index) TraitsOf(fqn string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return append([]string(nil), idx.traitsLocked(idx.classNameLocked(fqn))...)
}

// LookupOwnMember finds the member that the class owner itself declares by its
// bare name, as PickBestStandalone picks one.
func (idx *Index) LookupOwnMember(owner, name string) *Symbol {
	if owner == "" {
		return nil
	}
	members := idx.ownMembersNamed(owner, name)
	if members == nil {
		members = idx.LookupByName(name)
	}
	return PickBestStandalone(slices.DeleteFunc(members, func(sym *Symbol) bool { return sym.ParentFQN != owner }), name)
}

func (idx *Index) ownMembersNamed(owner, name string) []*Symbol {
	class := idx.own[owner]
	if class == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(class.Children), func(m *Symbol) bool { return m.Name != name })
}

// LookupStandalone finds a symbol by its bare name in any namespace, or a
// member of enclosingFQN. PHP finds no name that way, so it is only a guess at
// what a word in a comment or a string means. It never gives a constant declared outside a class:
// those are found only by PHP's rules (resolve.ConstantNames).
func (idx *Index) LookupStandalone(word, enclosingFQN string) *Symbol {
	name := word
	if i := strings.LastIndex(word, "\\"); i >= 0 {
		name = word[i+1:]
	}
	var candidates []*Symbol
	for _, sym := range idx.LookupByName(name) {
		if !sym.isGlobalConstant() && (sym.ParentFQN == "" || sym.ParentFQN == enclosingFQN) {
			candidates = append(candidates, sym)
		}
	}
	return PickBestStandalone(candidates, word)
}

// PickBestStandalone selects the most appropriate symbol when multiple symbols
// share the same short name and the word appears in standalone context (not
// after -> or ::). Prefers functions over classes over constants over
// methods/properties. Among equally-ranked kinds, prefers an exact case match.
func PickBestStandalone(syms []*Symbol, word string) *Symbol {
	var best *Symbol
	bestRank := 999
	bestExact := false

	for _, s := range syms {
		// Properties are never standalone in PHP — they require -> or :: access.
		if s.Kind == KindProperty {
			continue
		}
		r := standaloneRank(s)
		exact := s.Name == word
		if r < bestRank || (r == bestRank && exact && !bestExact) {
			best = s
			bestRank = r
			bestExact = exact
		}
	}
	return best
}

func standaloneRank(s *Symbol) int {
	switch s.Kind {
	case KindFunction:
		return 0
	case KindClass, KindInterface, KindEnum, KindTrait:
		return 1
	case KindConstant, KindEnumCase:
		return 2
	default: // KindMethod, KindProperty
		return 3
	}
}

// setParentLocked records that fqn extends parent, in both directions.
func (idx *Index) setParentLocked(fqn, parent string) {
	if old, ok := idx.inheritanceMap[fqn]; ok && old != parent {
		key := token.FoldName(old)
		idx.childrenMap[key] = removeFromSlice(idx.childrenMap[key], fqn)
	}
	idx.inheritanceMap[fqn] = parent
	key := token.FoldName(parent)
	idx.childrenMap[key] = appendUnique(idx.childrenMap[key], fqn)
}

func (idx *Index) DirectSupertypes(fqn string) []string {
	idx.ensureGenerated(fqn)
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	var out []string
	idx.walkAncestors(idx.classNameLocked(fqn), func(next string, _ bool) { out = append(out, next) })
	return out
}
