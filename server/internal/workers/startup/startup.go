// Package startup writes what starts a transcoding worker: a Kubernetes
// manifest, the settings for docker run or the Linux package, or a Compose
// file, with the server's address and a workers key filled in. The admin
// API writes them for the key it makes, and the examples in deploy/workers
// are written from the same templates (go run ./internal/workers/startup/examples).
package startup

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode"

	"watchmymedia/server/internal/config"
)

// How is how a worker is started.
type How string

const (
	// Kubernetes is a DaemonSet on the nodes with the GPU, which it asks
	// for through the vendor's device plugin.
	Kubernetes How = "kubernetes"
	// KubernetesDRI is a DaemonSet on the nodes an admin labels, mounting
	// the node's /dev/dri, for clusters without a device plugin.
	KubernetesDRI How = "kubernetes-dri"
	// Docker is docker run, with its settings in an env file.
	Docker How = "docker"
	// Compose is a Docker Compose file.
	Compose How = "compose"
	// Linux is the .deb or .rpm package's watchmymedia-worker service.
	Linux How = "linux"
)

// Hows are the ways a worker is started, in the order the API lists them.
var Hows = []How{Kubernetes, KubernetesDRI, Docker, Compose, Linux}

// GPU is what the worker converts with.
type GPU string

const (
	Intel  GPU = "intel"
	AMD    GPU = "amd"
	NVIDIA GPU = "nvidia"
	// NoGPU converts on the worker's processor, which an admin allows on
	// the worker's page before it takes plays.
	NoGPU GPU = "none"
)

// GPUs are the GPUs a worker may have, in the order the API lists them.
var GPUs = []GPU{Intel, AMD, NVIDIA, NoGPU}

// Image is the container image a worker runs, without its tag.
const Image = "ghcr.io/watchmymedia/watchmymedia"

// Request is what the file is written for.
type Request struct {
	How How
	GPU GPU
	// Server is the address workers reach the server at (CheckServer),
	// and Key the workers key they join with. Kubernetes and Compose,
	// whose replicas share the file, need one; without, a docker run or
	// Linux package worker asks to join and shows a code for an admin.
	Server, Key string
	// Version is the server's: a worker runs the image of the same
	// version, since one of another version takes no plays.
	Version string
	// Library is set when the worker will have the library's folders, and
	// reads their files itself. Folders are the server's library folders,
	// and Paths where the worker has them when not at the same paths
	// (WATCHMYMEDIA_WORKER_PATHS).
	Library bool
	Folders []string
	Paths   []config.PathMap
	// RenderGroup is the node's render group for KubernetesDRI, 0 when not
	// given.
	RenderGroup int
}

// File is what starts the worker: the file's name and text, and the
// command that starts it with the file beside it.
type File struct {
	Name, Content, Command string
}

// ErrRequest is a request no file is written for; the error says why.
var ErrRequest = errors.New("can't write the start-up file")

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRequest, fmt.Sprintf(format, args...))
}

//go:embed templates/*.tmpl
var templates embed.FS

var files = template.Must(template.New("").Funcs(template.FuncMap{
	"yaml":    yamlString,
	"compose": func(s string) string { return yamlString(strings.ReplaceAll(s, "$", "$$")) },
	"env":     envValue,
}).ParseFS(templates, "templates/*.tmpl"))

// mount is a library folder in a worker's container: the server's folder,
// where the worker's machine has it, and where the container has it.
type mount struct {
	Name, Server, Host, Mount string
}

// Volume is the mount as docker run's -v and Compose take it.
func (m mount) Volume() string { return m.Host + ":" + m.Mount + ":ro" }

// view is what the templates read.
type view struct {
	Request
	Image, Command, GPUName string
	CommandLines            []string
	Device, DRI             bool
	NodeLabel, Nodes        string
	NodeComment             []string
	Resource                string
	ResourceComment         []string
	Mounts                  []mount
	// Paths is WATCHMYMEDIA_WORKER_PATHS: server=worker pairs.
	Paths string
}

