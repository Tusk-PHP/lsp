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

func TestRenameToADeclaredNameIsRefused(t *testing.T) {
	const orderURI, saleURI, strayURI = "file:///Order.php", "file:///Sale.php", "file:///Stray.php"
	sources := map[string]string{
		orderURI: `<?php
namespace App;
trait Logs { private function write() {} }
class Order {
    use Logs;
    const TAX = 1;
    const FEE = 2;
    private int $net = 0;
    private int $gross = 0;
    public function total() { return $this->net + self::TAX; }
    public function subtotal() { return $this->total(); }
}
enum Status { case Open; case Closed; }
function price() {}
function cost() {}
const LOW = 1;
const HIGH = 2;
`,
		saleURI:  "<?php\nnamespace App;\nclass Sale extends Order { public function discount() {} }\nclass Plain { public function other() {} }\n",
		strayURI: "<?php\nnamespace App;\n(new Order)->total();\n",
	}
	a, read := setupRenameAnalyzer(sources)
	for _, c := range []struct{ uri, at, newName, why string }{
		{orderURI, "total() {", "subtotal", `total() can't be renamed: App\Order::subtotal() is already declared`},
		{orderURI, "total() {", "SubTotal", `total() can't be renamed: App\Order::subtotal() is already declared`},
		{orderURI, "total() {", "discount", `total() can't be renamed: App\Sale::discount() is already declared`},
		{orderURI, "total() {", "write", `total() can't be renamed: App\Logs::write() is already declared`},
		{strayURI, "total()", "subtotal", `total() can't be renamed: App\Order::subtotal() is already declared`},
		{orderURI, "$net =", "$gross", `$net can't be renamed: App\Order::$gross is already declared`},
		{orderURI, "net + ", "gross", `$net can't be renamed: App\Order::$gross is already declared`},
		{orderURI, "TAX =", "FEE", `TAX can't be renamed: App\Order::FEE is already declared`},
		{orderURI, "Open;", "Closed", `Open can't be renamed: App\Status::Closed is already declared`},
		{orderURI, "Order {", "sale", `Order can't be renamed: App\Sale is already declared`},
		{strayURI, "Order)", "Status", `Order can't be renamed: App\Status is already declared`},
		{orderURI, "price()", "Cost", `price() can't be renamed: App\cost() is already declared`},
		{orderURI, "LOW =", "HIGH", `LOW can't be renamed: App\HIGH is already declared`},

		{orderURI, "total() {", "Total", ""},
		{orderURI, "total() {", "other", ""},
		{orderURI, "total() {", "gross", ""},
		{orderURI, "$net =", "Gross", ""},
		{orderURI, "$net =", "total", ""},
		{orderURI, "TAX =", "Tax", ""},
		{orderURI, "Order {", "ORDER", ""},
		{orderURI, "Order {", "cost", ""},
		{orderURI, "price()", "Price", ""},
		{orderURI, "price()", "Sale", ""},
		{orderURI, "LOW =", "High", ""},
	} {
		edit, err := a.Rename(t.Context(), c.uri, sources[c.uri], positionOf(t, sources[c.uri], c.at), c.newName, read)
		if c.why == "" && (err != nil || edit == nil) || c.why != "" && (edit != nil || err == nil || err.Error() != c.why) {
			t.Errorf("%q to %s: got %v, %v, want %q", c.at, c.newName, edit, err, c.why)
		}
	}
}
