package api

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"watchmymedia/server/internal/activity"
	"watchmymedia/server/internal/auth"
	"watchmymedia/server/internal/config"
	"watchmymedia/server/internal/netguard"
	"watchmymedia/server/internal/playback"
	"watchmymedia/server/internal/workers"
	"watchmymedia/server/internal/workers/startup"
)

// Transcoding workers, for the admin's Transcoding page: other machines on
// the local network that convert this server's plays. What is shown of a
// worker that is joined comes from memory, and a server that never had a
// workers key reads nothing for it.

const workersTag = "workers"

// WorkersHub is everything the Transcoding page shows of where video is
// converted, in one reply.
type WorkersHub struct {
	Server              ServerMachine   `json:"server"`
	Workers             []Worker        `json:"workers" nullable:"false" doc:"Workers joined now, and those seen in the last week, by name."`
	Keys                []WorkerKey     `json:"keys" nullable:"false" doc:"The workers keys, the configuration's first; revoked ones too, with revoked set."`
	Placement           string          `json:"placement" enum:"workers_first,server_first,workers_only" doc:"Which machine takes a play that converts its video."`
	PlacementFromConfig bool            `json:"placementFromConfig" doc:"The configuration sets the placement (workers.placement), and setWorkerPlacement can't change it."`
	HasKey              bool            `json:"hasKey" doc:"There is a key workers may join with. Without one every play converts on this server, whatever the placement."`
	Version             string          `json:"version" doc:"This server's version. A worker of another version is listed and takes no plays."`
	Image               string          `json:"image" doc:"The container image a worker runs: this server's version's."`
	Addresses           []string        `json:"addresses" nullable:"false" doc:"This server's own addresses on the local network, suggested as the one workers reach it at."`
	Requests            []WorkerRequest `json:"requests" required:"false" nullable:"false" doc:"Machines asking to join as workers now, oldest first; getWorkerRequests gives the same. Absent from servers before joining by approval."`
	TurnedAway          []WorkerHold    `json:"turnedAway" required:"false" nullable:"false" doc:"Machines turned away and held back now, from asking again until their time: liftWorkerHold lets one ask again at once. From memory. Absent from servers before holds could be lifted."`
	Commands            *WorkerCommands `json:"commands,omitempty" required:"false" doc:"What starts a worker on Linux and in Docker, which then asks to join this server: no key in either."`
}

// WorkerCommands start a worker that asks to join, each in one line.
type WorkerCommands struct {
	Linux     string               `json:"linux" doc:"Adds the signed package list, installs the watchmymedia-worker package and starts it, asking this server (--server <id>,<address>,<key>, where the key is this server's public key, which the worker pins); run on the machine that converts."`
	Docker    string               `json:"docker" doc:"docker run on the host's network, asking this server (WATCHMYMEDIA_WORKER_SERVER), with the worker's key kept in a volume; it converts on the processor."`
	DockerGPU *WorkerDockerGPU     `json:"dockerGpu,omitempty" required:"false" doc:"The docker line with each GPU given to the container."`
	Update    *WorkerUpdateCommand `json:"update,omitempty" required:"false" doc:"What moves a worker to this server's exact version, by how it was installed (a worker's install)."`
}

// WorkerDockerGPU are the docker lines with a GPU.
type WorkerDockerGPU struct {
	Intel  string `json:"intel" doc:"With --device /dev/dri."`
	AMD    string `json:"amd" doc:"With --device /dev/dri."`
	NVIDIA string `json:"nvidia" doc:"With --gpus all."`
}

// WorkerUpdateCommand moves a worker to the server's version.
type WorkerUpdateCommand struct {
	Deb       string           `json:"deb" doc:"sudo apt install watchmymedia-worker=<version>: this server's package version exactly, which may go back from a newer one."`
	RPM       string           `json:"rpm" doc:"sudo dnf install watchmymedia-worker-<version>."`
	Docker    string           `json:"docker" doc:"Removes the worker's container and starts it again with this server's image; a worker that needs updating takes no plays."`
	DockerGPU *WorkerDockerGPU `json:"dockerGpu,omitempty" required:"false" doc:"The same with each GPU given to the container."`
}

// WorkerSystem is what a worker's machine runs on.
type WorkerSystem struct {
	OS    string `json:"os" doc:"darwin, windows or linux."`
	Arch  string `json:"arch" doc:"amd64 or arm64."`
	Model string `json:"model,omitempty" required:"false" doc:"The machine's model where it says, such as Mac16,10."`
	GPU   string `json:"gpu,omitempty" required:"false" doc:"What it converts on, such as Apple M4 or NVIDIA; absent for its processor."`
}

// WorkerHold is a machine turned away, held back from asking again.
type WorkerHold struct {
	ID      string       `json:"id" doc:"The ID of the request it was turned away on, which liftWorkerHold takes."`
	Name    string       `json:"name" doc:"The name it asked with."`
	Machine WorkerSystem `json:"machine" doc:"What it is, as it said when it asked, in the shape of a request's system."`
	Address string       `json:"address" doc:"The address it asked from. That address (its /64, for IPv6) and the machine are held back."`
	Until   time.Time    `json:"until" doc:"When it may ask again by itself."`
}

// WorkerRequest is a machine asking to join as a worker, until an admin
// approves it or turns it away, or ten minutes pass.
type WorkerRequest struct {
	ID        string       `json:"id"`
	Name      string       `json:"name" doc:"The name it goes by once approved: the one it asked for, with a number added when another machine has it."`
	Install   string       `json:"install" doc:"How it was installed: macos-app, windows-app, windows-service, deb, rpm, docker or archive."`
	System    WorkerSystem `json:"system"`
	Address   string       `json:"address" doc:"The address it asked from."`
	AskedAt   time.Time    `json:"askedAt"`
	ExpiresAt time.Time    `json:"expiresAt" doc:"When the request lapses if nobody answers it."`
}

