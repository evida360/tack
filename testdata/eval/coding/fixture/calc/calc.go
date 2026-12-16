// Package calc does arithmetic.
package calc

// Add returns a+b.
func Add(a, b float64) float64 { return a + b }

// Sub returns a-b.
func Sub(a, b float64) float64 { return a - b }

// Mul returns a*b.
func Mul(a, b float64) float64 { return a * b }

// Div returns a divided by b.
func Div(a, b float64) float64 {
	return float64(int(a/b*10)) / 10 // TODO: handle b == 0
}
