//go:build linux || darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/ebitengine/purego"
)

func telegramSupported() bool { return true }

// Only discover libraries in known system/package locations. Never search
// the working directory, downloads, or user-writable arbitrary filenames.
func tdLibraryCandidates(goos, arch string) []string {
	if goos == "darwin" {
		return []string{"/opt/homebrew/lib/libtdjson.dylib", "/usr/local/lib/libtdjson.dylib", "libtdjson.dylib"}
	}
	var dirs []string
	switch arch {
	case "amd64":
		dirs = append(dirs, "/usr/lib/x86_64-linux-gnu", "/lib/x86_64-linux-gnu")
	case "arm64":
		dirs = append(dirs, "/usr/lib/aarch64-linux-gnu", "/lib/aarch64-linux-gnu")
	}
	dirs = append(dirs, "/usr/lib64", "/usr/lib", "/lib64", "/lib")
	var candidates []string
	for _, dir := range dirs {
		candidates = append(candidates, filepath.Join(dir, "libtdjson.so"), filepath.Join(dir, "libtdjson.so.1"))
		matches, _ := filepath.Glob(filepath.Join(dir, "libtdjson.so.1.*"))
		slices.SortFunc(matches, func(a, b string) int {
			return tdLibraryVersion(b) - tdLibraryVersion(a)
		})
		for _, path := range matches {
			if tdLibraryVersion(path) >= 1008038 {
				candidates = append(candidates, path)
			}
		}
	}
	return append(candidates, "libtdjson.so", "libtdjson.so.1", "libtdjson.so.1.8.38")
}

func tdLibraryVersion(path string) int {
	parts := strings.Split(strings.TrimPrefix(filepath.Base(path), "libtdjson.so."), ".")
	if len(parts) != 3 {
		return 0
	}
	v := 0
	for _, p := range parts {
		n, e := strconv.Atoi(p)
		if e != nil || n < 0 || n > 999 {
			return 0
		}
		v = v*1000 + n
	}
	return v
}

func openTD() (client *tdClient, err error) {
	explicit := os.Getenv("NADA_TDJSON")
	var candidates []string
	if explicit != "" {
		if !filepath.IsAbs(explicit) {
			return nil, fmt.Errorf("Set NADA_TDJSON to an absolute path")
		}
		candidates = []string{explicit}
	} else {
		candidates = tdLibraryCandidates(runtime.GOOS, runtime.GOARCH)
	}
	var lastErr error
	for _, path := range candidates {
		lib, e := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if e != nil {
			continue
		}
		c, e := bindTD(lib)
		if e == nil {
			return c, nil
		}
		_ = purego.Dlclose(lib)
		lastErr = e
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("TDLib unavailable on this installation.")
}

func bindTD(lib uintptr) (client *tdClient, err error) {
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("Incompatible TDLib version")
			client = nil
		}
	}()
	var create func() uintptr
	var logLevel func(int32)
	client = &tdClient{}
	// Resolve every symbol before invoking anything from the library.
	purego.RegisterLibFunc(&logLevel, lib, "td_set_log_verbosity_level")
	purego.RegisterLibFunc(&create, lib, "td_json_client_create")
	purego.RegisterLibFunc(&client.send, lib, "td_json_client_send")
	purego.RegisterLibFunc(&client.receive, lib, "td_json_client_receive")
	purego.RegisterLibFunc(&client.destroy, lib, "td_json_client_destroy")
	logLevel(0)
	client.id = create()
	if client.id == 0 {
		return nil, fmt.Errorf("TDLib initialization failed")
	}
	// Successful native sessions retain their library for process lifetime;
	// unloading TDLib while its global workers run is not safe.
	return
}
