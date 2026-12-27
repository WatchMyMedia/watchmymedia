package api

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/db"
	"watchmymedia/server/internal/library"
	"watchmymedia/server/internal/scanner"
)

// A library holds one or more folders: Movies on two drives is one library
// with two folders, and a film with a file in each is one film. The routes
// here add a folder, remove one, and move folders between libraries, which
// is how libraries made before a library could hold several are combined.

// LibraryFolder is one of the folders a library reads. From API level 37.
type LibraryFolder struct {
	ID              int64               `json:"id" doc:"Folder ID."`
	Path            string              `json:"path" doc:"The folder on the server."`
	FileCount       *int64              `json:"fileCount,omitempty" required:"false" doc:"Video files present in it, without trailers. Only with folderCounts."`
	LastScannedAt   *time.Time          `json:"lastScannedAt,omitempty" required:"false" doc:"When a whole scan of this folder last finished."`
	LastScanError   *string             `json:"lastScanError,omitempty" required:"false" doc:"Why the last scan of this folder failed, such as a drive that is not mounted. Its files stay as they were, and the library's other folders are scanned all the same."`
	LastScanErrorAt *time.Time          `json:"lastScanErrorAt,omitempty" required:"false"`
	Watch           scanner.WatchStatus `json:"watch,omitzero" required:"false" doc:"How much of this folder the watcher covers."`
	Share           *ShareState         `json:"share,omitempty" required:"false" doc:"A \\\\computer\\share folder on a server that runs as a Windows service: the sign-in it uses and why the share couldn't be read the last time it was tried."`
}

type ListLibrariesInput struct {
	FolderCounts bool `query:"folderCounts" required:"false" doc:"Also count each folder's files (folders[].fileCount), for the page that lists folders. From API level 37."`
}

type LibraryFolderInput struct {
	ID       int64 `path:"id" doc:"Library ID."`
	FolderID int64 `path:"folderId" doc:"Folder ID, as the library's folders list it."`
}

type AddLibraryFolderInput struct {
	ID   int64 `path:"id" doc:"Library ID."`
	Body struct {
		Path string `json:"path" minLength:"1" maxLength:"4096" doc:"A folder on the server, as checkPath and browseFolders give it."`
	}
}

// LibraryFolderRemoval is what removing a folder takes out of its library.
type LibraryFolderRemoval struct {
	Files    int64 `json:"files" doc:"Video files indexed from the folder. The files on disk are not touched."`
	Titles   int64 `json:"titles" doc:"Movies or shows no file is left of once the folder is gone, which are removed. A title with a file in another of the library's folders stays."`
	Episodes int64 `json:"episodes" doc:"TV: episodes that lose a file."`
	Marks    int64 `json:"marks" doc:"Watched marks and resume points on the titles that are removed, everyone's."`
	People   int64 `json:"people" doc:"People those marks belong to."`
}

type LibraryFolderRemovalOutput struct{ Body LibraryFolderRemoval }

// LibraryRef names a library.
type LibraryRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Type string `json:"type" enum:"movie,tv"`
}

// LibraryFolderMove is what moving folders into a library does.
type LibraryFolderMove struct {
	Library        LibraryRef   `json:"library" doc:"The library the folders move into."`
	Folders        []string     `json:"folders" nullable:"false" doc:"The folders that move."`
	Files          int64        `json:"files" doc:"Files that change library. Nothing on disk is moved or renamed, and each file keeps its downloads, subtitles and skip markers."`
	InBoth         int64        `json:"inBoth" doc:"Movies or shows both libraries have, which become one with the files of both."`
	Arrive         int64        `json:"arrive" doc:"Movies or shows only the moving folders have, which move as they are."`
	PeopleWithBoth int64        `json:"peopleWithBoth" doc:"People with a watched mark or resume point on both copies of a title in inBoth. The one further along is kept: finished over unfinished, then the later."`
	Removed        []LibraryRef `json:"removed" nullable:"false" doc:"Libraries left with no folder, which are removed with their name, the rows people arranged on their pages and where their requests go."`
	Layouts        int64        `json:"layouts" doc:"People who arranged rows on a removed library's page. The library moved into keeps its own."`
	Reread         bool         `json:"reread" doc:"A folder comes from a library of the other type: its files are read again as this library's type, and wait to be matched."`
	TitlesGone     int64        `json:"titlesGone" doc:"With reread: movies or shows no file is left of, which are removed."`
	EpisodesGone   int64        `json:"episodesGone" doc:"With reread: episodes that lose a file."`
	MarksGone      int64        `json:"marksGone" doc:"With reread: watched marks and resume points on the titles that are removed."`
	PeopleLosing   int64        `json:"peopleLosing" doc:"With reread: people those marks belong to."`
}

