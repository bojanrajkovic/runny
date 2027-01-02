package home

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// InstanceIDPath holds the persisted per-install runner-name prefix.
func (d Dir) InstanceIDPath() string { return filepath.Join(string(d), "instance-id") }

var slugNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// A runner name is <hostname slug>-<random tail>-<pool>-<number>-<cycle ID>, where
// the number is between 1 and the pool's count. GitHub always rejects names longer
// than maxRunnerName, so a slot with a longer name can never start a runner.
const (
	maxRunnerName   = 64
	maxHostnameSlug = 24
	instanceTailLen = 8 // 4 random bytes in hex
	cycleIDLen      = 8 // 4 random bytes in hex, from cycle.NewID

	// maxPoolNameAndCount is the maximum combined length of a pool's name and the
	// digits of its count. The parentheses hold the longest possible prefix, which is
	// the hostname slug, a dash, and the random tail. The 3 is for the dashes between
	// the prefix, the pool, the number, and the cycle ID.
	maxPoolNameAndCount = maxRunnerName - (maxHostnameSlug + 1 + instanceTailLen) - 3 - cycleIDLen
)

// ReadInstancePrefix returns the saved runner-name prefix, or ("", false) if
// instance-id is missing, empty, or unreadable. Unlike InstancePrefix, it never
// creates instance-id. Startup needs the saved prefix to find leftover guests before
// it calls InstancePrefix.
func (d Dir) ReadInstancePrefix() (string, bool) {
	b, err := os.ReadFile(d.InstanceIDPath())
	if err != nil {
		return "", false
	}
	if s := strings.TrimSpace(string(b)); s != "" {
		return s, true
	}
	return "", false
}

// slugHostname reduces a hostname to a GitHub-runner-name-safe token: the
// short name (cut at the first dot), lowercased, every run of non-alphanumeric
// collapsed to a single dash, trimmed, and length-capped.
func slugHostname(h string) string {
	if i := strings.IndexByte(h, '.'); i >= 0 {
		h = h[:i]
	}
	h = slugNonAlnum.ReplaceAllString(strings.ToLower(h), "-")
	h = strings.Trim(h, "-")
	if len(h) > maxHostnameSlug {
		h = strings.Trim(h[:maxHostnameSlug], "-")
	}
	if h == "" {
		h = "runny"
	}
	return h
}

// InstancePrefix returns this install's runner-name prefix,
// <slug(hostname)>-<rand8>, generating and persisting it on first use.
//
// It is the daemon's ownership namespace, not a cosmetic label: every runner
// this install registers carries it, and the startup sweep deletes offline
// registrations by matching it (sweepRegistrations). That is why it is
// derived, not configured — a mistyped prefix would either orphan runners
// beyond the sweep's reach or, worse, match another host's — and why it is
// persisted rather than regenerated per process: a crash-and-restart must
// keep the same namespace or the previous cycles' runners become unsweepable.
func (d Dir) InstancePrefix() (string, error) {
	p := d.InstanceIDPath()
	switch b, err := os.ReadFile(p); {
	case err == nil:
		if s := strings.TrimSpace(string(b)); s != "" {
			return s, nil
		}
		// Empty/corrupt file: fall through and regenerate.
	case !os.IsNotExist(err):
		return "", fmt.Errorf("reading instance id: %w", err)
	}
	host, err := os.Hostname()
	if err != nil {
		host = "runny"
	}
	var rnd [4]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", fmt.Errorf("generating instance id: %w", err)
	}
	id := slugHostname(host) + "-" + hex.EncodeToString(rnd[:])
	// 0644, not 0600: the id is a hostname slug plus four random bytes, not a
	// secret, and it lives inside a home whose own mode is what withholds it.
	// An unreadable instance-id is a permanent startup failure — this accessor
	// regenerates only on IsNotExist/empty, so it surfaces a read denial as an
	// error — which is what an id created by any account other than the
	// daemon's own would otherwise produce.
	if err := os.WriteFile(p, []byte(id+"\n"), 0o644); err != nil {
		return "", fmt.Errorf("writing instance id: %w", err)
	}
	// WriteFile's mode is a REQUEST — the umask masks it — so a daemon started
	// from a shell with a restrictive umask would land 0600 here and quietly
	// reintroduce the unreadable-id failure above. Chmod is not masked.
	if err := os.Chmod(p, 0o644); err != nil {
		return "", fmt.Errorf("setting the mode on instance id: %w", err)
	}
	return id, nil
}
