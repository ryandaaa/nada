//go:build !linux && !darwin

package app

import "fmt"

func telegramSupported() bool { return false }

func openTD() (*tdClient, error) {
	return nil, fmt.Errorf("Telegram is available on Linux and macOS in this build")
}