type LibraryFolderMoveOutput struct{ Body LibraryFolderMove }

type PlanLibraryFolderMoveInput struct {
	ID      int64   `path:"id" doc:"The library the folders would move into."`
	Folders []int64 `query:"folders" required:"true" minItems:"1" maxItems:"64" doc:"Folder IDs, comma separated."`
}

type MoveLibraryFoldersInput struct {
	ID   int64 `path:"id" doc:"The library the folders move into."`
	Body struct {
		Folders []int64 `json:"folders" minItems:"1" maxItems:"64" doc:"Folder IDs."`
	}
}

func registerLibraryFolders(h huma.API, deps Deps) {
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "addLibraryFolder",
		Method:        http.MethodPost,
		Path:          Prefix + "/libraries/{id}/folders",
		Summary:       "Add a folder to a library (admin)",
		Description:   "The folder is read as a root of its own: a show's folder is the top-level folder under it. A title with a file in it and in another of the library's folders is one title. Away from home it needs the password entered again (confirmPassword). From API level 37.",
		Tags:          []string{"libraries"},
		DefaultStatus: http.StatusCreated,
	}), func(ctx context.Context, in *AddLibraryFolderInput) (*LibraryOutput, error) {
		lib, err := getLibrary(ctx, deps, in.ID)
		if err != nil {
			return nil, err
		}
		if err := requireConfirmed(ctx, deps, "addLibraryFolder", in.ID); err != nil {
			return nil, err
		}
		path, err := libraryPath(in.Body.Path)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		if err := overlapping(ctx, deps, "", path); err != nil {
			return nil, err
		}
		if _, err := deps.Queries.CreateLibraryFolder(ctx, db.CreateLibraryFolderParams{LibraryID: lib.ID, Path: path}); err != nil {
			if db.IsUniqueViolation(err) {
				return nil, huma.Error409Conflict("a library already uses that folder")
			}
			return nil, err
		}
		if deps.Scanner != nil {
			deps.Scanner.Request(lib.ID)
		}
		body, err := libraryReply(ctx, deps, lib)
		if err != nil {
			return nil, err
		}
		return &LibraryOutput{Status: http.StatusCreated, Body: body}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "getLibraryFolderRemoval",
		Method:      http.MethodGet,
		Path:        Prefix + "/libraries/{id}/folders/{folderId}/removal",
		Summary:     "What removing a folder from a library would remove (admin)",
		Description: "Counts for the dialog before removeLibraryFolder. Nothing changes. 409 for the library's only folder. From API level 37.",
		Tags:        []string{"libraries"},
	}), func(ctx context.Context, in *LibraryFolderInput) (*LibraryFolderRemovalOutput, error) {
		if err := folderIn(ctx, deps, in.ID, in.FolderID); err != nil {
			return nil, err
		}
		r, err := library.PlanRemoveFolder(ctx, deps.Queries, in.FolderID)
		if err != nil {
			return nil, folderError(err)
		}
		return &LibraryFolderRemovalOutput{Body: folderRemoval(r)}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID:   "removeLibraryFolder",
		Method:        http.MethodDelete,
		Path:          Prefix + "/libraries/{id}/folders/{folderId}",
		Summary:       "Remove a folder from a library (admin)",
		Description:   "Files on disk are untouched. The folder's files leave the library; a title with no file in another of its folders is removed, with the watch history on it. 409 for the library's only folder: remove the library instead. Away from home it needs the password entered again (confirmPassword). From API level 37.",
		Tags:          []string{"libraries"},
		DefaultStatus: http.StatusNoContent,
	}), func(ctx context.Context, in *LibraryFolderInput) (*struct{}, error) {
		if err := folderIn(ctx, deps, in.ID, in.FolderID); err != nil {
			return nil, err
		}
		if err := requireConfirmed(ctx, deps, "removeLibraryFolder", in.ID); err != nil {
			return nil, err
		}
		if err := notBusy(deps, in.ID); err != nil {
			return nil, err
		}
		r, err := library.RemoveFolder(ctx, deps.Queries, in.FolderID)
		if err != nil {
			return nil, folderError(err)
		}
		publishChanged(deps, r.Library)
		return nil, nil
	})

	const moving = "Folders move together or not at all. From a library of the same type, every folder of it has to move (409 otherwise): its titles join this library's, a title both have becoming one, and it is removed. " +
		"From a library of the other type, the folder's files are read again as this library's type. From API level 37."
	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "planLibraryFolderMove",
		Method:      http.MethodGet,
		Path:        Prefix + "/libraries/{id}/folders/move",
		Summary:     "What moving folders into a library would do (admin)",
		Description: "Counts for the review before moveLibraryFolders. Nothing changes. " + moving,
		Tags:        []string{"libraries"},
	}), func(ctx context.Context, in *PlanLibraryFolderMoveInput) (*LibraryFolderMoveOutput, error) {
		plan, err := library.PlanMove(ctx, deps.Queries, in.ID, in.Folders)
		if err != nil {
			return nil, folderError(err)
		}
		body, err := folderMove(ctx, deps, plan)
		if err != nil {
			return nil, err
		}
		return &LibraryFolderMoveOutput{Body: body}, nil
	})

	huma.Register(h, adminOp(h, huma.Operation{
		OperationID: "moveLibraryFolders",
		Method:      http.MethodPost,
		Path:        Prefix + "/libraries/{id}/folders/move",
		Summary:     "Move folders into a library (admin)",
		Description: moving + " 409 while a library involved is being scanned or matched. Away from home it needs the password entered again (confirmPassword).",
		Tags:        []string{"libraries"},
	}), func(ctx context.Context, in *MoveLibraryFoldersInput) (*LibraryFolderMoveOutput, error) {
		if _, err := getLibrary(ctx, deps, in.ID); err != nil {
			return nil, err
		}
		if err := requireConfirmed(ctx, deps, "moveLibraryFolders", in.ID); err != nil {
			return nil, err
		}
		busy := []int64{in.ID}
		for _, id := range in.Body.Folders {
			if f, err := deps.Queries.GetLibraryFolder(ctx, id); err == nil {
				busy = append(busy, f.LibraryID)
			}
		}
		if err := notBusy(deps, busy...); err != nil {
			return nil, err
		}
		// What the libraries that go leave behind is counted before they go.
		before, err := library.PlanMove(ctx, deps.Queries, in.ID, in.Body.Folders)
		if err != nil {
			return nil, folderError(err)
		}
		body, err := folderMove(ctx, deps, before)
		if err != nil {
			return nil, err
		}
		plan, err := library.Move(ctx, deps.Queries, in.ID, in.Body.Folders)
		if err != nil {
			return nil, folderError(err)
		}
		if deps.Activity != nil {
			deps.Activity.TitlesMoved()
		}
		for _, gone := range plan.Removed {
			forgetLibraryRows(ctx, deps, gone.ID)
			if deps.Recordings != nil {
				if err := deps.Recordings.LibraryMoved(ctx, gone.ID, plan.To.ID); err != nil {
					deps.Log.WarnContext(ctx, "could not point recordings at the library their folder moved to", "library", gone.ID, "to", plan.To.ID, "err", err)
				}
			}
		}
		publishChanged(deps, plan.To)
		if deps.Scanner != nil {
			deps.Scanner.Request(plan.To.ID)
		}
		return &LibraryFolderMoveOutput{Body: body}, nil
	})
}

