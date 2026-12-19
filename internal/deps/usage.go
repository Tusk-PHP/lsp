// Package deps provides briefing-grade dependency-usage analysis for Composer
// projects. It computes, for each installed package, the fraction of its
// exposed public class surface that is statically referenced by first-party
// code in the symbol index.
//
// # Approximation caveat
//
// Results are briefing-grade, not exhaustive. Three limits apply:
//
//  1. Only classes, interfaces, traits and enums under a package's PSR-4
//     autoload prefixes are counted. Classes a package loads through
//     `classmap` or `files` autoloading are not part of its surface here.
//
//  2. A class counts as touched when first-party code names it in a type:
//     a signature, a property, extends or implements. `new`, static calls and
//     facades don't count.
//
//  3. No code is executed. Dynamic usage patterns — service containers, runtime
//     class-string references, facade aliases, auto-discovered bundles — are
//     invisible to static analysis. Use the unuseddeps package for framework-aware
//     unused-candidate detection.
//
// Callers should communicate these limits to users (e.g. "≈ 4% of
// monolog/monolog's surface touched — briefing grade").
package deps

import (
	"github.com/Tusk-PHP/lsp/internal/php/token"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Tusk-PHP/lsp/internal/composer"
	"github.com/Tusk-PHP/lsp/internal/graph"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// PackageUsage holds the briefing-grade usage statistics for a single
// installed Composer package.
type PackageUsage struct {
	// Package is the Composer package name, e.g. "monolog/monolog".
	Package string `json:"package"`

	// Version is the installed version string, e.g. "3.7.0".
	Version string `json:"version"`

	// TouchedClasses is the numerator: the number of distinct class-likes from
	// this package that first-party code references.
	TouchedClasses int `json:"touchedClasses"`

	// ExposedClasses is the denominator: the number of distinct classes,
	// interfaces, traits and enums the package declares under its PSR-4
	// prefixes, at any namespace depth.
	ExposedClasses int `json:"exposedClasses"`

	// Percent is TouchedClasses/ExposedClasses expressed as a value in [0, 100].
	// It is 0 when ExposedClasses is 0 (division-by-zero guard).
	Percent float64 `json:"percent"`
}

// Usage computes a briefing-grade dependency-usage report for every installed
// Composer package that declares at least one PSR-4 autoload prefix.
//
// The returned slice is sorted by Package name ascending. Packages with zero
// touched classes are included — they are the primary signal for potential
// unused dependencies.
//
// A nil idx returns an empty slice without panicking. rootPath must be the
// project root (the directory containing composer.json).
//
// See the package-level documentation for accuracy caveats.
func Usage(idx *symbols.Index, rootPath string) []PackageUsage {
	if idx == nil {
		return []PackageUsage{}
	}

	installedPkgs := composer.InstalledPackages(rootPath)
	if len(installedPkgs) == 0 {
		return []PackageUsage{}
	}
	// Each vendor class-like belongs to the package whose install directory
	// holds its file. Several packages can share a PSR-4 prefix (Filament's
	// plugins all declare Filament\\), so the namespace alone can't tell.
	// Within its package, a class-like counts only under the package's PSR-4
	// prefixes: its autoloaded surface.
	byDir := make([]*composer.Package, 0, len(installedPkgs))
	for i := range installedPkgs {
		if installedPkgs[i].Dir != "" && len(installedPkgs[i].PSR4Prefixes) > 0 {
			byDir = append(byDir, &installedPkgs[i])
		}
	}
	// Longest directory first, so a package nested in another's folder wins.
	sort.Slice(byDir, func(i, j int) bool { return len(byDir[i].Dir) > len(byDir[j].Dir) })
	packageOf := func(sym *symbols.Symbol) string {
		if sym == nil || sym.Source != symbols.SourceVendor || !sym.IsClassLike() {
			return ""
		}
		path, err := symbols.URIToPath(sym.URI)
		if err != nil {
			return ""
		}
		for _, p := range byDir {
			if !strings.HasPrefix(path, p.Dir+string(filepath.Separator)) {
				continue
			}
			for _, prefix := range p.PSR4Prefixes {
				prefix = strings.TrimLeft(prefix, "\\")
				if len(sym.FQN) > len(prefix) && token.EqualFold(sym.FQN[:len(prefix)], prefix) {
					return p.Name
				}
			}
			return ""
		}
		return ""
	}

	// ── Numerator ─────────────────────────────────────────────────────────────
	//
	// Distinct vendor class-likes that a first-party class-like references.
	// References between vendor packages don't count.
	g := graph.BuildReferences(idx, graph.Options{Deps: graph.DepsFull})
	touched := make(map[string]map[string]struct{})
	for _, e := range g.Edges {
		from := idx.Lookup(e.From)
		if from == nil || from.Source == symbols.SourceVendor || from.Source == symbols.SourceBuiltin {
			continue
		}
		to := idx.Lookup(e.To)
		pkg := packageOf(to)
		if pkg == "" {
			continue
		}
		if touched[pkg] == nil {
			touched[pkg] = make(map[string]struct{})
		}
		touched[pkg][to.FQN] = struct{}{}
	}

	// ── Denominator ───────────────────────────────────────────────────────────
	//
	// Every class-like of the package under its PSR-4 prefixes, at any depth.
	result := make([]PackageUsage, 0, len(installedPkgs))
	for _, p := range installedPkgs {
		if len(p.PSR4Prefixes) == 0 {
			// No class surface to compute a percentage over (platform
			// pseudo-packages, files-only packages).
			continue
		}
		exposed := make(map[string]struct{})
		for _, prefix := range p.PSR4Prefixes {
			for _, sym := range idx.SymbolsWithFQNPrefix(strings.TrimLeft(prefix, "\\")) {
				if packageOf(sym) == p.Name {
					exposed[sym.FQN] = struct{}{}
				}
			}
		}

		u := PackageUsage{
			Package:        p.Name,
			Version:        p.Version,
			TouchedClasses: len(touched[p.Name]),
			ExposedClasses: len(exposed),
		}
		if u.ExposedClasses > 0 {
			u.Percent = float64(u.TouchedClasses) / float64(u.ExposedClasses) * 100.0
		}
		result = append(result, u)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Package < result[j].Package
	})

	return result
}
