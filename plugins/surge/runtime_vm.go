// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

type vmRunInput struct {
	InputJSON    []byte
	RequestBody  []byte
	ResponseBody []byte
	Source       string
	ScriptName   string
}

type scriptVM interface {
	SetHostFunc(func([]string) (any, error)) error
	SetBinaryHostFunc(func([]string, []byte) (any, error)) error
	RunScript(vmRunInput) error
	Dispatch(int, string) error
	ExecutePendingJobs() error
	MarkDone()
	Close()
}
