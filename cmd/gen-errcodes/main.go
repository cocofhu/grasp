package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"

	"github.com/cocofhu/grasp/internal/apperr"
)

func main() {
	out := flag.String("out", "web/src/data/errorCodes.generated.json", "path to the error code manifest")
	check := flag.Bool("check", false, "verify that the existing manifest is up to date")
	flag.Parse()
	if err := generate(*out, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(path string, check bool) error {
	codes := apperr.Codes()
	slices.Sort(codes)
	for i := 1; i < len(codes); i++ {
		if codes[i] == codes[i-1] {
			return fmt.Errorf("duplicate error code %q", codes[i])
		}
	}
	data, err := json.MarshalIndent(codes, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if !check {
		return os.WriteFile(path, data, 0o644)
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(old, data) {
		return fmt.Errorf("%s is out of date, run go run ./cmd/gen-errcodes from the repository root", path)
	}
	return nil
}
