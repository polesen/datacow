package main

import (
	"fmt"
	"os"
	"sync"
	"time"
)

type traceLog struct {
	mu sync.Mutex
	f  *os.File
}

func (t *traceLog) log(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, _ = fmt.Fprintf(t.f, "%s %s\n", time.Now().UTC().Format(time.RFC3339), line)
}

// openTraceLog appends credential-resolution lines to path with mode 0600. A
// failure disables tracing with a warning; it must never block a connection.
func openTraceLog(path string) (func(string), func()) {
	if path == "" {
		return nil, func() {}
	}
	expanded, err := expandHome(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "datacow: debug log disabled: %v\n", err)
		return nil, func() {}
	}
	f, err := os.OpenFile(expanded, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "datacow: debug log disabled: %v\n", err)
		return nil, func() {}
	}
	// OpenFile applies the mode only when it creates the file.
	if err := f.Chmod(0o600); err != nil {
		fmt.Fprintf(os.Stderr, "datacow: debug log disabled: %v\n", err)
		_ = f.Close()
		return nil, func() {}
	}
	t := &traceLog{f: f}
	return t.log, func() { _ = f.Close() }
}

// labeledTrace prefixes every line with the datasource name.
func labeledTrace(label string, trace func(string)) func(string) {
	if trace == nil {
		return nil
	}
	return func(line string) { trace(label + ": " + line) }
}
