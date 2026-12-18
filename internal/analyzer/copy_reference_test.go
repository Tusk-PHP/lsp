package analyzer

import (
	"reflect"
	"strings"
	"testing"
)

func TestCopyReferenceFormatsEachKindOfSymbol(t *testing.T) {
	source := `<?php
namespace App\Billing;

enum Status: string {
    case Paid = 'paid';
}

class Invoice {
    const PREFIX = 'INV';
    public float $amount = 0.0;

    public function total(float $tax, int $count = 1): float {
        echo self::PREFIX, Status::Paid->value;
        return $this->amount;
    }
}

function format_money(float $amount): string { return ''; }

format_money(1.0);
`
	uri := "file:///app/Billing/Invoice.php"
	a, _ := setupRenameAnalyzer(map[string]string{uri: source})

	cases := []struct {
		name   string
		needle string
		want   []ReferenceVariant
	}{
		{"class", "Invoice {", []ReferenceVariant{
			{"FQN", `App\Billing\Invoice`},
			{"Short name", "Invoice"},
		}},
		{"property", "amount;", []ReferenceVariant{
			{"FQN::$property", `App\Billing\Invoice::$amount`},
			{"Short::$property", "Invoice::$amount"},
			{"FQN", `App\Billing\Invoice`},
			{"Short name", "Invoice"},
		}},
		{"class constant", "PREFIX, ", []ReferenceVariant{
			{"FQN::CONSTANT", `App\Billing\Invoice::PREFIX`},
			{"Short::CONSTANT", "Invoice::PREFIX"},
			{"FQN", `App\Billing\Invoice`},
			{"Short name", "Invoice"},
		}},
		{"enum case", "Paid->", []ReferenceVariant{
			{"FQN::CONSTANT", `App\Billing\Status::Paid`},
			{"Short::CONSTANT", "Status::Paid"},
			{"FQN", `App\Billing\Status`},
			{"Short name", "Status"},
		}},
		{"function", "format_money(1.0)", []ReferenceVariant{
			{"FQN", `App\Billing\format_money`},
			{"Short name", "format_money"},
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := a.CopyReference(uri, source, positionOf(t, source, c.needle))
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v\nwant %+v", got, c.want)
			}
		})
	}

	t.Run("method", func(t *testing.T) {
		got := a.CopyReference(uri, source, positionOf(t, source, "total("))
		if len(got) != 6 {
			t.Fatalf("got %+v, want six variants", got)
		}
		byLabel := map[string]string{}
		for _, v := range got {
			byLabel[v.Label] = v.Value
		}
		if byLabel["FQN::member()"] != `App\Billing\Invoice::total()` || byLabel["Short::member()"] != "Invoice::total()" {
			t.Errorf("call variants = %+v", got)
		}
		sig := byLabel["Short::member(signature)"]
		if !strings.HasPrefix(sig, "Invoice::total(") || !strings.Contains(sig, "$tax") || !strings.Contains(sig, "$count") || !strings.HasSuffix(sig, "): float") {
			t.Errorf("signature variant = %q, want Invoice::total(...): float", sig)
		}
		if byLabel["FQN::member(signature)"] != `App\Billing\`+sig {
			t.Errorf("FQN signature = %q, want the short one qualified", byLabel["FQN::member(signature)"])
		}
	})

	t.Run("nothing under the cursor", func(t *testing.T) {
		if got := a.CopyReference(uri, source, positionOf(t, source, "\n\nclass Invoice")); got != nil {
			t.Errorf("got %+v, want nil", got)
		}
	})
}
