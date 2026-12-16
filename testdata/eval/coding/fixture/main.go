// Command fixture prints a small report.
package main

import (
	"fmt"

	"example.com/fixture/calc"
	"example.com/fixture/text"
)

func main() {
	// TODO: read the numbers from the command line
	fmt.Println(calc.Div(7, 2))
	fmt.Println(text.Sumary([]string{"calc", "text"}))
}
