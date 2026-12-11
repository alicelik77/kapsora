// seed is the local-only development fixture command.
package main

import (
	"fmt"
	"os"

	"github.com/celikbros/kapsora/internal/demo"
)

func main() {
	if err := demo.RunCLI(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}
