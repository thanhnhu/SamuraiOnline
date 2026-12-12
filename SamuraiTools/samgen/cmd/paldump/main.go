//go:build windows

// paldump copies the palette RAM out of a running SAMURAI2.EXE.
//
// The game keeps its 4096-entry RGB555 palette at VA 0x780000 (the renderer
// copies it from there every frame, FUN_004dfc80). Character palettes are
// loaded into it at run time from a source not yet located statically, so
// the reliable way to colour a converted character is to dump this block
// while that character is on screen, then pass the file to samgen -palram.
//
//	paldump -o haohmaru.pal        # during a fight, character on the P1 side
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const (
	paletteVA   = 0x780000
	paletteSize = 0x2000

	th32csSnapProcess = 0x2
	processVMRead     = 0x0010
	processQueryInfo  = 0x0400
)

type processEntry32 struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procSnapshot       = kernel32.NewProc("CreateToolhelp32Snapshot")
	procFirst          = kernel32.NewProc("Process32FirstW")
	procNext           = kernel32.NewProc("Process32NextW")
	procOpenProcess    = kernel32.NewProc("OpenProcess")
	procReadProcessMem = kernel32.NewProc("ReadProcessMemory")
	procCloseHandle    = kernel32.NewProc("CloseHandle")
)

func findProcess(name string) (uint32, error) {
	snap, _, err := procSnapshot.Call(th32csSnapProcess, 0)
	if snap == uintptr(syscall.InvalidHandle) {
		return 0, fmt.Errorf("process snapshot: %v", err)
	}
	defer procCloseHandle.Call(snap)
	var e processEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	ok, _, _ := procFirst.Call(snap, uintptr(unsafe.Pointer(&e)))
	for ok != 0 {
		if strings.EqualFold(syscall.UTF16ToString(e.ExeFile[:]), name) {
			return e.ProcessID, nil
		}
		ok, _, _ = procNext.Call(snap, uintptr(unsafe.Pointer(&e)))
	}
	return 0, fmt.Errorf("%s is not running", name)
}

func main() {
	out := flag.String("o", "palette.ram", "file to write the 8 KiB palette RAM image to")
	exe := flag.String("exe", "SAMURAI2.EXE", "process image name")
	flag.Parse()

	pid, err := findProcess(*exe)
	if err != nil {
		log.Fatal(err)
	}
	h, _, err := procOpenProcess.Call(processVMRead|processQueryInfo, 0, uintptr(pid))
	if h == 0 {
		log.Fatalf("open process %d: %v", pid, err)
	}
	defer procCloseHandle.Call(h)

	buf := make([]byte, paletteSize)
	var n uintptr
	r, _, err := procReadProcessMem.Call(h, paletteVA, uintptr(unsafe.Pointer(&buf[0])), paletteSize, uintptr(unsafe.Pointer(&n)))
	if r == 0 || n != paletteSize {
		log.Fatalf("read palette RAM: %v (%d bytes)", err, n)
	}
	if err := os.WriteFile(*out, buf, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("wrote %d bytes of palette RAM from pid %d to %s\n", n, pid, *out)
}
