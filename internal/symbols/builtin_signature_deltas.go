package symbols

import (
	"slices"
	"strings"
	"sync"
)

// builtinParameters are what a builtin method takes from version Since on;
// the first of a method's has no Since.
type builtinParameters struct {
	Since  string
	Params []ParamInfo
}

// builtinSignatureDeltas holds the builtin methods a later PHP version gave a
// parameter: every version's parameters by Class::method, oldest first, and the
// last version that gave one to a method of each name.
type builtinSignatureDeltas struct {
	methods map[string][]builtinParameters
	names   map[string]string
}

var signatureDeltas = sync.OnceValue(func() builtinSignatureDeltas {
	newest := make(map[string][]builtinParam, len(generatedBuiltinMethodSignatures))
	for _, m := range generatedBuiltinMethodSignatures {
		newest[m.Method] = nil
	}
	for _, c := range generatedBuiltinClassLikes {
		for i := range c.Members {
			if fqn := c.Name + "::" + c.Members[i].Name; c.Members[i].Kind == KindMethod {
				if _, layered := newest[fqn]; layered {
					newest[fqn] = c.Members[i].Params
				}
			}
		}
	}
	deltas := builtinSignatureDeltas{methods: map[string][]builtinParameters{}, names: map[string]string{}}
	for _, m := range generatedBuiltinMethodSignatures {
		since := ""
		versions := make([]builtinParameters, 0, len(m.Layers)+1)
		for _, layer := range m.Layers {
			versions = append(versions, builtinParameters{since, indexedParams(layer.Params)})
			since = layer.Until
		}
		versions = append(versions, builtinParameters{since, indexedParams(newest[m.Method])})
		last := ""
		for i := 1; i < len(versions); i++ {
			if versions[i].adds(versions[i-1]) {
				last = versions[i].Since
			}
		}
		if last == "" {
			continue
		}
		deltas.methods[m.Method] = versions
		name := m.Method[strings.LastIndexByte(m.Method, ':')+1:]
		if known := deltas.names[name]; known == "" || compareBuiltinVersions(known, last) < 0 {
			deltas.names[name] = last
		}
	}
	return deltas
})

// adds reports whether p takes more arguments than prev, the version before
// it. A variadic p proves nothing: PHP 7.4 reflects many a variadic parameter
// as a single one.
func (p builtinParameters) adds(prev builtinParameters) bool {
	return len(p.Params) > len(prev.Params) && !hasVariadic(p.Params)
}

// BuiltinMethodGainsParameters reports whether a builtin method called name,
// of any class, takes parameters in a PHP version after version that it
// doesn't take before.
func BuiltinMethodGainsParameters(name, version string) bool {
	last := signatureDeltas().names[name]
	return last != "" && compareBuiltinVersions(version, last) < 0
}

// BuiltinCallSince returns the first PHP version after version in which method,
// a builtin, takes a call with this many positional arguments and these named
// ones (without `$`). ok is false when version takes the call already, when no
// later one does, and when that can't be told.
//
// Only the number and the names of the parameters count: their types and
// default values are partly those of later versions. A parameter that was only
// renamed isn't looked at.
func BuiltinCallSince(method *Symbol, positional int, named []string, version string) (since string, ok bool) {
	versions := signatureDeltas().methods[method.FQN]
	if versions == nil || takesCall(method.Params, positional, named) {
		return "", false
	}
	if len(named) > 0 && compareBuiltinVersions(version, "8.0") < 0 {
		return "", false // a syntax error there
	}
	for i, v := range versions {
		if i+1 < len(versions) && compareBuiltinVersions(versions[i+1].Since, version) <= 0 {
			continue
		}
		if takesCall(v.Params, positional, named) {
			return v.Since, v.Since != "" && compareBuiltinVersions(v.Since, version) > 0
		}
	}
	return "", false
}

func takesCall(params []ParamInfo, positional int, named []string) bool {
	if hasVariadic(params) {
		return true
	}
	return positional <= len(params) && !slices.ContainsFunc(named, func(name string) bool { return !hasParameter(params, "$"+name) })
}

func hasParameter(params []ParamInfo, name string) bool {
	return slices.ContainsFunc(params, func(p ParamInfo) bool { return p.Name == name })
}

func hasVariadic(params []ParamInfo) bool {
	return slices.ContainsFunc(params, func(p ParamInfo) bool { return p.IsVariadic })
}
