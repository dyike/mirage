// Command probe connects to a real server without a window; see package
// internal/probe.
package main

import (
	"log"
	"os"

	"github.com/dyike/mirage/internal/probe"
)

func main() {
	if err := probe.Run(os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}
