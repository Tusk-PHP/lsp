package lsp

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const forwardingJob = `<?php
namespace App\Jobs;
use Illuminate\Container\Container;

abstract class Job
{
    /** @var Container */
    protected $container;

    /** @return mixed */
    protected function resolve($class)
    {
        return $this->container->make($class);
    }
}
`

const forwardingCaller = `<?php
namespace App\Jobs;
use App\BatchRepository;
use App\Resolver;

class RedisJob extends Job
{
    public function fire(Resolver $resolver)
    {
        $batches = $this->resolve(BatchRepository::class);
        $other = $resolver->resolve(BatchRepository::class);
        $batches->find(1);
        $batches->nothing();
        $other->nothing();
    }
}
`

// A method that hands its argument to the container is typed as the container
// types it, as Laravel's Job::resolve() is (#347), while a resolve() of
// another kind isn't, and an edit that makes it do something else is followed.
func TestForwardingMethodsAreTypedByTheContainer(t *testing.T) {
	t.Parallel()
	const job, caller = "app/Jobs/Job.php", "app/Jobs/RedisJob.php"
	h, root := startWatchedProject(t, map[string]string{
		"composer.json":           `{"require": {"laravel/framework": "^12.0"}, "autoload": {"psr-4": {"App\\": "app/"}}}`,
		"artisan":                 "",
		"app/Container.php":       "<?php\nnamespace Illuminate\\Container;\nclass Container { /** @return mixed */ public function make($abstract, array $parameters = []) {} }\n",
		"app/BatchRepository.php": "<?php\nnamespace App;\nclass BatchRepository { public function find($id) {} }\n",
		"app/Resolver.php":        "<?php\nnamespace App;\nclass Resolver { private $made = []; public function resolve($name) { return $this->made[$name]; } }\n",
		job:                       forwardingJob,
		caller:                    forwardingCaller,
	}, watchingClient(), nil)
	h.await("indexing", h.server.mainFolder().settled)
	uri := h.open(filepath.Join(root, caller), forwardingCaller)
	hints := func() string {
		return responseText(h.readResponse(h.send("textDocument/inlayHint", map[string]interface{}{
			"textDocument": map[string]interface{}{"uri": uri},
			"range":        map[string]interface{}{"start": map[string]int{"line": 0}, "end": map[string]int{"line": 20}},
		})))
	}
	if got := hints(); strings.Count(got, "BatchRepository") != 1 {
		t.Errorf("inlay hints = %s, want one for the job's resolve()", got)
	}
	pos := posOf(t, forwardingCaller, "$batches->find", len("$batches->"))
	if got := h.at("textDocument/completion", uri, pos["line"].(int), pos["character"].(int)); !strings.Contains(got, `"find"`) {
		t.Errorf("completion = %s, want find", got)
	}
	unknown := func(n int) func([]map[string]interface{}) bool {
		return func(diags []map[string]interface{}) bool {
			found := 0
			for _, d := range diags {
				if d["code"] == "unknown-member" {
					found++
				}
			}
			return found == n
		}
	}
	h.awaitDiagnostics(uri, unknown(1))

	jobURI := h.open(filepath.Join(root, job), forwardingJob)
	h.edit(jobURI, 2, strings.Replace(forwardingJob, "$this->container->make($class)", "new $class($this)", 1))
	h.awaitDiagnostics(uri, unknown(0))
	for deadline := time.Now().Add(10 * time.Second); strings.Contains(hints(), "BatchRepository"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the hint outlives the method's call to the container")
		}
	}
}
