package api

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/shares"
)

// Network shares and the Windows service. A server running as a Windows
// service (internal/shares) signs in to each NAS or computer with a name
// and password kept for it, says which account it runs as when it can't
// read a folder, and tells a drive letter it can't see from a folder that
// isn't there. On any other server these fields are absent and the routes
// list nothing.

func init() {
	// The sign-in's request carries a password: its refusals quote no value
	// back, as the AI keys' don't (withoutKeyValues).
	aiKeyOperations["saveShareSignIn"] = true
}

// ShareState is a \\computer\share folder as a Windows service reaches it.
type ShareState struct {
	Host    string `json:"host" doc:"The computer or NAS."`
	Share   string `json:"share" doc:"The share's name on it."`
	User    string `json:"user,omitempty" required:"false" doc:"The user the server signs in to host as; absent when it keeps no sign-in for it."`
	Problem string `json:"problem,omitempty" required:"false" doc:"Why the share couldn't be read: sign-in (the computer didn't let the server's own account in: give it a sign-in), refused (it refused the sign-in's name or password), offline (it didn't answer), no-share (it has no share of that name) or conflict (Windows is signed in to it as another user). A plain string: ignore values you don't know. Absent when the last attempt worked."`
	Message string `json:"message,omitempty" required:"false" doc:"The problem in words."`
}

// shareState is the state of path when it is a share on a server that is a
// Windows service, or nil.
func shareState(deps Deps, path string) *ShareState {
	if !deps.Shares.Service() {
		return nil
	}
	host, share, ok := shares.Split(path)
	if !ok {
		return nil
	}
	out := &ShareState{Host: host, Share: share}
	if s, ok := deps.Shares.For(host); ok {
		out.Host, out.User = s.Host, s.User
	}
	if p := deps.Shares.Problem(path); p != nil {
		out.Problem, out.Message = string(p.Kind), p.Error()
	}
	return out
}

// checkFolder is the folder check of Add a folder. On a Windows service it
// signs in to a share first, names the account a folder has to be readable
// by, and says when a path is on a drive letter the service can't see.
func checkFolder(ctx context.Context, deps Deps, p string) PathCheck {
	if !deps.Shares.Service() {
		return checkPath(p)
	}
	if shares.MappedDrive(p) {
		out := PathCheck{Path: p, Sample: []string{}, MappedDrive: true, Account: deps.Shares.Account()}
		return out
	}
	// Signing in first, so the check reads the share as the scans will.
	// Its problem, if any, is the share's (shareState).
	_ = deps.Shares.Reach(ctx, p)
	out := checkPath(p)
	out.Account = deps.Shares.Account()
	if _, _, ok := shares.Split(p); !ok {
		// A folder on this PC the service isn't allowed to read: the
		// notification area offers to give it access while it is added.
		switch {
		case out.Exists && !out.Readable:
			deps.Shares.NoteClosed(out.Path)
		case out.Readable:
			deps.Shares.Opened(out.Path)
		}
		return out
	}
	out.Share = shareState(deps, p)
	if !out.Readable && out.Share.Problem == "" {
		// The service's own account, or the sign-in, was refused, or the
		// computer is off: say which, rather than that it wasn't found.
		_, err := os.ReadDir(out.Path)
		if e := deps.Shares.Classify(out.Path, err); e != nil {
			out.Share.Problem, out.Share.Message = string(e.Kind), e.Error()
		}
	}
	if out.Share.Problem == string(shares.KindSignIn) {
		out.Exists = true // it's there; the server isn't let in yet
	}
	return out
}

// ShareSignIn is a NAS or computer the server signs in to.
type ShareSignIn struct {
	Host      string       `json:"host" doc:"The computer or NAS, as typed in its \\\\computer\\share paths."`
	User      string       `json:"user" doc:"The user the server signs in as. The password is never sent back."`
	Libraries []LibraryRef `json:"libraries" nullable:"false" doc:"The libraries with a folder on this computer."`
	Problem   string       `json:"problem,omitempty" required:"false" doc:"Why one of its shares couldn't be read the last time it was tried, as ShareState.problem."`
	Message   string       `json:"message,omitempty" required:"false"`
}