// folderIn is a 404 unless the folder is one of the library's.
func folderIn(ctx context.Context, deps Deps, libraryID, folderID int64) error {
	f, err := deps.Queries.GetLibraryFolder(ctx, folderID)
	if err != nil {
		return notFound(err, "folder not found")
	}
	if f.LibraryID != libraryID {
		return huma.Error404NotFound("folder not found")
	}
	return nil
}

// notBusy refuses a change to libraries' folders while one of them is being
// scanned or matched: the scan would go on writing to what is being moved.
func notBusy(deps Deps, ids ...int64) error {
	for _, id := range ids {
		if deps.Scanner != nil {
			if _, ok := deps.Scanner.Progress(id); ok {
				return huma.Error409Conflict("a library involved is being scanned; try again when the scan ends")
			}
		}
		if deps.Matcher != nil {
			if _, ok := deps.Matcher.Progress(id); ok {
				return huma.Error409Conflict("a library involved is being matched; try again when matching ends")
			}
		}
	}
	return nil
}

// folderError gives the folder routes' refusals their status.
func folderError(err error) error {
	var split *library.SplitError
	switch {
	case errors.Is(err, library.ErrNoFolder):
		return huma.Error404NotFound("folder or library not found")
	case errors.Is(err, library.ErrAlreadyThere):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, library.ErrLastFolder):
		return huma.Error409Conflict("this is the library's only folder; remove the library instead")
	case errors.As(err, &split):
		return huma.Error409Conflict(err.Error())
	}
	return err
}

