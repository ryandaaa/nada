//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"syscall"
)

func rootPhysicalSignature(_ string, info os.FileInfo) string {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("unix:%d:%d", stat.Dev, stat.Ino)
	}
	return ""
}
