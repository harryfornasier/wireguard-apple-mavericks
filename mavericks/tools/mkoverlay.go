// SPDX-License-Identifier: MIT

//go:build ignore

// Command mkoverlay writes a `go build -overlay` file that adapts the Go
// standard library to OS X 10.9. The installed toolchain is not modified.
// It fails if any of the expected source text is missing, so an unexpected Go
// version stops the build instead of producing a subtly broken program.
package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const goVersion = "go1.27.5" // the version these edits were checked against

type edit struct{ file, old, new string }

var edits = []edit{
	// clock_gettime is new in 10.12. gettimeofday fills {int64 sec; int32 usec};
	// the caller wants {int64 sec; int64 nsec}.
	{"runtime/sys_darwin.go",
		`//go:cgo_import_dynamic libc_clock_gettime clock_gettime "`,
		`//go:cgo_import_dynamic libc_gettimeofday gettimeofday "`},
	{"runtime/sys_darwin_amd64.s", `	MOVQ	DI, SI			// arg 2 timespec
	MOVL	$CLOCK_REALTIME, DI	// arg 1 clock_id
	CALL	libc_clock_gettime(SB)
	RET
`, `	MOVQ	DI, BX			// BX survives the call
	XORL	SI, SI			// arg 2 timezone
	CALL	libc_gettimeofday(SB)
	MOVLQSX	8(BX), AX
	IMULQ	$1000, AX
	MOVQ	AX, 8(BX)
	RET
`},
	// A workaround for a bug in macOS 13 and later, using a newer function.
	{"runtime/sys_darwin.go",
		"	if GOOS == \"darwin\" { // not ios\n		libcCall(unsafe.Pointer(abi.FuncPCABI0(osinit_hack_trampoline)), nil)\n	}\n	return\n",
		"	return\n"},
	// New in 10.10. Unused here (fdopendir, fstatat), or with a documented
	// fallback when it reports ENOSYS (faccessat).
	{"syscall/syscall_darwin.go",
		"func fdopendir(fd int) (dir uintptr, err error) {\n",
		"func fdopendir(fd int) (dir uintptr, err error) {\n	return 0, ENOSYS\n"},
	{"syscall/zsyscall_darwin_amd64.go",
		"func fstatat(fd int, path string, stat *Stat_t, flags int) (err error) {\n",
		"func fstatat(fd int, path string, stat *Stat_t, flags int) (err error) {\n	return ENOSYS\n"},
	{"internal/syscall/unix/faccessat_darwin.go",
		"func faccessat(dirfd int, path string, mode uint32, flags int) error {\n",
		"func faccessat(dirfd int, path string, mode uint32, flags int) error {\n	return syscall.ENOSYS\n"},
	// arc4random is only known to be a modern generator on macOS versions Go
	// supports; older ones used RC4. Take keys from the kernel instead.
	{"crypto/internal/sysrand/rand_arc4random.go",
		"	unix.ARC4Random(b)\n	return nil\n", "	return urandomRead(b)\n"},
	{"crypto/internal/sysrand/rand_arc4random.go",
		"import \"internal/syscall/unix\"\n", ""},
}

func main() {
	log.SetFlags(0)
	if runtime.Version() != goVersion {
		log.Fatalf("mkoverlay: need %s, have %s", goVersion, runtime.Version())
	}
	src := filepath.Join(os.Args[1], "src")
	out, err := filepath.Abs(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	text := map[string]string{}
	for _, e := range edits {
		if _, ok := text[e.file]; !ok {
			b, err := os.ReadFile(filepath.Join(src, e.file))
			if err != nil {
				log.Fatal(err)
			}
			text[e.file] = string(b)
		}
		if strings.Count(text[e.file], e.old) != 1 {
			log.Fatalf("mkoverlay: %s does not look as expected near %q", e.file, strings.TrimSpace(e.old))
		}
		text[e.file] = strings.Replace(text[e.file], e.old, e.new, 1)
	}
	replace := map[string]string{}
	for file, s := range text {
		p := filepath.Join(out, strings.ReplaceAll(file, "/", "_"))
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			log.Fatal(err)
		}
		replace[filepath.Join(src, file)] = p
	}
	b, _ := json.Marshal(map[string]any{"Replace": replace})
	if err := os.WriteFile(filepath.Join(out, "overlay.json"), b, 0o644); err != nil {
		log.Fatal(err)
	}
}
