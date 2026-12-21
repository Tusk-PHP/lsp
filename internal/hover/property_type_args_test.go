package hover

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

// A property read shows the type arguments its type has where it is read,
// here from the constructor's @param, not only its declared class.
func TestHoverPropertyShowsTypeArguments(t *testing.T) {
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///vendor/Repository.php", "<?php\n/** @template T */\nclass Repository {}\nclass Item {}\n")
	source := `<?php
class Service {
    /**
     * @param Repository<Item> $items
     */
    public function __construct(private Repository $items, private Repository $plain) {}
    public function run() {
        $this->items;
        $this->plain;
    }
}
`
	idx.IndexFile("file:///app/Service.php", source)
	p := NewProvider(idx, nil, "")
	for line, want := range map[string]string{"$this->items;": "Repository<Item> $items", "$this->plain;": "Repository $plain"} {
		target := strings.TrimSuffix(strings.TrimPrefix(line, "$this->"), ";")
		h := p.GetHover("file:///app/Service.php", source, charPosOf(t, source, target, line))
		if h == nil || !strings.Contains(h.Contents.Value, want) {
			t.Errorf("%s: got %+v, want %q", line, h, want)
		}
	}
}
