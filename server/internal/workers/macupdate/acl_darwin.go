//go:build darwin

package macupdate

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ls lists a folder's access list (-e), which its mode doesn't show.
const ls = "/bin/ls"

// clearACL takes any access list off the private folder, so nothing gives
// another account a way in that its owner and mode don't.
func clearACL(dir string) error {
	_, err := run(context.Background(), time.Minute, chmod, "-N", dir)
	return err
}

// aclWrites is what an access list entry allows that lets an account put
// something in a folder, take something out, or give itself that.
var aclWrites = []string{"add_file", "add_subdirectory", "delete_child", "delete", "write", "append", "writesecurity", "chown"}

// aclLetsOthersWrite refuses a folder above the private one whose access
// list lets an account but this one and root write in it, which its owner
// and mode don't show.
func aclLetsOthersWrite(p string) error {
	out, err := run(context.Background(), time.Minute, ls, "-lde", p)
	if err != nil {
		return err
	}
	me := map[string]bool{"user:root": true}
	if u, err := user.LookupId(strconv.Itoa(os.Geteuid())); err == nil {
		me["user:"+u.Username] = true
	}
	return aclRefuses(p, string(out), me)
}

// aclRefuses reads ls -lde's listing of p's access list: an entry per line
// after the first, "N: principal [inherited] allow|deny permissions".
func aclRefuses(p, listing string, me map[string]bool) error {
	lines := strings.Split(strings.TrimSpace(listing), "\n")
	for _, line := range lines[min(1, len(lines)):] {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		allow := slices.Index(f, "allow")
		if allow < 0 || allow == len(f)-1 || me[f[1]] {
			continue
		}
		for perm := range strings.SplitSeq(f[allow+1], ",") {
			if slices.Contains(aclWrites, perm) {
				return fmt.Errorf("%s lets %s write in it through its access list (%s)", p, f[1], f[allow+1])
			}
		}
	}
	return nil
}
