// SPDX-License-Identifier: MIT

//go:build ignore

// Command setgc marks a bundle as supporting Objective-C garbage collection.
// lld leaves out that mark even if every object file has it. Only use it on code
// compiled with -fobjc-gc.
package main

import (
	"debug/macho"
	"encoding/binary"
	"log"
	"os"
)

func main() {
	log.SetFlags(0)
	f, err := macho.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	s := f.Section("__objc_imageinfo")
	if s == nil || s.Size != 8 {
		log.Fatal("setgc: no image info")
	}
	b, err := s.Data()
	if err != nil {
		log.Fatal(err)
	}
	f.Close()
	const supportsGC = 1 << 1
	binary.LittleEndian.PutUint32(b[4:], binary.LittleEndian.Uint32(b[4:])|supportsGC)
	w, err := os.OpenFile(os.Args[1], os.O_WRONLY, 0)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := w.WriteAt(b, int64(s.Offset)); err != nil {
		log.Fatal(err)
	}
	if err := w.Close(); err != nil {
		log.Fatal(err)
	}
}
