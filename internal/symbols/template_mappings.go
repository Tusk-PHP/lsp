package symbols

type TemplateMapping struct {
	Params  []string
	Methods map[string]string
}

func (idx *Index) SetTemplateMappings(mappings map[string]TemplateMapping) {
	idx.mu.Lock()
	idx.templateMappings = mappings
	idx.mu.Unlock()
}

// TemplateMappingOf returns the template mapping of class fqn. Its Params and
// Methods are shared, as resolving a call looks one up each time and Methods
// may be large: they are read-only.
func (idx *Index) TemplateMappingOf(fqn string) (TemplateMapping, bool) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	m, ok := idx.templateMappings[fqn]
	return m, ok
}