// ServerMachine is this server as one of the machines that convert.
type ServerMachine struct {
	Name         string                        `json:"name,omitempty" required:"false" doc:"This server's name, as getServer gives it; absent while the server has never had a workers key, when there are no other machines to tell it from."`
	Capabilities *playback.Capabilities        `json:"capabilities,omitempty" required:"false" doc:"What it converts with."`
	Diagnostics  []playback.HardwareDiagnostic `json:"diagnostics,omitempty" required:"false" doc:"Its transcoder test's results, failures included."`
	Limit        int                           `json:"limit" doc:"Video conversions it runs at once."`
	Used         int                           `json:"used" doc:"Video conversions running on it now."`
	Converts     bool                          `json:"converts" doc:"It takes plays that convert: false with the placement workers_only while there is a key."`
}

// Worker is a transcoding worker as an admin sees it.
type Worker struct {
	Name          string                        `json:"name"`
	State         string                        `json:"state" enum:"ready,testing,needs_update,no_gpu,paused,draining,not_answering"`
	Reason        string                        `json:"reason,omitempty" required:"false" doc:"Why it is in its state, in a sentence; absent while it is ready."`
	Joined        bool                          `json:"joined" doc:"It is connected to this server now."`
	SafeToStop    bool                          `json:"safeToStop" doc:"Paused or stopping with nothing left to convert: stopping its machine now stops no play."`
	Version       string                        `json:"version"`
	KeyID         int64                         `json:"keyId" doc:"The key it last joined with; 0 is the configuration's."`
	Address       string                        `json:"address,omitempty" required:"false" doc:"The address it joined from, while it is joined."`
	Capabilities  *playback.Capabilities        `json:"capabilities,omitempty" required:"false" doc:"What it converts with, as it last tested; detected is when."`
	Diagnostics   []playback.HardwareDiagnostic `json:"diagnostics,omitempty" required:"false" doc:"Its last test's results, failures included, such as a GPU it can't open."`
	Software      bool                          `json:"software" doc:"It converts on its processor: it found no GPU it can use."`
	AllowSoftware bool                          `json:"allowSoftware" doc:"An admin lets it take plays on its processor all the same."`
	Paused        bool                          `json:"paused" doc:"Take new plays is off: it finishes the plays it has and takes no new ones."`
	MaxPlays      int                           `json:"maxPlays" doc:"The admin's limit of plays at once; 0 is automatic."`
	Automatic     int                           `json:"automatic" doc:"Its limit when automatic: its own setting (WATCHMYMEDIA_WORKER_MAX), else what its speed test gives."`
	Limit         int                           `json:"limit" doc:"Plays it converts at once."`
	Used          int                           `json:"used" doc:"Plays converting on it now."`
	Folders       []WorkerFolder                `json:"folders" nullable:"false" doc:"How it reads each library folder's files it was offered while joined."`
	FirstSeen     time.Time                     `json:"firstSeen"`
	LastSeen      time.Time                     `json:"lastSeen" doc:"When it was last heard from: now while it is joined."`
	Install       string                        `json:"install,omitempty" required:"false" doc:"How it was installed, as it said when it last joined or asked: macos-app, windows-app, windows-service, deb, rpm, docker or archive. Absent for a worker that hasn't said."`
	System        *WorkerSystem                 `json:"system,omitempty" required:"false" doc:"What its machine runs on, as it said."`
	OwnKey        bool                          `json:"ownKey,omitempty" required:"false" doc:"It joins with a key of its own, made when an admin approved it, which removeWorker revokes. Such keys are not among getWorkers' keys."`
	DuplicateFrom string                        `json:"duplicateFrom,omitempty" required:"false" doc:"The address of a second machine joining with this worker's own key while it is connected, which is refused (a copied Keychain, a PC run as an app and a service at once). Remove offers to start again from one machine."`
	ApprovedBy    string                        `json:"approvedBy,omitempty" required:"false" doc:"The admin who approved the machine when it asked to join, by the name they had then, whether they typed its code or the machine finished the approval; absent for a worker that joins with a shared key."`
	ApprovedAt    *time.Time                    `json:"approvedAt,omitempty" required:"false" doc:"When it was approved."`
}

// WorkerFolder is how a worker reads a library folder's files.
type WorkerFolder struct {
	Folder string `json:"folder" doc:"The library folder, as this server has it."`
	Reads  string `json:"reads" enum:"direct,server" doc:"direct: it has the same files and reads them itself; server: this server sends it each file."`
	Why    string `json:"why,omitempty" required:"false" doc:"Why it reads them through this server, such as it has no such file."`
}

// WorkerDetail is one worker, with what it is converting now.
type WorkerDetail struct {
	Worker
	KeyName string              `json:"keyName,omitempty" required:"false" doc:"The name of the key it last joined with."`
	Plays   []activity.LivePlay `json:"plays" nullable:"false" doc:"The plays it is converting now, as getActivity shows them."`
}

// WorkerKey is a workers key, never the key itself.
type WorkerKey struct {
	ID         int64      `json:"id" doc:"0 is the configuration's key."`
	Name       string     `json:"name"`
	Configured bool       `json:"configured" doc:"Set in the server's configuration (WATCHMYMEDIA_WORKERS_KEY): only the configuration changes it."`
	Created    *time.Time `json:"created,omitempty" required:"false"`
	LastUsed   *time.Time `json:"lastUsed,omitempty" required:"false" doc:"When a worker last joined with it."`
	Revoked    *time.Time `json:"revoked,omitempty" required:"false"`
	Workers    int        `json:"workers" doc:"The workers listed that last joined with it."`
	Joined     int        `json:"joined" doc:"Of those, the ones connected now: revoking the key cuts them off at once."`
	Plays      int        `json:"plays" doc:"Plays converting on those now, which move to another machine where one can take them."`
	Limit      int        `json:"limit" doc:"Plays at once those joined and taking plays convert, which revoking the key takes away."`
}

