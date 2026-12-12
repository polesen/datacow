package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/polesen/datacow/internal/core/db"
)

const pingTimeout = 5 * time.Second

// connectWithPrompt opens a connection and, when the server rejects an empty
// credential and no source can supply one, asks the terminal once. A run with no
// terminal, or with --no-ask, fails fast and names the sources instead.
func connectWithPrompt(label, dsn string, cred db.CredentialSource, tlsCfg *db.TLSConfig, noAsk bool, trace func(string)) (db.Client, error) {
	traced := labeledTrace(label, trace)
	client, err := db.ConnectWith(dsn, db.ConnectOptions{Credential: cred, TLS: tlsCfg, Trace: traced})
	if err != nil {
		return nil, err
	}
	err = ping(client)
	if err == nil {
		return client, nil
	}
	_ = client.Close()

	if !db.IsAuthError(err) || db.PasswordAvailable(dsn, cred) {
		return nil, err
	}

	if noAsk {
		return nil, noPasswordError(label, dsn, cred)
	}
	tty, closer, ok := openTTY()
	if !ok {
		return nil, noPasswordError(label, dsn, cred)
	}
	defer closer()

	password, err := promptPassword(tty, label)
	if err != nil {
		return nil, err
	}

	client, err = db.ConnectWith(dsn, db.ConnectOptions{Credential: cred, Password: &password, TLS: tlsCfg, Trace: traced})
	if err != nil {
		return nil, err
	}
	if err := ping(client); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

func ping(client db.Client) error {
	ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
	defer cancel()
	return client.Ping(ctx)
}

func noPasswordError(label, dsn string, cred db.CredentialSource) error {
	sources := db.PasswordSources(dsn, cred)
	if len(sources) == 0 {
		return fmt.Errorf("no password for %s and no terminal to ask on", label)
	}
	return fmt.Errorf("no password for %s and no terminal to ask on (tried %s)", label, strings.Join(sources, ", "))
}

// promptPassword writes the prompt to tty and reads one line with echo off.
// path is nil when no terminal can be opened.
func promptPassword(tty *os.File, label string) (string, error) {
	if _, err := fmt.Fprintf(tty, "Password for %s: ", label); err != nil {
		return "", fmt.Errorf("write password prompt: %w", err)
	}
	password, err := term.ReadPassword(tty.Fd())
	_, _ = fmt.Fprintln(tty)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	if len(password) == 0 {
		return "", fmt.Errorf("read password: empty input")
	}
	return string(password), nil
}

// openTTY returns a terminal for the prompt even when stdin is redirected. The
// second return closes the file only when this function opened it.
func openTTY() (*os.File, func(), bool) {
	if f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
		return f, func() { _ = f.Close() }, true
	}
	if term.IsTerminal(os.Stdin.Fd()) {
		return os.Stdin, func() {}, true
	}
	return nil, func() {}, false
}

func connectionLabel(name, dsn string) string {
	if name != "" {
		return name
	}
	return db.RedactDSN(dsn)
}
