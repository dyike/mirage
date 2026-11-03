//go:build (linux && !android) || (darwin && !ios)

package main

import (
	"fmt"
	"github.com/dyike/mirage/internal/sessionagent"
	"os"
)

func main() {
	if err := sessionagent.Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