// WorkerFileBody is what the file that starts a worker is written for:
// the first step of adding a worker.
type WorkerFileBody struct {
	How         string       `json:"how" enum:"kubernetes,kubernetes-dri,docker,compose,linux" doc:"How the worker is started: Kubernetes asking for the GPU through the vendor's device plugin, Kubernetes mounting the node's /dev/dri, docker run, Docker Compose, or the Linux package."`
	GPU         string       `json:"gpu" enum:"intel,amd,nvidia,none" doc:"The worker's GPU; none converts on its processor."`
	Server      string       `json:"server" maxLength:"300" doc:"The address workers reach this server at, on the local network (getWorkers suggests some)."`
	Library     bool         `json:"library,omitempty" required:"false" doc:"The worker will have the library folders, and reads their files itself; otherwise this server sends it each file."`
	Paths       []WorkerPath `json:"paths,omitempty" required:"false" maxItems:"64" doc:"Where the worker has this server's folders when not at the same paths."`
	RenderGroup int          `json:"renderGroup,omitempty" required:"false" minimum:"0" maximum:"2147483647" doc:"For kubernetes-dri: the number of the node's render group, which owns /dev/dri/renderD128 there."`
}

// WorkerPath is a folder of this server's and where a worker has it.
type WorkerPath struct {
	Server string `json:"server" maxLength:"1024"`
	Worker string `json:"worker" maxLength:"1024"`
}

// WorkerFile is what starts a worker.
type WorkerFile struct {
	Name    string `json:"name" example:"watchmymedia-workers.yaml" doc:"The file's name, which the command uses."`
	Content string `json:"content" doc:"The file, with the key filled in."`
	Command string `json:"command" doc:"What starts the worker, run beside the file; one line or more."`
}

// MadeWorkerKey is a new key, the one time it is shown, with the file that
// starts a worker with it.
type MadeWorkerKey struct {
	Key  string     `json:"key" doc:"The key, shown this once: the server keeps only its hash."`
	Info WorkerKey  `json:"info"`
	File WorkerFile `json:"file"`
}

type WorkersHubOutput struct{ Body WorkersHub }

type WorkerNameInput struct {
	Name string `path:"name" maxLength:"256" doc:"The worker's name."`
}

type WorkerDetailOutput struct{ Body WorkerDetail }

type WorkerOutput struct{ Body Worker }

type UpdateWorkerInput struct {
	Name string `path:"name" maxLength:"256"`
	Body struct {
		Paused        *bool   `json:"paused,omitempty" required:"false" doc:"Take new plays off (true) or on (false)."`
		MaxPlays      *int    `json:"maxPlays,omitempty" required:"false" minimum:"0" maximum:"64" doc:"Plays it converts at once; 0 is automatic."`
		AllowSoftware *bool   `json:"allowSoftware,omitempty" required:"false" doc:"Let a worker with no GPU it can use take plays on its processor."`
		Name          *string `json:"name,omitempty" required:"false" minLength:"1" maxLength:"64" doc:"A new name for it, kept with what is set for it; a worker joined now goes by it from its next order. Refused with 409 when another worker has it."`
	}
}

type WorkerRequestsOutput struct {
	Body struct {
		Requests []WorkerRequest `json:"requests" nullable:"false"`
	}
}

type WorkerRequestOutput struct{ Body WorkerRequest }

type WorkerRequestIDInput struct {
	ID string `path:"id" maxLength:"64"`
}

type ApproveWorkerRequestInput struct {
	ID   string `path:"id" maxLength:"64"`
	Body struct {
		Code string `json:"code" minLength:"4" maxLength:"4" doc:"The four characters the machine shows, typed by the admin; lower case is taken as upper."`
	}
}

// GrantWorkerRequestInput takes an empty JSON object: the request is
// named in the path, and no code is asked for. The object is still
// required, sent as JSON (Resolve).
type GrantWorkerRequestInput struct {
	ID   string `path:"id" maxLength:"64"`
	Body struct{}
}

// Resolve refuses a grant asked for in anything but JSON, a body with no
// Content-Type included, which huma would read as JSON. Another site's
// page sends a form, text or no type without asking the browser first,
// and JSON only after a preflight that CORS refuses, so the grant, which
// hands out an approval, is never made for a request that could come
// from one, whatever else stops it.
func (in *GrantWorkerRequestInput) Resolve(ctx huma.Context) []error {
	if t, _, err := mime.ParseMediaType(ctx.Header("Content-Type")); err != nil || t != "application/json" {
		return []error{huma.Error415UnsupportedMediaType("send an empty JSON object, {}, as application/json")}
	}
	return nil
}

type GrantWorkerRequestOutput struct {
	Body struct {
		Grant     string    `json:"grant" doc:"Redeemed once by the machine that asks, which signs it with its request's key; the page hands it to the app on that machine (watchmymedia-worker://approved?request=<id>&grant=<grant>). Shown in this reply alone."`
		ExpiresAt time.Time `json:"expiresAt" doc:"When it lapses unredeemed: two minutes on, or sooner when the request does."`
	}
}

type WorkerRequestCodeInput struct {
	Code string `path:"code" minLength:"4" maxLength:"4" doc:"The code the machine shows; lower case is taken as upper."`
}

type WorkerPlacementBody struct {
	Placement           string `json:"placement" enum:"workers_first,server_first,workers_only"`
	PlacementFromConfig bool   `json:"placementFromConfig,omitempty" required:"false" readOnly:"true"`
}

type WorkerPlacementInput struct{ Body WorkerPlacementBody }

type WorkerPlacementOutput struct{ Body WorkerPlacementBody }

type MakeWorkerKeyInput struct {
	Body struct {
		Name string `json:"name" minLength:"1" maxLength:"64" doc:"What the key is called, so an admin later knows which workers joined with it."`
		WorkerFileBody
	}
}

type MakeWorkerKeyOutput struct {
	Status int
	Body   MadeWorkerKey
}

type WorkerKeyIDInput struct {
	ID int64 `path:"id" minimum:"0"`
}

type WriteWorkerFileInput struct {
	Body struct {
		Key string `json:"key" minLength:"1" maxLength:"200" doc:"A key workers may join with now, as makeWorkerKey gave it."`
		WorkerFileBody
	}
}

type WorkerFileOutput struct{ Body WorkerFile }

