// Command dfx reports filesystem usage across macOS and Linux.
//
// dfx is designed to be aliased to df in interactive shells, which constrains
// the flag surface: -h MUST mean human-readable (as in df), never help. Help is
// --help only. See DESIGN.md.
package main

import (
	"flag"
	"fmt"
	"os"
)

// version is overridden at build time via -ldflags.
var version = "0.0.0-dev"

func main() {
	fs := flag.NewFlagSet("dfx", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	// df-compatible: -h is human-readable sizes, matching df(1).
	human := fs.Bool("h", false, "human-readable sizes (df-compatible); help is --help")
	showVersion := fs.Bool("version", false, "print version and exit")

	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}
	if *showVersion {
		fmt.Printf("dfx %s\n", version)
		return
	}

	_ = *human
	fmt.Fprintln(os.Stderr, "dfx: not implemented yet - see DESIGN.md")
	os.Exit(1)
}
