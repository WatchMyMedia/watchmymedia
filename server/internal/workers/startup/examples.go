package startup

import "watchmymedia/server/internal/config"

// The examples in deploy/workers stand for a key, the server's address and
// its version with these.
const (
	ExampleKey     = "wmw_PUT-YOUR-WORKERS-KEY-HERE"
	ExampleServer  = "http://192.0.2.10:27587"
	ExampleVersion = "X.Y.Z"
)

// ExampleHeader starts each example with a key, which the generator
// writes, and ExampleHeaderAsks each without.
const (
	ExampleHeader = `# An example: put in your workers key, your server's address and its
# version where it says X.Y.Z, or have Settings › Transcoding › Add a
# worker write the file with them filled in. Written by make
# worker-examples from the server's templates: don't edit it here.
`
	ExampleHeaderAsks = `# An example: put in your server's address and its version where it
# says X.Y.Z, or take the lines Settings › Transcoding › Add a worker
# gives. Written by make worker-examples from the server's templates:
# don't edit it here.
`
)

// Example is one of the examples in deploy/workers: its name there and
// what it is written for.
type Example struct {
	Name    string
	Request Request
}

// Examples are the examples in deploy/workers.
func Examples() []Example {
	base := Request{Key: ExampleKey, Server: ExampleServer, Version: ExampleVersion}
	with := func(how How, gpu GPU) Request {
		r := base
		r.How, r.GPU = how, gpu
		if how == Docker || how == Linux {
			// One machine of its own: it asks.
			r.Key = ""
		}
		return r
	}
	library := func(r Request) Request {
		r.Library = true
		r.Folders = []string{"/media/movies", "/media/tv"}
		r.Paths = []config.PathMap{{Server: "/media", Worker: "/mnt/media"}}
		return r
	}
	dri := with(KubernetesDRI, Intel)
	dri.RenderGroup = 109
	return []Example{
		{"kubernetes-intel.yaml", with(Kubernetes, Intel)},
		{"kubernetes-amd.yaml", with(Kubernetes, AMD)},
		{"kubernetes-nvidia.yaml", with(Kubernetes, NVIDIA)},
		{"kubernetes-no-gpu.yaml", with(Kubernetes, NoGPU)},
		{"kubernetes-dri.yaml", dri},
		{"kubernetes-library.yaml", library(with(Kubernetes, Intel))},
		{"docker-intel.env", with(Docker, Intel)},
		{"docker-nvidia.env", with(Docker, NVIDIA)},
		{"docker-library.env", library(with(Docker, Intel))},
		{"compose-intel.yaml", with(Compose, Intel)},
		{"compose-nvidia.yaml", with(Compose, NVIDIA)},
		{"compose-library.yaml", library(with(Compose, Intel))},
		{"linux.env", with(Linux, Intel)},
		{"linux-library.env", library(with(Linux, Intel))},
	}
}

// ExampleText is the example's text, as the generator writes it.
func ExampleText(e Example) (string, error) {
	f, err := Write(e.Request)
	if err != nil {
		return "", err
	}
	if e.Request.Key == "" {
		return ExampleHeaderAsks + f.Content, nil
	}
	return ExampleHeader + f.Content, nil
}
