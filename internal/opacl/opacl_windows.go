//go:build windows

package opacl

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/bojanrajkovic/runny/internal/bounded"
)

// ListIDs reads homeDir's DACL and returns the SID string of every operator
// ACE, skipping the username resolution that List does. It still looks up each
// account's type, and that lookup can contact a domain controller. See
// operatorSIDs.
func ListIDs(homeDir string) ([]string, error) {
	sd, err := windows.GetNamedSecurityInfo(homeDir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return nil, fmt.Errorf("reading %s's security descriptor: %w", homeDir, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return nil, fmt.Errorf("reading %s's DACL: %w", homeDir, err)
	}
	return operatorSIDs(dacl)
}

// operatorSIDs walks a DACL and applies the operator membership rule,
// validated against a real installed system daemon's home DACL: an
// ACCESS_ALLOWED ACE, not INHERIT_ONLY (an inherit-only ACE grants nothing
// on the directory itself), whose mask carries FILE_WRITE_DATA (the
// operator-defining bit, exactly like darwin's ACL_WRITE_DATA check — it is
// what lets a principal write to inherited artifacts), for a SID that is not a
// well-known / service principal.
//
// The well-known exclusion is structural — by SID-string prefix, BEFORE
// trusting LookupAccountSid's type — because that type check is not reliable:
// in the daemon's own process context LookupAccountSid reports the service SID
// `NT SERVICE\runnyd` (S-1-5-80-*) as SidTypeUser, which would slip the
// bootstrap's own service ACE into the operator set — the daemon counting
// itself as an operator. ExcludedSID drops SYSTEM/LOCAL SERVICE/NETWORK
// SERVICE, the S-1-5-32- built-in aliases
// (Administrators, Users, ...), and the S-1-5-80- service range up front. The
// SidTypeUser check is kept as a secondary filter: it still drops the SID of
// a deleted account, which no longer resolves. To check one caller, use HasID,
// which works when the domain controller is unreachable. The DACL's uint16 ACE
// count limits the loop.
func operatorSIDs(dacl *windows.ACL) ([]string, error) {
	if dacl == nil {
		// A nil DACL means "everything allowed" via no entries at all — not
		// a state the install bootstrap ever writes, and nothing enumerable.
		return nil, nil
	}
	var ids []string
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return nil, fmt.Errorf("reading ACE %d: %w", i, err)
		}
		if !operatorACEShape(ace.Header.AceType, ace.Header.AceFlags, uint32(ace.Mask)) {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		s := sid.String()
		if ExcludedSID(s) {
			continue
		}
		if _, _, accType, err := sid.LookupAccount(""); err != nil || accType != windows.SidTypeUser {
			continue
		}
		ids = append(ids, s)
	}
	return ids, nil
}

// HasID reports whether id holds an operator ACE on homeDir. operatorGate
// (internal/socket) calls it on every RPC. HasID compares SIDs and skips the name
// lookup that operatorSIDs does. That lookup can contact the domain controller, so
// an unreachable controller would lock operators out of the daemon. operatorSIDs
// needs the lookup because it uses each account's type to leave out groups and
// deleted accounts.
func HasID(homeDir, id string) (bool, error) {
	sd, err := windows.GetNamedSecurityInfo(homeDir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false, fmt.Errorf("reading %s's security descriptor: %w", homeDir, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return false, fmt.Errorf("reading %s's DACL: %w", homeDir, err)
	}
	if dacl == nil {
		return false, nil
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return false, fmt.Errorf("reading ACE %d: %w", i, err)
		}
		if !operatorACEShape(ace.Header.AceType, ace.Header.AceFlags, uint32(ace.Mask)) {
			continue
		}
		s := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		if !ExcludedSID(s) && s == id {
			return true, nil
		}
	}
	return false, nil
}

// ExcludedSID reports whether a SID string can never be an operator: the
// well-known singletons SYSTEM (S-1-5-18), LOCAL SERVICE (S-1-5-19), and
// NETWORK SERVICE (S-1-5-20); the S-1-5-32- built-in alias range
// (Administrators, Users, and the rest); and the S-1-5-80- service SID range
// (`NT SERVICE\*`, including the daemon's own account). Prefix-matched so it is
// independent of LookupAccountSid's type verdict, which misreports the service
// SID as a user in the daemon's context.
func ExcludedSID(sid string) bool {
	switch sid {
	case "S-1-5-18", "S-1-5-19", "S-1-5-20":
		return true
	}
	return strings.HasPrefix(sid, "S-1-5-32-") || strings.HasPrefix(sid, "S-1-5-80-")
}

// operatorACEShape is the type/flags/mask half of the membership rule, kept
// pure (no syscalls) so it is unit-testable against synthetic ACE data; the
// SidTypeUser half needs a live account lookup and stays in operatorSIDs.
func operatorACEShape(aceType, aceFlags uint8, mask uint32) bool {
	return aceType == windows.ACCESS_ALLOWED_ACE_TYPE &&
		aceFlags&windows.INHERIT_ONLY_ACE == 0 &&
		mask&windows.FILE_WRITE_DATA != 0
}

// StampSocket is a no-op on windows: the control channel is a named pipe whose
// security descriptor is built when the pipe is created (internal/socket's
// listen), not a filesystem node anything can stamp afterwards.
func StampSocket(ctx bounded.Context, homeDir, sock string) error { return nil }
