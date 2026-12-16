package container

import (
	"maps"
	"slices"
	"testing"
)

const sendmailMailer = "<?php\nnamespace App\\Mail;\nuse App\\Contract\\MailerInterface;\nclass ASendmailMailer implements MailerInterface {}\n"

func withEnvironment(dotenv string, files map[string]string) map[string]string {
	files = maps.Clone(files)
	if dotenv != "" {
		files[".env"] = dotenv
	}
	return files
}

func TestAsAliasWhenFollowsTheEnvironment(t *testing.T) {
	for name, tc := range map[string]struct {
		dotenv string
		attr   string
		bound  bool
	}{
		"named when, default dev":         {"", "#[AsAlias(MailerInterface::class, when: 'dev')]", true},
		"named when, another env":         {"", "#[AsAlias(MailerInterface::class, when: 'test')]", false},
		"positional when":                 {"", "#[AsAlias(MailerInterface::class, false, 'dev')]", true},
		"a list including the env":        {"", "#[AsAlias(MailerInterface::class, when: ['dev', 'prod'])]", true},
		"a list from .env":                {"APP_ENV=prod\n", "#[AsAlias(MailerInterface::class, when: ['dev', 'test'])]", false},
		"the env from .env":               {"APP_ENV=prod\n", "#[AsAlias(MailerInterface::class, when: ['dev', 'prod'])]", true},
		"an empty list":                   {"APP_ENV=prod\n", "#[AsAlias(MailerInterface::class, when: [])]", true},
		"a when that isn't a literal":     {"", "#[AsAlias(MailerInterface::class, when: self::ENVS)]", false},
		"an env that can't be told":       {"APP_ENV=${DEPLOY_ENV}\n", "#[AsAlias(MailerInterface::class, when: 'dev')]", false},
		"no when, env that can't be told": {"APP_ENV=${DEPLOY_ENV}\n", "#[AsAlias(MailerInterface::class)]", true},
	} {
		t.Run(name, func(t *testing.T) {
			ca, _ := symfonyProject(t, withEnvironment(tc.dotenv, map[string]string{
				"src/Mail/ASendmailMailer.php": sendmailMailer,
				"src/Mail/SmtpMailer.php":      smtpMailerWith + tc.attr + "\nclass SmtpMailer implements MailerInterface {}\n",
			}))
			want := `App\Mail\ASendmailMailer`
			if tc.bound {
				want = `App\Mail\SmtpMailer`
			}
			if got := resolvedConcrete(ca, `App\Contract\MailerInterface`); got != want {
				t.Errorf("MailerInterface resolves to %q, want %q", got, want)
			}
		})
	}
}

func TestWhenAttributesRegisterAClassOnlyInTheirEnvironments(t *testing.T) {
	const header = "<?php\nnamespace App\\Mail;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\When;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\WhenNot;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\AsAlias;\nuse App\\Contract\\MailerInterface;\n"
	for name, tc := range map[string]struct {
		dotenv string
		attrs  string
		bound  bool
	}{
		"no attribute":                {"", "", true},
		"When another env":            {"", "#[When('prod')]", false},
		"When the env":                {"APP_ENV=prod\n", "#[When(env: 'prod')]", true},
		"one of several When":         {"", "#[When('prod')]\n#[When('dev')]", true},
		"WhenNot the env":             {"", "#[WhenNot('dev')]", false},
		"WhenNot another env":         {"APP_ENV=prod\n", "#[WhenNot('dev')]", true},
		"When and WhenNot":            {"", "#[When('dev')]\n#[WhenNot('prod')]", false},
		"a When that isn't a literal": {"", "#[When(self::ENV)]", false},
		"another library's When":      {"", "#[\\App\\Attribute\\When('prod')]", true},
		"fully qualified When":        {"", "#[\\Symfony\\Component\\DependencyInjection\\Attribute\\When('prod')]", false},
		"an env that can't be told":   {"APP_ENV=${DEPLOY_ENV}\n", "#[When('dev')]", false},
	} {
		t.Run(name, func(t *testing.T) {
			ca, _ := symfonyProject(t, withEnvironment(tc.dotenv, map[string]string{
				"src/Mail/SmtpMailer.php": header + tc.attrs + "\n#[AsAlias(id: 'app.mailer')]\nclass SmtpMailer implements MailerInterface {}\nclass Unconditional {}\n",
			}))
			if ca.LookupBinding(`App\Mail\Unconditional`) == nil {
				t.Error("a class without attributes in the same file is bound")
			}
			if got := ca.LookupBinding(`App\Mail\SmtpMailer`) != nil; got != tc.bound {
				t.Errorf("SmtpMailer bound = %v, want %v", got, tc.bound)
			}
			if got := ca.LookupBinding("app.mailer") != nil; got != tc.bound {
				t.Errorf("its #[AsAlias] bound = %v, want %v", got, tc.bound)
			}
			want := ""
			if tc.bound {
				want = `App\Mail\SmtpMailer`
			}
			if got := resolvedConcrete(ca, `App\Contract\MailerInterface`); got != want {
				t.Errorf("MailerInterface resolves to %q, want %q", got, want)
			}
		})
	}
}

