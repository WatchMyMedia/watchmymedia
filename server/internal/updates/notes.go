package updates

import (
	"embed"
	"io/fs"
	"strings"
)

// notes holds this build's own release's notes, as the build put them
// there (deploy/release/embed-notes.sh): notes/X.Y.Z.md, the section of
// CHANGELOG.md the GitHub release has. A build that ran no script, or of a
// version that is no release's, has only .gitkeep.
//
//go:embed all:notes
var notes embed.FS

// CurrentNotes are the notes of the release this server is, as Markdown
// without their heading, and whether there are any: none for a build that
// is no release (a development build, a commit between tags, a dirty
// tree), and none for one built without them. A pre-release has the notes
// of the release it leads to.
func CurrentNotes(version string) (string, bool) { return NotesIn(notes, version) }

// NotesIn are a release's notes as CurrentNotes reads them, from fsys laid
// out as the embedded folder is (notes/X.Y.Z.md): tests give their own.
func NotesIn(fsys fs.FS, version string) (string, bool) {
	if !isRelease(version) {
		return "", false
	}
	release, _, _ := strings.Cut(strings.TrimPrefix(version, "v"), "-")
	b, err := fs.ReadFile(fsys, "notes/"+release+".md")
	if err != nil {
		return "", false
	}
	text := strings.TrimSpace(string(b))
	return text, text != ""
}
