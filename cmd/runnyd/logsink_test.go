package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// A foreground daemon writes each line to its log file and to the console.
func TestOpenLogSinkDaemonOpensTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runnyd.log")
	var console bytes.Buffer

	w, closer, err := openLogSink(launchForeground, path, &console)
	if err != nil {
		t.Fatalf("openLogSink(daemon) err = %v, want nil", err)
	}
	if _, err := w.Write([]byte("runnyd starting\n")); err != nil {
		t.Fatalf("writing to the daemon sink: %v", err)
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("closing the daemon sink: %v", err)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	if string(b) != "runnyd starting\n" {
		t.Errorf("%s holds %q, want the line written to it", path, b)
	}
	if console.String() != "runnyd starting\n" {
		t.Errorf("a foreground daemon wrote %q to the console, want the line teed there too", console.String())
	}
}

// When launchd or the Service Control Manager starts the daemon, the daemon writes
// only to the log file.
func TestOpenLogSinkServiceDoesNotTee(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runnyd.log")
	var console bytes.Buffer

	w, closer, err := openLogSink(launchService, path, &console)
	if err != nil {
		t.Fatalf("openLogSink(service) err = %v, want nil", err)
	}
	defer closer.Close()

	if _, err := w.Write([]byte("runnyd starting\n")); err != nil {
		t.Fatalf("writing to the service sink: %v", err)
	}
	if console.String() != "" {
		t.Errorf("a service-started daemon wrote %q to the console, want the file only", console.String())
	}
}