// Write writes the file that starts a worker as r asks.
func Write(r Request) (File, error) {
	if err := r.check(); err != nil {
		return File{}, err
	}
	v := view{Request: r, Image: Image + ":" + strings.TrimPrefix(r.Version, "v"), Device: r.GPU == Intel || r.GPU == AMD, GPUName: gpuNames[r.GPU]}
	var f File
	var tmpl string
	switch r.How {
	case Kubernetes, KubernetesDRI:
		f.Name, tmpl = "watchmymedia-workers.yaml", "kubernetes.yaml.tmpl"
		v.kubernetes()
		f.Command = "kubectl apply -f " + f.Name
		if ns := namespaceOf(r.Server); ns != "" {
			f.Command = "kubectl -n " + ns + " apply -f " + f.Name
		}
		v.mounts()
	case Docker:
		f.Name, tmpl = "watchmymedia-worker.env", "docker.env.tmpl"
		v.mounts()
		v.CommandLines = v.dockerRun(f.Name)
		f.Command = strings.Join(v.CommandLines, "\n")
	case Compose:
		f.Name, tmpl = "watchmymedia-worker.yaml", "compose.yaml.tmpl"
		v.mounts()
		f.Command = "docker compose -f " + f.Name + " up -d"
	case Linux:
		f.Name, tmpl = "worker.env", "linux.env.tmpl"
		if r.Library {
			v.Paths = pairs(r.Paths)
		}
		v.CommandLines = []string{
			"sudo install -m 0640 -o root -g watchmymedia-worker " + f.Name + " /etc/watchmymedia-worker/worker.env",
			"sudo systemctl enable --now watchmymedia-worker",
		}
		f.Command = strings.Join(v.CommandLines, "\n")
	}
	v.Command = f.Command
	var b bytes.Buffer
	if err := files.ExecuteTemplate(&b, tmpl, v); err != nil {
		return File{}, err
	}
	f.Content = b.String()
	return f, nil
}

var gpuNames = map[GPU]string{Intel: "Intel", AMD: "AMD", NVIDIA: "NVIDIA"}

// kubernetes picks the nodes and the GPU's resource: the vendor's device
// plugin's, or the node's /dev/dri.
func (v *view) kubernetes() {
	v.DRI = v.How == KubernetesDRI
	label := []string{"The nodes you label for workers:", "  kubectl label node <node> watchmy.media/worker=true"}
	switch {
	case v.DRI:
		v.NodeLabel, v.Nodes, v.NodeComment = "watchmy.media/worker", "the nodes labelled for them", append(label,
			"Each has an "+v.GPUName+" GPU, whose /dev/dri the worker opens.")
	case v.GPU == Intel:
		v.NodeLabel, v.Nodes = "intel.feature.node.kubernetes.io/gpu", "every node with an Intel GPU"
		v.NodeComment = []string{"Nodes with an Intel GPU, as Node Feature Discovery labels them for", "Intel's GPU device plugin."}
		v.Resource = "gpu.intel.com/i915"
		v.ResourceComment = []string{"One GPU for each worker, through Intel's GPU device plugin. A GPU on", "the xe driver (Lunar Lake, Battlemage and later) is gpu.intel.com/xe."}
	case v.GPU == AMD:
		v.NodeLabel, v.Nodes = "feature.node.kubernetes.io/amd-gpu", "every node with an AMD GPU"
		v.NodeComment = []string{"Nodes with an AMD GPU, as Node Feature Discovery labels them for", "AMD's GPU device plugin."}
		v.Resource = "amd.com/gpu"
		v.ResourceComment = []string{"One GPU for each worker, through AMD's GPU device plugin."}
	case v.GPU == NVIDIA:
		v.NodeLabel, v.Nodes = "nvidia.com/gpu.present", "every node with an NVIDIA GPU"
		v.NodeComment = []string{"Nodes with an NVIDIA GPU, as NVIDIA's GPU Feature Discovery labels", "them. Where NVIDIA's container runtime isn't the node's default, add", "runtimeClassName: nvidia beside this."}
		v.Resource = "nvidia.com/gpu"
		v.ResourceComment = []string{"One GPU for each worker, through NVIDIA's device plugin."}
	default:
		v.NodeLabel, v.Nodes, v.NodeComment = "watchmy.media/worker", "the nodes labelled for them", append(label,
			"With no GPU a worker converts on the node's processor, once an admin", "lets it on its page in Settings › Transcoding.")
	}
}