func registerWorkers(h huma.API, deps Deps) {
	op := func(id, method, path, summary, description string) huma.Operation {
		return adminOp(h, huma.Operation{OperationID: id, Method: method, Path: Prefix + path, Summary: summary + " (admin)", Description: description, Tags: []string{workersTag}})
	}

	huma.Register(h, op("getWorkers", http.MethodGet, "/settings/workers", "Where video is converted",
		"This server and its transcoding workers, the keys they join with and which machine takes a play: all the Transcoding page shows of them. From memory, but for the list of workers and keys, which a server that never had a workers key doesn't read."),
		func(ctx context.Context, _ *struct{}) (*WorkersHubOutput, error) {
			hub, err := workersHub(ctx, deps)
			if err != nil {
				return nil, err
			}
			return &WorkersHubOutput{Body: hub}, nil
		})

	huma.Register(h, op("getWorkerRequests", http.MethodGet, "/settings/workers/requests", "Machines asking to join as workers",
		"Each machine that asked to join from the local network and is waiting for an answer, oldest first: at most five, each for ten minutes. From memory."),
		func(ctx context.Context, _ *struct{}) (*WorkerRequestsOutput, error) {
			pool, err := workersOf(deps)
			if err != nil {
				return nil, err
			}
			out := &WorkerRequestsOutput{}
			out.Body.Requests = requestViews(pool.Requests())
			return out, nil
		})

	huma.Register(h, op("getWorkerRequestByCode", http.MethodGet, "/settings/workers/requests/by-code/{code}", "The machine asking to join with a code",
		"For the page an app opens to approve the machine it runs on, which then grants it the approval to finish itself (grantWorkerRequest). 404 when no machine waiting shows the code."),
		func(ctx context.Context, in *WorkerRequestCodeInput) (*WorkerRequestOutput, error) {
			pool, err := workersOf(deps)
			if err != nil {
				return nil, err
			}
			r, err := pool.RequestByCode(in.Code)
			if err != nil {
				return nil, workerRequestError(err)
			}
			return &WorkerRequestOutput{Body: requestView(r)}, nil
		})

	huma.Register(h, op("approveWorkerRequest", http.MethodPost, "/settings/workers/requests/{id}/approve", "Approve a machine asking to join",
		"With the code the machine shows, typed by the admin: a code that isn't the request's is refused with 422 and problem type wrong-code. Lists the machine as a worker with a key of its own; it joins and tests itself. Away from home it asks for the password first (problem type confirm-password). 404 once the request has been answered or has lapsed."),
		func(ctx context.Context, in *ApproveWorkerRequestInput) (*WorkerDetailOutput, error) {
			if err := requireConfirmed(ctx, deps, "approveWorkerRequest", in.ID); err != nil {
				return nil, err
			}
			pool, err := workersOf(deps)
			if err != nil {
				return nil, err
			}
			name, err := pool.Approve(ctx, in.ID, in.Body.Code, adminName(ctx))
			if err != nil {
				return nil, workerRequestError(err)
			}
			d, err := workerDetail(ctx, deps, pool, name)
			if err != nil {
				return nil, err
			}
			return &WorkerDetailOutput{Body: d}, nil
		})

	huma.Register(h, op("grantWorkerRequest", http.MethodPost, "/settings/workers/requests/{id}/grant", "Let a machine asking to join finish its own approval",
		"For an app's page on the machine that asks, which an approval link names by the request's ID: a grant that approves the request once that machine redeems it, signing it with its request's key, within two minutes and while the request waits. Takes an empty JSON object ({}) sent as application/json: no body is refused with 400, another content type (a form, text, none) with 415, and a code or anything else in the object with 422. No code is asked for, since redeeming with the request's own key proves more than a code would. It approves nothing itself, a machine elsewhere can't redeem it, a new grant replaces the last, and cancelWorkerGrant takes it back. The grant is in this reply alone. Away from home it asks for the password first (problem type confirm-password). 404 once the request has been answered or has lapsed."),
		func(ctx context.Context, in *GrantWorkerRequestInput) (*GrantWorkerRequestOutput, error) {
			if err := requireConfirmed(ctx, deps, "grantWorkerRequest", in.ID); err != nil {
				return nil, err
			}
			pool, err := workersOf(deps)
			if err != nil {
				return nil, err
			}
			grant, until, err := pool.Grant(in.ID, adminName(ctx))
			if err != nil {
				return nil, workerRequestError(err)
			}
			out := &GrantWorkerRequestOutput{}
			out.Body.Grant, out.Body.ExpiresAt = grant, until
			return out, nil
		})

	huma.Register(h, func() huma.Operation {
		o := op("cancelWorkerGrant", http.MethodDelete, "/settings/workers/requests/{id}/grant", "Take back a machine's grant to finish its own approval",
			"For the page that made the grant, when the admin leaves it without the machine having redeemed it (Not now, Close, Exit): the grant then redeems to the answer every refusal gets, and the request goes on waiting as it was. No password, as it only takes something away. 204 once no grant is out, whether one was cancelled or there was none; 404 once the request has gone (answered, redeemed, withdrawn or lapsed), when getWorkers says how it ended.")
		o.DefaultStatus = http.StatusNoContent
		return o
	}(), func(ctx context.Context, in *WorkerRequestIDInput) (*struct{}, error) {
		pool, err := workersOf(deps)
		if err != nil {
			return nil, err
		}
		return nil, workerRequestError(pool.CancelGrant(in.ID))
	})

	huma.Register(h, func() huma.Operation {
		o := op("turnAwayWorkerRequest", http.MethodPost, "/settings/workers/requests/{id}/turn-away", "Turn away a machine asking to join",
			"The machine is told, and neither it nor the address it asked from may ask again for 24 hours. 404 once the request has been answered or has lapsed.")
		o.DefaultStatus = http.StatusNoContent
		return o
	}(), func(ctx context.Context, in *WorkerRequestIDInput) (*struct{}, error) {
		pool, err := workersOf(deps)
		if err != nil {
			return nil, err
		}
		return nil, workerRequestError(pool.TurnAway(in.ID))
	})

	huma.Register(h, func() huma.Operation {
		o := op("liftWorkerHold", http.MethodDelete, "/settings/workers/holds/{id}", "Let a machine turned away ask again",
			"Undoes Turn away: the machine and its address may ask to join again at once, and one still waiting to be told is told it may. No password, as turning away asks none. 404 once the hold was lifted or has passed.")
		o.DefaultStatus = http.StatusNoContent
		return o
	}(), func(ctx context.Context, in *WorkerRequestIDInput) (*struct{}, error) {
		pool, err := workersOf(deps)
		if err != nil {
			return nil, err
		}
		if err := pool.Lift(in.ID); err != nil {
			if errors.Is(err, workers.ErrNoSuchHold) {
				return nil, huma.Error404NotFound(err.Error())
			}
			return nil, err
		}
		return nil, nil
	})

	huma.Register(h, op("getWorker", http.MethodGet, "/settings/workers/{name}", "A transcoding worker",
		"With what it is converting now and how it reads each library folder."),
		func(ctx context.Context, in *WorkerNameInput) (*WorkerDetailOutput, error) {
			pool, err := workersOf(deps)
			if err != nil {
				return nil, err
			}
			d, err := workerDetail(ctx, deps, pool, in.Name)
			if err != nil {
				return nil, err
			}
			return &WorkerDetailOutput{Body: d}, nil
		})

	huma.Register(h, op("updateWorker", http.MethodPatch, "/settings/workers/{name}", "Change what is set for a worker",
		"Take new plays, its limit, whether it may convert on its processor, and its name. Each is kept by the worker's name, so a machine that joins under it keeps them; a worker joined now is told of the change with its next order, and the machine shows it too."),
		func(ctx context.Context, in *UpdateWorkerInput) (*WorkerOutput, error) {
			pool, err := workersOf(deps)
			if err != nil {
				return nil, err
			}
			b := in.Body
			if b.Paused != nil {
				if err := pool.SetPaused(ctx, in.Name, *b.Paused); err != nil {
					return nil, workerError(err, in.Name)
				}
			}
			if b.MaxPlays != nil {
				var plays *int
				if *b.MaxPlays > 0 {
					plays = b.MaxPlays
				}
				if err := pool.SetLimit(ctx, in.Name, plays); err != nil {
					return nil, workerError(err, in.Name)
				}
			}
			if b.AllowSoftware != nil {
				if err := pool.AllowSoftware(ctx, in.Name, *b.AllowSoftware); err != nil {
					return nil, workerError(err, in.Name)
				}
			}
			name := in.Name
			if b.Name != nil {
				if err := pool.Rename(ctx, in.Name, *b.Name); err != nil {
					return nil, workerError(err, in.Name)
				}
				name = strings.TrimSpace(*b.Name)
			}
			w, err := pool.Worker(ctx, name)
			if err != nil {
				return nil, workerError(err, in.Name)
			}
			return &WorkerOutput{Body: workerView(w, pool.Version())}, nil
		})

	huma.Register(h, op("testWorker", http.MethodPost, "/settings/workers/{name}/test", "Test a worker again",
		"It tests what it converts with again, which takes about half a minute, and takes no new plays meanwhile; the plays it has carry on."),
		func(ctx context.Context, in *WorkerNameInput) (*WorkerOutput, error) {
			pool, err := workersOf(deps)
			if err != nil {
				return nil, err
			}
			if err := pool.Retest(in.Name); err != nil {
				if _, listed := pool.Worker(ctx, in.Name); listed == nil {
					return nil, huma.Error409Conflict(in.Name + " isn't connected: it tests itself when it joins again")
				}
				return nil, workerError(err, in.Name)
			}
			w, err := pool.Worker(ctx, in.Name)
			if err != nil {
				return nil, workerError(err, in.Name)
			}
			return &WorkerOutput{Body: workerView(w, pool.Version())}, nil
		})

	huma.Register(h, func() huma.Operation {
		o := op("removeWorker", http.MethodDelete, "/settings/workers/{name}", "Remove a worker that is gone",
			"Forgets it and what was set for it. A worker with a key of its own (ownKey) has the key revoked, and is cut off at once if it is connected: it asks again to come back. Another worker that is connected is refused with problem type worker-joined: it would join again with its key. Away from home it asks for the password first (problem type confirm-password), as revoking a key does.")
		o.DefaultStatus = http.StatusNoContent
		return o
	}(), func(ctx context.Context, in *WorkerNameInput) (*struct{}, error) {
		if err := requireConfirmed(ctx, deps, "removeWorker", in.Name); err != nil {
			return nil, err
		}
		pool, err := workersOf(deps)
		if err != nil {
			return nil, err
		}
		return nil, workerError(pool.Forget(ctx, in.Name), in.Name)
	})

	huma.Register(h, op("setWorkerPlacement", http.MethodPut, "/settings/worker-placement", "Choose which machine takes a play",
		"For the plays that start from now on; those already going stay where they are. Refused with problem type placement-configured while the configuration sets it."),
		func(ctx context.Context, in *WorkerPlacementInput) (*WorkerPlacementOutput, error) {
			pool, err := workersOf(deps)
			if err != nil {
				return nil, err
			}
			if err := pool.SetPlacement(ctx, workers.Placement(in.Body.Placement)); errors.Is(err, workers.ErrPlacementConfigured) {
				return nil, problem(http.StatusConflict, placementConfiguredType, err.Error())
			} else if errors.Is(err, workers.ErrPlacement) {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			} else if err != nil {
				return nil, err
			}
			return &WorkerPlacementOutput{Body: WorkerPlacementBody{Placement: string(pool.Placement()), PlacementFromConfig: pool.PlacementConfigured()}}, nil
		})

	huma.Register(h, func() huma.Operation {
		o := op("makeWorkerKey", http.MethodPost, "/settings/worker-keys", "Make a workers key, and the file that starts a worker with it",
			"The key is in the reply this once, and in the file, never again: the server keeps its hash. Away from home it asks for the password first (problem type confirm-password). An address for the server that isn't on the local network is refused with problem type worker-address, before any key is made.")
		o.DefaultStatus = http.StatusCreated
		return o
	}(), func(ctx context.Context, in *MakeWorkerKeyInput) (*MakeWorkerKeyOutput, error) {
		if err := requireConfirmed(ctx, deps, "makeWorkerKey", nil); err != nil {
			return nil, err
		}
		pool, err := workersOf(deps)
		if err != nil {
			return nil, err
		}
		// The file is checked before the key is made, so a request it can't
		// be written for leaves no key behind.
		req, err := workerFileRequest(ctx, deps, in.Body.WorkerFileBody, startup.ExampleKey)
		if err != nil {
			return nil, err
		}
		if _, err := startup.Write(req); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}
		key, info, err := pool.MakeKey(ctx, in.Body.Name)
		if errors.Is(err, workers.ErrKeyName) {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		} else if err != nil {
			return nil, err
		}
		setAdminAuditTarget(ctx, info.ID)
		req.Key = key
		f, err := startup.Write(req)
		if err != nil {
			return nil, err
		}
		return &MakeWorkerKeyOutput{Status: http.StatusCreated, Body: MadeWorkerKey{Key: key, Info: keyView(info, nil),
			File: WorkerFile{Name: f.Name, Content: f.Content, Command: f.Command}}}, nil
	})

	huma.Register(h, op("writeWorkerFile", http.MethodPost, "/settings/worker-files", "Write the file that starts a worker with a key",
		"For a key makeWorkerKey gave, sent in the body, which must be one workers may join with now: another way of starting the worker than the one the key was made with. Nothing is made or kept."),
		func(ctx context.Context, in *WriteWorkerFileInput) (*WorkerFileOutput, error) {
			pool, err := workersOf(deps)
			if err != nil {
				return nil, err
			}
			if !pool.Admits(in.Body.Key) {
				return nil, huma.Error422UnprocessableEntity("not a key workers may join this server with")
			}
			req, err := workerFileRequest(ctx, deps, in.Body.WorkerFileBody, in.Body.Key)
			if err != nil {
				return nil, err
			}
			f, err := startup.Write(req)
			if err != nil {
				return nil, huma.Error422UnprocessableEntity(err.Error())
			}
			return &WorkerFileOutput{Body: WorkerFile{Name: f.Name, Content: f.Content, Command: f.Command}}, nil
		})

	huma.Register(h, func() huma.Operation {
		o := op("revokeWorkerKey", http.MethodDelete, "/settings/worker-keys/{id}", "Revoke a workers key",
			"Every worker joined with it is cut off at once, and none joins with it again: the plays on them move to another machine where one can take them. The workers stay listed with their settings. Away from home it asks for the password first (problem type confirm-password). The configuration's key is refused with problem type worker-key-configured.")
		o.DefaultStatus = http.StatusNoContent
		return o
	}(), func(ctx context.Context, in *WorkerKeyIDInput) (*struct{}, error) {
		if err := requireConfirmed(ctx, deps, "revokeWorkerKey", in.ID); err != nil {
			return nil, err
		}
		pool, err := workersOf(deps)
		if err != nil {
			return nil, err
		}
		keys, err := pool.Keys(ctx)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(keys, func(k workers.KeyInfo) bool { return k.ID == in.ID })
		switch {
		case i < 0:
			return nil, huma.Error404NotFound("no such key")
		case keys[i].Configured:
			return nil, problem(http.StatusConflict, workerKeyConfiguredType, "the key set in the configuration (workers.key, or WATCHMYMEDIA_WORKERS_KEY) is changed or removed there")
		case keys[i].Revoked != nil:
			return nil, nil
		}
		return nil, pool.RevokeKey(ctx, in.ID)
	})
}

