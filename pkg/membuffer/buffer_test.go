// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package membuffer

import (
	"errors"
	"io"
	"sync"
	"testing"
)

func TestBudgetLimitRegistrationAndConcurrentAdmission(t *testing.T) {
	budget := NewBudget(100)
	old := budget.UseLimit(200)
	held, _ := budget.Reserve(150)
	candidate := budget.UseLimit(80)
	if _, err := budget.Reserve(1); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatal("lowered limit admitted more")
	}
	candidate.Close() // Withdrawing a registration restores the other limit.
	if budget.Status().Limit != 200 {
		t.Fatal("candidate limit leaked")
	}
	held.Close()
	old.Close()
	var workers sync.WaitGroup
	for range 64 {
		workers.Go(func() {
			for range 100 {
				r, err := budget.Reserve(40)
				if err == nil {
					r.Close()
					r.Close()
				}
			}
		})
	}
	workers.Wait()
	if budget.Status().Used != 0 || budget.Status().Limit != 100 {
		t.Fatal(budget.Status())
	}
}

func TestBufferGrow(t *testing.T) {
	budget := NewBudget(513)
	b := &Buffer{Budget: budget, Limit: 1024}
	if err := b.Grow(513); err != nil || b.Len() != 0 || budget.Status().Used != 513 {
		t.Fatal(err, b.Len(), budget.Status())
	}
	if _, err := b.Write([]byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := b.Grow(509); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatal(err)
	}
	if err := b.Grow(-1); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if b.Len() != 5 || budget.Status().Used != 513 {
		t.Fatal(b.Len(), budget.Status())
	}
	view := b.View()
	if string(view.Bytes()) != "value" {
		t.Fatal(view.Bytes())
	}
	view.Close()
	if budget.Status().Used != 0 {
		t.Fatal(budget.Status())
	}
}

func TestBufferFailedGrowthPreservesPreviousOutput(t *testing.T) {
	budget := NewBudget(8192)
	w := &Buffer{Budget: budget, Limit: 1 << 20}
	if _, err := w.Write(make([]byte, 4096)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte{1}); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatal(err)
	}
	if w.Len() != 4096 || budget.Status().Used != 4096 {
		t.Fatal("failed write changed output")
	}
	w.Close()
	if budget.Status().Used != 0 {
		t.Fatal("writer leaked")
	}
}

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("boom") }

func TestCopyRequiresBudgetAndReadReleasesOnPanic(t *testing.T) {
	if _, err := Copy([]byte("x"), nil); !errors.Is(err, ErrBudgetRequired) {
		t.Fatalf("Copy(nil budget) = %v, want ErrBudgetRequired", err)
	}
	budget := NewBudget(4096)
	for _, fn := range []func(){
		func() { _, _ = Read(panicReader{}, 1024, budget) },
		func() { _, _ = ReadComplete(panicReader{}, 1024, budget) },
		func() { _, _ = ReadExact(panicReader{}, 128, budget) },
	} {
		func() {
			defer func() { _ = recover() }()
			fn()
		}()
		if budget.Status().Used != 0 {
			t.Fatalf("budget leaked after reader panic: %+v", budget.Status())
		}
	}
	var _ io.Reader = panicReader{}
}
