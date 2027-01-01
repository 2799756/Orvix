package main

import (
	"unsafe"

	w "github.com/lxn/win"
	"golang.org/x/sys/windows"
)

var dumpImageBase, dumpImageEnd, dumpContinueCallback uintptr

func dumpContinueAddress() uintptr

func installDumpContinueHandler(callback uintptr) error {
	var image windows.ModuleInfo
	if err := windows.GetModuleInformation(windows.CurrentProcess(), windows.Handle(w.GetModuleHandle(nil)), &image, uint32(unsafe.Sizeof(image))); err != nil {
		return err
	}
	dumpImageBase, dumpImageEnd = image.BaseOfDll, image.BaseOfDll+uintptr(image.SizeOfImage)
	dumpContinueCallback = callback
	add := windows.NewLazySystemDLL("kernel32.dll").NewProc("AddVectoredContinueHandler")
	if err := add.Find(); err != nil {
		return err
	}
	if h, _, err := add.Call(1, dumpContinueAddress()); h == 0 {
		return err
	}
	return nil
}