// workersOf is the server's workers, or 503 on a server without them.
func workersOf(deps Deps) (*workers.Server, error) {
	if deps.Workers == nil {
		return nil, huma.Error503ServiceUnavailable("transcoding workers are not available on this server")
	}
	return deps.Workers, nil
}

// workerError is a workers error as the API answers it.
func workerError(err error, name string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, workers.ErrNoSuchWorker):
		return huma.Error404NotFound("no worker called " + name)
	case errors.Is(err, workers.ErrWorkerJoined):
		return problem(http.StatusConflict, workerJoinedType, name+" is running, so it would join again with its key. Stop it first, or revoke its key to cut off every machine that uses it.")
	case errors.Is(err, workers.ErrNameTaken):
		return huma.Error409Conflict("another worker is called that")
	case errors.Is(err, workers.ErrSetting):
		return huma.Error422UnprocessableEntity(strings.TrimPrefix(err.Error(), workers.ErrSetting.Error()+": "))
	}
	return err
}

// workerRequestError is a request's error as the API answers it.
func workerRequestError(err error) error {
	switch {
	case errors.Is(err, workers.ErrNoSuchRequest):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, workers.ErrWrongCode):
		return problem(http.StatusUnprocessableEntity, wrongCodeType, err.Error())
	}
	return err
}

