//go:build !linux && !darwin && !windows

package main

import "os"

func rootPhysicalSignature(string, os.FileInfo) string { return "" }
