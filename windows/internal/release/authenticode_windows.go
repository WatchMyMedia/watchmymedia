package release

import (
	"crypto/x509"
	"errors"
	"fmt"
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
	return Signer.Check(s)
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
}

// cryptProviderCert is the start of CRYPT_PROVIDER_CERT.
type cryptProviderCert struct {
	size uint32
	cert *windows.CertContext
}

// Verify has Windows check a file's Authenticode signature, as
// verify-installer.ps1's Get-AuthenticodeSignature does, without checking
// revocation, and says whose it is.
func Verify(file string) (Signature, error) {
	path, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return Signature{}, err
	}
	info := windows.WinTrustFileInfo{FilePath: path}
	info.Size = uint32(unsafe.Sizeof(info))
	data := windows.WinTrustData{UIChoice: windows.WTD_UI_NONE, RevocationChecks: windows.WTD_REVOKE_NONE,
		UnionChoice: windows.WTD_CHOICE_FILE, StateAction: windows.WTD_STATEACTION_VERIFY, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&info)}
	data.Size = uint32(unsafe.Sizeof(data))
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
	s := Signature{Timestamped: sg.counterSigners > 0}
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
