package main

import (
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// The prompt must read from the terminal it was handed, and the typed characters
// must never be written back to it.
func TestPromptPassword_NoEcho(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatalf("open pty: %v", err)
	}
	defer func() { _ = ptmx.Close() }()
	defer func() { _ = tty.Close() }()

	go func() {
		// Give ReadPassword time to switch off echo before the keystrokes land.
		time.Sleep(100 * time.Millisecond)
		_, _ = ptmx.Write([]byte("s3cret\n"))
	}()

	got, err := promptPassword(tty, "prod")
	if err != nil {
		t.Fatalf("promptPassword: %v", err)
	}
	if got != "s3cret" {
		t.Fatalf("password = %q", got)
	}

	_ = ptmx.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	buf := make([]byte, 512)
	n, _ := ptmx.Read(buf)
	out := string(buf[:n])
	if strings.Contains(out, "s3cret") {
		t.Fatalf("the terminal echoed the password: %q", out)
	}
	if !strings.Contains(out, "Password for prod") {
		t.Fatalf("prompt text missing from the terminal: %q", out)
	}
}
