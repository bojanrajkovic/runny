package main

import (
	"testing"

	"github.com/bojanrajkovic/runny/internal/home"
)

// For an operator who doesn't own the system home, ResolveServer returns their own
// ~/.runny. If that operator passes the system daemon's config to -doctor, -doctor
// must check the system home.
func TestDoctorHomeExplicitConfigPinsHome(t *testing.T) {
	invoker := home.Dir("/Users/someone/.runny")
	configFlag := home.SystemHomeDir + "/config.yaml"
	if dir := doctorHome(configFlag, invoker); dir != home.Dir(home.SystemHomeDir) {
		t.Fatalf("doctorHome(explicit system -config) dir = %q, want %q", dir, home.SystemHomeDir)
	}
}

// Without -config, -doctor checks the home that ResolveServer picked.
func TestDoctorHomeNoConfigKeepsResolved(t *testing.T) {
	resolved := home.Dir("/Users/someone/.runny")
	if dir := doctorHome("", resolved); dir != resolved {
		t.Fatalf("doctorHome(no -config) dir = %q, want %q", dir, resolved)
	}
}