// ShareSignIns is the Libraries page's Network sign-ins.
type ShareSignIns struct {
	Service bool          `json:"service" doc:"The server runs as a Windows service, the only time it keeps sign-ins for network shares."`
	Account string        `json:"account,omitempty" required:"false" doc:"The Windows account the service runs as (NT SERVICE\\WatchMyMedia)."`
	SignIns []ShareSignIn `json:"signIns" nullable:"false"`
}

type ShareSignInsOutput struct{ Body ShareSignIns }

type SaveShareSignInInput struct {
	Body struct {
		Path     string `json:"path" minLength:"3" doc:"A \\\\computer\\share path on the computer to sign in to: the server tries the sign-in on it."`
		User     string `json:"user" minLength:"1" maxLength:"256" doc:"A user that computer knows."`
		Password string `json:"password" minLength:"1" maxLength:"256" doc:"Kept encrypted for the server's Windows account; never sent back or logged."`
	}
}

// ShareSignInResult is a sign-in tried: kept when the computer took it.
type ShareSignInResult struct {
	OK      bool         `json:"ok" doc:"The computer took the sign-in, and the server keeps it for every share on that computer."`
	SignIn  *ShareSignIn `json:"signIn,omitempty" required:"false"`
	Problem string       `json:"problem,omitempty" required:"false" doc:"Why it wasn't taken, as ShareState.problem: refused, offline, no-share, conflict or other."`
	Message string       `json:"message" doc:"What happened, in words."`
}

type ShareSignInResultOutput struct{ Body ShareSignInResult }

type ShareHostInput struct {
	Host string `path:"host" doc:"The computer, as its sign-in names it."`
}

func registerShares(h huma.API, deps Deps) {
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "listShareSignIns",
		Method:      http.MethodGet,
		Path:        Prefix + "/settings/share-sign-ins",
		Summary:     "Network sign-ins (admin)",
		Description: "The NAS or computers a server running as a Windows service signs in to, with the user each sign-in uses and the libraries reading from it. Empty, with service false, on any other server.",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, _ *struct{}) (*ShareSignInsOutput, error) {
		out := ShareSignIns{Service: deps.Shares.Service(), Account: deps.Shares.Account(), SignIns: []ShareSignIn{}}
		if !out.Service {
			return &ShareSignInsOutput{Body: out}, nil
		}
		folders, err := shareFolders(ctx, deps)
		if err != nil {
			return nil, err
		}
		for _, s := range deps.Shares.List() {
			out.SignIns = append(out.SignIns, signInReply(deps, s, folders))
		}
		return &ShareSignInsOutput{Body: out}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "saveShareSignIn",
		Method:      http.MethodPut,
		Path:        Prefix + "/settings/share-sign-ins",
		Summary:     "Sign in to a NAS or computer (admin)",
		Description: "Tries the user and password on the share the path names, and keeps them for every share on that computer when it takes them, in place of the one kept before. A refusal, a computer that doesn't answer and the rest are ok false with a problem (200). 409 when the server isn't a Windows service. Away from trusted networks requires HTTPS and password confirmation (403 confirm-password).",
		Tags:        []string{"settings"},
	}), func(ctx context.Context, in *SaveShareSignInInput) (*ShareSignInResultOutput, error) {
		if err := requireConfirmed(ctx, deps, "saveShareSignIn", nil); err != nil {
			return nil, err
		}
		if !deps.Shares.Service() {
			return nil, huma.Error409Conflict("share sign-ins are kept only when the server runs as a Windows service")
		}
		path := strings.TrimSpace(in.Body.Path)
		if _, _, ok := shares.Split(path); !ok {
			return nil, huma.Error422UnprocessableEntity(`path must be a \\computer\share path`)
		}
		s, err := deps.Shares.Put(ctx, path, in.Body.User, shares.NewSecret(in.Body.Password))
		if e, ok := errors.AsType[*shares.Error](err); ok {
			return &ShareSignInResultOutput{Body: ShareSignInResult{Problem: string(e.Kind), Message: e.Error()}}, nil
		}
		if err != nil {
			return nil, err
		}
		folders, err := shareFolders(ctx, deps)
		if err != nil {
			return nil, err
		}
		reply := signInReply(deps, s, folders)
		// Scan the libraries on that computer again, now they can be read.
		if deps.Scanner != nil {
			for _, l := range reply.Libraries {
				deps.Scanner.Request(l.ID)
			}
		}
		return &ShareSignInResultOutput{Body: ShareSignInResult{OK: true, SignIn: &reply, Message: "The server signs in to " + s.Host + " as " + s.User + "."}}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "removeShareSignIn",
		Method:        http.MethodDelete,
		Path:          Prefix + "/settings/share-sign-ins/{host}",
		Summary:       "Forget a network sign-in (admin)",
		Description:   "The server stops signing in to the computer, and its folders there can't be read until it has a sign-in again; their titles stay. Away from trusted networks requires HTTPS and password confirmation (403 confirm-password).",
		Tags:          []string{"settings"},
		DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *ShareHostInput) (*struct{}, error) {
		if err := requireConfirmed(ctx, deps, "removeShareSignIn", in.Host); err != nil {
			return nil, err
		}
		if _, ok := deps.Shares.For(in.Host); !ok {
			return nil, huma.Error404NotFound("no sign-in for that computer")
		}
		return nil, deps.Shares.Remove(in.Host)
	})
}

