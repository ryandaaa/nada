//go:build linux || darwin

package main

import (
	"fmt"
	"github.com/ebitengine/purego"
	"os"
	"path/filepath"
	"runtime"
)

func openTD() (client *tdClient, err error) {
	path := os.Getenv("NADA_TDJSON")
	if path == "" {
		path = "libtdjson.so"
		if runtime.GOOS == "darwin" {
			path = "libtdjson.dylib"
		}
	} else if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("Set NADA_TDJSON to an absolute path")
	}
	lib, e := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if e != nil {
		return nil, fmt.Errorf("TDLib unavailable. Set NADA_TDJSON to your TDLib library path.")
	}
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("Incompatible TDLib version")
			client = nil
		}
	}()
	var create func() uintptr
	var logLevel func(int32)
	client = &tdClient{}
	purego.RegisterLibFunc(&logLevel, lib, "td_set_log_verbosity_level")
	logLevel(0)
	purego.RegisterLibFunc(&create, lib, "td_json_client_create")
	purego.RegisterLibFunc(&client.send, lib, "td_json_client_send")
	purego.RegisterLibFunc(&client.receive, lib, "td_json_client_receive")
	purego.RegisterLibFunc(&client.destroy, lib, "td_json_client_destroy")
	client.id = create()
	if client.id == 0 {
		return nil, fmt.Errorf("TDLib initialization failed")
	}
	return
}
