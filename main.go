// Firebreak — cut Fire OS loose from Amazon's telemetry.
//
// A privacy-first, verification-first CLI for de-Amazoning Fire TV devices
// over ADB, and for twinning one set-up Stick onto another.
package main

import (
	"os"

	"github.com/keeeaaan/firebreak/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
