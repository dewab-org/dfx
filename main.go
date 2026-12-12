// Command dfx reports filesystem usage across macOS and Linux.
//
// dfx exists because duf and dysk both get macOS wrong. duf's mount-point
// filters are broken, so it lists every APFS system volume; and both report
// statfs' container-wide usage for each volume in an APFS container, which
// makes their Used and Use% columns wrong on every volume of a Mac boot disk.
// See DESIGN.md.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/dewab-org/dfx/internal/cli"
)

// version is overridden at build time via -ldflags.
var version = "0.0.0-dev"

func main() {
	cmd := cli.NewRootCommand(version, os.Stdout, os.Stderr)
	if err := cmd.Execute(); err != nil {
		// A broken pipe is what happens when output is piped into head; it is
		// not an error worth reporting.
		if errors.Is(err, os.ErrClosed) {
			return
		}
		fmt.Fprintf(os.Stderr, "dfx: %v\n", err)
		os.Exit(1)
	}
}
