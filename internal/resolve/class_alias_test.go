package resolve

import "testing"

func TestTypesThroughAClassAlias(t *testing.T) {
	src := `<?php
namespace App;
class User {}
/** @template T */
class Bag {
    /** @return T */
    public function first() {}
}
class_alias(Bag::class, 'App\Sack');
/** @extends Sack<User> */
class Users extends Sack {}
class Loose {
    /** @param Sack<User> $sack */
    public function run(Users $users, Sack $sack): void {
        echo $users; // here
    }
}
`
	r, _ := fixtureAt(t, src, "here")
	if got := r.ResolveClassName(`\App\Sack`, nil); got != `\App\Sack` {
		t.Errorf("without a file a name stays as written: %q", got)
	}
	user := []ResolvedType{{FQN: `App\User`}}
	for _, c := range []struct {
		class, ancestor string
		args            []ResolvedType
		want            string
		ok              bool
	}{
		{`App\Users`, `App\Bag`, nil, `App\User`, true},
		{`App\Users`, `App\Sack`, nil, `App\User`, true},
		{`App\Sack`, `App\Bag`, user, `App\User`, true},
		{`App\Bag`, `App\Sack`, user, `App\User`, true},
		{`App\User`, `App\Sack`, nil, "", false},
	} {
		args, ok := r.AncestorTypeArgs(c.class, c.args, c.ancestor)
		got := ""
		if len(args) == 1 {
			got = args[0].FQN
		}
		if ok != c.ok || got != c.want {
			t.Errorf("AncestorTypeArgs(%s, %s) = %v, %v", c.class, c.ancestor, args, ok)
		}
	}
	if m := r.FindMember(`App\Users`, "first"); m == nil || m.ParentFQN != `App\Bag` {
		t.Errorf("Users::first = %+v", m)
	}
}
