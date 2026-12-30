// Command manifestcheck validates module manifests.
//
//	go run github.com/fastygo/core/manifest/cmd/manifestcheck -root . design/modules/crm/manifest.json
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/fastygo/core/manifest"
)

func main() {
	root := flag.String("root", ".", "repository root that screen and schema paths are relative to")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: manifestcheck [-root dir] manifest.json...")
		os.Exit(2)
	}
	failed := false
	for _, f := range flag.Args() {
		errs := manifest.ValidateFile(f, *root)
		for _, err := range errs {
			fmt.Fprintf(os.Stderr, "%s: %v\n", f, err)
		}
		if len(errs) > 0 {
			failed = true
			continue
		}
		fmt.Printf("%s: ok\n", f)
	}
	if failed {
		os.Exit(1)
	}
}