// mounts are the library folders a worker's container is given, each at
// the server's path where that is a path the container can have, else at
// where the worker's machine has it, with WATCHMYMEDIA_WORKER_PATHS saying
// so.
func (v *view) mounts() {
	if !v.Library {
		return
	}
	var maps []config.PathMap
	for i, folder := range v.Folders {
		host := workerPath(v.Request.Paths, folder)
		m := mount{Name: "library-" + strconv.Itoa(i+1), Server: folder, Host: host, Mount: folder}
		if !strings.HasPrefix(folder, "/") {
			// A Windows server's folder: a Linux container has it under
			// another path.
			m.Mount = "/library/" + strconv.Itoa(i+1)
			if strings.HasPrefix(host, "/") {
				m.Mount = host
			}
			maps = append(maps, config.PathMap{Server: folder, Worker: m.Mount})
		}
		v.Mounts = append(v.Mounts, m)
	}
	v.Paths = pairs(maps)
}

// dockerRun is the docker run command that starts the worker with the
// settings in env, a line each part.
func (v *view) dockerRun(env string) []string {
	lines := []string{
		"docker run -d --name watchmymedia-worker --restart unless-stopped --stop-timeout 60",
		"--env-file " + env + ` -e WATCHMYMEDIA_WORKER_NAME="$(hostname)"`,
		// Its folder lasts: the key it was approved with, and its tests.
		"-v watchmymedia-worker:/data",
	}
	switch {
	case v.GPU == NVIDIA:
		lines = append(lines, "--gpus all")
	case v.Device:
		lines = append(lines, "--device /dev/dri")
	}
	for _, m := range v.Mounts {
		lines = append(lines, "-v "+shellWord(m.Volume()))
	}
	lines = append(lines, v.Image+" worker")
	for i := range lines[:len(lines)-1] {
		lines[i] += ` \`
	}
	for i := 1; i < len(lines); i++ {
		lines[i] = "  " + lines[i]
	}
	return lines
}

// workerPath is where a worker has the server's folder: under the
// mapping's folder for the longest of maps it is in, else at the same path.
func workerPath(maps []config.PathMap, folder string) string {
	var best config.PathMap
	for _, m := range maps {
		if within(folder, m.Server) && len(m.Server) > len(best.Server) {
			best = m
		}
	}
	if best.Server == "" {
		return folder
	}
	rest := strings.Trim(strings.ReplaceAll(folder[len(strings.TrimRight(best.Server, `/\`)):], `\`, "/"), "/")
	if rest == "" {
		return best.Worker
	}
	if strings.HasPrefix(best.Worker, "/") {
		return path.Join(best.Worker, rest)
	}
	return strings.TrimRight(best.Worker, `/\`) + `\` + strings.ReplaceAll(rest, "/", `\`)
}

// within reports whether p is dir or under it.
func within(p, dir string) bool {
	dir = strings.TrimRight(dir, `/\`)
	if !strings.HasPrefix(p, dir) {
		return false
	}
	rest := p[len(dir):]
	return rest == "" || rest[0] == '/' || rest[0] == '\\'
}

// pairs is WATCHMYMEDIA_WORKER_PATHS for maps.
func pairs(maps []config.PathMap) string {
	out := make([]string, len(maps))
	for i, m := range maps {
		out[i] = m.Server + "=" + m.Worker
	}
	return strings.Join(out, ",")
}

// check refuses a request no file can be written for.
func (r Request) check() error {
	switch {
	case !slices.Contains(Hows, r.How):
		return refuse("how it is started is one of %s", list(Hows))
	case !slices.Contains(GPUs, r.GPU):
		return refuse("its GPU is one of %s", list(GPUs))
	case r.How == KubernetesDRI && r.GPU != Intel && r.GPU != AMD:
		return refuse("mounting /dev/dri is for an Intel or AMD GPU: an NVIDIA GPU is given through NVIDIA's device plugin, and a worker with no GPU needs neither")
	case r.Key == "" && r.How != Docker && r.How != Linux:
		return refuse("the file starts workers that share it, which join with a key")
	case strings.ContainsFunc(r.Key, unsafeRune) || strings.ContainsAny(r.Key, " \"'\\$`#"):
		return refuse("the key has characters a start-up file can't hold")
	case r.Version == "" || strings.ContainsFunc(r.Version, func(c rune) bool { return !versionRune(c) }):
		return refuse("the server's version %q is not an image's tag", r.Version)
	case r.RenderGroup < 0:
		return refuse("the render group is a group's number")
	}
	if _, err := url.Parse(r.Server); err != nil || r.Server == "" || strings.ContainsFunc(r.Server, unsafeRune) || strings.ContainsAny(r.Server, " \"'\\$`") {
		return refuse("the server's address %q is not one a file can hold", r.Server)
	}
	for _, p := range r.Folders {
		if err := checkPath(p); err != nil {
			return err
		}
	}
	for _, m := range r.Paths {
		if err := checkPath(m.Server); err != nil {
			return err
		}
		if err := checkPath(m.Worker); err != nil {
			return err
		}
	}
	return nil
}

