//go:build !unix && !windows

package mmap

import (
	"fmt"
	"os"
)

// Open falls back to reading the file into memory on targets without OS mmap (e.g. js/wasm).
func Open(path string) (*Region, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", path, err)
	}
	return &Region{data: data}, nil
}
