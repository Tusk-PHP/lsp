package symbols

import "testing"

func takenIndex(t *testing.T, source string) func(from, name string) string {
	t.Helper()
	idx := NewIndex()
	idx.RegisterBuiltins()
	idx.IndexFile("file:///taken.php", source)
	return func(from, name string) string {
		t.Helper()
		sym := idx.Lookup(from)
		if sym == nil {
			t.Fatalf("%s isn't indexed", from)
		}
		if taken := idx.NameTaken(sym, name); taken != nil {
			return taken.FQN
		}
		return ""
	}
}

type takenCase struct{ from, name, want string }

func checkTaken(t *testing.T, source string, cases []takenCase) {
	t.Helper()
	taken := takenIndex(t, source)
	for _, c := range cases {
		if got := taken(c.from, c.name); got != c.want {
			t.Errorf("%s to %s: taken by %q, want %q", c.from, c.name, got, c.want)
		}
	}
}

func TestNameTakenInTheClassOfAMember(t *testing.T) {
	checkTaken(t, `<?php
namespace App;
/**
 * @property int $documented
 * @method int counted()
 */
class Order {
    const TAX = 1;
    const FEE = 2;
    private int $net = 0;
    public int $Gross = 0;
    public function total() {}
    private function subTotal() {}
    public function __construct(private int $promoted) {}
}
enum Status {
    case Open;
    case Closed;
    const FIRST = self::Open;
    public function label() {}
}
`, []takenCase{
		{`App\Order::total`, "subTotal", `App\Order::subTotal`},
		{`App\Order::total`, "SUBTOTAL", `App\Order::subTotal`},
		{`App\Order::total`, "free", ""},
		{`App\Order::total`, "total", ""},
		{`App\Order::total`, "Total", ""},
		{`App\Order::total`, "net", ""},
		{`App\Order::total`, "TAX", ""},
		{`App\Order::$net`, "$Gross", `App\Order::$Gross`},
		{`App\Order::$net`, "Gross", `App\Order::$Gross`},
		{`App\Order::$net`, "gross", ""},
		{`App\Order::$net`, "net", ""},
		{`App\Order::$net`, "promoted", `App\Order::$promoted`},
		{`App\Order::$net`, "total", ""},
		{`App\Order::TAX`, "FEE", `App\Order::FEE`},
		{`App\Order::TAX`, "fee", ""},
		{`App\Order::TAX`, "total", ""},
		{`App\Status::Open`, "Closed", `App\Status::Closed`},
		{`App\Status::Open`, "FIRST", `App\Status::FIRST`},
		{`App\Status::FIRST`, "Closed", `App\Status::Closed`},
		{`App\Status::Open`, "label", ""},
		{`App\Status::label`, "cases", `App\Status::cases`},

		// PHPDoc declares nothing for PHP, but a tag can't take a name in use.
		{`App\Order::total`, "counted", ""},
		{`App\Order::$net`, "documented", ""},
		{`App\Order::counted`, "total", `App\Order::total`},
	})
}

func TestNameTakenAcrossTheHierarchyOfAMember(t *testing.T) {
	checkTaken(t, `<?php
namespace App;
interface Priced { const RATE = 1; public function price(); }
interface Taxed extends Priced { public function tax(); }
abstract class Base implements Taxed {
    protected int $id = 0;
    private int $secret = 0;
    protected function log() {}
    private function hidden() {}
}
class Order extends Base {
    const LIMIT = 1;
    public int $amount = 0;
    private int $own = 0;
    public function total() {}
    private function inner() {}
}
class Sale extends Order {
    private int $sold = 0;
    public function discount() {}
    private function quiet() {}
}
class FlashSale extends Sale { public function flash() {} }
class Refund extends Base { public function refund() {} }
class Failure extends \Exception { public function why() {} }
interface Rushed { public function rush(); }
abstract class Express extends Order implements Rushed {}
class Knot extends Loop { public function a() {} }
class Loop extends Knot { public function b() {} }
class Lost extends Missing { public function found() {} }
`, []takenCase{
		{`App\Order::total`, "log", `App\Base::log`},
		{`App\Order::total`, "tax", `App\Taxed::tax`},
		{`App\Order::total`, "price", `App\Priced::price`},
		{`App\Order::total`, "discount", `App\Sale::discount`},
		{`App\Order::total`, "flash", `App\FlashSale::flash`},
		{`App\Order::total`, "rush", `App\Rushed::rush`},
		{`App\Order::total`, "refund", ""},
		{`App\Order::LIMIT`, "RATE", `App\Priced::RATE`},
		{`App\Order::$amount`, "id", `App\Base::$id`},

		// A parent's private member isn't inherited, but a child can't
		// declare one less visible than what it inherits.
		{`App\Order::total`, "hidden", ""},
		{`App\Order::$amount`, "secret", ""},
		{`App\Order::total`, "quiet", `App\Sale::quiet`},
		{`App\Order::$amount`, "sold", `App\Sale::$sold`},
		{`App\Order::inner`, "discount", ""},
		{`App\Order::$own`, "sold", ""},
		{`App\Order::inner`, "log", `App\Base::log`},
		{`App\Order::inner`, "total", `App\Order::total`},

		// The rename changes the whole family, so all of it is checked.
		{`App\Priced::price`, "refund", `App\Refund::refund`},
		{`App\Failure::why`, "getMessage", `Exception::getMessage`},
		{`App\Knot::a`, "b", `App\Loop::b`},
		{`App\Lost::found`, "a", ""},
	})
}

