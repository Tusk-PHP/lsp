package container

import (
	"testing"

	"github.com/Tusk-PHP/lsp/internal/parser"
	"github.com/Tusk-PHP/lsp/internal/resolve"
	"github.com/Tusk-PHP/lsp/internal/symbols"
	"github.com/Tusk-PHP/parser/ast"
	"github.com/Tusk-PHP/parser/token"
)

const forwardingClasses = `<?php
namespace Illuminate\Contracts\Container { interface Container extends \Psr\Container\ContainerInterface { public function make($abstract, array $parameters = []); } }
namespace Psr\Container { interface ContainerInterface { public function get(string $id): mixed; public function has(string $id): bool; } }
namespace Illuminate\Container {
class Container implements \Illuminate\Contracts\Container\Container {
    /** @return static */ public static function getInstance() {}
    /** @return mixed */ public function make($abstract, array $parameters = []) {}
    public function get(string $id): mixed {}
    public function has(string $id): bool {}
}
}
namespace {
/**
 * @template TClass of object
 * @param string|class-string<TClass>|null $abstract
 * @return ($abstract is class-string<TClass> ? TClass : ($abstract is null ? \Illuminate\Container\Container : mixed))
 */
function app($abstract = null, array $parameters = []) {}
function service($id) { return app($id); }
}
namespace App {
use Illuminate\Container\Container;
use Psr\Container\ContainerInterface;
use App\Contracts\Sender as SenderContract;

class Mailer { public function send() {} }
class Repo {}
function local($id) { return \app($id); }

class Registry {
    public function make($name) { return $this->entries[$name]; }
    public function get($name) {}
}

abstract class Job {
    /** @var Container */
    protected $container;
    private ContainerInterface $psr;
    protected static ?Container $shared;
    private Registry $registry;
    private $untyped;

    /** @return mixed */
    protected function resolve($class) { return $this->container->make($class); }
    protected function withParameters(string $class, array $parameters = []): object { return $this->container->make($class, $parameters); }
    public function second(int $times, $class) { return $this->container->make($class); }
    public function chained($class) { return $this->resolve($class); }
    public function chainedTwice($class) { return $this->chained($class); }
    public static function byHelper($class) { return app($class); }
    public static function byInstance($class) { return Container::getInstance()->make($class); }
    public static function byShared($class) { return static::$shared->make($class); }
    public static function bySelf($class) { return self::byHelper($class); }
    public function byApp($class) { return app()->make($class); }
    public function byPrivate($id) { return $this->psr->get($id); }
    public function byFunction($id) { return service($id); }
    public function maybe($id) { return $this->psr->has($id) ? $this->psr->get($id) : null; }
    public function defaulted($id = 'mailer') { return app($id); }
    public function defaultedClass($id = SenderContract::class) { return app($id); }

    public function sender($id): Mailer { return app($id); }
    /** @return Repo */
    public function documented($id) { return app($id); }
    /**
     * @template T of object
     * @param class-string<T> $class
     * @return T
     */
    public function templated($class) { return app($class); }

    public function entry($name) { return $this->registry->make($name); }
    public function unknown($name) { return $this->untyped->make($name); }
    public function missing($name) { return $this->nothing->make($name); }
    public function has($name) { return $this->container->has($name); }
    public function ping($x) { return $this->pong($x); }
    public function pong($x) { return $this->ping($x); }
    public function resolveSender($x) { return $this->sender($x); }
    public function wrongParameter($name, $class) { return $this->second($class, 1); }
    public function middle($class) { return $this->second($class); }
}
class RedisJob extends Job {}
class OwnJob extends Job {
    protected function resolve($class) { return $this->make($class); }
    private function make($name) { return new Repo; }
}

trait ResolvesServices {
    public function fromTrait($class) { return app()->make($class); }
    public function fromHost($class) { return $this->app->make($class); }
}
class Host { use ResolvesServices; public Container $app; }
class Renamed { use ResolvesServices { fromTrait as service; } public Registry $app; }
}
namespace App\Contracts { interface Sender {} }
`

func forwardingProject(t *testing.T) *resolve.Engine {
	t.Helper()
	idx := symbols.NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///forwards.php", forwardingClasses)
	root := t.TempDir()
	writeProjectFile(t, root, "app/Providers/AppServiceProvider.php", "<?php\nnamespace App\\Providers;\nclass AppServiceProvider {\n    public function register() {\n        $this->app->bind('mailer', \\App\\Mailer::class);\n        $this->app->bind(\\App\\Contracts\\Sender::class, \\App\\Mailer::class);\n        $this->app->bind('closure.bound', function () { return 1; });\n    }\n}\n")
	ca := NewContainerAnalyzer(idx, root, "laravel")
	if err := ca.Analyze(); err != nil {
		t.Fatal(err)
	}
	return NewEngine(idx, ca)
}

