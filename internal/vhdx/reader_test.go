package vhdx

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"strings"
	"testing"

	"github.com/Microsoft/go-winio/pkg/guid"
)

// buildFixture assembles the parts of a VHDX that Read parses: the file
// identifier, the primary region table with a valid checksum, and a metadata
// table with four items. It leaves out the log, the secondary region table,
// and the BAT contents, because Read doesn't need them.
func buildFixture(blockSize, virtualDiskSize uint64) []byte {
	const (
		metadataRegionOffset = 2 * 1024 * 1024
		metadataRegionLength = 128 * 1024
		batRegionOffset      = 3 * 1024 * 1024
		itemDataBase         = 64 * 1024 // §2.6.1.2: item Offset MUST be >= 64KiB, relative to region start
	)

	buf := make([]byte, batRegionOffset)
	copy(buf[0:8], "vhdxfile")

	// Region table @ 192KiB: header (16B) + 2 entries (32B each).
	rt := buf[regionTable1Offset : regionTable1Offset+regionTableSize]
	copy(rt[0:4], "regi")
	binary.LittleEndian.PutUint32(rt[8:12], 2)
	writeRegionEntry := func(idx int, g guid.GUID, fileOffset uint64, length uint32) {
		off := 16 + idx*32
		raw := g.ToWindowsArray()
		copy(rt[off:off+16], raw[:])
		binary.LittleEndian.PutUint64(rt[off+16:off+24], fileOffset)
		binary.LittleEndian.PutUint32(rt[off+24:off+28], length)
	}
	writeRegionEntry(0, regionBAT, batRegionOffset, 1024*1024)
	writeRegionEntry(1, regionMetadata, metadataRegionOffset, metadataRegionLength)
	// Checksum field (rt[4:8]) is still zero here, matching §2.2.3.1's
	// zero-then-compute procedure -- Read now verifies this, so a fixture
	// with a zero/wrong checksum would be rejected as corrupt.
	binary.LittleEndian.PutUint32(rt[4:8], crc32.Checksum(rt, castagnoliTable))

	// Metadata table @ metadataRegionOffset: header (32B) + 4 entries (32B each).
	mt := buf[metadataRegionOffset : metadataRegionOffset+metadataRegionLength]
	copy(mt[0:8], "metadata")
	binary.LittleEndian.PutUint16(mt[10:12], 4)
	writeItemEntry := func(idx int, g guid.GUID, itemOffset, itemLength uint32) {
		off := uint32(32 + idx*32)
		raw := g.ToWindowsArray()
		copy(mt[off:off+16], raw[:])
		binary.LittleEndian.PutUint32(mt[off+16:off+20], itemOffset)
		binary.LittleEndian.PutUint32(mt[off+20:off+24], itemLength)
	}
	writeItemEntry(0, itemFileParameters, itemDataBase, 8)
	writeItemEntry(1, itemVirtualDiskSize, itemDataBase+8, 8)
	writeItemEntry(2, itemLogicalSectorSize, itemDataBase+16, 4)
	writeItemEntry(3, itemPhysicalSectorSize, itemDataBase+20, 4)

	binary.LittleEndian.PutUint32(mt[itemDataBase:itemDataBase+4], uint32(blockSize))
	binary.LittleEndian.PutUint32(mt[itemDataBase+4:itemDataBase+8], 0x1) // LeaveBlockAllocated=1, HasParent=0
	binary.LittleEndian.PutUint64(mt[itemDataBase+8:itemDataBase+16], virtualDiskSize)
	binary.LittleEndian.PutUint32(mt[itemDataBase+16:itemDataBase+20], 512)
	binary.LittleEndian.PutUint32(mt[itemDataBase+20:itemDataBase+24], 512)

	return buf
}

func TestRead(t *testing.T) {
	buf := buildFixture(1024*1024, 3*1024*1024+512*1024)

	info, err := Read(bytes.NewReader(buf))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	want := Info{
		MetadataRegionOffset: 2 * 1024 * 1024,
		MetadataRegionLength: 128 * 1024,
	}
	if info != want {
		t.Errorf("Read = %+v, want %+v", info, want)
	}
}