func TestNameTakenThroughTraits(t *testing.T) {
	checkTaken(t, `<?php
namespace App;
trait Logs { private int $lines = 0; private function write() {} public function flush() {} }
trait Audits { use Logs; public function audit() {} }
trait Sends { public function send() {} private function pack() {} }
class Base { use Sends; }
class Order extends Base { use Audits; private int $n = 0; public function total() {} private function mine() {} }
class Sale extends Order { public function discount() {} }
trait Left { public function run() {} public function left() {} }
trait Right { public function run() {} public function right() {} }
class Both { use Left, Right { Left::run insteadof Right; Right::run as walk; } public function go() {} }
class Picky { use Left, Right { Left::run insteadof Right; Right::run insteadof Left; } public function go() {} }
trait Alone { public function solo() {} }
`, []takenCase{
		// A trait's private members are those of the class that uses it.
		{`App\Order::total`, "write", `App\Logs::write`},
		{`App\Order::$n`, "lines", `App\Logs::$lines`},
		{`App\Order::total`, "audit", `App\Audits::audit`},
		{`App\Order::total`, "send", `App\Sends::send`},
		{`App\Order::total`, "pack", ""},

		{`App\Logs::flush`, "total", `App\Order::total`},
		{`App\Logs::flush`, "mine", `App\Order::mine`},
		{`App\Logs::flush`, "audit", `App\Audits::audit`},
		{`App\Logs::flush`, "send", `App\Sends::send`},
		{`App\Logs::flush`, "discount", `App\Sale::discount`},
		{`App\Logs::write`, "mine", `App\Order::mine`},
		{`App\Logs::write`, "discount", ""},
		{`App\Alone::solo`, "total", ""},

		{`App\Left::left`, "right", `App\Right::right`},
		{`App\Both::go`, "walk", `App\Both::walk`},
		{`App\Both::go`, "run", `App\Left::run`},
		{`App\Picky::go`, "run", ""},
		{`App\Right::run`, "go", ""},
	})
}

func TestNameTakenInANamespace(t *testing.T) {
	checkTaken(t, `<?php
namespace App {
    class Order {}
    interface Invoice {}
    trait Printable {}
    enum Status {}
    function order_total() {}
    function Twice() {}
    const LIMIT = 1;
    const RATE = 2;
    class Twice {}
    const Twice = 3;
}
namespace Other { class Elsewhere {} function away() {} const FAR = 1; }
namespace {
    class Plain {}
    function plain() {}
    const PLAIN = 1;
}
`, []takenCase{
		{`App\Order`, "Invoice", `App\Invoice`},
		{`App\Order`, "printable", `App\Printable`},
		{`App\Invoice`, "STATUS", `App\Status`},
		{`App\Order`, "ORDER", ""},
		{`App\Order`, "Order", ""},
		{`App\Order`, "Elsewhere", ""},
		{`App\Order`, "DateTime", ""},
		{`App\Order`, "order_total", ""},
		{`App\Order`, "LIMIT", ""},
		{`Plain`, "datetime", `DateTime`},

		{`App\order_total`, "Order", ""},
		{`App\order_total`, "away", ""},
		{`App\order_total`, "strlen", ""},
		{`plain`, "STRLEN", `strlen`},

		{`App\LIMIT`, "RATE", `App\RATE`},
		{`App\LIMIT`, "rate", ""},
		{`App\LIMIT`, "Order", ""},
		{`App\LIMIT`, "E_ALL", ""},
		{`PLAIN`, "E_ALL", `E_ALL`},

		// A class, a function and a constant of one name are three things.
		{`App\Order`, "Twice", `App\Twice`},
		{`App\order_total`, "twice", `App\Twice`},
		{`App\LIMIT`, "Twice", `App\Twice`},
	})
}

// A class a framework would write isn't in the way of a real one.
func TestNameTakenIgnoresGeneratedClasses(t *testing.T) {
	idx := NewIndex()
	idx.IndexFile("file:///a.php", "<?php\nnamespace App;\nclass Order {}\n")
	idx.IndexFileWithSource("file:///b.php", "<?php\nnamespace App;\nclass OrderFactory {}\n", SourceGenerated)
	if taken := idx.NameTaken(idx.Lookup(`App\Order`), "OrderFactory"); taken != nil {
		t.Errorf("taken by %s", taken.FQN)
	}
}
