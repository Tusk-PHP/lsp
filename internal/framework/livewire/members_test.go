package livewire

import (
	"slices"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestTypesOfLivewiresOwnMembers(t *testing.T) {
	idx := indexOf(t, map[string]string{
		"file:///v/Component.php":       "<?php\nnamespace Livewire;\nabstract class Component {}\n",
		"file:///v/WithPagination.php":  "<?php\nnamespace Livewire;\ntrait WithPagination { use \\Livewire\\Features\\SupportPagination\\HandlesPagination; }\n",
		"file:///v/Handles.php":         "<?php\nnamespace Livewire\\Features\\SupportPagination;\ntrait HandlesPagination { public $paginators = []; public function getPage($pageName = 'page') {} public function nextPage() {} public function queryStringHandlesPagination() {} }\n",
		"file:///v/WithFileUploads.php": "<?php\nnamespace Livewire;\ntrait WithFileUploads { function _startUpload($name) {} }\n",
		"file:///v/Temporary.php":       "<?php\nnamespace Livewire\\Features\\SupportFileUploads;\nclass TemporaryUploadedFile { public function temporaryUrl() {} public function isPreviewable() {} public function getSize(): int {} }\n",
		"file:///app/Photos.php": `<?php
namespace App;
use Livewire\Attributes\Validate;
use Livewire\Attributes\Rule;
class Photos extends \Livewire\Component {
    use \Livewire\WithPagination, \Livewire\WithFileUploads;
    #[Validate('nullable|image|max:1024')] public $photo;
    #[Rule(['required', 'mimes:pdf,doc'])] public $paper;
    #[Validate(rule: 'file')] public $any;
    #[Validate('required')] public $title;
    #[Validate(['photos.*' => 'image'])] public $photos = [];
    #[Validate('image')] public ?string $path;
    /** @var string */
    #[Validate('image')] public $documented;
    #[Validate('image')] protected $hidden;
    public $plain;
}
`,
		"file:///app/Other.php": "<?php\nnamespace App;\nuse Livewire\\Attributes\\Validate;\nclass Other extends \\Livewire\\Component { #[Validate('image')] public $photo; }\n",
	})
	AddAllMembers(idx)
	const file = uploadedFile + "|null"
	for fqn, want := range map[string]string{
		pagesTrait + "::$paginators":     "array<string, int|string>",
		pagesTrait + "::getPage":         "int|string",
		uploadedFile + "::temporaryUrl":  "string",
		uploadedFile + "::isPreviewable": "bool",
		uploadedFile + "::getSize":       "int",
		`App\Photos::$photo`:             file,
		`App\Photos::$paper`:             file,
		`App\Photos::$any`:               file,
		`App\Photos::$title`:             "",
		`App\Photos::$photos`:            "",
		`App\Photos::$path`:              "?string",
		`App\Photos::$documented`:        "",
		`App\Photos::$hidden`:            "",
		`App\Photos::$plain`:             "",
		`App\Other::$photo`:              "", // without the trait
	} {
		m := idx.Lookup(fqn)
		if m == nil {
			t.Errorf("%s isn't indexed", fqn)
		} else if got := m.Type.Text() + m.ReturnType.Text(); got != want {
			t.Errorf("%s is %q, want %q", fqn, got, want)
		}
	}
	// A view calls the pages' actions, not what Livewire calls itself.
	var labels []string
	for _, item := range (offer{views: &Views{Index: idx}, class: `App\Photos`}).methods(func(m *symbols.Symbol) Item { return Item{Insert: m.Name} }) {
		labels = append(labels, item.Label)
	}
	slices.Sort(labels)
	if !slices.Equal(labels, []string{"getPage", "nextPage"}) {
		t.Errorf("actions: %v", labels)
	}
}
