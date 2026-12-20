package release

import (
	"crypto/x509"
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wintrust          = windows.NewLazySystemDLL("wintrust.dll")
	provDataFromState = wintrust.NewProc("WTHelperProvDataFromStateData")
	provSigner        = wintrust.NewProc("WTHelperGetProvSignerFromChain")
)

// Authenticode checks that a file carries a valid Authenticode signature
// from Signer: Windows checks the signature and builds its chain
// (WinVerifyTrust), then Signer.Check checks whose it is.
func Authenticode(file string) error {
	s, err := Verify(file)
	if err != nil {
		return err
	}
	return signer().Check(s)
}

// FileVersion is the ProductVersion a file's version resource gives, in
// the first language it has one in: the installer's, which installer.nsi
// sets from the release's tag.
func FileVersion(file string) (string, error) {
	size, err := windows.GetFileVersionInfoSize(file, nil)
	if err != nil {
		return "", err
	}
	buf := make([]byte, size)
	if err = windows.GetFileVersionInfo(file, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return "", err
	}
	var p unsafe.Pointer
	var n uint32
	if err = windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&p), &n); err != nil || n < 4 {
		return "", errors.New("it has no version resource")
	}
	pairs := unsafe.Slice((*uint16)(p), n/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		var v unsafe.Pointer
		var vn uint32
		key := fmt.Sprintf(`\StringFileInfo\%04x%04x\ProductVersion`, pairs[i], pairs[i+1])
		if windows.VerQueryValue(unsafe.Pointer(&buf[0]), key, unsafe.Pointer(&v), &vn) == nil && vn > 0 {
			return windows.UTF16PtrToString((*uint16)(v)), nil
		}
	}
	return "", errors.New("its version resource names no product version")
}

// cryptProviderSgnr is CRYPT_PROVIDER_SGNR, to its counter-signers.
type cryptProviderSgnr struct {
	size           uint32
	verifyAsOf     windows.Filetime
	certs          uint32
	chain          unsafe.Pointer // CRYPT_PROVIDER_CERT[certs]
	signerType     uint32
	signer         uintptr
	err            uint32
	counterSigners uint32
	counterSigner  unsafe.Pointer // CRYPT_PROVIDER_SGNR[counterSigners]
}

// cryptProviderCert is the start of CRYPT_PROVIDER_CERT.
type cryptProviderCert struct {
	size uint32
	cert *windows.CertContext
}

// Verify has Windows check a file's Authenticode signature, as
// verify-installer.ps1's Get-AuthenticodeSignature does, and says whose it
// is. Windows also asks each certificate's authority whether it was
// revoked, every one in the chain but the root, the signer's and the
// timestamp's: a revoked one is refused. When Windows can't find out (no
// network to the authority, or a proxy in the way), the signature is
// checked again without asking and taken, with Revocation false: a PC
// that fetched the installer but can't reach a revocation list still
// updates, and a revoked certificate is refused wherever Windows can tell.
func Verify(file string) (Signature, error) {
	s, err := verifyAs(file, windows.WTD_REVOKE_WHOLECHAIN)
	if err == nil {
		s.Revocation = true
		return s, nil
	}
	if revocationUnknown(err) {
		return verifyAs(file, windows.WTD_REVOKE_NONE)
	}
	return s, err
}

// verifyAs is verify; a test stands in for Windows' answers.
var verifyAs = verify

// revocationUnknown reports whether Windows refused a signature only
// because it couldn't learn whether a certificate was revoked: never for
// one it learned was revoked, or any other fault.
func revocationUnknown(err error) bool {
	var e syscall.Errno
	if !errors.As(err, &e) {
		return false
	}
	switch windows.Handle(e) {
	case windows.CERT_E_REVOCATION_FAILURE, windows.CRYPT_E_REVOCATION_OFFLINE, windows.CRYPT_E_NO_REVOCATION_CHECK:
		return true
	}
	return false
}

// verify is Verify with revocation checked as revocation says.
func verify(file string, revocation uint32) (Signature, error) {
	path, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return Signature{}, err
	}
	info := windows.WinTrustFileInfo{FilePath: path}
	info.Size = uint32(unsafe.Sizeof(info))
	data := trustData(&info, revocation)
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	defer func() {
		data.StateAction = windows.WTD_STATEACTION_CLOSE
		_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	}()
	if err != nil {
		return Signature{}, fmt.Errorf("its signature isn't valid: %w", err)
	}
	prov, _, _ := provDataFromState.Call(uintptr(data.StateData))
	if prov == 0 {
		return Signature{}, errors.New("Windows kept nothing of its signature")
	}
	p, _, _ := provSigner.Call(prov, 0, 0, 0)
	if p == 0 {
		return Signature{}, errors.New("its signature has no signer")
	}
	// Windows' memory, kept until the state closes, not Go's.
	sg := *(**cryptProviderSgnr)(unsafe.Pointer(&p))
	s := Signature{Timestamped: timestamped(sg)}
	if sg.certs == 0 || sg.chain == nil {
		return s, errors.New("its signer has no certificate")
	}
	// Each CRYPT_PROVIDER_CERT starts with its size and then the
	// certificate; the first is the signer's, the last the root's.
	stride := uintptr(*(*uint32)(sg.chain))
	if stride < unsafe.Sizeof(cryptProviderCert{}) {
		return s, errors.New("Windows described its chain in a way this app doesn't know")
	}
	cert := func(i uint32) (*x509.Certificate, error) {
		ctx := *(**windows.CertContext)(unsafe.Add(sg.chain, uintptr(i)*stride+unsafe.Offsetof(cryptProviderCert{}.cert)))
		if ctx == nil {
			return nil, errors.New("a certificate is missing from its chain")
		}
		return x509.ParseCertificate(append([]byte(nil), unsafe.Slice(ctx.EncodedCert, ctx.Length)...))
	}
	if s.Signer, err = cert(0); err != nil {
		return s, err
	}
	s.Root, err = cert(sg.certs - 1)
	return s, err
}

// trustData asks WinVerifyTrust to check info's file, keeping what it
// learns until it is asked to close, with revocation checked as
// revocation says: for a chain, every certificate but the root's.
func trustData(info *windows.WinTrustFileInfo, revocation uint32) windows.WinTrustData {
	data := windows.WinTrustData{UIChoice: windows.WTD_UI_NONE, RevocationChecks: revocation,
		UnionChoice: windows.WTD_CHOICE_FILE, StateAction: windows.WTD_STATEACTION_VERIFY, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(info)}
	if revocation != windows.WTD_REVOKE_NONE {
		data.ProvFlags = windows.WTD_REVOCATION_CHECK_CHAIN_EXCLUDE_ROOT
	}
	data.Size = uint32(unsafe.Sizeof(data))
	return data
}

// timestamped reports whether Windows found a timestamp on the signature
// and checked it: a counter-signer, of either kind (an RFC 3161 timestamp,
// in the signature's unauthenticated attributes, or an older Authenticode
// counter-signature), that Windows found no fault in.
func timestamped(sg *cryptProviderSgnr) bool {
	if sg.counterSigners == 0 || sg.counterSigner == nil {
		return false
	}
	stride := uintptr(*(*uint32)(sg.counterSigner))
	if stride < unsafe.Offsetof(cryptProviderSgnr{}.counterSigners) {
		return false
	}
	for i := range sg.counterSigners {
		if c := (*cryptProviderSgnr)(unsafe.Add(sg.counterSigner, uintptr(i)*stride)); c.err == 0 {
			return true
		}
	}
	return false
}
