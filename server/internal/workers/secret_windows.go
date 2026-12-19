//go:build windows

package workers

import "golang.org/x/sys/windows"

// secureFile gives path an access list of its own, inheriting nothing from
// the worker's folder: the account the worker runs as, SYSTEM and
// Administrators, who run and switch a worker installed as a service, and
// with readers also every user of the PC, read only. The tray of a worker
// run as a service reads control.json that way, while its key and the
// control token that changes its server stay with Administrators.
func secureFile(path string, readers bool) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	grant := func(sid *windows.SID, access windows.ACCESS_MASK) (windows.EXPLICIT_ACCESS, error) {
		return windows.EXPLICIT_ACCESS{AccessPermissions: access, AccessMode: windows.GRANT_ACCESS, Inheritance: windows.NO_INHERITANCE,
			Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_UNKNOWN, TrusteeValue: windows.TrusteeValueFromSID(sid)}}, nil
	}
	entries := make([]windows.EXPLICIT_ACCESS, 0, 4)
	me, _ := grant(user.User.Sid, windows.GENERIC_ALL)
	entries = append(entries, me)
	known := []windows.WELL_KNOWN_SID_TYPE{windows.WinLocalSystemSid, windows.WinBuiltinAdministratorsSid}
	if readers {
		known = append(known, windows.WinBuiltinUsersSid)
	}
	for _, k := range known {
		sid, err := windows.CreateWellKnownSid(k)
		if err != nil {
			return err
		}
		access := windows.ACCESS_MASK(windows.GENERIC_ALL)
		if k == windows.WinBuiltinUsersSid {
			access = windows.GENERIC_READ
		}
		e, _ := grant(sid, access)
		entries = append(entries, e)
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

// twoControlFiles: on Windows, a worker run as a service is read by the
// tray of whoever is signed in, who may not be an administrator.
const twoControlFiles = true
