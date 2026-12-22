package analyzer

import (
	"strings"
	"testing"
)

const renameCollisionURI = "file:///price.php"

func TestRenameThatWouldMergeVariablesIsRefused(t *testing.T) {
	const price = `<?php
function price(int $base, int $fee): int {
    $total = $base * 2;
    $rate = 1;
    $round = function ($sum) use ($total, $rate) { return $sum + $total; };
    $each = fn($line) => $line + $rate;
    echo "${total}";
    preg_match('/a/', 'a', $found);
    return $total + $fee;
}
function other(int $unrelated): int { return $unrelated; }
class Order {
    public function __construct(private int $net, int $tax) { $sum = $net + $tax; }
    public function net(): int { return $this->net; }
}
class Sale extends Order {
    private int $tax = 0;
}
`
	a, read := setupRenameAnalyzer(map[string]string{renameCollisionURI: price})
	for _, c := range []struct{ at, newName, oldName, existing string }{
		{"$total = ", "fee", "$total", "$fee"},
		{"$total = ", "$fee", "$total", "$fee"},
		{"$fee;", "total", "$fee", "$total"},
		{"$base,", "fee", "$base", "$fee"},
		{"$total = ", "rate", "$total", "$rate"},
		{"$total = ", "found", "$total", "$found"},
		{"$total, $rate)", "rate", "$total", "$rate"},
		{"$total = ", "sum", "$total", "$sum"},
		{"$sum)", "total", "$sum", "$total"},
		{"$rate;\n    echo", "line", "$rate", "$line"},
		{"$line)", "rate", "$line", "$rate"},
		{`total}"`, "fee", "$total", "$fee"},
		{"$net, int", "tax", "$net", "$tax"},
		{"net; }", "tax", "$net", "$tax"},
		{"net; }", "$sum", "$net", "$sum"},
	} {
		edit, err := a.Rename(t.Context(), renameCollisionURI, price, positionOf(t, price, c.at), c.newName, read)
		if edit != nil || err == nil {
			t.Errorf("%q to %s: got %v, %v, want only an error", c.at, c.newName, edit, err)
			continue
		}
		if want := c.existing + " is already used in the scope of " + c.oldName + ": renaming would mix up the two variables"; err.Error() != want {
			t.Errorf("%q to %s: error %q, want %q", c.at, c.newName, err, want)
		}
	}

	for _, c := range []struct{ at, newName string }{
		{"$total = ", "other"},
		{"$total = ", "unrelated"},
		{"$total = ", "total"},
		{"$total = ", "line"},
		{"$base,", "sum"},
		{"$net, int", "net"},
		{"net; }", "total"},
		{"$tax = 0", "sum"},
	} {
		edit, err := a.Rename(t.Context(), renameCollisionURI, price, positionOf(t, price, c.at), c.newName, read)
		if err != nil || edit == nil {
			t.Errorf("%q to %s: got %v, %v, want edits", c.at, c.newName, edit, err)
		}
	}
}

func TestRenameChecksPromotedParametersOfTheWholeFamily(t *testing.T) {
	const parentURI, childURI = "file:///Base.php", "file:///Child.php"
	sources := map[string]string{
		parentURI: "<?php\nclass Base { protected int $net = 0; }\n",
		childURI:  "<?php\nclass Child extends Base { public function __construct(protected int $net, int $tax) {} }\n",
	}
	a, read := setupRenameAnalyzer(sources)
	at := positionOf(t, sources[parentURI], "$net")
	for _, newName := range []string{"tax", "this"} {
		if edit, err := a.Rename(t.Context(), parentURI, sources[parentURI], at, newName, read); edit != nil || err == nil {
			t.Errorf("to %s: got %v, %v, want only an error: the child's constructor can't have that parameter", newName, edit, err)
		}
	}
	edit, err := a.Rename(t.Context(), parentURI, sources[parentURI], at, "gross", read)
	if err != nil || edit == nil {
		t.Fatalf("got %v, %v, want edits", edit, err)
	}
	if got := applyEdits(sources[childURI], edit.Changes[childURI]); !strings.Contains(got, "protected int $gross, int $tax") {
		t.Errorf("the child's parameter is renamed too, got %s", got)
	}
}