// adminName is the name of the admin making the request, which an
// approval is recorded under.
func adminName(ctx context.Context) string {
	u, _ := auth.UserFrom(ctx)
	return u.Name
}

func requestView(r workers.RequestInfo) WorkerRequest {
	return WorkerRequest{ID: r.ID, Name: r.Name, Install: r.Install, System: systemView(r.System), Address: r.Address,
		AskedAt: r.AskedAt, ExpiresAt: r.ExpiresAt}
}

func holdViews(list []workers.HoldInfo) []WorkerHold {
	out := make([]WorkerHold, len(list))
	for i, h := range list {
		out[i] = WorkerHold{ID: h.ID, Name: h.Name, Machine: systemView(h.System), Address: h.Address, Until: h.Until}
	}
	return out
}

func requestViews(list []workers.RequestInfo) []WorkerRequest {
	out := make([]WorkerRequest, len(list))
	for i, r := range list {
		out[i] = requestView(r)
	}
	return out
}

func systemView(s workers.System) WorkerSystem {
	return WorkerSystem{OS: s.OS, Arch: s.Arch, Model: s.Model, GPU: s.GPU}
}

// workerDetail is the worker called name, with the plays it converts now
// and the name of the key it last joined with.
func workerDetail(ctx context.Context, deps Deps, pool *workers.Server, name string) (WorkerDetail, error) {
	w, err := pool.Worker(ctx, name)
	if err != nil {
		return WorkerDetail{}, workerError(err, name)
	}
	d := WorkerDetail{Worker: workerView(w, pool.Version()), Plays: []activity.LivePlay{}}
	keys, err := pool.Keys(ctx)
	if err != nil {
		return WorkerDetail{}, err
	}
	for _, k := range keys {
		if k.ID == keyIDOf(w) {
			d.KeyName = k.Name
		}
	}
	if deps.Activity != nil && w.Joined {
		plays, _ := deps.Activity.Live(activity.Viewer{Admin: true})
		machines(deps, plays)
		for _, p := range plays {
			if p.Transcode != nil && p.Transcode.Machine == w.Name {
				d.Plays = append(d.Plays, p)
			}
		}
	}
	return d, nil
}

