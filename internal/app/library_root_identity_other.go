//go:build !linux && !darwin && !windows

package app

import "os"

func rootPhysicalSignature(string, os.FileInfo) string { return "" }
