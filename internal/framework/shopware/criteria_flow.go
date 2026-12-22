package shopware

import (
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/scope"
	"github.com/Tusk-PHP/lsp/internal/textpos"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// Which entity a Criteria searches is said where it is passed to a
// repository, usually after it was filled in. criteriaFlow finds that call in
// the function the Criteria is used in: the Criteria is followed through the
// variables it is assigned to, by the writes that reach each read
// (scope.ReachingWrites), its fluent calls, clones and closures. A Criteria
// that goes to repositories of different entities, or leaves the function
// before it reaches one, has no known entity.

const (
	maxValueDepth = 8
	// maxCriteriaCalls bounds the calls to a repository looked at in one
	// function, each of which has its receiver typed.
	maxCriteriaCalls = 128
	// maxCriteriaValues bounds the places one Criteria can come from.
	maxCriteriaValues = 64
)

var (
	repositoryClasses = []string{EntityRepositoryClass, `Shopware\Core\System\SalesChannel\Entity\SalesChannelRepository`}
	iteratorClasses   = []string{dal + `Dbal\Common\RepositoryIterator`, dal + `Dbal\Common\SalesChannelRepositoryIterator`}
)

type criteriaFlow struct {
	r        *resolve.Resolver
	file     *parser.FileNode
	entities *Entities

	doc   *scope.Document
	lines ast.Lines
	// assigned are the values assigned to variables in the function, by
	// where the variable starts, and calls the calls that search with a
	// Criteria.
	assigned map[uint32]ast.Expr
	calls    []criteriaCall
	values   map[uint32][]criteriaValue
}

// criteriaCall is a call that passes criteria to a repository.
type criteriaCall struct {
	repository, criteria ast.Expr
}

// criteriaValue is a Criteria as one place made it, a write to a variable or
// an expression, or the one of an association of it.
type criteriaValue struct {
	binding *scope.Binding
	write   int
	made    ast.Expr // when it was never assigned
	path    string   // the association, "" for the Criteria itself
}

func (f *criteriaFlow) isCriteria(e ast.Expr) bool {
	return e != nil && slices.ContainsFunc(f.r.NodeType(f.file, e).Parts(), func(t resolve.ResolvedType) bool {
		return t.FQN != "" && isAny(f.r.Index, t.FQN, []string{criteriaClass})
	})
}

// criteriaGiven is the Criteria that part, a filter or the like, is given to
// in the call around it: `$criteria->addFilter(new OrFilter([part]))`.
func (f *criteriaFlow) criteriaGiven(part ast.Expr) ast.Expr {
	path := pathTo(f.file.Tree, part)
	for i := len(path) - 2; i >= 0; i-- {
		switch n := path[i].(type) {
		case *ast.MethodCall:
			if ast.Node(n.Object) != path[i+1] && f.isCriteria(n.Object) {
				return n.Object
			}
		case ast.Stmt, *ast.Closure:
			return nil
		}
	}
	return nil
}

// pathTo is the nodes from root down to target.
func pathTo(root, target ast.Node) []ast.Node {
	at := target.Bounds()
	path := []ast.Node{root}
	for n := root; n != target; {
		var next ast.Node
		ast.Children(n, func(c ast.Node) {
			if span := c.Bounds(); next == nil && span.Start <= at.Start && at.End <= span.End {
				next = c
			}
		})
		if next == nil {
			return nil
		}
		path = append(path, next)
		n = next
	}
	return path
}

// entityOf is the entity the Criteria e is searches, or for the Criteria of
// an association the one the association leads to.
func (f *criteriaFlow) entityOf(e ast.Expr) (Entity, bool) {
	f.read(e)
	values := f.valuesOf(e, 0)
	if len(values) == 0 || slices.ContainsFunc(values, func(v criteriaValue) bool { return v.path != values[0].path }) {
		return Entity{}, false
	}
	var found Entity
	for _, call := range f.calls {
		if !slices.ContainsFunc(f.valuesOf(call.criteria, 0), func(passed criteriaValue) bool {
			return passed.path == "" && slices.ContainsFunc(values, func(v criteriaValue) bool { return v.sameCriteria(passed) })
		}) {
			continue
		}
		entity, ok := f.searched(call.repository)
		if !ok {
			continue
		}
		if found.Name != "" && found.Name != entity.Name {
			return Entity{}, false
		}
		found = entity
	}
	if found.Name == "" || values[0].path == "" {
		return found, found.Name != ""
	}
	return f.entities.follow(found, values[0].path)
}

func (v criteriaValue) sameCriteria(other criteriaValue) bool {
	return v.binding == other.binding && v.write == other.write && v.made == other.made
}

// read collects the assignments and the searches of the function e is in:
// the outermost one, so a closure's are read with what it captures.
func (f *criteriaFlow) read(e ast.Expr) {
	f.doc = f.r.ScopeDocument(f.r.Lines(f.file.Source))
	f.lines = ast.NewLines(f.file.Source)
	f.assigned = make(map[uint32]ast.Expr)
	f.values = make(map[uint32][]criteriaValue)
	var around ast.Node = f.file.Tree
	for _, n := range pathTo(f.file.Tree, e) {
		if isFunction(n) {
			around = n
			break
		}
	}
	ast.Walk(around, func(n ast.Node) bool {
		if len(f.calls) == maxCriteriaCalls || n != around && isFunction(n) {
			return false
		}
		switch n := n.(type) {
		case *ast.Assign:
			if v, ok := n.Target.(*ast.Variable); ok && n.Op == token.Equals {
				f.assigned[v.Start] = n.Value
			}
		case *ast.MethodCall:
			switch strings.ToLower(ast.MethodName(f.file.Source, n)) {
			case "search", "searchids", "aggregate":
				if c := f.argument(n.Args, "criteria", 0); c != nil {
					f.calls = append(f.calls, criteriaCall{repository: n.Object, criteria: c})
				}
			}
		case *ast.New:
			repository, c := f.argument(n.Args, "repository", 0), f.argument(n.Args, "criteria", 2)
			if repository != nil && c != nil && isAny(f.r.Index, f.r.NodeType(f.file, n).FQN, iteratorClasses) {
				f.calls = append(f.calls, criteriaCall{repository: repository, criteria: c})
			}
		}
		return true
	})
	if len(f.calls) == maxCriteriaCalls {
		f.calls = nil // the rest could say otherwise
	}
}

func isFunction(n ast.Node) bool {
	switch n.(type) {
	case *ast.Method, *ast.FunctionDecl:
		return true
	}
	return false
}

func (f *criteriaFlow) argument(args *ast.ArgList, name string, position int) ast.Expr {
	if args == nil {
		return nil
	}
	return argument(&parsedFile{src: f.file.Source}, args, name, position)
}

// valuesOf is the Criteria e can be: what its fluent calls, clones and
// variables started from. It is nil when that can't be told.
func (f *criteriaFlow) valuesOf(e ast.Expr, depth int) []criteriaValue {
	path := ""
	for {
		switch n := e.(type) {
		case *ast.Clone:
			e = n.Operand
			continue
		case *ast.MethodCall:
			method := strings.ToLower(ast.MethodName(f.file.Source, n))
			if method == "getassociation" {
				segment, ok := ast.StringValue(f.argument(n.Args, "path", 0), f.file.Source)
				if !ok || segment == "" {
					return nil
				}
				path = joinPath(segment, path)
			} else if !strings.HasPrefix(method, "add") && !strings.HasPrefix(method, "set") && !strings.HasPrefix(method, "reset") {
				return nil
			}
			e = n.Object
			continue
		case *ast.Assign:
			e = n.Value
			continue
		case *ast.New:
			return []criteriaValue{{made: n, path: path}}
		case *ast.Variable:
			var out []criteriaValue
			for _, v := range f.variable(n.Start, n, depth) {
				v.path = joinPath(v.path, path)
				out = append(out, v)
			}
			return out
		}
		return nil
	}
}

func joinPath(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "." + b
}

// variable is what the writes that reach the variable at off gave it.
func (f *criteriaFlow) variable(off uint32, v *ast.Variable, depth int) []criteriaValue {
	if values, ok := f.values[off]; ok {
		return values
	}
	f.values[off] = nil // `$c = $c->…` in a loop ends here
	line, col := f.lines.Position(v.Start)
	at := textpos.Position{Line: line, Character: col}
	values := f.binding(f.doc.BindingAt(at), at, depth)
	f.values[off] = values
	return values
}

func (f *criteriaFlow) binding(b *scope.Binding, at textpos.Position, depth int) []criteriaValue {
	if b == nil || depth > maxValueDepth {
		return nil
	}
	var out []criteriaValue
	for _, write := range f.doc.ReachingWrites(b, at).Writes {
		for _, v := range f.written(b, write, depth) {
			// Branches that assign the same Criteria give it once: kept
			// twice, it would double with each variable it goes through.
			if slices.Contains(out, v) {
				continue
			}
			if len(out) == maxCriteriaValues {
				return nil
			}
			out = append(out, v)
		}
	}
	return out
}

// written is what one write to b gave it: the value assigned where it can be
// followed, or else whatever that write made.
func (f *criteriaFlow) written(b *scope.Binding, write, depth int) []criteriaValue {
	if write == scope.DeclWrite && b.Origin != nil {
		// A closure's captured variable is the outer one where the closure
		// is made.
		return f.binding(b.Origin, b.Scope.Range.Start, depth+1)
	}
	site := b.Site(write).At
	if off, ok := f.lines.Offset(site.Line, site.Character, len(f.file.Source)); ok {
		if value := f.assigned[off]; value != nil {
			if values := f.valuesOf(value, depth+1); len(values) > 0 {
				return values
			}
		}
	}
	return []criteriaValue{{binding: b, write: write}}
}

// searched is the entity of the repository e, from the collection its type
// says it holds.
func (f *criteriaFlow) searched(e ast.Expr) (Entity, bool) {
	for _, t := range f.r.NodeType(f.file, e).Parts() {
		for _, class := range repositoryClasses {
			args, ok := f.r.AncestorTypeArgs(t.FQN, t.Params, class)
			if !ok || len(args) == 0 {
				continue
			}
			collection := args[0]
			if token.EqualFold(collection.FQN, EntityCollectionClass) && len(collection.Params) > 0 {
				collection = collection.Params[len(collection.Params)-1]
			}
			return f.entities.OfClass(collection.FQN)
		}
	}
	return Entity{}, false
}