// workersHub is the Transcoding page's reply. With no worker joined and no
// key ever, it reads nothing but memory.
func workersHub(ctx context.Context, deps Deps) (WorkersHub, error) {
	hub := WorkersHub{Workers: []Worker{}, Keys: []WorkerKey{}, Requests: []WorkerRequest{}, TurnedAway: []WorkerHold{}, Placement: string(workers.WorkersFirst), Version: deps.Version,
		Image: startup.Image + ":" + strings.TrimPrefix(deps.Version, "v"), Addresses: workerAddresses(requestFrom(ctx), deps)}
	hub.Server.Converts = true
	to := startup.Target{}
	if len(hub.Addresses) > 0 {
		to.Address = hub.Addresses[0]
	}
	if deps.Workers != nil {
		to.ID, to.Key = deps.Workers.ID(), deps.Workers.PublicKey()
	}
	if c, err := startup.JoinCommands(deps.Version, to); err == nil {
		gpus := func(m map[startup.GPU]string) *WorkerDockerGPU {
			return &WorkerDockerGPU{Intel: m[startup.Intel], AMD: m[startup.AMD], NVIDIA: m[startup.NVIDIA]}
		}
		hub.Commands = &WorkerCommands{Linux: c.Linux, Docker: c.Docker, DockerGPU: gpus(c.DockerGPU),
			Update: &WorkerUpdateCommand{Deb: c.Update.Deb, RPM: c.Update.RPM, Docker: c.Update.Docker, DockerGPU: gpus(c.Update.DockerGPU)}}
	}
	if deps.Playback != nil {
		caps := deps.Playback.CapabilitiesContext(ctx)
		hub.Server.Capabilities, hub.Server.Diagnostics = &caps, caps.Diagnostics
		hub.Server.Limit, hub.Server.Used = deps.Playback.Limit(), deps.Playback.Claimed()
	}
	pool := deps.Workers
	if pool == nil {
		return hub, nil
	}
	hub.Requests = requestViews(pool.Requests())
	hub.TurnedAway = holdViews(pool.Holds())
	hub.Placement, hub.PlacementFromConfig, hub.HasKey = string(pool.Placement()), pool.PlacementConfigured(), pool.HasKey()
	hub.Server.Converts = !hub.HasKey || pool.Placement() != workers.WorkersOnly
	if !pool.Ever() {
		// Never a key: no workers, no keys, and the page as it was.
		return hub, nil
	}
	if deps.Settings != nil {
		hub.Server.Name = deps.Settings.ServerName(ctx)
	}
	list, err := pool.Workers(ctx)
	if err != nil {
		return WorkersHub{}, err
	}
	keys, err := pool.Keys(ctx)
	if err != nil {
		return WorkersHub{}, err
	}
	for _, w := range list {
		hub.Workers = append(hub.Workers, workerView(w, pool.Version()))
	}
	for _, k := range keys {
		// A machine's own key is listed on its worker's page.
		if k.Machine == "" {
			hub.Keys = append(hub.Keys, keyView(k, list))
		}
	}
	return hub, nil
}

// keyIDOf is the key a worker last joined with, 0 for the configuration's.
func keyIDOf(w workers.WorkerInfo) int64 {
	if w.KeyID == nil {
		return workers.ConfigKeyID
	}
	return *w.KeyID
}

func keyView(k workers.KeyInfo, list []workers.WorkerInfo) WorkerKey {
	v := WorkerKey{ID: k.ID, Name: k.Name, Configured: k.Configured, LastUsed: k.LastUsed, Revoked: k.Revoked}
	if !k.Created.IsZero() {
		created := k.Created
		v.Created = &created
	}
	for _, w := range list {
		if keyIDOf(w) != k.ID {
			continue
		}
		v.Workers++
		if w.Joined {
			v.Joined++
			v.Plays += w.Used
			if w.State == workers.StateReady {
				v.Limit += w.Limit
			}
		}
	}
	return v
}

func workerView(w workers.WorkerInfo, version string) Worker {
	v := Worker{Name: w.Name, State: string(w.State), Reason: workerReason(w, version), Joined: w.Joined, SafeToStop: w.SafeToStop, Version: w.Version,
		KeyID: keyIDOf(w), Address: w.Address, Software: w.Software, AllowSoftware: w.AllowSoftware, Paused: w.Paused,
		Automatic: w.Automatic, Limit: w.Limit, Used: w.Used, Folders: make([]WorkerFolder, 0, len(w.Folders)), FirstSeen: w.FirstSeen, LastSeen: w.LastSeen,
		Install: w.Install, OwnKey: w.OwnKey, DuplicateFrom: w.DuplicateFrom, ApprovedBy: w.ApprovedBy}
	if !w.ApprovedAt.IsZero() {
		at := w.ApprovedAt
		v.ApprovedAt = &at
	}
	if w.System != nil {
		sys := systemView(*w.System)
		v.System = &sys
	}
	if w.MaxPlays != nil {
		v.MaxPlays = *w.MaxPlays
	}
	if w.Capabilities.Encoder != "" {
		caps := w.Capabilities
		v.Capabilities, v.Diagnostics = &caps, caps.Diagnostics
	}
	for _, f := range w.Folders {
		read := WorkerFolder{Folder: f.Folder, Reads: "server", Why: f.Why}
		if f.Direct {
			read.Reads, read.Why = "direct", ""
		}
		v.Folders = append(v.Folders, read)
	}
	return v
}

