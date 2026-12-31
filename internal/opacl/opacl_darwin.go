//go:build darwin

package opacl

/*
#include <sys/types.h>
#include <sys/acl.h>
#include <membership.h>
#include <stdint.h>
#include <stdlib.h>
#include <errno.h>

// read_acl_allow_uids reads ALLOW ACEs whose principal resolves to a uid AND
// whose permission set carries write. write is the operator-defining bit,
// not an arbitrary filter: it is what lets a principal connect() to the
// socket. Without this check, the
// _runny service account's read-only ACE (sysdaemon's serviceACE, granted so
// the daemon can read operator-landed files) would count as an operator.
// Returns the count written to out (<=max), or -1 if the path carries no ACL.
static int read_acl_allow_uids(const char *path, uint32_t *out, int max) {
    errno = 0;
    acl_t acl = acl_get_file(path, ACL_TYPE_EXTENDED);
    if (acl == NULL) {
        return -1; // no extended ACL, or unreadable (errno set)
    }
    int n = 0;
    acl_entry_t entry;
    for (int r = acl_get_entry(acl, ACL_FIRST_ENTRY, &entry);
         r == 0;
         r = acl_get_entry(acl, ACL_NEXT_ENTRY, &entry)) {
        acl_tag_t tag;
        if (acl_get_tag_type(entry, &tag) != 0 || tag != ACL_EXTENDED_ALLOW) {
            continue;
        }
        acl_permset_t permset;
        if (acl_get_permset(entry, &permset) != 0 || acl_get_perm_np(permset, ACL_WRITE_DATA) != 1) {
            continue;
        }
        void *q = acl_get_qualifier(entry); // guid_t* for user/group entries
        if (q == NULL) {
            continue;
        }
        uid_t id;
        int idtype;
        if (mbr_uuid_to_id((unsigned char *)q, &id, &idtype) == 0 && idtype == ID_TYPE_UID) {
            if (n < max) {
                out[n++] = (uint32_t)id;
            }
        }
        acl_free(q);
    }
    acl_free(acl);
    return n;
}
*/
import "C"

import (
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"github.com/bojanrajkovic/runny/internal/bounded"
)

// maxACLOperators limits how many entries ListIDs reads from one ACL.
// read_acl_allow_uids drops entries beyond this limit without an error, and those
// operators couldn't connect to the socket. The limit is far above any expected
// number of operators. A complete fix would return an error when the list is
// truncated.
const maxACLOperators = 1024

// ListIDs reads homeDir's ACL for ALLOW-user-with-write entries and returns
// the raw uids as decimal strings (os/user.User.Uid's platform-native
// convention), skipping the per-entry user.LookupId resolution List does —
// that resolution is display-only and the sole NSS-backed (potentially
// slow) part of List. HasID calls ListIDs on every RPC that the
// daemon checks, so ListIDs must not wait for a directory service.
func ListIDs(homeDir string) ([]string, error) {
	cpath := C.CString(homeDir)
	defer C.free(unsafe.Pointer(cpath))
	var buf [maxACLOperators]C.uint32_t
	n := int(C.read_acl_allow_uids(cpath, &buf[0], C.int(len(buf))))
	if n < 0 {
		return nil, nil // no ACL, or unreadable: no operators
	}
	ids := make([]string, n)
	for i := 0; i < n; i++ {
		ids[i] = strconv.FormatUint(uint64(buf[i]), 10)
	}
	return ids, nil
}

// StampSocket gives every current operator write on sock. A freshly created
// socket carries no operator entry of its own: the operator entry lives on the
// home dir and does not inherit, and the socket is 0600 owned by the daemon
// (internal/socket's listen). The daemon re-creates the socket on every start,
// so without this a restart would lock every operator out of their own daemon.
//
// Windows needs no equivalent: its pipe has no filesystem node, and its security
// descriptor names only the daemon's own SID and Authenticated Users. On Windows,
// operatorGate (internal/socket) checks the caller on every call. StampSocket
// reads the operator set from the home dir's ACL, the only place that lists
// operators.
//
// An operator whose identity no longer resolves to a name cannot be stamped --
// chmod addresses a principal by name -- and is logged rather than dropped
// quietly, because the consequence is that they are refused at connect().
func StampSocket(ctx bounded.Context, homeDir, sock string) error {
	ops, err := List(homeDir)
	if err != nil {
		return fmt.Errorf("reading %s's operator set: %w", homeDir, err)
	}
	for _, op := range ops {
		if op.User == "" {
			// chmod addresses a principal by name, so there is nothing to
			// stamp -- but this operator is refused at connect() until the
			// next restart, which is not an outcome to reach silently.
			slog.Warn("operator identity does not resolve to a name; they will be refused on the control socket",
				"operator_id", op.ID, "socket", sock)
			continue
		}
		if err := addACE(ctx, OperatorACE(op.User), sock); err != nil {
			return err
		}
	}
	return nil
}

// addACE adds one entry to path's access list.
func addACE(ctx bounded.Context, ace, path string) error {
	out, err := exec.CommandContext(ctx, "/bin/chmod", "+a", ace, path).CombinedOutput()
	if err != nil {
		return fmt.Errorf("chmod +a %q %s: %w: %s", ace, path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// HasID reports whether id holds an operator ACE on homeDir. On darwin the ACL
// read yields raw uids with no name resolution involved, so there is no lookup
// that could fail and membership is simply the listing -- unlike windows,
// where the two paths must differ.
func HasID(homeDir, id string) (bool, error) {
	ids, err := ListIDs(homeDir)
	if err != nil {
		return false, err
	}
	return slices.Contains(ids, id), nil
}
