// Package versioncore parses and compares x.y.z versions. runnyctl uses it to
// warn when the daemon's version differs from its own, and the daemon uses it to
// choose which runner tarballs to prune.
package versioncore

import (
	"regexp"
	"strconv"
	"strings"
)

var coreRE = regexp.MustCompile(`^\d+\.\d+\.\d+`)

// Core returns the leading x.y.z of a version label, or "" if it does not start
// with one. A release daemon and a release CLI both publish a suffixed label
// (0.6.0-beta.<sha>) while sharing the same core, so normalizing both before
// comparing keeps a same-commit pair from false-alarming. The pattern is
// anchored at the start, so an unstamped "dev" label or an unexpected prefix
// returns "" instead of a version matched in the middle of the string.
func Core(s string) string {
	return coreRE.FindString(s)
}

// Compare orders two x.y.z cores numerically: -1 if a < b, 0 if equal, 1 if
// a > b. Inputs must be Core output (^\d+\.\d+\.\d+) so each part parses; an
// empty input (an unstamped build) splits to 0.0.0, so callers that must stay
// quiet on "" guard before calling rather than relying on the ordering.
func Compare(a, b string) int {
	pa, pb := split(a), split(b)
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func split(s string) [3]int {
	var p [3]int
	for i, part := range strings.SplitN(s, ".", 3) {
		p[i], _ = strconv.Atoi(part)
	}
	return p
}