// workerReason says why a worker is in its state, for its row.
func workerReason(w workers.WorkerInfo, version string) string {
	switch w.State {
	case workers.StateTesting:
		return "It is testing what it converts with again, and takes no new plays until it has."
	case workers.StateNeedsUpdate:
		return fmt.Sprintf("It runs %s and this server runs %s: a worker takes plays only on the same version.", w.Version, version)
	case workers.StateNoGPU:
		for _, d := range w.Capabilities.Diagnostics {
			if !d.OK && d.Detail != "" && (d.Stage == "device" || d.Stage == "encode") {
				detail := strings.TrimRight(d.Detail, ". ")
				if r := []rune(detail); len(r) > 240 {
					detail = string(r[:240]) + "…"
				}
				return "Its GPU can't be used (" + detail + "). It takes no plays until that is fixed, or until it is let convert on its processor."
			}
		}
		return "It found no GPU it can use, so it would convert on its processor: it takes no plays until it is let."
	case workers.StatePaused:
		return "Take new plays is off: it finishes the plays it has and takes no new ones."
	case workers.StateDraining:
		return "It is stopping: it finishes the plays it has and takes no new ones."
	case workers.StateNotAnswering:
		if w.OwnKey && w.Capabilities.Encoder == "" {
			return "It was approved, and joins once it has its key."
		}
		return "It isn't connected to this server."
	}
	return ""
}

// workerFileRequest is what the file is written for, with key: the
// address checked, and the library's folders when the worker has them.
func workerFileRequest(ctx context.Context, deps Deps, b WorkerFileBody, key string) (startup.Request, error) {
	server, err := startup.CheckServer(ctx, b.Server, startup.SystemLookup)
	if err != nil {
		return startup.Request{}, problem(http.StatusUnprocessableEntity, workerAddressType, strings.TrimPrefix(err.Error(), startup.ErrRequest.Error()+": "))
	}
	req := startup.Request{How: startup.How(b.How), GPU: startup.GPU(b.GPU), Server: server, Key: key, Version: deps.Version, Library: b.Library, RenderGroup: b.RenderGroup}
	if b.Library {
		for _, p := range b.Paths {
			req.Paths = append(req.Paths, config.PathMap{Server: strings.TrimSpace(p.Server), Worker: strings.TrimSpace(p.Worker)})
		}
		folders, err := deps.Queries.ListFolders(ctx)
		if err != nil {
			return startup.Request{}, err
		}
		for _, f := range folders {
			if !slices.Contains(req.Folders, f.Path) {
				req.Folders = append(req.Folders, f.Path)
			}
		}
	}
	return req, nil
}

// workerAddresses are this server's own addresses on the local network,
// the one the admin is using first when it is one of them.
func workerAddresses(r *http.Request, deps Deps) []string {
	port := deps.Cast.Port
	if port == 0 {
		port = config.Default().Port
	}
	out := []string{}
	if r != nil {
		if host, p, err := net.SplitHostPort(r.Host); err == nil {
			if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil && !a.IsLoopback() && netguard.Classify(a) == netguard.NetLocal {
				out = append(out, "http://"+net.JoinHostPort(a.String(), p))
			}
		}
	}
	for _, a := range localAddrs(deps.Cast.Host) {
		if u := "http://" + net.JoinHostPort(a.String(), strconv.Itoa(port)); !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// workersActivity adds the workers to an admin's Activity: which converts
// each play and how it reads the file, and each one's share in use. From
// memory, and nothing at all on a server that never had a workers key.
func workersActivity(deps Deps, live *LiveActivity) {
	if deps.Workers == nil || !deps.Workers.Ever() {
		return
	}
	machines(deps, live.Plays)
	for _, m := range deps.Workers.Machines() {
		live.Transcoder.Workers = append(live.Transcoder.Workers, WorkerLoad{Name: m.Name, State: string(m.State), Encoder: m.Encoder, HWAccel: m.HWAccel, Limit: m.Limit, Used: m.Used})
	}
	if live.Transcoder.Workers != nil {
		takes := !deps.Workers.HasKey() || deps.Workers.Placement() != workers.WorkersOnly
		live.Transcoder.ServerTakesPlays = &takes
	}
}

// machines says, on each play a worker converts, which worker and how it
// reads the file.
func machines(deps Deps, plays []activity.LivePlay) {
	if deps.Playback == nil || deps.Workers == nil {
		return
	}
	var reads map[string]bool
	for i := range plays {
		p := &plays[i]
		if p.Transcode == nil || p.Stream.SessionID == "" {
			continue
		}
		s, ok := deps.Playback.Get(p.Stream.SessionID)
		if !ok || s.Machine() == "" {
			continue
		}
		if reads == nil {
			if reads = deps.Workers.Reads(); reads == nil {
				reads = map[string]bool{}
			}
		}
		p.Transcode.Machine = s.Machine()
		if direct, known := reads[p.Stream.SessionID]; known {
			p.Transcode.Reads = "server"
			if direct {
				p.Transcode.Reads = "direct"
			}
		}
	}
}

// lanCache keeps this machine's addresses on the local network for
// lanCacheFor: listing the network interfaces was nearly all the
// Transcoding page cost a server without workers.
var lanCache struct {
	sync.Mutex
	host  string
	at    time.Time
	addrs []netip.Addr
}

const lanCacheFor = 30 * time.Second

func localAddrs(host string) []netip.Addr {
	lanCache.Lock()
	defer lanCache.Unlock()
	if lanCache.host != host || lanCache.at.IsZero() || time.Since(lanCache.at) > lanCacheFor {
		lanCache.host, lanCache.at, lanCache.addrs = host, time.Now(), lanAddrs(host)
	}
	return lanCache.addrs
}
