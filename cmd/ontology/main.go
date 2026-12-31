// Command ontology generates ontology/tags.json from ontology/canonical-tags.md.
//
//	go run ./cmd/ontology gen     # write tags.json
//	go run ./cmd/ontology check   # exit 1 if tags.json is stale
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"

	"github.com/no-emr/platform/internal/clinical"
)

func main() {
	src := flag.String("src", "ontology/canonical-tags.md", "canonical tag markdown")
	out := flag.String("out", "ontology/tags.json", "generated ontology JSON")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: ontology [-src path] [-out path] gen|check\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	md, err := os.ReadFile(*src)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read %s: %v\n", *src, err)
		os.Exit(1)
	}
	generated, err := clinical.GenerateOntologyJSON(md)
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate ontology: %v\n", err)
		os.Exit(1)
	}

	switch flag.Arg(0) {
	case "gen":
		if err := os.WriteFile(*out, generated, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", *out, err)
			os.Exit(1)
		}
		fmt.Printf("wrote %s\n", *out)
	case "check":
		current, err := os.ReadFile(*out)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s: %v\n", *out, err)
			os.Exit(1)
		}
		if !bytes.Equal(current, generated) {
			fmt.Fprintf(os.Stderr, "%s is stale; run: go run ./cmd/ontology gen\n", *out)
			os.Exit(1)
		}
		fmt.Printf("%s is up to date\n", *out)
	default:
		flag.Usage()
		os.Exit(2)
	}
}
