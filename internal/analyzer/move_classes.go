package analyzer

import (
	"cmp"
	"context"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	sourcectx "github.com/Tusk-PHP/lsp/internal/source"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// classMoves are classes that get new fully qualified names, all at once.
type classMoves struct {
	// names maps each old name, folded, to the new one.
	names map[string]string
	// words are the folded last segments of the old names: a file with none
	// of them doesn't name a moved class.
	words map[string]bool
	// files are the files that declare moved classes, by URI.
	files map[string]fileMove
}

// fileMove is the class a moved file is named after, before and after.
type fileMove struct {
	from, to fileClass
}

func newClassMoves() *classMoves {
	return &classMoves{names: map[string]string{}, words: map[string]bool{}, files: map[string]fileMove{}}
}

// add moves the file at uri, which declares the classes named declared:
// those in from's namespace go to to's, and from itself gets to's name.
func (m *classMoves) add(uri string, from, to fileClass, declared []string) {
	if from == to {
		return
	}
	m.files[uri] = fileMove{from: from, to: to}
	for _, fqn := range declared {
		short, inside := strings.CutPrefix(fqn, from.namespace+`\`)
		if !inside {
			continue
		}
		m.words[token.FoldName(short)] = true
		if short == from.name {
			short = to.name
		}
		m.names[token.FoldName(fqn)] = to.namespace + `\` + short
	}
}

// target is the name the class fqn has after the moves, and whether they
// change it.
func (m *classMoves) target(fqn string) (string, bool) {
	if target, ok := m.names[token.FoldName(fqn)]; ok {
		return target, true
	}
	return fqn, false
}

// mentionedIn reports whether a word of source is a moved class's old name.
func (m *classMoves) mentionedIn(source string) bool {
	var buf [64]byte
	for i := 0; i < len(source); {
		if !parser.IsIdentByte(source[i]) {
			i++
			continue
		}
		start := i
		for i < len(source) && parser.IsIdentByte(source[i]) {
			i++
		}
		if m.words[string(token.FoldKey(&buf, source[start:i]))] {
			return true
		}
	}
	return false
}

// moveClasses returns the edits that give the moved classes their new names
// in the files that declare them and wherever the project's files and
// templates refer to them. Vendor files are never edited. Files are read on
// one worker per CPU, which stop taking files once ctx is done.
func (a *Analyzer) moveClasses(ctx context.Context, moves *classMoves, readDocument func(string) string) map[string][]protocol.TextEdit {
	changes := make(map[string][]protocol.TextEdit)
	if len(moves.files) == 0 {
		return changes
	}
	uris := slices.DeleteFunc(a.index.GetAllFileURIs(), func(uri string) bool {
		return strings.HasPrefix(uri, "builtin://") || a.index.IsVendorFile(uri)
	})
	code := len(uris)
	uris = append(uris, a.index.TemplateFileURIs()...)
	found := make([][]protocol.TextEdit, len(uris))
	next := atomic.Int64{}
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(uris)) {
		wg.Go(func() {
			for i := int(next.Add(1) - 1); i < len(uris) && ctx.Err() == nil; i = int(next.Add(1) - 1) {
				if i < code {
					found[i] = a.moveClassesInFile(moves, uris[i], a.projectSource(uris[i], readDocument), nil)
				} else {
					found[i] = a.moveClassesInTemplate(moves, uris[i], readDocument)
				}
			}
		})
	}
	wg.Wait()
	for i, edits := range found {
		if len(edits) > 0 {
			changes[uris[i]] = edits
		}
	}
	return changes
}

// moveClassesInFile returns the edits for one file. quoteAt is set for the PHP
// of a Blade view (see movedNames).
func (a *Analyzer) moveClassesInFile(moves *classMoves, uri, source string, quoteAt func(uint32) string) []protocol.TextEdit {
	move, moved := moves.files[uri]
	if source == "" || !moved && !moves.mentionedIn(source) {
		return nil
	}
	tree := parser.ParseTreeIn(source, a.index.GrammarOf(uri))
	file := parser.FileNodeOf(source, tree)
	if file == nil {
		return nil
	}
	f := &movedNames{
		index: a.index, moves: moves, own: move, source: source, lines: ast.NewLines(source), tree: tree, file: file,
		blocks: make(map[*parser.NamespaceNode]*movedBlock), quoteAt: quoteAt,
	}
	return f.edit()
}

// moveClassesInTemplate is moveClassesInFile for the PHP of a Blade view,
// keeping the edits that replace text the view itself has.
func (a *Analyzer) moveClassesInTemplate(moves *classMoves, uri string, readDocument func(string) string) []protocol.TextEdit {
	source := ""
	if readDocument != nil {
		source = readDocument(uri)
	}
	if source == "" {
		source = a.readFileFromDisk(uri)
	}
	if !moves.mentionedIn(source) {
		return nil
	}
	doc := blade.Compile(source)
	quoteAt := func(php uint32) string {
		at, _ := doc.TemplateOffset(int(php))
		before := strings.TrimSuffix(source[:at], `\`)
		if quote := before[max(len(before)-1, 0):]; quote == "'" || quote == `"` {
			return quote
		}
		return ""
	}
	var edits []protocol.TextEdit
	for _, e := range a.moveClassesInFile(moves, uri, doc.PHP, quoteAt) {
		from, to := e.Range.Start, e.Range.End
		startLine, startCol, endLine, endCol, ok := doc.TemplateRange(from.Line, from.Character, to.Line, to.Character)
		if from.Line == to.Line {
			ok = ok && endCol-startCol == to.Character-from.Character
		} else {
			ok = ok && endCol == to.Character
		}
		if !ok || endLine-startLine != to.Line-from.Line {
			continue // part of it is generated
		}
		e.Range = protocol.Range{Start: protocol.Position{Line: startLine, Character: startCol}, End: protocol.Position{Line: endLine, Character: endCol}}
		edits = append(edits, e)
	}
	return edits
}

// movedNames writes one file's edits for a set of class moves.
type movedNames struct {
	index  *symbols.Index
	moves  *classMoves
	own    fileMove
	source string
	lines  ast.Lines
	tree   *ast.File
	file   *parser.FileNode
	blocks map[*parser.NamespaceNode]*movedBlock
	// quoteAt is the quote around the import whose name starts at an offset,
	// when a Blade view wrote it as an `@use('…')` directive, and "" for a
	// PHP statement. It is nil for a PHP file.
	quoteAt func(uint32) string
	refs    []classRef
	edits   []protocol.TextEdit
}

// classRef is a class name written in code or in a doc comment.
type classRef struct {
	span    ast.Span
	written string
	block   *movedBlock
	// use is the import the name's first segment uses, if any.
	use *parser.UseNode
	// fqn is the class named, and target its name after the moves.
	fqn, target string
	moved       bool
}

// movedBlock is a namespace block of the file, whose names PHP reads
// through the block's namespace and imports.
type movedBlock struct {
	node *parser.NamespaceNode
	at   protocol.Position
	// namespace is the block's namespace after the moves.
	namespace string
	// names maps each short name the block uses after the moves, folded, to
	// the class it stands for.
	names map[string]string
	// imports maps the folded old name of each moved class imported without
	// an alias to the short name the code uses for it after the moves.
	imports map[string]string
	// realiased maps the folded alias of each import whose short name the
	// file's own class takes to the alias it gets instead.
	realiased map[string]string
	added     []string
}

// claim makes short stand for the class fqn in the block, unless it already
// stands for another.
func (b *movedBlock) claim(short, fqn string) bool {
	key := token.FoldName(short)
	if owner, taken := b.names[key]; taken {
		return token.EqualFold(owner, fqn)
	}
	b.names[key] = fqn
	return true
}

// relative is how the block writes the class fqn without an import, when
// its namespace holds it.
func (b *movedBlock) relative(fqn string) (string, bool) {
	return cutNamespace(fqn, b.namespace)
}

func cutNamespace(fqn, namespace string) (string, bool) {
	if namespace == "" {
		return fqn, true
	}
	if len(fqn) > len(namespace) && fqn[len(namespace)] == '\\' && token.EqualFold(fqn[:len(namespace)], namespace) {
		return fqn[len(namespace)+1:], true
	}
	return "", false
}

func (f *movedNames) edit() []protocol.TextEdit {
	f.collectRefs()
	f.aliasedNames()
	f.claimKeptNames()
	f.declarations(f.tree.Stmts)
	for _, ref := range f.refs {
		if text := f.spelling(ref); text != "" && text != ref.written {
			f.replace(ref.span, text)
		}
	}
	f.addImports()
	slices.SortStableFunc(f.edits, func(a, b protocol.TextEdit) int {
		return cmp.Or(a.Range.Start.Line-b.Range.Start.Line, a.Range.Start.Character-b.Range.Start.Character)
	})
	return f.edits
}

func (f *movedNames) replace(span ast.Span, text string) {
	f.edits = append(f.edits, protocol.TextEdit{Range: protocol.Range{Start: f.position(span.Start), End: f.position(span.End)}, NewText: text})
}

func (f *movedNames) position(offset uint32) protocol.Position {
	line, character := f.lines.Position(offset)
	return protocol.Position{Line: line, Character: character}
}

func (f *movedNames) blockAt(offset uint32) *movedBlock {
	at := f.position(offset)
	node := f.file.NamespaceAt(at.Line, at.Character)
	block, ok := f.blocks[node]
	if !ok {
		block = &movedBlock{node: node, at: at, namespace: node.Name, names: map[string]string{}, imports: map[string]string{}, realiased: map[string]string{}}
		if f.own.from.namespace != "" && node.Name == f.own.from.namespace {
			block.namespace = f.own.to.namespace
		}
		f.blocks[node] = block
	}
	return block
}

func (f *movedNames) collectRefs() {
	parser.ForEachClassName(f.tree, func(n *ast.Name) { f.addRef(n.Span, n.Text(f.source)) })
	for _, doc := range f.tree.Docs {
		symbols.ForEachDocClassName(doc.Doc.Text(f.source), func(start, end int, written string) {
			f.addRef(ast.Span{Start: doc.Doc.Start + uint32(start), End: doc.Doc.Start + uint32(end)}, written)
		})
	}
}

// addRef records the name written at span if it may be spelled differently
// after the moves: it names a moved class, or one the block's old namespace
// gave it.
func (f *movedNames) addRef(span ast.Span, written string) {
	block := f.blockAt(span.Start)
	ref := classRef{span: span, written: written, block: block, fqn: block.node.ResolveClassName(written)}
	ref.target, ref.moved = f.moves.target(ref.fqn)
	if head, _, _ := strings.Cut(written, `\`); head != "" {
		for i, use := range block.node.Uses {
			if use.Kind == "class" && token.EqualFold(use.Alias, head) {
				ref.use = &block.node.Uses[i]
				break
			}
		}
	}
	if !ref.moved {
		switch {
		case ref.use != nil:
			if !f.clashes(block, *ref.use) {
				return
			}
		case strings.HasPrefix(written, `\`):
			return
		default:
			class := f.index.LookupFold(ref.fqn, (*symbols.Symbol).IsClassLike)
			if class == nil {
				return
			}
			if token.EqualFold(class.FQN, ref.fqn) { // not an alias of the class
				ref.target = class.FQN
			}
		}
	}
	f.refs = append(f.refs, ref)
}

// clashes reports whether an import in block has the short name the class
// the file is named after gets there: PHP allows only one of them.
func (f *movedNames) clashes(block *movedBlock, use parser.UseNode) bool {
	from, to := f.own.from, f.own.to
	return from.namespace != "" && block.node.Name == from.namespace && !token.EqualFold(from.name, to.name) &&
		use.Kind == "class" && token.EqualFold(use.Alias, to.name)
}

// claimKeptNames claims the short names the moves don't change: the types
// each block declares, its other imports, and the names its namespace gives.
// An import that clashes with the file's class then gets a free alias.
func (f *movedNames) claimKeptNames() {
	var clashing []parser.UseNode
	for _, node := range f.file.Namespaces {
		for _, use := range node.Uses {
			if use.Kind != "class" {
				continue
			}
			if f.clashes(f.blockOf(use), use) {
				clashing = append(clashing, use)
				continue
			}
			target, moved := f.moves.target(use.FullName)
			if !moved || !token.EqualFold(use.Alias, shortName(use.FullName)) {
				f.blockOf(use).claim(use.Alias, target)
			}
		}
	}
	ast.Walk(f.tree, func(n ast.Node) bool {
		if name := declaredName(n); name != nil {
			block := f.blockAt(name.Start)
			target, _ := f.moves.target(block.node.ResolveClassName(`namespace\` + name.Text(f.source)))
			block.claim(shortName(target), target)
		}
		return true
	})
	for _, ref := range f.refs {
		if ref.use == nil && !strings.Contains(ref.written, `\`) {
			if short, ok := ref.block.relative(ref.target); ok {
				ref.block.claim(short, ref.target)
			}
		}
	}
	for _, use := range clashing {
		block, target := f.blockOf(use), use.FullName
		alias := "Base" + use.Alias
		for !block.claim(alias, target) {
			alias = "Base" + alias
		}
		block.realiased[token.FoldName(use.Alias)] = alias
	}
}

func (f *movedNames) blockOf(use parser.UseNode) *movedBlock {
	return f.blockAt(f.lines[use.StartLine] + uint32(use.StartCol))
}

// declaredName is the name n declares, when it is a class, interface, trait
// or enum with one.
func declaredName(n ast.Node) *ast.Identifier {
	switch n := n.(type) {
	case *ast.ClassDecl:
		return n.Name
	case *ast.InterfaceDecl:
		return n.Name
	case *ast.TraitDecl:
		return n.Name
	case *ast.EnumDecl:
		return n.Name
	}
	return nil
}

// declarations edits the namespace, import and class declarations of stmts.
func (f *movedNames) declarations(stmts []ast.Stmt) {
	for _, stmt := range stmts {
		switch stmt := stmt.(type) {
		case *ast.Namespace:
			if stmt.Name != nil {
				if block := f.blockAt(stmt.Name.Start); block.namespace != block.node.Name {
					f.replace(stmt.Name.Span, block.namespace)
				}
			}
			f.declarations(stmt.Stmts)
		case *ast.Use:
			f.use(stmt)
		default:
			ast.Walk(stmt, func(n ast.Node) bool {
				if name := declaredName(n); name != nil {
					written := name.Text(f.source)
					target, moved := f.moves.target(f.blockAt(name.Start).node.ResolveClassName(`namespace\` + written))
					if short := shortName(target); moved && short != written {
						f.replace(name.Span, short)
					}
				}
				return true
			})
		}
	}
}

// use edits an import statement. A class that leaves a group's prefix
// (`use App\Models\{Post, Tag};`) gets a statement of its own.
func (f *movedNames) use(use *ast.Use) {
	prefix := ""
	if use.Prefix != nil {
		prefix = strings.TrimPrefix(use.Prefix.Text(f.source), `\`)
	}
	type rewrite struct {
		span ast.Span
		text string
	}
	var inPlace []rewrite
	var kept, pulled []string
	for _, item := range use.Items {
		text := item.Text(f.source)
		if item.Name == nil || item.Kind == token.Function || item.Kind == token.Const {
			kept = append(kept, text)
			continue
		}
		fqn := strings.TrimPrefix(item.Name.Text(f.source), `\`)
		if prefix != "" {
			fqn = prefix + `\` + fqn
		}
		block, local := f.blockAt(item.Start), shortName(fqn)
		if item.Alias != nil {
			local = item.Alias.Text(f.source)
		}
		target, moved := f.moves.target(fqn)
		realias, realiased := block.realiased[token.FoldName(local)]
		if !moved && !realiased {
			kept = append(kept, text)
			continue
		}
		alias := ""
		switch {
		case realiased:
			alias = realias
		case item.Alias != nil:
			alias = local
		default:
			alias = f.importedName(block, fqn, target)
		}
		if name, ok := cutNamespace(target, prefix); ok {
			kept = append(kept, aliased(name, alias))
			switch {
			case item.Alias != nil && !realiased:
				inPlace = append(inPlace, rewrite{item.Name.Span, name})
			case prefix == "":
				inPlace = append(inPlace, rewrite{ast.Span{Start: item.Name.Start, End: item.End}, f.imported(name, alias, item.Name.Start)})
			default:
				inPlace = append(inPlace, rewrite{ast.Span{Start: item.Name.Start, End: item.End}, aliased(name, alias)})
			}
			continue
		}
		pulled = append(pulled, f.imported(target, alias, use.Prefix.Start))
	}
	if len(pulled) == 0 {
		for _, r := range inPlace {
			f.replace(r.span, r.text)
		}
		return
	}
	if len(kept) > 0 {
		open, separator, end := "{", ", ", "}"
		if strings.Contains(use.Text(f.source), "\n") {
			open, separator, end = "{\n    ", ",\n    ", ",\n}"
		}
		group := prefix + `\` + open + strings.Join(kept, separator) + end
		pulled = append([]string{group}, pulled...)
	}
	if quote := f.directiveQuote(use.Prefix.Start); quote != "" {
		// Only what the quotes hold is the view's own text, so the edit
		// closes the first directive and leaves the last one open.
		group := ast.Span{Start: use.Prefix.Start, End: use.Start + uint32(strings.LastIndexByte(use.Text(f.source), '}')) + 1}
		f.replace(group, strings.Join(pulled, quote+")\n@use("+quote))
		return
	}
	f.replace(use.Span, "use "+strings.Join(pulled, ";\nuse ")+";")
}

// directiveQuote is quoteAt, and "" in a PHP file.
func (f *movedNames) directiveQuote(start uint32) string {
	if f.quoteAt == nil {
		return ""
	}
	return f.quoteAt(start)
}

// aliased is an import of name in PHP, under alias unless that is empty.
func aliased(name, alias string) string {
	if alias == "" {
		return name
	}
	return name + " as " + alias
}

// imported is aliased for an import of its own, at offset start: a Blade
// directive takes the alias as a second argument.
func (f *movedNames) imported(name, alias string, start uint32) string {
	quote := f.directiveQuote(start)
	if alias == "" || quote == "" {
		return aliased(name, alias)
	}
	return name + quote + ", " + quote + alias
}

// importedName settles the short name code uses for the moved class fqn,
// imported without an alias: its new one, or, when the block has another use
// for that, the old one, which it returns as the alias the import needs.
func (f *movedNames) importedName(block *movedBlock, fqn, target string) string {
	key, old, short := token.FoldName(fqn), shortName(fqn), shortName(target)
	if block.claim(short, target) {
		block.imports[key] = short
		return ""
	}
	block.imports[key] = old
	return old
}

// spelling is how ref is written after the moves, "" to leave it alone.
func (f *movedNames) spelling(ref classRef) string {
	full := `\` + ref.target
	first, _, qualified := strings.Cut(ref.written, `\`)
	realias, realiased := ref.block.realiased[token.FoldName(first)]
	if ref.use != nil && realiased {
		if !qualified {
			return realias
		}
		first = realias
	}
	switch {
	case first == "":
		return full
	case token.EqualFold(first, "namespace") && qualified:
		if short, ok := ref.block.relative(ref.target); ok {
			return first + `\` + short
		}
		return full
	case ref.use != nil && !qualified:
		return ref.block.imports[token.FoldName(ref.fqn)]
	case ref.use != nil:
		if rest, ok := cutNamespace(ref.target, ref.use.FullName); ok {
			return first + `\` + rest
		}
		return full
	}
	if short, ok := ref.block.relative(ref.target); ok {
		return short
	}
	if qualified {
		return full
	}
	short := shortName(ref.target)
	if !ref.block.claim(short, ref.target) {
		return full
	}
	if !slices.Contains(ref.block.added, ref.target) {
		ref.block.added = append(ref.block.added, ref.target)
	}
	return short
}

// addImports imports the classes a block's namespace no longer gives it.
func (f *movedNames) addImports() {
	imports := sourcectx.ImportsOf(f.source, f.tree, f.file)
	for block := range maps.Values(f.blocks) {
		if len(block.added) == 0 {
			continue
		}
		slices.Sort(block.added)
		var uses strings.Builder
		for _, fqn := range block.added {
			uses.WriteString("use " + fqn + ";\n")
		}
		_, site := imports.At(block.at)
		f.edits = append(f.edits, site.Insert(uses.String()))
	}
}
