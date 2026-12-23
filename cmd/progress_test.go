package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/dataset"
)

func TestParseProgressMode(t *testing.T) {
	tests := []struct {
		value   string
		want    progressMode
		wantErr bool
	}{
		{value: "auto", want: progressAuto},
		{value: "on", want: progressOn},
		{value: "off", want: progressOff},
		{value: "true", want: progressOn},
		{value: "false", want: progressOff},
		{value: "AUTO", want: progressAuto},
		{value: "yes", wantErr: true},
		{value: "", wantErr: true},
	}
	for _, tt := range tests {
		got, err := parseProgressMode(tt.value)
		if tt.wantErr {
			if err == nil {
				t.Errorf("parseProgressMode(%q) succeeded, want error", tt.value)
				continue
			}
			if code := exitCode(err); code != exitUsage {
				t.Errorf("parseProgressMode(%q) exit code = %d, want %d", tt.value, code, exitUsage)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseProgressMode(%q): %v", tt.value, err)
		} else if got != tt.want {
			t.Errorf("parseProgressMode(%q) = %v, want %v", tt.value, got, tt.want)
		}
	}
}

func TestProgressEnabled(t *testing.T) {
	tests := []struct {
		mode  progressMode
		isTTY bool
		want  bool
	}{
		{mode: progressOn, isTTY: true, want: true},
		{mode: progressOn, isTTY: false, want: true},
		{mode: progressOff, isTTY: true, want: false},
		{mode: progressOff, isTTY: false, want: false},
		{mode: progressAuto, isTTY: true, want: true},
		{mode: progressAuto, isTTY: false, want: false},
	}
	for _, tt := range tests {
		if got := progressEnabled(tt.mode, tt.isTTY); got != tt.want {
			t.Errorf("progressEnabled(%v, %v) = %v, want %v", tt.mode, tt.isTTY, got, tt.want)
		}
	}
}

func TestProgressFlagParsing(t *testing.T) {
	cmd := newQueryCommand()
	if err := cmd.Flags().Parse([]string{"--progress", "off"}); err != nil {
		t.Fatalf("parse --progress off: %v", err)
	}
	if cmd.Flags().NArg() != 0 {
		t.Fatalf("--progress off left %d positional args, want 0", cmd.Flags().NArg())
	}
	in, err := readQueryFlags(cmd)
	if err != nil {
		t.Fatalf("readQueryFlags: %v", err)
	}
	if in.progress != progressOff {
		t.Errorf("--progress off = %v, want off", in.progress)
	}

	cmd = newQueryCommand()
	if err := cmd.Flags().Parse([]string{"--progress=on"}); err != nil {
		t.Fatalf("parse --progress=on: %v", err)
	}
	in, err = readQueryFlags(cmd)
	if err != nil {
		t.Fatalf("readQueryFlags: %v", err)
	}
	if in.progress != progressOn {
		t.Errorf("--progress=on = %v, want on", in.progress)
	}

	cmd = newQueryCommand()
	if err := cmd.Flags().Parse([]string{"--progress=bogus"}); err != nil {
		t.Fatalf("parse --progress=bogus: %v", err)
	}
	if _, err := readQueryFlags(cmd); err == nil {
		t.Fatal("readQueryFlags with --progress=bogus succeeded, want usage error")
	} else if code := exitCode(err); code != exitUsage {
		t.Errorf("exit code = %d, want %d (%v)", code, exitUsage, err)
	}
}

func TestFormatThousands(t *testing.T) {
	for n, want := range map[int64]string{
		0:       "0",
		999:     "999",
		1000:    "1,000",
		1203:    "1,203",
		1000000: "1,000,000",
	} {
		if got := formatThousands(n); got != want {
			t.Errorf("formatThousands(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestProgressReporterDisabledWritesNothing(t *testing.T) {
	var buf bytes.Buffer
	r := newProgressReporter(&buf, false, false)
	r.Start()
	r.Update(dataset.Progress{Phase: dataset.PhaseQuerying, Rows: 0})
	r.Update(dataset.Progress{Phase: dataset.PhaseWriting, Rows: 5000})
	r.Stop()
	if buf.Len() != 0 {
		t.Fatalf("disabled reporter wrote %q, want nothing", buf.String())
	}
}

func TestProgressReporterNonTTYLines(t *testing.T) {
	var buf bytes.Buffer
	r := newProgressReporter(&buf, true, false)
	r.Start()
	defer r.Stop()

	r.Update(dataset.Progress{Phase: dataset.PhaseQuerying, Rows: 0})
	r.Update(dataset.Progress{Phase: dataset.PhaseWriting, Rows: 0})
	r.Update(dataset.Progress{Phase: dataset.PhaseWriting, Rows: 100})
	r.Update(dataset.Progress{Phase: dataset.PhaseWriting, Rows: 500})
	r.Update(dataset.Progress{Phase: dataset.PhaseFinishing, Rows: 510})

	want := "querying... 0 rows written\n" +
		"writing... 0 rows written\n" +
		"writing... 500 rows written\n" +
		"finishing... 510 rows written\n"
	if buf.String() != want {
		t.Fatalf("lines = %q, want %q", buf.String(), want)
	}
}

func TestProgressReporterNonTTYAlternatingPhasesDoNotFlood(t *testing.T) {
	var buf bytes.Buffer
	r := newProgressReporter(&buf, true, false)
	r.Start()
	defer r.Stop()

	for rows := int64(0); rows < 10; rows++ {
		r.Update(dataset.Progress{Phase: dataset.PhaseQuerying, Rows: rows})
		r.Update(dataset.Progress{Phase: dataset.PhaseWriting, Rows: rows + 1})
	}
	if lines := strings.Count(buf.String(), "\n"); lines != 1 {
		t.Fatalf("alternating updates wrote %d lines (%q), want 1", lines, buf.String())
	}
}

func TestProgressReporterTTYTickAndStop(t *testing.T) {
	var buf bytes.Buffer
	r := newProgressReporter(&buf, true, true)
	r.Start()
	r.Update(dataset.Progress{Phase: dataset.PhaseWriting, Rows: 1203})
	r.tick()

	out := buf.String()
	if !strings.Contains(out, spinnerFrames[0]) && !strings.Contains(out, "⠙") {
		t.Fatalf("tick output %q has no spinner frame", out)
	}
	if !strings.Contains(out, "writing... 1,203 rows written") {
		t.Fatalf("tick output %q missing writing label and rows", out)
	}

	r.Stop()
	r.Stop()
	if n := strings.Count(buf.String(), "\r\x1b[K"); n != 1 {
		t.Fatalf("clear sequence written %d times, want 1: %q", n, buf.String())
	}
}

func TestProgressReporterNilReceiver(t *testing.T) {
	var r *progressReporter
	r.Start()
	r.Update(dataset.Progress{Phase: dataset.PhaseWriting, Rows: 1})
	r.Stop()
}