// checkPath refuses a folder's path a file can't hold, or that
// WATCHMYMEDIA_WORKER_PATHS or docker run's -v can't (a comma, an equals
// sign or a colon past a Windows drive's).
func checkPath(p string) error {
	rest := p
	if len(p) >= 3 && p[1] == ':' {
		rest = p[2:]
	}
	if _, err := config.ParsePathMaps(p + "=" + p); err != nil || strings.ContainsAny(rest, ",=:\"'$`") || strings.ContainsFunc(p, unsafeRune) {
		return refuse("the folder %q is not an absolute path a start-up file can hold (no commas, colons, equals signs or quotes)", p)
	}
	return nil
}

func unsafeRune(r rune) bool { return unicode.IsControl(r) || r == unicode.ReplacementChar }

func versionRune(r rune) bool {
	return r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_')
}

func list[T ~string](s []T) string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = string(x)
	}
	return strings.Join(out, ", ")
}

// yamlString is s as a YAML double-quoted string, which takes JSON's.
func yamlString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// envValue is s as a value in a systemd environment file: quoted when it
// has a space.
func envValue(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}

// shellWord is s as one word of a POSIX shell's command line.
func shellWord(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:=@%+,-]+$`)

// namespaceOf is the Kubernetes namespace of a Service's address
// (name.namespace.svc, or name.namespace.svc.cluster.local), "" for any
// other address.
func namespaceOf(server string) string {
	u, err := url.Parse(server)
	if err != nil {
		return ""
	}
	labels := strings.Split(strings.TrimSuffix(strings.ToLower(u.Hostname()), ".cluster.local"), ".")
	if len(labels) == 3 && labels[2] == "svc" && labels[1] != "" {
		return labels[1]
	}
	return ""
}

// JoinURL is where the script that installs a Linux worker is served.
const JoinURL = "https://downloads.watchmy.media/worker"

// Target is the server a worker started by Commands asks: its ID, which
// it finds the server by on the local network when the address stops
// answering, the address it reaches it at, and its public key, which the
// worker pins before it first asks. Any may be "".
type Target struct {
	ID, Address, Key string
}

// Value is the target as WATCHMYMEDIA_WORKER_SERVER and the Linux
// script's --server take it: "<id>,<address>,<key>", "<id>,<address>"
// without a key, or just the address.
func (t Target) Value() string {
	switch {
	case t.ID == "":
		return t.Address
	case t.Key == "":
		return t.ID + "," + t.Address
	}
	return t.ID + "," + t.Address + "," + t.Key
}

// serverKey is a server's public key as a line can hold it: an Ed25519
// key in unpadded base64url.
var serverKey = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// Commands start a worker that asks to join, with no key: an admin
// approves it once it shows its code. Each is one line.
type Commands struct {
	// Linux adds the signed package list, installs the watchmymedia-worker
	// package and starts it, as root.
	Linux string
	// Docker runs the worker's container on the host's network, with its
	// folder (its key and the server it follows) in a volume, converting
	// on the processor; DockerGPU the same with each GPU given to it.
	Docker    string
	DockerGPU map[GPU]string
	// Update moves a worker to the server's version: the package's exact
	// version with apt or dnf, or the container started again with the
	// server's image (DockerGPU for each GPU).
	Update Updates
}

// Updates move a worker to the server's version, by how it was installed.
type Updates struct {
	Deb, RPM, Docker string
	DockerGPU        map[GPU]string
}

// JoinCommands are the commands for a server of version, which name the
// server they ask when to is known.
func JoinCommands(version string, to Target) (Commands, error) {
	if version == "" || strings.ContainsFunc(version, func(c rune) bool { return !versionRune(c) }) {
		return Commands{}, refuse("the server's version %q is not an image's tag", version)
	}
	if to.Address != "" {
		if _, err := url.Parse(to.Address); err != nil || strings.ContainsFunc(to.Address, unsafeRune) || strings.ContainsAny(to.Address, " ,\"'\\$`") {
			return Commands{}, refuse("the server's address %q is not one a command can hold", to.Address)
		}
	}
	if to.ID != "" && (!plainWord.MatchString(to.ID) || strings.Contains(to.ID, ",")) {
		return Commands{}, refuse("the server's ID %q is not one a command can hold", to.ID)
	}
	if to.Key != "" && !serverKey.MatchString(to.Key) {
		return Commands{}, refuse("the server's key %q is not one a command can hold", to.Key)
	}
	if to.Address == "" {
		to.ID = "" // an ID alone finds nothing where announcements don't reach
	}
	c := Commands{Linux: "curl -fsSL " + JoinURL + " | sudo sh", DockerGPU: map[GPU]string{}, Update: Updates{DockerGPU: map[GPU]string{}}}
	if to.Address != "" {
		c.Linux += " -s -- --server " + to.Value()
	}
	run := func(gpu GPU) string {
		line := "docker run -d --name watchmymedia-worker --restart unless-stopped --network host -v watchmymedia-worker:/data"
		if to.Address != "" {
			line += " -e " + config.EnvPrefix + "WORKER_SERVER=" + to.Value()
		}
		switch gpu {
		case NVIDIA:
			line += " --gpus all"
		case Intel, AMD:
			line += " --device /dev/dri"
		}
		return line + " " + Image + ":" + strings.TrimPrefix(version, "v") + " worker"
	}
	// A worker that needs updating takes no plays, so its container is
	// removed at once rather than drained.
	const replace = "docker rm -f watchmymedia-worker && "
	c.Docker, c.Update.Docker = run(NoGPU), replace+run(NoGPU)
	for _, gpu := range []GPU{Intel, AMD, NVIDIA} {
		c.DockerGPU[gpu], c.Update.DockerGPU[gpu] = run(gpu), replace+run(gpu)
	}
	pkg := PackageVersion(version)
	c.Update.Deb = "sudo apt install watchmymedia-worker=" + pkg
	c.Update.RPM = "sudo dnf install watchmymedia-worker-" + pkg
	return c, nil
}

