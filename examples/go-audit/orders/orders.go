// Package orders prices the orders of a shop. It holds two mistakes for
// go-audit to find: one for go vet, one for staticcheck.
package orders

import (
	"errors"
	"fmt"
)

// Order is one line of a customer's basket.
type Order struct {
	SKU      string
	Quantity int
	Price    int
}

// Total is what the order costs.
func (o Order) Total() int {
	return o.Quantity * o.Price
}

// String describes the order for a log line.
func (o Order) String() string {
	// vet: the verb %d is given a string.
	return fmt.Sprintf("order of %d: %d pieces", o.SKU, o.Quantity)
}

// Validate reports why the order cannot be taken.
func (o Order) Validate() error {
	if o.Quantity <= 0 {
		// staticcheck: an error string is not capitalized.
		return errors.New("Quantity must be positive")
	}
	return nil
}
