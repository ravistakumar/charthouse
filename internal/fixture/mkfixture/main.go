// Command mkfixture builds the acme-shop sample repository:
//
//	go run ./internal/fixture/mkfixture -out /tmp/acme
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/ravistakumar/charthouse/internal/fixture"
)

func main() {
	out := flag.String("out", "", "directory to create (must not exist or be empty)")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "usage: mkfixture -out DIR")
		os.Exit(2)
	}
	if err := fixture.BuildAt(*out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(*out)
}
