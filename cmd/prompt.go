package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/dataset"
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

// resolveVariables fills ds.Params from the provided --param values, then
// prompts on the TTY for variables still missing, or fails with a usage error
// when there is no terminal or --no-ask is set.
func resolveVariables(cmd *cobra.Command, ds dataset.Dataset, provided map[string]any) (dataset.Dataset, error) {
	ds.Params = provided

	unbound, err := ds.UnboundVariables()
	if err != nil {
		return ds, err
	}
	if len(unbound) == 0 {
		return ds, nil
	}

	noAsk, _ := cmd.Flags().GetBool("no-ask")
	if noAsk || !stdoutIsTerminal() {
		return ds, missingVariablesError(unbound)
	}

	tty, closer, ok := openTTY()
	if !ok {
		return ds, missingVariablesError(unbound)
	}
	defer closer()

	if ds.Params == nil {
		ds.Params = make(map[string]any, len(unbound))
	}
	reader := bufio.NewReader(tty)
	for _, v := range unbound {
		value, err := promptVariable(reader, tty, v.Name)
		if err != nil {
			return ds, err
		}
		ds.Params[v.Name] = value
	}
	return ds, nil
}

// missingVariablesError reports the variables that have no value and no default.
func missingVariablesError(unbound []dataset.Variable) error {
	names := make([]string, len(unbound))
	for i, v := range unbound {
		names[i] = strconv.Quote(v.Name)
	}
	return usageErrorf("query variable(s) %s have no value and no default; pass --param name=value or run on a terminal", strings.Join(names, ", "))
}

// promptVariable writes the prompt to tty and reads one line with echo on.
func promptVariable(r *bufio.Reader, tty *os.File, name string) (string, error) {
	if _, err := fmt.Fprintf(tty, "%s: ", name); err != nil {
		return "", fmt.Errorf("write variable prompt: %w", err)
	}
	line, err := r.ReadString('\n')
	if line == "" && err != nil {
		return "", fmt.Errorf("read variable %q: %w", name, err)
	}
	value := strings.TrimSpace(line)
	if value == "" {
		return "", fmt.Errorf("variable %q: empty value", name)
	}
	return value, nil
}

func connectionLabel(name, dsn string) string {
	if name != "" {
		return name
	}
	return db.RedactDSN(dsn)
}
