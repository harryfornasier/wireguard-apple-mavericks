// SPDX-License-Identifier: MIT

//go:build ignore

// Command checkmacho fails if a program needs anything that is not in the given
// list of symbols known to exist on OS X 10.9.
package main

import (
	"debug/macho"
	"log"
	"os"
	"strings"
)

func main() {
	log.SetFlags(0)
	f, err := macho.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	b, err := os.ReadFile(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	known := map[string]bool{}
	for _, s := range strings.Fields(string(b)) {
		known[s] = true
	}
	syms, err := f.ImportedSymbols()
	if err != nil || len(syms) == 0 {
		log.Fatal("checkmacho: cannot read imports: ", err)
	}
	bad := 0
	for _, s := range syms {
		if !known[s] {
			log.Printf("checkmacho: %s is not known to exist on 10.9", s)
			bad++
		}
	}
	if bad > 0 {
		os.Exit(1)
	}
	log.Printf("checkmacho: all %d imported symbols exist on 10.9", len(syms))
}