func folderRemoval(r library.Removal) LibraryFolderRemoval {
	return LibraryFolderRemoval{Files: r.Files, Titles: r.Titles, Episodes: r.Episodes, Marks: r.Marks, People: r.People}
}

func libraryRef(l db.Library) LibraryRef { return LibraryRef{ID: l.ID, Name: l.Name, Type: l.Type} }

// folderMove is a move as the API says it, with what the libraries that go
// leave behind outside the library tables: people's row layouts.
func folderMove(ctx context.Context, deps Deps, p library.MovePlan) (LibraryFolderMove, error) {
	out := LibraryFolderMove{Library: libraryRef(p.To), Folders: make([]string, 0, len(p.Folders)), Removed: make([]LibraryRef, 0, len(p.Removed)),
		Files: p.Files, InBoth: p.InBoth, Arrive: p.Arrive, PeopleWithBoth: p.PeopleWithBoth,
		Reread: p.Reread, TitlesGone: p.TitlesGone, EpisodesGone: p.EpisodesGone, MarksGone: p.MarksGone, PeopleLosing: p.PeopleLosingMarks}
	for _, f := range p.Folders {
		out.Folders = append(out.Folders, f.Path)
	}
	for _, l := range p.Removed {
		out.Removed = append(out.Removed, libraryRef(l))
		ref := screenRef{Name: libraryScreenName(l.ID), LibraryID: l.ID}
		n, err := deps.Queries.CountUserPreferencesByKey(ctx, ref.prefKey())
		if err != nil {
			return out, err
		}
		out.Layouts += n
	}
	return out, nil
}

// libraryFolders are a library's folders as the API sends them. counts,
// when set, holds each folder's present files by its cleaned path.
func libraryFolders(deps Deps, folders []db.LibraryFolder, counts map[string]int64) []LibraryFolder {
	out := make([]LibraryFolder, 0, len(folders))
	for _, f := range folders {
		lf := LibraryFolder{ID: f.ID, Path: f.Path, LastScannedAt: db.ParseTimePtr(f.LastScannedAt), LastScanError: f.LastScanError,
			Watch: scanner.WatchStatus{State: "off"}}
		if f.LastScanError != nil {
			lf.LastScanErrorAt = db.ParseTimePtr(f.LastScanErrorAt)
		}
		if deps.Scanner != nil {
			lf.Watch = deps.Scanner.FolderWatchStatus(f.Path)
		}
		lf.Share = shareState(deps, f.Path)
		if counts != nil {
			n := counts[filepath.Clean(f.Path)]
			lf.FileCount = &n
		}
		out = append(out, lf)
	}
	return out
}

// folderFileCounts counts each folder's present files. A library of one
// folder has the library's own count; with several, its files' paths are
// read once and sorted into their folders.
func folderFileCounts(ctx context.Context, deps Deps, lib db.Library, folders []db.LibraryFolder, present int64) (map[string]int64, error) {
	counts := map[string]int64{}
	if len(folders) == 1 {
		counts[filepath.Clean(folders[0].Path)] = present
		return counts, nil
	}
	roots := make([]string, len(folders))
	for i, f := range folders {
		roots[i] = filepath.Clean(f.Path)
	}
	paths, err := deps.Queries.ListLibraryPresentPaths(ctx, lib.ID)
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		counts[library.RootOf(roots, p)]++
	}
	return counts, nil
}

// libraryReply is one library as the API sends it, with its folders.
func libraryReply(ctx context.Context, deps Deps, lib db.Library) (Library, error) {
	lib, err := deps.Queries.GetLibrary(ctx, lib.ID)
	if err != nil {
		return Library{}, err
	}
	counts, err := fileCounts(ctx, deps)
	if err != nil {
		return Library{}, err
	}
	folders, err := library.Folders(ctx, deps.Queries, lib)
	if err != nil {
		return Library{}, err
	}
	return libraryFromDB(deps, lib, counts[lib.ID], libraryFolders(deps, folders, nil)), nil
}
