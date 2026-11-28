// Package mmap provides read-only cross-platform memory-mapped file views with an
// in-memory byte-slice fallback for hermetic tests and platforms without mmap.
package mmap

import "sync"

// Region exposes a read-only byte slice backed by either an OS memory mapping or a Go slice.
// Close is safe to call multiple times; callers must ensure no goroutine reads Bytes() after Close.
type Region struct {
	mu    sync.Mutex
	data  []byte
	unmap func() error
}

// FromBytes wraps an in-memory byte slice as a Region whose Close is a no-op.
func FromBytes(b []byte) *Region {
	return &Region{data: b}
}

// Bytes returns the underlying read-only byte slice (empty after Close).
func (r *Region) Bytes() []byte {
	if r == nil {
		return nil
	}
	return r.data
}

// Len returns the byte length of the mapped region.
func (r *Region) Len() int {
	if r == nil {
		return 0
	}
	return len(r.data)
}

// Close releases the underlying OS memory mapping if present. Subsequent calls are no-ops.
func (r *Region) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	fn := r.unmap
	r.unmap = nil
	r.data = nil
	r.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return nil
}
