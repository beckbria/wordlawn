//go:build windows

package mmap

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// Open maps path read-only into the process address space using Win32 file mappings.
func Open(path string) (*Region, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("mmap open %q: %w", path, err)
	}

	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("mmap stat %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("mmap %q: not a regular file", path)
	}
	size := info.Size()
	if size == 0 {
		_ = f.Close()
		return &Region{data: []byte{}}, nil
	}
	if size != int64(int(size)) {
		_ = f.Close()
		return nil, fmt.Errorf("mmap %q: file size %d exceeds addressable range", path, size)
	}

	low := uint32(size)
	high := uint32(uint64(size) >> 32)
	h, err := syscall.CreateFileMapping(syscall.Handle(f.Fd()), nil, syscall.PAGE_READONLY, high, low, nil)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("create file mapping %q: %w", path, err)
	}
	addr, err := syscall.MapViewOfFile(h, syscall.FILE_MAP_READ, 0, 0, uintptr(size))
	_ = syscall.CloseHandle(h)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("map view of file %q: %w", path, err)
	}

	// Retain f open until unmap on Windows so the backing file cannot be truncated beneath the view.
	data := unsafe.Slice((*byte)(unsafe.Pointer(addr)), int(size))
	return &Region{
		data: data,
		unmap: func() error {
			uErr := syscall.UnmapViewOfFile(addr)
			cErr := f.Close()
			if uErr != nil {
				return uErr
			}
			return cErr
		},
	}, nil
}
