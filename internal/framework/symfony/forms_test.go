package symfony

import (
	"strings"
	"testing"

	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/parser"
	"github.com/Tusk-PHP/parser/token"
)

// FormFixture is a small Symfony Form component and an app's form types.
var FormFixture = map[string]string{
	"file:///vendor/form/FormTypeInterface.php": `<?php
namespace Symfony\Component\Form;
interface FormTypeInterface {}
interface FormTypeExtensionInterface {}
interface FormBuilderInterface {}
interface FormFactoryInterface {}
interface FormInterface {}
`,
	"file:///vendor/form/AbstractType.php": `<?php
namespace Symfony\Component\Form;
use Symfony\Component\Form\Extension\Core\Type\FormType;
abstract class AbstractType implements FormTypeInterface {
    public function configureOptions($resolver): void {}
    public function getParent(): ?string { return FormType::class; }
}
abstract class AbstractTypeExtension implements FormTypeExtensionInterface {
    public function configureOptions($resolver): void {}
}
`,
	"file:///vendor/form/BaseType.php": `<?php
namespace Symfony\Component\Form\Extension\Core\Type;
use Symfony\Component\Form\AbstractType;
abstract class BaseType extends AbstractType {
    public function configureOptions($resolver): void {
        $resolver->setDefaults(['block_name' => null, 'disabled' => false, 'label' => null]);
    }
}
class FormType extends BaseType {
    public function configureOptions($resolver): void {
        parent::configureOptions($resolver);
        $resolver->setDefined(['action', 'method']);
        $resolver->setDefaults(['required' => true, 'data_class' => null]);
    }
    public function getParent(): ?string { return null; }
}
class TextType extends AbstractType {}
class ChoiceType extends AbstractType {
    public function configureOptions($resolver): void {
        $resolver->setDefaults(['choices' => [], 'multiple' => false])
            ->setRequired('choice_loader');
        $resolver->define('placeholder')->default(null);
        $resolver->setDefault('expanded', false);
    }
}
`,
	"file:///vendor/form/ValidatorExtension.php": `<?php
namespace Symfony\Component\Form\Extension\Validator\Type;
use Symfony\Component\Form\AbstractTypeExtension;
use Symfony\Component\Form\Extension\Core\Type\FormType;
class FormTypeValidatorExtension extends AbstractTypeExtension {
    public function configureOptions($resolver): void {
        $resolver->setDefaults(['constraints' => [], 'validation_groups' => null]);
    }
    public static function getExtendedTypes(): iterable { return [FormType::class]; }
}
`,
	"file:///src/Form/ColorType.php": `<?php
namespace App\Form;
use Symfony\Component\Form\AbstractType;
use Symfony\Component\Form\Extension\Core\Type\ChoiceType;
final class ColorType extends AbstractType {
    public function configureOptions($resolver): void {
        $resolver->setDefaults(['palette' => 'web', 'choices' => ['red']]);
    }
    public function getParent(): string { return ChoiceType::class; }
}
`,
}

func formIndex() (*symbols.Index, *FormTypes) {
	idx := symbols.NewIndex()
	for uri, src := range FormFixture {
		idx.IndexFile(uri, src)
	}
	read := func(uri string) (string, error) { return FormFixture[uri], nil }
	return idx, NewFormTypes(idx, read)
}

func optionNames(options []FormOption) string {
	names := make([]string, len(options))
	for i, o := range options {
		names[i] = o.Name
	}
	return strings.Join(names, " ")
}

func TestFormTypeOptions(t *testing.T) {
	idx, forms := formIndex()
	if got, want := optionNames(forms.Options(`App\Form\ColorType`)), "palette choices choice_loader multiple placeholder expanded action method required data_class block_name disabled label constraints validation_groups"; got != want {
		t.Errorf("ColorType:\n got %s\nwant %s", got, want)
	}
	if got := optionNames(forms.Options(`Symfony\Component\Form\Extension\Core\Type\TextType`)); !strings.HasPrefix(got, "action method required") || !strings.Contains(got, "constraints") {
		t.Errorf("TextType: got %s", got)
	}
	if got := forms.Options(`App\Missing`); got != nil {
		t.Errorf("a class that isn't a form type: got %v", got)
	}
	palette := forms.Options(`App\Form\ColorType`)[0]
	if palette.URI != "file:///src/Form/ColorType.php" || palette.Range.Start.Line != 6 || palette.Class != `App\Form\ColorType` {
		t.Errorf("palette's definition: %+v", palette)
	}

	FormFixture["file:///src/Form/ColorType.php"] = strings.Replace(FormFixture["file:///src/Form/ColorType.php"], "'palette'", "'shade'", 1)
	defer func() {
		FormFixture["file:///src/Form/ColorType.php"] = strings.Replace(FormFixture["file:///src/Form/ColorType.php"], "'shade'", "'palette'", 1)
	}()
	if got := optionNames(forms.Options(`App\Form\ColorType`)); !strings.HasPrefix(got, "palette") {
		t.Errorf("read again before the file changed: %s", got)
	}
	idx.IndexFile("file:///src/Form/ColorType.php", FormFixture["file:///src/Form/ColorType.php"])
	forms.UpdateFile("file:///src/Form/ColorType.php")
	if got := optionNames(forms.Options(`App\Form\ColorType`)); !strings.HasPrefix(got, "shade") {
		t.Errorf("after the file changed: %s", got)
	}
	forms.Invalidate()
	if got := optionNames(forms.Options(`App\Form\ColorType`)); !strings.HasPrefix(got, "shade") || !strings.Contains(got, "constraints") {
		t.Errorf("after Invalidate: %s", got)
	}

	// A type extension in a new file counts once that file is indexed.
	const help = "file:///src/Form/HelpExtension.php"
	FormFixture[help] = `<?php
namespace App\Form;
use Symfony\Component\Form\AbstractTypeExtension;
use Symfony\Component\Form\Extension\Core\Type\TextType;
final class HelpExtension extends AbstractTypeExtension {
    public function configureOptions($resolver): void { $resolver->setDefaults(['help_icon' => null]); }
    public static function getExtendedTypes(): iterable { return [TextType::class]; }
}
`
	defer delete(FormFixture, help)
	text := `Symfony\Component\Form\Extension\Core\Type\TextType`
	if strings.Contains(optionNames(forms.Options(text)), "help_icon") {
		t.Fatal("help_icon before the extension exists")
	}
	idx.IndexFile(help, FormFixture[help])
	forms.UpdateFile(help)
	if got := optionNames(forms.Options(text)); !strings.Contains(got, "help_icon") {
		t.Errorf("a new type extension's option is missing: %s", got)
	}

	var none *FormTypes
	none.UpdateFile("file:///x.php")
	none.Invalidate()
	if none.Options(`App\Form\ColorType`) != nil {
		t.Error("nil FormTypes gave options")
	}
}