// packageVersion is a release's tag, or what git describe says between
// tags, in parts.
var packageVersion = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)(-(?:alpha|beta|rc)\.\d+)?(?:-(\d+)-g([0-9a-f]+))?(-dirty)?$`)

// PackageVersion is the version the server's Linux packages of version
// have, as apt and dnf name it, which deploy/linux/build.py's
// package_version gives the packager: v3.3.0 is 3.3.0 and v3.3.0-beta.1
// 3.3.0~beta.1, a pre-release sorting before its release; a build between
// tags is <tag>+<commits>.g<commit>, newer than the tag; anything else
// 0.0.0+<it>.
func PackageVersion(version string) string {
	m := packageVersion.FindStringSubmatch(version)
	if m == nil {
		rest := strings.Trim(regexp.MustCompile(`[^0-9A-Za-z]+`).ReplaceAllString(version, "."), ".")
		return "0.0.0+" + cmp.Or(rest, "dev")
	}
	number, prerelease, commits, commit, dirty := m[1], m[2], m[3], m[4], m[5]
	var build []string
	if commits != "" {
		build = append(build, commits, "g"+commit)
	}
	if dirty != "" {
		build = append(build, "dirty")
	}
	v := number + strings.Replace(prerelease, "-", "~", 1)
	if len(build) > 0 {
		v += "+" + strings.Join(build, ".")
	}
	return v
}
