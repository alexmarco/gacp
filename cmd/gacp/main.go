// Command gacp is the GACP v0.1 client.
package main

import (
	"os"

	"github.com/alexmarco/gacp/internal/cli"
)

func main() {
	os.Exit(cli.Execute(os.Args[1:], os.Stdout, os.Stderr))
}