func TestServicesYAMLWhenBlocksApplyInTheirEnvironment(t *testing.T) {
	const services = `parameters:
    locale: en
services:
    app.mailer:
        class: App\Mail\SmtpMailer
when@dev:
    parameters:
        debug: true
    services:
        app.mailer:
            class: App\Mail\DebugMailer
        app.profiler:
            class: App\Profiler
when@prod:
    services:
        app.cache:
            class: App\Cache
"when@test":
    services:
        app.mailer: '@app.null_mailer'
`
	for env, want := range map[string]map[string]string{
		"":     {"app.mailer": `App\Mail\DebugMailer`, "app.profiler": `App\Profiler`, "app.cache": ""},
		"prod": {"app.mailer": `App\Mail\SmtpMailer`, "app.profiler": "", "app.cache": `App\Cache`},
		"test": {"app.mailer": "app.null_mailer", "app.profiler": "", "app.cache": ""},
	} {
		t.Run(env, func(t *testing.T) {
			dotenv := ""
			if env != "" {
				dotenv = "APP_ENV=" + env + "\n"
			}
			ca, _ := symfonyProject(t, withEnvironment(dotenv, map[string]string{"config/services.yaml": services}))
			for id, concrete := range want {
				if got := resolvedConcrete(ca, id); got != concrete {
					t.Errorf("%s resolves to %q, want %q", id, got, concrete)
				}
			}
		})
	}
}

func TestPHPConfigOfAnotherEnvironmentIsNotRead(t *testing.T) {
	const preamble = "<?php\nnamespace Symfony\\Component\\DependencyInjection\\Loader\\Configurator;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\When;\nuse Symfony\\Component\\DependencyInjection\\Attribute\\WhenNot;\n"
	set := func(id string) string {
		return "    $c->services()->set('" + id + "', 'App\\\\Service');\n"
	}
	ca, _ := symfonyProject(t, map[string]string{
		"config/services.php":           preamble + "return function (ContainerConfigurator $c) {\n" + set("app.always") + "};\n",
		"config/services_dev.php":       preamble + "return function (ContainerConfigurator $c) {\n" + set("app.services_dev") + "};\n",
		"config/services_prod.php":      preamble + "return function (ContainerConfigurator $c) {\n" + set("app.services_prod") + "};\n",
		"config/packages/mail.php":      preamble + "return function (ContainerConfigurator $c) {\n" + set("app.packages") + "};\n",
		"config/packages/dev/mail.php":  preamble + "return function (ContainerConfigurator $c) {\n" + set("app.packages_dev") + "};\n",
		"config/packages/prod/mail.php": preamble + "return function (ContainerConfigurator $c) {\n" + set("app.packages_prod") + "};\n",
		"config/packages/when_prod.php": preamble + "return #[When('prod')] function (ContainerConfigurator $c) {\n" + set("app.when_prod") + "};\n",
		"config/packages/when_dev.php":  preamble + "return #[When(env: 'dev')] static fn (ContainerConfigurator $c) =>\n" + set("app.when_dev") + ";\n",
		"config/packages/not_dev.php":   preamble + "return #[WhenNot('dev')] function (ContainerConfigurator $c) {\n" + set("app.not_dev") + "};\n",
		"config/packages/dev/prod.php":  preamble + "return #[When('prod')] function (ContainerConfigurator $c) {\n" + set("app.dev_and_prod") + "};\n",
	})
	for id, bound := range map[string]bool{
		"app.always":        true,
		"app.services_dev":  true,
		"app.services_prod": false,
		"app.packages":      true,
		"app.packages_dev":  true,
		"app.packages_prod": false,
		"app.when_prod":     false,
		"app.when_dev":      true,
		"app.not_dev":       false,
		"app.dev_and_prod":  false,
	} {
		if got := ca.LookupBinding(id) != nil; got != bound {
			t.Errorf("%s bound = %v, want %v", id, got, bound)
		}
	}
}

