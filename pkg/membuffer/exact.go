// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package membuffer

import (
	"io"
	"math"
)

func ReadExact(r io.Reader, size int64, budget *Budget) (*View, error) {
	return ReadExactWithPrefix(r, size, nil, budget)
}

// ReadExactWithPrefix reads the rest of a known-size record after its prefix
// has been consumed. A partial view includes the prefix and bytes read from r.
func ReadExactWithPrefix(r io.Reader, size int64, prefix []byte, budget *Budget) (*View, error) {
	if size < int64(len(prefix)) || size > int64(math.MaxInt) {
		return nil, ErrInvalidLimit
	}
	if budget == nil {
		return nil, ErrBudgetRequired
	}
	memory, err := budget.Reserve(size)
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			memory.Close()
		}
	}()
	data := make([]byte, int(size))
	used := copy(data, prefix)
	for used < len(data) {
		n, err := r.Read(data[used:])
		used += n
		if err != nil {
			if err == io.EOF {
				err = nil
				if used != len(data) {
					err = io.ErrUnexpectedEOF
				}
			}
			committed = true
			return newView(data[:used], memory, budget), err
		}
	}
	committed = true
	return newView(data, memory, budget), nil
}
