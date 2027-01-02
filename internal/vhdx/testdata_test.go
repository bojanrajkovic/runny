package vhdx

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// readFixture decompresses testdata/<name>.gz. A minimal VHDX is almost
// entirely zero bytes, so it compresses to a few KB and can be committed as an
// ordinary git blob. That keeps it out of git-lfs, whose bandwidth on a public
// repo bills the repo owner for every clone.
func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name+".gz"))
	if err != nil {
		t.Fatalf("opening fixture: %v", err)
	}
	defer f.Close()

	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gunzip %s.gz: %v", name, err)
	}
	defer zr.Close()

	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("decompressing %s.gz: %v", name, err)
	}
	return raw
}

// TestRead_RealFixture parses testdata/fixed-min.vhdx.gz -- a real fixed VHDX
// produced by CreateVirtualDisk+FullPhysicalAllocation on real Windows
// hardware (see internal/vhdx/CLAUDE.md for how to regenerate it), not a
// synthetic in-code fixture. It's the smallest fixed VHDX the API will
// produce: MaximumSize below 3 MiB fails with ERROR_INVALID_PARAMETER
// regardless of block size (see minSourceSize in vhdx.go).
func TestRead_RealFixture(t *testing.T) {
	const name = "fixed-min.vhdx"
	r := bytes.NewReader(readFixture(t, name))

	info, err := Read(r)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	want := Info{
		MetadataRegionOffset: 2 * 1024 * 1024,
		MetadataRegionLength: 1024 * 1024,
	}
	if info != want {
		t.Errorf("Read(%s) = %+v, want %+v", name, info, want)
	}
}