// A method that only hands its argument to the container gives what the
// container gives for it, however it reaches the container.
func TestForwardingCallType(t *testing.T) {
	e := forwardingProject(t)
	const mailer, repo = `App\Mailer`, `App\Repo`
	for call, want := range map[string]string{
		`$job->resolve(Repo::class)`:                               repo,
		`$job->resolve('mailer')`:                                  mailer,
		`$job->resolve('App\Repo')`:                                repo,
		`$job->resolve(Contracts\Sender::class)`:                   mailer,
		`$job->withParameters(Repo::class, ['a' => 1])`:            repo,
		`$job->withParameters(parameters: [], class: Repo::class)`: repo,
		`$job->second(2, Repo::class)`:                             repo,
		`$job->chained('mailer')`:                                  mailer,
		`$job->chainedTwice('mailer')`:                             mailer,
		`Job::byHelper('mailer')`:                                  mailer,
		`RedisJob::byInstance('mailer')`:                           mailer,
		`Job::byShared('mailer')`:                                  mailer,
		`Job::bySelf('mailer')`:                                    mailer,
		`$job->byApp('mailer')`:                                    mailer,
		`(new RedisJob)->byPrivate('mailer')`:                      mailer,
		`$job->byFunction('mailer')`:                               mailer,
		`service('mailer')`:                                        mailer,
		`local('mailer')`:                                          mailer,
		`$job->maybe('mailer')`:                                    "?" + mailer,
		`$job->defaulted()`:                                        mailer,
		`$job->defaulted(Repo::class)`:                             repo,
		`$job->defaultedClass()`:                                   mailer,
		`(new Host)->fromTrait('mailer')`:                          mailer,
		`(new Host)->fromHost('mailer')`:                           mailer,
		`(new Renamed)->service('mailer')`:                         mailer,

		// A type of its own stays.
		`$job->sender('App\Repo')`:                 mailer,
		`$job->resolveSender('App\Repo')`:          "",
		`$job->documented('mailer')`:               repo,
		`$job->templated(Contracts\Sender::class)`: `App\Contracts\Sender`,

		// What the container isn't asked for, or can't be read.
		`$job->resolve('nothing')`:            "mixed",
		`$job->resolve('closure.bound')`:      "mixed",
		`$job->resolve($class)`:               "mixed",
		`$job->resolve(static::class)`:        "mixed",
		`$job->resolve(...$ids)`:              "mixed",
		`$job->resolve()`:                     "mixed",
		`$job->withParameters($class)`:        "object",
		`$job->entry('mailer')`:               "",
		`$job->unknown('mailer')`:             "",
		`$job->missing('mailer')`:             "",
		`$job->has('mailer')`:                 "",
		`$job->ping('mailer')`:                "",
		`$job->middle('mailer')`:              "",
		`$job->wrongParameter('a', 'mailer')`: "",
		`(new OwnJob)->resolve('mailer')`:     "mixed",
		`(new OwnJob)->chained('mailer')`:     "",
		`(new Renamed)->fromHost('mailer')`:   "",
	} {
		src := "<?php\nnamespace App;\nfunction run(Job $job, $class, $ids) {\n    return " + call + ";\n}\n"
		file, node := outerCall(t, src)
		if got := e.Resolver().NodeType(file, node).FullString(); got != want {
			t.Errorf("%s = %q, want %q", call, got, want)
		}
	}
}

func TestForwardedType(t *testing.T) {
	idx := symbols.NewIndex()
	idx.IndexFile("file:///a.php", "<?php\nclass Foo {}\nclass Drupal {}\n")
	drupal, laravel := NewContainerAnalyzer(idx, t.TempDir(), "drupal"), NewContainerAnalyzer(idx, t.TempDir(), "laravel")
	container := resolve.ResolvedType{FQN: `Psr\Container\ContainerInterface`}
	for _, c := range []struct {
		name  string
		ca    *ContainerAnalyzer
		owner resolve.ResolvedType
		call  string
		ok    bool
	}{
		{"container get", laravel, container, "GET", true},
		{"other method", laravel, container, "has", false},
		{"unknown receiver", laravel, resolve.ResolvedType{FQN: "Nope"}, "get", false},
		{"function", laravel, resolve.ResolvedType{}, "app", true},
		{"other function", laravel, resolve.ResolvedType{}, `App\app`, false},
		{"Drupal::service", drupal, resolve.ResolvedType{FQN: "Drupal"}, "service", true},
	} {
		if rt, ok := c.ca.ForwardedType(c.owner, c.call, "Foo"); ok != c.ok || ok && rt.FQN != "Foo" {
			t.Errorf("%s: %+v, %v", c.name, rt, ok)
		}
	}
}

// outerCall gives the call run() returns.
func outerCall(t *testing.T, src string) (*parser.FileNode, ast.Expr) {
	t.Helper()
	file := parser.ParseFile(src, token.Latest)
	var value ast.Expr
	ast.Walk(file.Tree, func(n ast.Node) bool {
		if ret, ok := n.(*ast.Return); ok {
			value = ret.Value
		}
		return true
	})
	if value == nil {
		t.Fatalf("no return in %q", src)
	}
	return file, value
}