func TestFormOptionsSkipWhatIsNotAnOption(t *testing.T) {
	src := `<?php
namespace App\Form;
final class OddType extends \Symfony\Component\Form\AbstractType {
    public function configureOptions($resolver): void {
        $resolver->setDefined([$dynamic, 'kept', '']);
        $resolver->setDefaults(compact('x'));
        $resolver->setNormalizer('kept', fn () => 1);
        $resolver->setDefault(self::NAME, 1);
    }
    public function getParent(): string { return self::class; }
}
`
	idx, _ := formIndex()
	idx.IndexFile("file:///src/Form/OddType.php", src)
	forms := NewFormTypes(idx, func(uri string) (string, error) {
		if uri == "file:///src/Form/OddType.php" {
			return src, nil
		}
		return FormFixture[uri], nil
	})
	if got := optionNames(forms.Options(`App\Form\OddType`)); got != "kept" {
		t.Errorf("got %q", got)
	}
}

func TestFormOptionsArg(t *testing.T) {
	idx, _ := formIndex()
	idx.IndexFile("file:///vendor/AbstractController.php", "<?php\nnamespace Symfony\\Bundle\\FrameworkBundle\\Controller;\nabstract class AbstractController {}\n")
	types := map[string]string{
		"$builder": `Symfony\Component\Form\FormBuilderInterface`,
		"$factory": `Symfony\Component\Form\FormFactoryInterface`,
		"$this":    `Symfony\Bundle\FrameworkBundle\Controller\AbstractController`,
		"$either":  `App\Other Symfony\Component\Form\FormBuilderInterface`,
	}
	for _, tc := range []struct{ src, want string }{
		{`$builder->add('color', ColorType::class, ['pal|']);`, `App\Form\ColorType`},
		{`$builder->add('color', ColorType::class, ['label' => 'x', |]);`, `App\Form\ColorType`},
		{`$either->add('color', ColorType::class, ['|']);`, `App\Form\ColorType`},
		{`$builder->create('color', ColorType::class, ['|']);`, `App\Form\ColorType`},
		{`$this->createForm(ColorType::class, null, ['|']);`, `App\Form\ColorType`},
		{`$this->createFormBuilder(null, ['|']);`, `Symfony\Component\Form\Extension\Core\Type\FormType`},
		{`$factory->create(ColorType::class, null, ['|']);`, `App\Form\ColorType`},
		{`$factory->createNamed('c', ColorType::class, null, ['|']);`, `App\Form\ColorType`},
		{`$builder->add('color', null, ['|']);`, ""},
		{`$builder->add('color', ColorType::class, ['label' => '|']);`, ""},
		{`$other->add('color', ColorType::class, ['|']);`, ""},
		{`$builder->add('color', ColorType::class, ['|'], 'x');`, `App\Form\ColorType`},
		{`$builder->add('color', ['|']);`, ""},
	} {
		at := strings.Index(tc.src, "|")
		src := "<?php\n" + tc.src[:at] + tc.src[at+1:]
		tree := parser.Parse(src, token.Latest)
		var got string
		if arg, ok := ast.ArrayKeyArgAt(tree, src, uint32(len("<?php\n")+at)); ok {
			receiverClasses := func(e ast.Expr) []string { return strings.Split(types[e.Bounds().Text(src)], " ") }
			resolve := func(name string) string { return `App\Form\` + name }
			got, _ = FormOptionsArg(idx, arg, receiverClasses, resolve)
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.src, got, tc.want)
		}
	}
}
