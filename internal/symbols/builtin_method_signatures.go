package symbols

import (
	"slices"
	"strings"
)

// builtinMethodSignatures is what a method of generatedBuiltinClassLikes,
// which has its newest signature, declared in older PHP versions.
type builtinMethodSignatures struct {
	Method string
	Layers []builtinMethodSignature
}

// builtinMethodSignature is a method's signature in the versions before
// Until, back to the previous layer's.
type builtinMethodSignature struct {
	Until      string
	Params     []builtinParam
	ReturnType string
}

// builtinMethodSignatureIn returns the parameters and return type the method
// fqn, whose newest signature m has, declares in version.
func builtinMethodSignatureIn(fqn string, m *builtinMember, version string) ([]builtinParam, string) {
	i, found := slices.BinarySearchFunc(generatedBuiltinMethodSignatures, fqn, func(s builtinMethodSignatures, fqn string) int {
		return strings.Compare(s.Method, fqn)
	})
	if found {
		for _, layer := range generatedBuiltinMethodSignatures[i].Layers {
			if compareBuiltinVersions(version, layer.Until) < 0 {
				return layer.Params, layer.ReturnType
			}
		}
	}
	return m.Params, m.ReturnType
}
