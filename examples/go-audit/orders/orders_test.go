package orders

import "testing"

func TestTotal(t *testing.T) {
	o := Order{SKU: "tea", Quantity: 3, Price: 450}
	if got := o.Total(); got != 1350 {
		// vet, with -tests: the verb %s is given an int.
		t.Errorf("Total() = %s, want 1350", got)
	}
}
