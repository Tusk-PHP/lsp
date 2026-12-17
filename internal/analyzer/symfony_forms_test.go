package analyzer

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/container"
	frameworksymfony "github.com/Tusk-PHP/lsp/internal/framework/symfony"
	"github.com/Tusk-PHP/lsp/internal/protocol"
	"github.com/Tusk-PHP/lsp/internal/symbols"
)

func TestDefinitionSymfonyFormOption(t *testing.T) {
	const typeURI = "file:///project/src/Form/ColorType.php"
	types := `<?php
namespace Symfony\Component\Form {
    interface FormTypeInterface {}
    interface FormBuilderInterface {}
}
namespace App\Form {
    final class ColorType implements \Symfony\Component\Form\FormTypeInterface {
        public function configureOptions($resolver): void {
            $resolver->setDefaults(['palette' => 'web']);
        }
    }
}
`
	idx := symbols.NewIndex()
	idx.IndexFile(typeURI, types)
	const uri = "file:///project/src/Form/ProductType.php"
	src := `<?php
namespace App\Form;
use Symfony\Component\Form\FormBuilderInterface;
function build(FormBuilderInterface $builder) {
    $builder->add('color', ColorType::class, ['palette' => 'x', 'missing' => 1]);
}
`
	idx.IndexFile(uri, src)
	a := NewAnalyzer(idx, container.NewContainerAnalyzer(idx, "/project", "symfony"))
	a.SetSymfonyForms(frameworksymfony.NewFormTypes(idx, func(string) (string, error) { return types, nil }))
	at := func(anchor string) protocol.Position {
		i := strings.Index(src, anchor) + 2
		return protocol.Position{Line: strings.Count(src[:i], "\n"), Character: i - strings.LastIndex(src[:i], "\n") - 1}
	}
	if loc := a.FindDefinition(uri, src, at("'palette'")); loc == nil || loc.URI != typeURI || loc.Range.Start.Line != 8 {
		t.Errorf("palette: got %+v", loc)
	}
	if loc := a.FindDefinition(uri, src, at("'missing'")); loc != nil {
		t.Errorf("an option the type doesn't define: got %+v", loc)
	}
}