func TestChangingADotenvFileRebuildsForTheNewEnvironment(t *testing.T) {
	ca, root := symfonyProject(t, map[string]string{
		".env":                    "APP_ENV=dev\n",
		"src/Mail/SmtpMailer.php": smtpMailerWith + "#[AsAlias(id: 'app.mailer', when: 'prod')]\nclass SmtpMailer {}\n",
	})
	if ca.LookupBinding("app.mailer") != nil {
		t.Fatal("the prod alias is not bound in dev")
	}
	nested := writeProjectFile(t, root, "src/.env.local", "APP_ENV=prod\n")
	if err := ca.Update(nested); err != nil {
		t.Fatal(err)
	}
	if ca.LookupBinding("app.mailer") != nil {
		t.Error("a .env.local outside the project root changes nothing")
	}
	local := writeProjectFile(t, root, ".env.local", "APP_ENV=prod\n")
	if err := ca.Update(local); err != nil {
		t.Fatal(err)
	}
	if ca.LookupBinding("app.mailer") == nil {
		t.Error("the prod alias is bound once .env.local selects prod")
	}
}

// runInEnvironments builds the project once per environment ("" is the
// default, dev) and checks what each service id resolves to ("" for unbound).
func runInEnvironments(t *testing.T, files map[string]string, want map[string]map[string]string) {
	t.Helper()
	for env, ids := range want {
		t.Run(cmpOr(env, "default"), func(t *testing.T) {
			dotenv := ""
			if env != "" {
				dotenv = "APP_ENV=" + env + "\n"
			}
			ca, _ := symfonyProject(t, withEnvironment(dotenv, files))
			for id, concrete := range ids {
				if got := resolvedConcrete(ca, id); got != concrete {
					t.Errorf("%s resolves to %q, want %q", id, got, concrete)
				}
			}
		})
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func TestServicesEnvYAMLAppliesInItsEnvironment(t *testing.T) {
	runInEnvironments(t, map[string]string{
		"config/services.yaml": "services:\n    app.mailer:\n        class: App\\Mail\\SmtpMailer\n",
		"config/services_dev.yaml": `services:
    App\Contract\MailerInterface: '@app.mailer'
    app.mailer:
        class: App\Mail\DebugMailer
when@prod:
    services:
        app.never:
            class: App\Never
`,
		"config/services_test.yml":          "services:\n    app.mailer:\n        class: App\\Mail\\NullMailer\n",
		"config/packages/services_dev.yaml": "services:\n    app.package:\n        class: App\\Package\n",
	}, map[string]map[string]string{
		"":     {"app.mailer": `App\Mail\DebugMailer`, `App\Contract\MailerInterface`: `App\Mail\DebugMailer`, "app.never": "", "app.package": ""},
		"prod": {"app.mailer": `App\Mail\SmtpMailer`, `App\Contract\MailerInterface`: "", "app.never": ""},
		"test": {"app.mailer": `App\Mail\NullMailer`, `App\Contract\MailerInterface`: ""},
	})
}

func TestPHPArrayConfigWhenKeysApplyInTheirEnvironment(t *testing.T) {
	const services = `<?php
namespace Symfony\Component\DependencyInjection\Loader\Configurator;

use App\Contract\MailerInterface;
use App\Mail\DebugMailer;

return App::config([
    'when@dev' => [
        'services' => [
            'app.mailer' => ['class' => DebugMailer::class],
            MailerInterface::class => '@app.mailer',
        ],
    ],
    'services' => [
        '_defaults' => ['autowire' => true],
        'App\\' => ['resource' => '../src/'],
        'app.mailer' => ['class' => 'App\Mail\SmtpMailer', 'shared' => false],
        'app.cache' => null,
    ],
    'when@test' => [
        'services' => [
            'app.mailer' => service('app.null_mailer'),
        ],
    ],
]);
`
	runInEnvironments(t, map[string]string{"config/services.php": services}, map[string]map[string]string{
		"":     {"app.mailer": `App\Mail\DebugMailer`, `App\Contract\MailerInterface`: `App\Mail\DebugMailer`, "app.cache": "app.cache"},
		"prod": {"app.mailer": `App\Mail\SmtpMailer`, `App\Contract\MailerInterface`: "", "app.cache": "app.cache"},
		"test": {"app.mailer": "app.null_mailer", `App\Contract\MailerInterface`: ""},
	})
}

func TestBareArrayConfigIsRead(t *testing.T) {
	ca, _ := symfonyProject(t, map[string]string{
		"config/services.php": "<?php\nreturn [\n    'services' => [\n        'app.mailer' => ['alias' => 'app.smtp'],\n    ],\n    'when@prod' => ['services' => ['app.prod' => null]],\n];\n",
	})
	if got := resolvedConcrete(ca, "app.mailer"); got != "app.smtp" {
		t.Errorf("app.mailer resolves to %q, want app.smtp", got)
	}
	if ca.LookupBinding("app.prod") != nil {
		t.Error("app.prod is bound in dev")
	}
}

func TestConfiguratorEnvBlocksApplyInTheirEnvironment(t *testing.T) {
	const services = `<?php
namespace Symfony\Component\DependencyInjection\Loader\Configurator;

return function (ContainerConfigurator $container) {
    $services = $container->services();
    $services->set('app.mailer', 'App\Mail\SmtpMailer');
    if ('dev' === $container->env()) {
        $services->set('app.mailer', 'App\Mail\DebugMailer');
        $services->alias('App\Contract\MailerInterface', 'app.mailer');
    } elseif ($container->env() == 'test') {
        $services->set('app.mailer', 'App\Mail\NullMailer');
    } else {
        $services->set('app.otherwise', 'App\Otherwise');
    }
    if ($container->env() !== 'prod') {
        $services->set('app.not_prod', 'App\NotProd');
    }
    if (in_array($container->env(), ['dev', 'test'], true)) {
        $services->set('app.dev_or_test', 'App\DevOrTest');
        if (!($container->env() === 'test')) {
            $services->set('app.nested_dev', 'App\NestedDev');
        }
    }
    if ($container->env() === 'test' || $container->env() === 'prod') {
        $services->set('app.test_or_prod', 'App\TestOrProd');
    }
    if ($container->env() === $container->getParameter('env')) {
        $services->set('app.unreadable', 'App\Unreadable');
    } else {
        $services->set('app.after_unreadable', 'App\AfterUnreadable');
    }
    if (true) {
        $services->set('app.unrelated', 'App\Unrelated');
    }
};
`
	runInEnvironments(t, map[string]string{"config/services.php": services}, map[string]map[string]string{
		"": {
			"app.mailer": `App\Mail\DebugMailer`, `App\Contract\MailerInterface`: `App\Mail\DebugMailer`,
			"app.otherwise": "", "app.not_prod": `App\NotProd`, "app.dev_or_test": `App\DevOrTest`,
			"app.nested_dev": `App\NestedDev`, "app.test_or_prod": "", "app.unreadable": "",
			"app.after_unreadable": "", "app.unrelated": `App\Unrelated`,
		},
		"test": {
			"app.mailer": `App\Mail\NullMailer`, `App\Contract\MailerInterface`: "", "app.otherwise": "",
			"app.dev_or_test": `App\DevOrTest`, "app.nested_dev": "", "app.test_or_prod": `App\TestOrProd`,
		},
		"prod": {
			"app.mailer": `App\Mail\SmtpMailer`, "app.otherwise": `App\Otherwise`, "app.not_prod": "",
			"app.dev_or_test": "", "app.test_or_prod": `App\TestOrProd`, "app.unrelated": `App\Unrelated`,
		},
	})
}

func TestArrayConfigServiceOptions(t *testing.T) {
	ca, _ := symfonyProject(t, map[string]string{
		"config/services.php": `<?php
return [
    'services' => [
        'app.unshared' => ['class' => 'App\Unshared', 'shared' => false, 'tags' => ['app.handler', ['name' => 'ignored'], 'kernel.reset']],
        'app.shared' => ['class' => 'App\Shared', 'shared' => \true],
        'app.unread_shared' => ['class' => 'App\Unread', 'shared' => 'yes'],
        'app.alias' => ['alias' => '@app.shared'],
        'app.ref' => ref('app.shared'),
        'app.unknown_call' => factory('app.shared'),
        0 => ['class' => 'App\NoId'],
    ],
];
`,
	})
	unshared := ca.LookupBinding("app.unshared")
	if unshared == nil || unshared.Singleton || !slices.Equal(unshared.Tags, []string{"app.handler", "kernel.reset"}) {
		t.Errorf("app.unshared = %+v, want unshared with tags app.handler and kernel.reset", unshared)
	}
	if shared := ca.LookupBinding("app.shared"); shared == nil || !shared.Singleton {
		t.Errorf("app.shared = %+v, want shared", shared)
	}
	if unread := ca.LookupBinding("app.unread_shared"); unread == nil || !unread.Singleton {
		t.Errorf("app.unread_shared = %+v, want the default, shared", unread)
	}
	for id, concrete := range map[string]string{"app.alias": `App\Shared`, "app.ref": `App\Shared`, "app.unknown_call": "app.unknown_call"} {
		if got := resolvedConcrete(ca, id); got != concrete {
			t.Errorf("%s resolves to %q, want %q", id, got, concrete)
		}
	}
}

func TestConfiguratorEnvTestsThatCantBeRead(t *testing.T) {
	const services = `<?php
namespace Symfony\Component\DependencyInjection\Loader\Configurator;

return function (ContainerConfigurator $container) {
    $services = $container->services();
    if (in_array($container->env(), $envs)) {
        $services->set('app.variable_list', 'App\A');
    }
    if (in_array($container->env(), ['dev', ...$more])) {
        $services->set('app.unpacked', 'App\B');
    }
    if (in_array($container->env(), ['dev', $other])) {
        $services->set('app.variable_item', 'App\C');
    }
    if (in_array($container->env(), [])) {
        $services->set('app.empty', 'App\D');
    }
    if (in_array('dev', [$container->env()])) {
        $services->set('app.needle_not_env', 'App\E');
    }
    if ($container->env() === 'dev' || $container->env() !== 'prod') {
        $services->set('app.mixed_or', 'App\F');
    }
    if ($container->env() !== 'test' && $container->env() !== 'prod') {
        $services->set('app.neither', 'App\G');
    }
    if ($container->env() === 'test') {
        $services->set('app.test', 'App\H');
    } elseif ($container->env() === $other) {
        $services->set('app.unreadable_elseif', 'App\I');
    } elseif ($container->env() === 'dev') {
        $services->set('app.after_unreadable', 'App\J');
    }
};
`
	runInEnvironments(t, map[string]string{"config/services.php": services}, map[string]map[string]string{
		"": {
			"app.variable_list": "", "app.unpacked": "", "app.variable_item": "", "app.empty": "",
			"app.needle_not_env": "", "app.mixed_or": "", "app.neither": `App\G`, "app.test": "",
			"app.unreadable_elseif": "", "app.after_unreadable": "",
		},
		"test": {"app.neither": "", "app.test": `App\H`},
	})
}
