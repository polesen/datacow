package main

import (
	"errors"
	"fmt"
)

// Exit statuses shared by every subcommand. Runtime failures are the default;
// the others are marked where the cause is known.
const (
	exitRuntime        = 1
	exitUsage          = 2
	exitUnknownDataset = 3
	exitConnect        = 4
)

// exitError attaches a process status to an error. main maps it; cobra still
// prints Error(), so the message stays lowercase and wrapped.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }

func (e *exitError) Unwrap() error { return e.err }

func usageErrorf(format string, args ...any) error {
	return &exitError{code: exitUsage, err: fmt.Errorf(format, args...)}
}

func unknownDatasetError(err error) error {
	return &exitError{code: exitUnknownDataset, err: err}
}

func connectError(err error) error {
	return &exitError{code: exitConnect, err: err}
}

// exitCode returns the process status for err, defaulting to 1.
func exitCode(err error) int {
	var marked *exitError
	if errors.As(err, &marked) {
		return marked.code
	}
	return exitRuntime
}
