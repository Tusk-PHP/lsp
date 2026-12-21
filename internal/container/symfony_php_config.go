package container

import (
	"cmp"
	"slices"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

// parseSymfonyPHPConfigFile reads the services a PHP config file under
// config/ defines: either a configurator closure calling set() and alias(), or
// an array returned the way services.yaml is written (Symfony 7.4+), with its
// when@<env> keys.
func (ca *ContainerAnalyzer) parseSymfonyPHPConfigFile(path, content string) []part {
	calls := newConfigCalls(content, ca.index.GrammarOf(symbols.PathToURI(path)))
	fileWhen := ca.symfonyConfigFileWhen(path)
	if config, ok := calls.returnedArray(); ok {
		return calls.arrayConfigParts(path, config, fileWhen)
	}
	fileWhen = fileWhen.and(calls.configuratorWhen())
	branches := calls.envBranches()
	parameterBags := calls.parameterBags()
	arguments := calls.phpArguments()

	var (
		parts   []part
		defs    serviceDefinitions
		params  parameterDefinitions
		current []int
	)
	flush := func() {
		w := fileWhen
		for _, i := range current {
			w = w.and(branches[i].when)
		}
		if len(defs) > 0 {
			parts = append(parts, part{phase: phaseSymfonyServicesPHP, when: w, contribution: defs})
		}
		if len(params) > 0 {
			parts = append(parts, part{phase: phaseSymfonyServicesPHP, when: w, contribution: params})
		}
		defs, params = nil, nil
	}
	for _, call := range calls.named("set", "alias") {
		param, isParam := calls.parameterSet(path, call, parameterBags)
		def, isDef := calls.serviceCall(path, call, parameterBags)
		if !isParam && !isDef {
			continue
		}
		if around := branchesAround(branches, call.at); !slices.Equal(around, current) {
			flush()
			current = around
		}
		if isParam {
			params = append(params, param)
		} else {
			for key, id := range arguments[call.nameAt] {
				def.setArgument(key, id)
			}
			defs = append(defs, def)
		}
	}
	flush()
	// A handler tagged only in some environments counts in every one: a
	// handler too many only keeps the no-handler warning quiet.
	if tags := calls.phpHandlerTags(path); len(tags) > 0 {
		parts = append(parts, part{phase: phaseSymfonyServicesPHP, when: fileWhen, contribution: tags})
	}
	return parts
}

func (c configCalls) serviceCall(path string, call configCall, parameterBags map[string]bool) (serviceDefinition, bool) {
	if len(call.args) == 0 || c.isParameterBag(call.owner, parameterBags) {
		return serviceDefinition{}, false
	}
	serviceID := c.serviceName(call.args[0].Value)
	if serviceID == "" || !shouldTrackSymfonyServiceID(serviceID) {
		return serviceDefinition{}, false
	}
	var target string
	if len(call.args) > 1 {
		target = c.serviceName(call.args[1].Value)
	}
	alias := token.EqualFold(call.method, "alias")
	if alias && target == "" {
		return serviceDefinition{}, false
	}
	def := serviceDefinition{id: serviceID, source: path, at: c.position(call.args[0]), class: cmp.Or(target, serviceID)}
	if alias {
		def.alias = target
	}
	return def, true
}

// returnedArray is the array a config file returns, bare or through
// App::config([...]).
func (c configCalls) returnedArray() (*ast.Array, bool) {
	value, ok := returnedValue(c.tree.Stmts)
	if !ok {
		return nil, false
	}
	if call, isCall := value.(*ast.StaticCall); isCall && call.Class != nil && call.Name != nil &&
		token.EqualFold(lastSegment(c.text(call.Class)), "App") && token.EqualFold(c.text(call.Name), "config") {
		value = c.argument(call.Args, "config", 0)
	}
	array, ok := value.(*ast.Array)
	return array, ok
}

func returnedValue(stmts []ast.Stmt) (ast.Expr, bool) {
	for _, stmt := range stmts {
		switch stmt := stmt.(type) {
		case *ast.Namespace:
			if value, ok := returnedValue(stmt.Stmts); ok {
				return value, true
			}
		case *ast.Return:
			return stmt.Value, stmt.Value != nil
		}
	}
	return nil, false
}

// arrayConfigParts reads the services and parameters of an array config: its
// services and parameters keys, then each when@<env> key's, bound only in that
// environment.
func (c configCalls) arrayConfigParts(path string, config *ast.Array, fileWhen when) []part {
	var parts []part
	add := func(key string, value ast.Expr, w when) {
		switch key {
		case "services":
			if defs := c.arrayServices(path, value); len(defs) > 0 {
				parts = append(parts, part{phase: phaseSymfonyServicesPHP, when: w, contribution: defs})
			}
		case "parameters":
			if params := c.arrayParameters(path, value); len(params) > 0 {
				parts = append(parts, part{phase: phaseSymfonyServicesPHP, when: w, contribution: params})
			}
		}
	}
	for _, item := range config.Items {
		if key, ok := c.itemKey(item); ok {
			add(key, item.Value, fileWhen)
		}
	}
	for _, item := range config.Items {
		key, ok := c.itemKey(item)
		if !ok {
			continue
		}
		env, ok := strings.CutPrefix(key, "when@")
		if !ok {
			continue
		}
		block, ok := item.Value.(*ast.Array)
		if !ok {
			continue
		}
		for _, sub := range block.Items {
			if key, ok := c.itemKey(sub); ok {
				add(key, sub.Value, fileWhen.and(onlyIn(env)))
			}
		}
	}
	return parts
}

func (c configCalls) itemKey(item *ast.ArrayItem) (string, bool) {
	if item == nil || item.Key == nil {
		return "", false
	}
	return ast.StringValue(item.Key, c.src)
}

// arrayServices reads a services array the way the services key of
// services.yaml is read: an id mapped to null, to '@target' (an alias), to
// service('target'), or to an array with class, alias, shared and tags.
func (c configCalls) arrayServices(path string, e ast.Expr) serviceDefinitions {
	services, ok := e.(*ast.Array)
	if !ok {
		return nil
	}
	var defs serviceDefinitions
	for _, item := range services.Items {
		if item == nil || item.Key == nil {
			continue
		}
		serviceID := c.serviceName(item.Key)
		if !shouldTrackSymfonyServiceID(serviceID) {
			continue
		}
		def := serviceDefinition{id: serviceID, source: path, at: c.position(item.Key)}
		switch value := item.Value.(type) {
		case *ast.Array:
			c.readServiceArray(&def, value)
		default:
			if target, ok := c.serviceReference(value); ok {
				def.setAlias(target)
			}
		}
		defs = append(defs, def)
	}
	return defs
}

func (c configCalls) readServiceArray(def *serviceDefinition, service *ast.Array) {
	for _, item := range service.Items {
		key, ok := c.itemKey(item)
		if !ok {
			continue
		}
		switch key {
		case "class":
			if class := c.serviceName(item.Value); class != "" {
				def.class = class
			}
		case "alias":
			if target, ok := c.serviceReference(item.Value); ok {
				def.setAlias(target)
			} else if target := c.serviceName(item.Value); target != "" {
				def.setAlias(target)
			}
		case "shared":
			switch c.boolValue(item.Value) {
			case 1:
				def.sharing = sharingShared
			case -1:
				def.sharing = sharingUnshared
			}
		case "tags":
			tags, ok := item.Value.(*ast.Array)
			if !ok {
				continue
			}
			for _, tag := range tags.Items {
				if tag == nil || tag.Key != nil {
					continue
				}
				if name, ok := ast.StringValue(tag.Value, c.src); ok {
					def.tags = append(def.tags, name)
				}
			}
		}
	}
}

// serviceReference reads '@target' and service('target') (or ref()).
func (c configCalls) serviceReference(e ast.Expr) (string, bool) {
	if value, ok := ast.StringValue(e, c.src); ok {
		return yamlServiceReference(value)
	}
	call, ok := e.(*ast.Call)
	if !ok {
		return "", false
	}
	name, ok := call.Callee.(*ast.ConstFetch)
	if !ok || name.Name == nil {
		return "", false
	}
	switch token.FoldName(lastSegment(c.text(name.Name))) {
	case "service", "ref":
		target := c.serviceName(c.argument(call.Args, "serviceId", 0))
		return target, target != ""
	}
	return "", false
}

// boolValue is 1 for true, -1 for false and 0 for anything else.
func (c configCalls) boolValue(e ast.Expr) int {
	fetch, ok := e.(*ast.ConstFetch)
	if !ok || fetch.Name == nil {
		return 0
	}
	switch token.FoldName(lastSegment(c.text(fetch.Name))) {
	case "true":
		return 1
	case "false":
		return -1
	}
	return 0
}

func lastSegment(name string) string {
	return name[strings.LastIndexByte(name, '\\')+1:]
}

// envBranch is a branch of an if statement in a PHP configurator that runs
// only in some environments, because its condition reads $container->env().
type envBranch struct {
	span ast.Span
	when when
}

// branchesAround lists the branches that contain offset, outermost first.
func branchesAround(branches []envBranch, offset uint32) []int {
	var around []int
	for i, b := range branches {
		if b.span.Start <= offset && offset < b.span.End {
			around = append(around, i)
		}
	}
	return around
}

// envBranches finds the branches of if statements that compare
// $container->env() with a literal environment. A branch whose condition reads
// env() in a way that can't be followed, and every branch after it, runs in no
// environment, so nothing it registers is bound.
func (c configCalls) envBranches() []envBranch {
	var branches []envBranch
	ast.Walk(c.tree, func(n ast.Node) bool {
		stmt, ok := n.(*ast.If)
		if !ok {
			return true
		}
		var (
			earlier when // every earlier condition was false
			blocked bool
		)
		add := func(body ast.Stmt, w when) {
			if body != nil && !w.always() {
				branches = append(branches, envBranch{span: body.Bounds(), when: w})
			}
		}
		arm := func(cond ast.Expr, body ast.Stmt) {
			if blocked {
				add(body, never)
				return
			}
			if !c.readsEnv(cond) {
				add(body, earlier)
				return
			}
			test, ok := c.envTest(cond)
			if !ok {
				blocked = true
				add(body, never)
				return
			}
			add(body, earlier.and(test.when()))
			earlier = earlier.and(test.negate().when())
		}
		arm(stmt.Cond, stmt.Then)
		for _, elseIf := range stmt.ElseIfs {
			if elseIf != nil {
				arm(elseIf.Cond, elseIf.Body)
			}
		}
		if stmt.Else != nil {
			if blocked {
				add(stmt.Else, never)
			} else {
				add(stmt.Else, earlier)
			}
		}
		return true
	})
	return branches
}

// envTest is a condition on the environment: it is one of envs, or with not,
// none of them.
type envTest struct {
	envs []string
	not  bool
}

func (t envTest) when() when {
	if t.not {
		return notIn(t.envs...)
	}
	return onlyIn(t.envs...)
}

func (t envTest) negate() envTest {
	return envTest{envs: t.envs, not: !t.not}
}

func (c configCalls) envTest(e ast.Expr) (envTest, bool) {
	switch e := e.(type) {
	case *ast.Unary:
		if e.Op == token.Bang {
			t, ok := c.envTest(e.Operand)
			return t.negate(), ok
		}
	case *ast.Binary:
		switch e.Op {
		case token.IsIdentical, token.IsEqual, token.IsNotIdentical, token.IsNotEqual:
			env, ok := c.comparedEnv(e.Left, e.Right)
			if !ok {
				env, ok = c.comparedEnv(e.Right, e.Left)
			}
			if !ok {
				return envTest{}, false
			}
			return envTest{envs: []string{env}, not: e.Op == token.IsNotIdentical || e.Op == token.IsNotEqual}, true
		case token.BooleanOr, token.BooleanAnd:
			// env is a or b; env is neither a nor b.
			left, lok := c.envTest(e.Left)
			right, rok := c.envTest(e.Right)
			not := e.Op == token.BooleanAnd
			if lok && rok && left.not == not && right.not == not {
				return envTest{envs: slices.Concat(left.envs, right.envs), not: not}, true
			}
		}
	case *ast.Call:
		return c.inArrayEnvTest(e)
	}
	return envTest{}, false
}

// inArrayEnvTest reads in_array($container->env(), ['dev', 'test']).
func (c configCalls) inArrayEnvTest(call *ast.Call) (envTest, bool) {
	name, ok := call.Callee.(*ast.ConstFetch)
	if !ok || name.Name == nil || !token.EqualFold(lastSegment(c.text(name.Name)), "in_array") {
		return envTest{}, false
	}
	if !c.isEnvCall(c.argument(call.Args, "needle", 0)) {
		return envTest{}, false
	}
	list, ok := c.argument(call.Args, "haystack", 1).(*ast.Array)
	if !ok || len(list.Items) == 0 {
		return envTest{}, false
	}
	envs := make([]string, 0, len(list.Items))
	for _, item := range list.Items {
		if item == nil || item.Unpack {
			return envTest{}, false
		}
		env, ok := ast.StringValue(item.Value, c.src)
		if !ok {
			return envTest{}, false
		}
		envs = append(envs, env)
	}
	return envTest{envs: envs}, true
}

func (c configCalls) comparedEnv(call, literal ast.Expr) (string, bool) {
	if !c.isEnvCall(call) {
		return "", false
	}
	return ast.StringValue(literal, c.src)
}

// isEnvCall reports whether e is $container->env().
func (c configCalls) isEnvCall(e ast.Expr) bool {
	call, ok := e.(*ast.MethodCall)
	if !ok || (call.Args != nil && len(call.Args.Args) > 0) {
		return false
	}
	name, ok := call.Name.(*ast.IdentifierExpr)
	return ok && token.EqualFold(c.text(name), "env")
}

func (c configCalls) readsEnv(e ast.Expr) bool {
	found := false
	ast.Walk(e, func(n ast.Node) bool {
		if found {
			return false
		}
		if expr, ok := n.(ast.Expr); ok && c.isEnvCall(expr) {
			found = true
		}
		return !found
	})
	return found
}
