package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/db"
)

func newConfigCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect configuration without connecting",
	}
	check := &cobra.Command{
		Use:   "check",
		Short: "Report how each datasource would connect",
		Long: "Report the driver, address, user, credential source, and TLS mode for every\n" +
			"datasource. The first line names the config file it loaded\n" +
			"(`config: <path>`), or `config: none` when none was loaded. No password\n" +
			"is ever printed. With --connect, also attempt a connection and report\n" +
			"whether it succeeds.",
		RunE: runConfigCheck,
	}
	check.Flags().Bool("connect", false, "attempt a connection and report the result")
	cmd.AddCommand(check, newConfigInitCommand())
	return cmd
}

func runConfigCheck(cmd *cobra.Command, _ []string) error {
	connStr, _ := cmd.Flags().GetString("connection-string") // error only if flag unregistered, impossible here
	configPath, _ := cmd.Flags().GetString("config")         // same
	doConnect, _ := cmd.Flags().GetBool("connect")           // same
	debugLogPath, _ := cmd.Flags().GetString("debug-log")    // same

	trace, closeTrace := openTraceLog(debugLogPath)
	defer closeTrace()

	return checkConfig(cmd.OutOrStdout(), checkOptions{
		connStr:    connStr,
		configPath: configPath,
		connect:    doConnect,
		trace:      trace,
	})
}

type checkOptions struct {
	connStr    string
	configPath string
	connect    bool
	trace      func(string)
}

func checkConfig(out io.Writer, opts checkOptions) error {
	r := &reportWriter{w: out}
	var targets []connectionTarget
	if opts.connStr != "" {
		r.printf("config: none (--connection-string)\n")
		targets = append(targets, connectionTarget{name: "connection-string", label: connectionLabel("", opts.connStr), dsn: opts.connStr})
	} else {
		cfg, loadedPath, err := loadConfig(opts.configPath)
		if err != nil {
			return err
		}
		if loadedPath != "" {
			r.printf("config: %s\n", loadedPath)
		} else {
			r.printf("config: none (searched: %s)\n", strings.Join(config.DefaultPaths(), ", "))
		}
		if len(cfg.Datasources) == 0 {
			if r.err != nil {
				return fmt.Errorf("write report: %w", r.err)
			}
			return fmt.Errorf("no datasources configured")
		}
		for _, ds := range cfg.Datasources {
			targets = append(targets, targetFromConfig(ds))
		}
	}

	failures := 0
	for i, t := range targets {
		if i > 0 {
			r.printf("\n")
		}
		r.printf("%s\n", t.name)

		insp := inspectTarget(t.dsn, t.cred, t.tls)
		r.printf("  driver:   %s\n", insp.Driver)
		if address := inspectionAddress(insp); address != "" {
			r.printf("  address:  %s\n", address)
		}
		if insp.Database != "" {
			r.printf("  database: %s\n", insp.Database)
		}
		if insp.User != "" {
			r.printf("  user:     %s\n", insp.User)
		}
		r.printf("  password: %s\n", insp.PasswordSource)
		r.printf("  tls:      %s\n", insp.TLSMode)
		if insp.Err != nil {
			r.printf("  error:    %v\n", insp.Err)
			failures++
		}

		if !opts.connect {
			continue
		}
		client, err := db.ConnectWith(t.dsn, db.ConnectOptions{
			Credential: t.cred,
			TLS:        t.tls,
			Trace:      labeledTrace(t.name, opts.trace),
		})
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err = client.Ping(ctx)
			cancel()
			_ = client.Close()
		}
		if err != nil {
			r.printf("  connect:  failed: %v\n", err)
			failures++
			continue
		}
		r.printf("  connect:  ok\n")
	}

	if r.err != nil {
		return fmt.Errorf("write report: %w", r.err)
	}
	if failures > 0 {
		return fmt.Errorf("%d datasource(s) need attention", failures)
	}
	return nil
}

// inspectTarget resolves how a datasource would connect without opening one.
func inspectTarget(dsn string, cred db.CredentialSource, tlsCfg *db.TLSConfig) db.Inspection {
	return db.Inspect(dsn, db.ConnectOptions{Credential: cred, TLS: tlsCfg})
}

// inspectionAddress formats host:port, host alone, or empty when the driver has
// no address.
func inspectionAddress(insp db.Inspection) string {
	if insp.Host == "" {
		return ""
	}
	if insp.Port == "" {
		return insp.Host
	}
	return net.JoinHostPort(insp.Host, insp.Port)
}

// reportWriter records the first write error so a broken pipe or a full disk does
// not turn into a silently truncated report.
type reportWriter struct {
	w   io.Writer
	err error
}

func (r *reportWriter) printf(format string, args ...any) {
	if r.err != nil {
		return
	}
	_, r.err = fmt.Fprintf(r.w, format, args...)
}