func TestRead_ZeroBlockSize(t *testing.T) {
	buf := buildFixture(0, 4*1024*1024)
	if _, err := Read(bytes.NewReader(buf)); err == nil {
		t.Fatal("Read with BlockSize=0: want error, got nil")
	}
}

func TestRead_CorruptRegionTableChecksum(t *testing.T) {
	buf := buildFixture(1024*1024, 4*1024*1024)
	// Flip a byte inside the primary region table's entries, after the
	// checksum was already computed over the original bytes -- the
	// secondary copy (never populated by buildFixture) is equally invalid,
	// so this must surface as a hard error, not silently wrong offsets.
	buf[regionTable1Offset+20] ^= 0xFF
	if _, err := Read(bytes.NewReader(buf)); err == nil {
		t.Fatal("Read with a corrupted region table: want error, got nil")
	}
}

func TestRead_MetadataItemLengthExceedsRegion(t *testing.T) {
	buf := buildFixture(1024*1024, 4*1024*1024)
	// The File Parameters item entry is the metadata table's first entry,
	// at metadataRegionOffset+32; its Length field is the 4 bytes at +20.
	const metadataRegionOffset = 2 * 1024 * 1024
	binary.LittleEndian.PutUint32(buf[metadataRegionOffset+32+20:], 0xFFFFFFFF)
	if _, err := Read(bytes.NewReader(buf)); err == nil {
		t.Fatal("Read with an out-of-bounds metadata item length: want error, got nil")
	}
}

// TestRead_MetadataItemLengthExceedsSpecMax is the regression test for the
// bug where a metadata item length was only bounded against
// MetadataRegionLength -- a value read from the same untrusted file, so a
// crafted VHDX could inflate both together and defeat that bound alone.
// This inflates the declared metadata region length too (and recomputes
// the region-table checksum, since buildFixture's original one no longer
// matches), so the item length here passes the region-length-relative
// check and can only be caught by the independent [MS-VHDX] §2.6.1.2
// 1 MiB ceiling.
func TestRead_MetadataItemLengthExceedsSpecMax(t *testing.T) {
	buf := buildFixture(1024*1024, 4*1024*1024)
	const (
		metadataRegionOffset = 2 * 1024 * 1024
		inflatedRegionLength = 2 * 1024 * 1024
		oversizedItemLength  = maxMetadataItemLength + (1024 * 1024) // 2 MiB: > spec max, but < inflatedRegionLength
	)

	// Region table entry 1 (Metadata) is at regionTable1Offset+16+32; its
	// Length field is the 4 bytes at +24 within that entry.
	const metadataRegionEntryOffset = regionTable1Offset + 16 + 32
	binary.LittleEndian.PutUint32(buf[metadataRegionEntryOffset+24:], inflatedRegionLength)
	rt := buf[regionTable1Offset : regionTable1Offset+regionTableSize]
	binary.LittleEndian.PutUint32(rt[4:8], 0) // zero before recomputing, §2.2.3.1
	binary.LittleEndian.PutUint32(rt[4:8], crc32.Checksum(rt, castagnoliTable))

	// File Parameters item's Length field, metadataRegionOffset+32+20.
	binary.LittleEndian.PutUint32(buf[metadataRegionOffset+32+20:], oversizedItemLength)

	_, err := Read(bytes.NewReader(buf))
	if err == nil {
		t.Fatal("Read with a metadata item length over the spec max (but under the region length): want error, got nil")
	}
	if !strings.Contains(err.Error(), "spec maximum") {
		t.Errorf("Read error = %q, want it to name the spec maximum", err)
	}
}

func TestRead_NotAVHDX(t *testing.T) {
	_, err := Read(bytes.NewReader(make([]byte, 4096)))
	if !errors.Is(err, ErrNotAVHDX) {
		t.Fatalf("Read(garbage) = %v, want ErrNotAVHDX", err)
	}
}

// TestRead_TooShortForSignature: Read returns ErrNotAVHDX for a file too short
// to hold the 8-byte signature.
func TestRead_TooShortForSignature(t *testing.T) {
	_, err := Read(bytes.NewReader(make([]byte, 3)))
	if !errors.Is(err, ErrNotAVHDX) {
		t.Fatalf("Read(3-byte file) = %v, want ErrNotAVHDX", err)
	}
}
