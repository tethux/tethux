package main

import (
	"fmt"
	"os"

	"github.com/tethux/tethux/cmd/runtime"
)

func main() {
	if err := runtime.NewRootCmd().Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "tethux-runtime: %v\n", err)
		os.Exit(1)
	}
}
