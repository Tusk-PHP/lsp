package diagnostics

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/checks"
	"github.com/Tusk-PHP/lsp/internal/container"
	frameworklaravel "github.com/Tusk-PHP/lsp/internal/framework/laravel"
	"github.com/Tusk-PHP/lsp/internal/framework/laravel/blade"
	"github.com/Tusk-PHP/lsp/internal/framework/livewire"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/rule"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
)

type stubAuthNames struct{}

func (stubAuthNames) AuthName(*parser.FileNode, ast.CallArg) (frameworklaravel.AuthName, bool) {
	return frameworklaravel.AuthName{}, false
}

func (stubAuthNames) ModelClass(*parser.FileNode, ast.Expr) string { return "" }

func TestEveryRuleCodeIsEmittedByARule(t *testing.T) {
	rules := NativeRules(NativeRulesOptions{
		TypeResolver:           func(*parser.FileNode, ast.Expr) resolve.ResolvedType { return resolve.ResolvedType{} },
		BuiltinUnavailableRule: &checks.BuiltinUnavailableRule{},
		BuilderModelResolver:   func(*parser.FileNode, ast.Expr) frameworklaravel.QueriedModel { return frameworklaravel.QueriedModel{} },
		BuilderMemberChecker:   &stubMemberChecker{},
		ValidationRules:        frameworklaravel.NewValidationRules(symbols.NewIndex(), nil, nil, func(string) string { return "" }),
		Authorization:          frameworklaravel.NewAuthorization("", symbols.NewIndex(), nil),
		AuthNames:              stubAuthNames{},
		MessageHandlers:        frameworksymfony.NewMessageHandlers(),
		MessengerConfig:        container.NewContainerAnalyzer(symbols.NewIndex(), "", "symfony"),
	}, &checks.Shared{})
	emitted := map[rule.Code]bool{}
	for _, r := range rules {
		for _, code := range r.Codes() {
			emitted[code] = true
		}
	}
	for _, code := range slices.Concat(blade.Codes, livewire.Codes) {
		emitted[code] = true
	}
	for _, code := range rule.All {
		if !emitted[code] {
			t.Errorf("%q is declared in rule.All but no rule emits it", code)
		}
	}
	if len(emitted) != len(rule.All) {
		t.Errorf("rules emit %d codes, rule.All declares %d", len(emitted), len(rule.All))
	}
}

func TestEveryRuleAcceptsAFileThatDidNotParse(t *testing.T) {
	rules := NativeRules(NativeRulesOptions{
		TypeResolver:           func(*parser.FileNode, ast.Expr) resolve.ResolvedType { return resolve.ResolvedType{} },
		BuiltinUnavailableRule: &checks.BuiltinUnavailableRule{PHPVersion: "8.4"},
		BuilderModelResolver:   func(*parser.FileNode, ast.Expr) frameworklaravel.QueriedModel { return frameworklaravel.QueriedModel{} },
		BuilderMemberChecker:   &stubMemberChecker{},
		ValidationRules:        frameworklaravel.NewValidationRules(symbols.NewIndex(), nil, nil, func(string) string { return "" }),
	}, &checks.Shared{})
	for _, r := range rules {
		if got := r.Check(nil, "<?php $a?->b; missing();", nil); len(got) != 0 {
			t.Errorf("%v reported %+v for a file that didn't parse", r.Codes(), got)
		}
	}
}

// TestNativeRulesWithoutDepsOmitsDependentRules ensures that rules requiring
// optional deps are silently omitted when those deps are nil.
func TestNativeRulesWithoutDepsOmitsDependentRules(t *testing.T) {
	rules := NativeRules(NativeRulesOptions{}, &checks.Shared{}) // no deps
	for _, r := range rules {
		switch r.Codes()[0] {
		case rule.UnknownMember, rule.RedundantNullsafe, rule.BuiltinUnavailable, rule.UnknownColumn:
			t.Errorf("rule %v should be omitted when no deps provided, but was included", r.Codes())
		}
	}
}

// TestNativeRulesDeterministicOrder ensures the parameterless rules always
// appear before the dep-requiring ones, in a stable order.
func TestNativeRulesDeterministicOrder(t *testing.T) {
	rules := NativeRules(NativeRulesOptions{}, &checks.Shared{})

	wantOrder := []rule.Code{
		rule.SyntaxError,
		rule.AbstractInConcrete,
		rule.UnknownClass,
		rule.UnknownFunction,
		rule.UnusedImport,
		rule.UnusedPrivateMethod,
		rule.UnreachableCode,
		rule.RedundantUnionMember,
		rule.UndefinedVariable,
		rule.UnusedVariable,
		rule.CompileError,
		rule.Deprecated,
		rule.Deprecated,
		rule.Deprecated,
		rule.UnusedResult,
		rule.InvalidOverride,
		rule.ArgumentCountMismatch,
		rule.UnknownNamedArgument,
	}
	if len(rules) != len(wantOrder) {
		t.Fatalf("expected %d parameterless rules, got %d", len(wantOrder), len(rules))
	}
	for i, want := range wantOrder {
		if got := rules[i].Codes()[0]; got != want {
			t.Errorf("rules[%d]: expected %q, got %q", i, want, got)
		}
	}
}

func TestUnusedVariableDoesNotRunOnBladeViews(t *testing.T) {
	runs := func(opts NativeRulesOptions) bool {
		return slices.ContainsFunc(EditRules(opts, &checks.Shared{}), func(r checks.Rule) bool {
			return slices.Contains(r.Codes(), rule.UnusedVariable)
		})
	}
	if runs(NativeRulesOptions{BladePHP: true}) {
		t.Error("unused-variable runs on a Blade view")
	}
	if !runs(NativeRulesOptions{}) {
		t.Error("unused-variable doesn't run on a PHP file")
	}
}

func TestCompileErrorRunsOnViewsWithLaravelsControlFlow(t *testing.T) {
	compileErrors := func(opts NativeRulesOptions) []*checks.CompileErrorRule {
		var found []*checks.CompileErrorRule
		for _, r := range EditRules(opts, &checks.Shared{}) {
			if c, ok := r.(*checks.CompileErrorRule); ok {
				found = append(found, c)
			}
		}
		return found
	}
	if got := compileErrors(NativeRulesOptions{BladePHP: true}); len(got) != 0 {
		t.Error("compile-error runs on a view whose control flow isn't Laravel's")
	}
	if got := compileErrors(NativeRulesOptions{BladePHP: true, BladeControlFlow: true}); len(got) != 1 || !got[0].View {
		t.Errorf("got %+v, want one compile-error rule for a view", got)
	}
	if got := compileErrors(NativeRulesOptions{}); len(got) != 1 || got[0].View {
		t.Errorf("got %+v, want one compile-error rule for a PHP file", got)
	}
}

// stubMemberChecker is a no-op MemberChecker for test use.
type stubMemberChecker struct{}

func (s *stubMemberChecker) IsColumn(modelFQN, name string) bool          { return false }
func (s *stubMemberChecker) IsDBColumn(modelFQN, name string) bool        { return false }
func (s *stubMemberChecker) IsRelation(modelFQN, name string) bool        { return false }
func (s *stubMemberChecker) RelatedModelFQN(modelFQN, name string) string { return "" }
func (s *stubMemberChecker) KnowsColumns(modelFQN string) bool            { return true }
func (s *stubMemberChecker) KnowsRelations(modelFQN string) bool          { return true }