// shareFolder is a library folder on a share.
type shareFolder struct {
	host, path string
	lib        db.Library
}

func shareFolders(ctx context.Context, deps Deps) ([]shareFolder, error) {
	libs, err := library.EachFolder(ctx, deps.Queries)
	if err != nil {
		return nil, err
	}
	var out []shareFolder
	for _, l := range libs {
		if host, _, ok := shares.Split(l.Path); ok {
			out = append(out, shareFolder{host: host, path: l.Path, lib: l})
		}
	}
	return out, nil
}

func signInReply(deps Deps, s shares.SignIn, folders []shareFolder) ShareSignIn {
	out := ShareSignIn{Host: s.Host, User: s.User, Libraries: []LibraryRef{}}
	seen := map[int64]bool{}
	for _, f := range folders {
		if !strings.EqualFold(f.host, s.Host) {
			continue
		}
		if !seen[f.lib.ID] {
			seen[f.lib.ID] = true
			out.Libraries = append(out.Libraries, libraryRef(f.lib))
		}
		if p := deps.Shares.Problem(f.path); p != nil && out.Problem == "" {
			out.Problem, out.Message = string(p.Kind), p.Error()
		}
	}
	sort.Slice(out.Libraries, func(i, j int) bool { return out.Libraries[i].Name < out.Libraries[j].Name })
	return out
}

// LocalFolder is a library folder on this PC that a Windows service can't
// read, for the notification-area app's Give access row.
type LocalFolder struct {
	Path string `json:"path"`
	// Write is a recordings library's folder, which the service writes to.
	Write bool `json:"write,omitempty"`
}

// unreadableFolders are the library folders on this PC that a Windows
// service can't read. A folder that can be read again is scanned again.
func unreadableFolders(ctx context.Context, deps Deps) []LocalFolder {
	if !deps.Shares.Service() || deps.Queries == nil {
		return nil
	}
	libs, err := library.EachFolder(ctx, deps.Queries)
	if err != nil {
		return nil
	}
	recordings := map[int64]bool{}
	if deps.Recordings != nil {
		if s, err := deps.Recordings.Settings(ctx); err == nil {
			recordings[s.TVLibraryID], recordings[s.MovieLibraryID] = true, true
		}
	}
	var folders []shares.LocalFolder
	for _, l := range libs {
		if _, _, share := shares.Split(l.Path); share || l.Path == "" {
			continue
		}
		folders = append(folders, shares.LocalFolder{Path: l.Path, LibraryID: l.ID, Write: recordings[l.ID]})
	}
	// With the folders a folder check found closed to the service while an
	// admin adds them, which the notification area offers to open too.
	unreadable, back := deps.Shares.Unreadable(deps.Shares.WithClosed(folders), permissionRefused)
	for _, f := range back {
		switch {
		case f.LibraryID == 0:
			deps.Shares.Opened(f.Path)
		case deps.Scanner != nil:
			deps.Scanner.Request(f.LibraryID)
		}
	}
	out := make([]LocalFolder, 0, len(unreadable))
	for _, f := range unreadable {
		out = append(out, LocalFolder{Path: f.Path, Write: f.Write})
	}
	return out
}

// permissionRefused reports a folder that is there but can't be read.
func permissionRefused(path string) bool {
	f, err := os.Open(path)
	if err == nil {
		_, err = f.Readdirnames(1)
		_ = f.Close()
		if errors.Is(err, io.EOF) {
			err = nil
		}
	}
	return errors.Is(err, fs.ErrPermission)
}
