// Command gen-openapi prints the complete source contract for browser types.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/cocofhu/grasp/internal/openapi"
)

func main() {
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: gen-openapi [schema ...]")
	}
	flag.Parse()
	bundle, err := openapi.Repository(".")
	if err == nil && flag.NArg() > 0 {
		err = bundle.SelectSchemas(flag.Args())
	}
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(bundle.Document)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
