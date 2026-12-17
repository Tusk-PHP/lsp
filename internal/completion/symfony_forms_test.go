package completion

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

const formFixture = `<?php
namespace Symfony\Component\Form {
    interface FormTypeInterface {}
    interface FormBuilderInterface { public function add($child, ?string $type = null, array $options = []): static; }
    abstract class AbstractType implements FormTypeInterface {
        public function getParent(): ?string { return null; }
    }
}
namespace App\Form {
    use Symfony\Component\Form\AbstractType;
    final class ColorType extends AbstractType {
        public function configureOptions($resolver): void {
            $resolver->setDefaults(['palette' => 'web', 'placeholder' => null]);
        }
    }
}
`

func TestSymfonyFormOptionCompletion(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///vendor/form.php", formFixture)
	src := `<?php
namespace App\Form;
use Symfony\Component\Form\FormBuilderInterface;
final class ProductType {
    public function buildForm(FormBuilderInterface $builder): void {
        $builder->add('color', ColorType::class, ['pal']);
        $builder->add('shade', ColorType::class, ['palette' => 'x', ]);
        $builder->add('tone', ColorType::class, ['palette' => 'pl']);
        $builder->add('other', \Vendor\UnindexedType::class, [$buil]);
    }
}
`
	uri := "file:///src/Form/ProductType.php"
	idx.IndexFile(uri, src)
	p := NewProvider(idx, container.NewContainerAnalyzer(idx, "/project", "symfony"), "symfony")
	p.SetSymfonyForms(frameworksymfony.NewFormTypes(idx, func(string) (string, error) { return formFixture, nil }))
	complete := func(anchor string) []protocol.CompletionItem {
		i := strings.Index(src, anchor) + len(anchor)
		pos := protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
		return p.GetCompletions(uri, src, pos)
	}
	items := complete("['pal")
	if len(items) != 1 || items[0].Label != "palette" || items[0].TextEdit == nil || items[0].TextEdit.NewText != "palette" || items[0].Detail != "ColorType option" {
		t.Errorf("a key being typed: got %+v", items)
	}
	items = complete("'palette' => 'x', ")
	if len(items) != 2 || items[0].TextEdit.NewText != "'palette' => " {
		t.Errorf("an empty key: got %+v", items)
	}
	if items := complete("UnindexedType::class, [$buil"); len(items) == 0 {
		t.Error("an array of a type whose options can't be read lost the other completions")
	}
	for _, it := range complete("'palette' => 'pl") {
		if it.Label == "palette" || it.Label == "placeholder" {
			t.Errorf("an option's value got option names: %+v", it)
		}
	}
}
