//go:build darwin && desktop

package main

// Wails 2.10.2 uses UTType for file dialogs and omits this framework.

// #cgo LDFLAGS: -framework UniformTypeIdentifiers
import "C"
