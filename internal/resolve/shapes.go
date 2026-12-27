package resolve

import (
	"slices"

	"github.com/Tusk-PHP/lsp/internal/types"
)

// ShapeEntries reads the fields of a shape as they are written.
func ShapeEntries(fields []types.ShapeExprField) []ShapeEntry {
	out := make([]ShapeEntry, 0, len(fields))
	for _, f := range fields {
		out = append(out, ShapeEntry{Key: f.Key, Type: resolvedTypeFromDocType(f.Type), Optional: f.Optional})
	}
	return out
}

// ShapeFields are the fields of rt's shape, or of the shape among the parts of
// a union.
func (rt ResolvedType) ShapeFields() []ShapeEntry {
	if len(rt.Fields) > 0 {
		return rt.Fields
	}
	for _, part := range rt.Union {
		if len(part.Fields) > 0 {
			return part.Fields
		}
	}
	return nil
}

// FieldsAt follows path, one key after another, into the shapes of fields.
func FieldsAt(fields []ShapeEntry, path []string) []ShapeEntry {
	for _, key := range path {
		i := slices.IndexFunc(fields, func(f ShapeEntry) bool { return f.Key == key })
		if i < 0 {
			return nil
		}
		fields = fields[i].Type.ShapeFields()
	}
	return fields
}
