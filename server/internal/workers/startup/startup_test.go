package startup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"watchmymedia/server/internal/config"
)

// examplesDir is deploy/workers, where the examples are kept.
var examplesDir = filepath.Join("..", "..", "..", "..", "deploy", "workers")

// The examples in deploy/workers are what the templates write: a change to
// a template that isn't written there fails here.
func TestExamplesAreCurrent(t *testing.T) {
	t.Parallel()
	want := map[string]bool{}
	for _, e := range Examples() {
		want[e.Name] = true
		text, err := ExampleText(e)
		if err != nil {
			t.Fatalf("%s: %v", e.Name, err)
		}
		got, err := os.ReadFile(filepath.Join(examplesDir, e.Name))
		// A checkout on Windows may end its lines with CRLF.
		if err != nil || strings.ReplaceAll(string(got), "\r\n", "\n") != text {
			t.Errorf("deploy/workers/%s is not what the templates write (%v): run make worker-examples", e.Name, err)
		}
	}
	entries, err := os.ReadDir(examplesDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !want[e.Name()] {
			t.Errorf("deploy/workers/%s is no example the templates write: run make worker-examples, and remove it", e.Name())
		}
	}
}

// Each file holds the key and the server's address as written, the key
// nowhere else and never in the command; and each command starts the file
// by its name.
func TestKeyFilledIn(t *testing.T) {
	t.Parallel()
	key := "wmw_" + strings.Repeat("Ab3-_", 8) + "xyz"
	for _, how := range Hows {
		for _, gpu := range GPUs {
			r := Request{How: how, GPU: gpu, Server: "http://watchmymedia.media.svc:27587", Key: key, Version: "v3.3.0",
				Library: true, Folders: []string{"/media/movies"}}
			f, err := Write(r)
			if how == KubernetesDRI && (gpu == NVIDIA || gpu == NoGPU) {
				if !errors.Is(err, ErrRequest) {
					t.Errorf("%s with %s: %v", how, gpu, err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s with %s: %v", how, gpu, err)
			}
			if n := strings.Count(f.Content, key); n != 1 {
				t.Errorf("%s with %s: the key is in the file %d times", how, gpu, n)
			}
			if strings.Contains(f.Command, key) || strings.Contains(f.Name, key) {
				t.Errorf("%s with %s: the key is in the command or the name", how, gpu)
			}
			if !strings.Contains(f.Content, r.Server) || !strings.Contains(f.Command, f.Name) {
				t.Errorf("%s with %s: %q, %q\n%s", how, gpu, f.Name, f.Command, f.Content)
			}
			if how != Linux && !strings.Contains(f.Content+f.Command, Image+":3.3.0") {
				t.Errorf("%s with %s: not the server's version's image\n%s", how, gpu, f.Content)
			}
		}
	}
}

// The Kubernetes files are a Secret and a DaemonSet with no namespace, on
// the nodes with the GPU, which they ask for through the vendor's device
// plugin, or by mounting the node's /dev/dri; nothing else.
func TestKubernetes(t *testing.T) {
	t.Parallel()
	type container struct {
		Image     string   `yaml:"image"`
		Args      []string `yaml:"args"`
		Resources struct {
			Limits map[string]int `yaml:"limits"`
		} `yaml:"resources"`
		SecurityContext *struct {
			Privileged bool `yaml:"privileged"`
		} `yaml:"securityContext"`
		VolumeMounts []struct {
			Name      string `yaml:"name"`
			MountPath string `yaml:"mountPath"`
			ReadOnly  bool   `yaml:"readOnly"`
		} `yaml:"volumeMounts"`
	}
	type object struct {
		Kind     string `yaml:"kind"`
		Metadata struct {
			Name      string `yaml:"name"`
			Namespace string `yaml:"namespace"`
		} `yaml:"metadata"`
		StringData map[string]string `yaml:"stringData"`
		Spec       struct {
			Template struct {
				Spec struct {
					NodeSelector    map[string]string `yaml:"nodeSelector"`
					SecurityContext struct {
						SupplementalGroups []int `yaml:"supplementalGroups"`
					} `yaml:"securityContext"`
					ServiceAccountName string      `yaml:"serviceAccountName"`
					Containers         []container `yaml:"containers"`
					Volumes            []struct {
						Name     string `yaml:"name"`
						EmptyDir *struct {
							SizeLimit string `yaml:"sizeLimit"`
						} `yaml:"emptyDir"`
						HostPath *struct {
							Path string `yaml:"path"`
						} `yaml:"hostPath"`
						PersistentVolumeClaim any `yaml:"persistentVolumeClaim"`
					} `yaml:"volumes"`
				} `yaml:"spec"`
			} `yaml:"template"`
		} `yaml:"spec"`
	}
	for _, c := range []struct {
		how                  How
		gpu                  GPU
		library              bool
		label, resource      string
		dri                  bool
		renderGroup, volumes int
	}{
		{Kubernetes, Intel, false, "intel.feature.node.kubernetes.io/gpu", "gpu.intel.com/i915", false, 0, 1},
		{Kubernetes, AMD, false, "feature.node.kubernetes.io/amd-gpu", "amd.com/gpu", false, 0, 1},
		{Kubernetes, NVIDIA, true, "nvidia.com/gpu.present", "nvidia.com/gpu", false, 0, 3},
		{Kubernetes, NoGPU, false, "watchmy.media/worker", "", false, 0, 1},
		{KubernetesDRI, AMD, false, "watchmy.media/worker", "", true, 0, 2},
		{KubernetesDRI, Intel, true, "watchmy.media/worker", "", true, 105, 4},
	} {
		r := Request{How: c.how, GPU: c.gpu, Server: "http://192.168.1.10:27587", Key: "wmw_k", Version: "v3.3.0", Library: c.library,
			Folders: []string{"/media/movies", `D:\TV`}, Paths: []config.PathMap{{Server: `D:\TV`, Worker: "/mnt/tv"}}, RenderGroup: c.renderGroup}
		f, err := Write(r)
		if err != nil {
			t.Fatal(err)
		}
		dec := yaml.NewDecoder(strings.NewReader(f.Content))
		var objects []object
		for {
			var o object
			if err := dec.Decode(&o); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatalf("%s %s: %v\n%s", c.how, c.gpu, err, f.Content)
			}
			objects = append(objects, o)
		}
		if len(objects) != 2 || objects[0].Kind != "Secret" || objects[1].Kind != "DaemonSet" || objects[0].StringData["key"] != "wmw_k" {
			t.Fatalf("%s %s: %+v", c.how, c.gpu, objects)
		}
		pod := objects[1].Spec.Template.Spec
		ctr := pod.Containers[0]
		if objects[0].Metadata.Namespace != "" || objects[1].Metadata.Namespace != "" || pod.ServiceAccountName != "" ||
			pod.NodeSelector[c.label] != "true" || len(pod.NodeSelector) != 1 || ctr.Image != Image+":3.3.0" || strings.Join(ctr.Args, " ") != "worker" {
			t.Errorf("%s %s: %+v", c.how, c.gpu, objects[1])
		}
		if c.resource != "" && (len(ctr.Resources.Limits) != 1 || ctr.Resources.Limits[c.resource] != 1) || c.resource == "" && len(ctr.Resources.Limits) != 0 {
			t.Errorf("%s %s: limits %v", c.how, c.gpu, ctr.Resources.Limits)
		}
		if (ctr.SecurityContext != nil && ctr.SecurityContext.Privileged) != c.dri {
			t.Errorf("%s %s: privileged %v", c.how, c.gpu, ctr.SecurityContext)
		}
		if groups := pod.SecurityContext.SupplementalGroups; c.renderGroup != 0 && (len(groups) != 1 || groups[0] != c.renderGroup) || c.renderGroup == 0 && len(groups) != 0 {
			t.Errorf("%s %s: groups %v", c.how, c.gpu, groups)
		}
		if len(pod.Volumes) != c.volumes || pod.Volumes[0].EmptyDir == nil || pod.Volumes[0].EmptyDir.SizeLimit != "2Gi" {
			t.Fatalf("%s %s: volumes %+v", c.how, c.gpu, pod.Volumes)
		}
		for _, v := range pod.Volumes {
			if v.PersistentVolumeClaim != nil {
				t.Errorf("%s %s: a volume claim", c.how, c.gpu)
			}
		}
		if c.library {
			// The server's folders at its paths, a Windows server's where
			// the worker has it, said in WATCHMYMEDIA_WORKER_PATHS.
			last := ctr.VolumeMounts[len(ctr.VolumeMounts)-2:]
			if last[0].MountPath != "/media/movies" || last[1].MountPath != "/mnt/tv" || !last[0].ReadOnly || !last[1].ReadOnly ||
				pod.Volumes[len(pod.Volumes)-1].HostPath.Path != "/mnt/tv" || !strings.Contains(f.Content, `value: "D:\\TV=/mnt/tv"`) {
				t.Errorf("%s %s: mounts %+v\n%s", c.how, c.gpu, ctr.VolumeMounts, f.Content)
			}
		}
	}
	// The address of a Service gives the command its namespace.
	f, err := Write(Request{How: Kubernetes, GPU: Intel, Server: "http://watchmymedia.media.svc.cluster.local:27587", Key: "wmw_k", Version: "v1.0.0"})
	if err != nil || f.Command != "kubectl -n media apply -f watchmymedia-workers.yaml" {
		t.Errorf("command %q, %v", f.Command, err)
	}
}

// The examples are valid where a tool that reads them is here: Compose
// files with docker compose config, Kubernetes files with kubectl's
// client dry run when kubectl has a cluster to ask.
func TestExamplesValid(t *testing.T) {
	t.Parallel()
	docker, dockerErr := exec.LookPath("docker")
	kubectl, kubectlErr := exec.LookPath("kubectl")
	if kubectlErr == nil && exec.CommandContext(t.Context(), kubectl, "version", "--request-timeout=3s").Run() != nil {
		t.Log("kubectl has no cluster to ask: the Kubernetes examples are only parsed")
		kubectlErr = errors.New("no cluster")
	}
	for _, e := range Examples() {
		file := filepath.Join(examplesDir, e.Name)
		if strings.HasSuffix(e.Name, ".yaml") {
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			dec := yaml.NewDecoder(bytes.NewReader(b))
			for docs := 0; ; docs++ {
				var doc map[string]any
				if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
					if docs == 0 {
						t.Errorf("%s: empty", e.Name)
					}
					break
				} else if err != nil {
					t.Fatalf("%s: %v", e.Name, err)
				}
			}
		}
		var cmd *exec.Cmd
		switch {
		case strings.HasPrefix(e.Name, "compose-") && dockerErr == nil:
			cmd = exec.CommandContext(t.Context(), docker, "compose", "-f", file, "config", "-q")
		case strings.HasPrefix(e.Name, "kubernetes-") && kubectlErr == nil:
			cmd = exec.CommandContext(t.Context(), kubectl, "apply", "--dry-run=client", "-f", file)
		default:
			continue
		}
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		if err := cmd.Run(); err != nil {
			if errors.Is(err, exec.ErrNotFound) || strings.Contains(out.String(), "is not a docker command") {
				t.Logf("%s: %s", e.Name, out.String())
				continue
			}
			t.Errorf("%s: %v\n%s", e.Name, err, out.String())
		}
	}
}

// Docker's command gives the GPU and the library folders, and the env file
// the rest; the Linux package's file maps the folders the admin said.
func TestDockerAndLinux(t *testing.T) {
	t.Parallel()
	r := Request{How: Docker, GPU: NVIDIA, Server: "http://192.168.1.10:27587", Key: "wmw_k", Version: "v3.3.0", Library: true,
		Folders: []string{"/media/My Movies"}}
	f, err := Write(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.Command, "--gpus all") || strings.Contains(f.Command, "/dev/dri") || !strings.Contains(f.Command, `-v '/media/My Movies:/media/My Movies:ro'`) ||
		!strings.HasSuffix(f.Command, Image+":3.3.0 worker") || f.Name != "watchmymedia-worker.env" {
		t.Errorf("docker: %s", f.Command)
	}
	if !strings.Contains(f.Content, "\nWATCHMYMEDIA_WORKER_KEY=wmw_k\n") || !strings.Contains(f.Content, "\nWATCHMYMEDIA_WORKER_SERVER=http://192.168.1.10:27587\n") {
		t.Errorf("docker's settings:\n%s", f.Content)
	}
	r.How, r.GPU = Linux, Intel
	r.Paths = []config.PathMap{{Server: "/media", Worker: "/srv/media"}}
	if f, err = Write(r); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(f.Content, "\nWATCHMYMEDIA_WORKER_PATHS=/media=/srv/media\n") || f.Name != "worker.env" ||
		f.Command != "sudo install -m 0640 -o root -g watchmymedia-worker worker.env /etc/watchmymedia-worker/worker.env\nsudo systemctl enable --now watchmymedia-worker" {
		t.Errorf("linux: %q\n%s", f.Command, f.Content)
	}
	r.Library = false
	if f, err = Write(r); err != nil || strings.Contains(f.Content, "PATHS") {
		t.Errorf("linux without the library: %v\n%s", err, f.Content)
	}

	// Without a key, the one machine asks to join, and keeps its folder.
	for _, how := range []How{Docker, Linux} {
		r := Request{How: how, GPU: Intel, Server: "http://192.168.1.10:27587", Version: "v3.3.0"}
		f, err := Write(r)
		if err != nil || strings.Contains(f.Content, "WORKER_KEY") || !strings.Contains(f.Content, "shows a code to type in") {
			t.Errorf("%s without a key: %v\n%s", how, err, f.Content)
		}
		if how == Docker && !strings.Contains(f.Command, "-v watchmymedia-worker:/data") {
			t.Errorf("docker's folder: %s", f.Command)
		}
	}
	for _, how := range []How{Kubernetes, Compose} {
		if _, err := Write(Request{How: how, GPU: Intel, Server: "http://192.168.1.10:27587", Version: "v3.3.0"}); !errors.Is(err, ErrRequest) {
			t.Errorf("%s without a key: %v", how, err)
		}
	}
}

// A request no file can hold is refused with the reason.
func TestRefused(t *testing.T) {
	t.Parallel()
	ok := Request{How: Kubernetes, GPU: Intel, Server: "http://192.168.1.10:27587", Key: "wmw_k", Version: "v3.3.0"}
	for name, edit := range map[string]func(*Request){
		"how":           func(r *Request) { r.How = "nomad" },
		"gpu":           func(r *Request) { r.GPU = "tpu" },
		"no key":        func(r *Request) { r.Key = "" },
		"a quote":       func(r *Request) { r.Key = `wmw_"` },
		"version":       func(r *Request) { r.Version = "3.3 beta" },
		"address":       func(r *Request) { r.Server = "http://a b" },
		"a comma":       func(r *Request) { r.Library, r.Folders = true, []string{"/media/a,b"} },
		"relative":      func(r *Request) { r.Library, r.Folders = true, []string{"media"} },
		"a colon":       func(r *Request) { r.Library, r.Folders = true, []string{"/media/a:b"} },
		"render group":  func(r *Request) { r.How, r.RenderGroup = KubernetesDRI, -1 },
		"dri on nvidia": func(r *Request) { r.How, r.GPU = KubernetesDRI, NVIDIA },
	} {
		r := ok
		edit(&r)
		if _, err := Write(r); !errors.Is(err, ErrRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Write(ok); err != nil {
		t.Fatal(err)
	}
}

// The address workers reach the server at is on the local network: an
// address there, or a name whose addresses are all there.
func TestCheckServer(t *testing.T) {
	t.Parallel()
	names := map[string][]netip.Addr{
		"nas.example.com":    {netip.MustParseAddr("192.168.1.20")},
		"public.example.com": {netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr("203.0.113.9")},
	}
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if a, ok := names[host]; ok {
			return a, nil
		}
		return nil, errors.New("no such host")
	}
	for raw, want := range map[string]string{
		"http://192.168.1.10:27587":                   "http://192.168.1.10:27587",
		" 192.168.1.10:27587/ ":                       "http://192.168.1.10:27587",
		"https://10.0.0.5":                            "https://10.0.0.5",
		"http://[fd00::5]:27587":                      "http://[fd00::5]:27587",
		"http://127.0.0.1:27587":                      "http://127.0.0.1:27587",
		"http://localhost:27587":                      "http://localhost:27587",
		"http://nas.example.com:27587":                "http://nas.example.com:27587",
		"http://watchmymedia.media.svc:27587":         "http://watchmymedia.media.svc:27587",
		"http://watchmymedia:27587":                   "http://watchmymedia:27587",
		"http://mediabox.local:27587":                 "http://mediabox.local:27587",
		"http://watchmymedia.media.svc.cluster.local": "http://watchmymedia.media.svc.cluster.local",
	} {
		if got, err := CheckServer(t.Context(), raw, lookup); err != nil || got != want {
			t.Errorf("%q: %q, %v", raw, got, err)
		}
	}
	for raw, why := range map[string]string{
		"":                               "give the address",
		"http://203.0.113.9:27587":       "isn't on your network",
		"http://100.101.102.103:27587":   "Tailscale",
		"http://public.example.com":      "public.example.com (203.0.113.9) isn't on your network",
		"http://media.example.org:27587": "can't find media.example.org",
		"ftp://192.168.1.10":             "not an address",
		"http://192.168.1.10:27587/web":  "not an address",
		"http://user@192.168.1.10":       "not an address",
		"http://192.168.1.10:0":          "not a port",
	} {
		if _, err := CheckServer(t.Context(), raw, lookup); !errors.Is(err, ErrRequest) || !strings.Contains(err.Error(), why) {
			t.Errorf("%q: %v, want %q", raw, err, why)
		}
	}
}

// The lines Add a worker shows carry no key: the worker asks to join the
// server they name. The Docker image is the server's version, never
// latest, and the update lines name its exact version.
func TestJoinCommands(t *testing.T) {
	to := Target{ID: "5f0c2a9e3b7d4e619a8f2c4d6e8f0a1b", Address: "http://192.0.2.17:27587"}
	c, err := JoinCommands("v3.3.0-beta.1", to)
	if err != nil {
		t.Fatal(err)
	}
	server := "5f0c2a9e3b7d4e619a8f2c4d6e8f0a1b,http://192.0.2.17:27587"
	if c.Linux != "curl -fsSL https://downloads.watchmy.media/worker | sudo sh -s -- --server "+server {
		t.Errorf("Linux: %s", c.Linux)
	}
	run := "docker run -d --name watchmymedia-worker --restart unless-stopped --network host -v watchmymedia-worker:/data -e WATCHMYMEDIA_WORKER_SERVER=" + server
	image := " " + Image + ":3.3.0-beta.1 worker"
	want := map[GPU]string{NoGPU: run + image, NVIDIA: run + " --gpus all" + image, Intel: run + " --device /dev/dri" + image, AMD: run + " --device /dev/dri" + image}
	if c.Docker != want[NoGPU] || c.Update.Docker != "docker rm -f watchmymedia-worker && "+want[NoGPU] {
		t.Errorf("Docker: %s\nupdate: %s", c.Docker, c.Update.Docker)
	}
	for _, gpu := range []GPU{Intel, AMD, NVIDIA} {
		if c.DockerGPU[gpu] != want[gpu] || c.Update.DockerGPU[gpu] != "docker rm -f watchmymedia-worker && "+want[gpu] {
			t.Errorf("Docker with %s: %s\nupdate: %s", gpu, c.DockerGPU[gpu], c.Update.DockerGPU[gpu])
		}
	}
	if c.Update.Deb != "sudo apt install watchmymedia-worker=3.3.0~beta.1" || c.Update.RPM != "sudo dnf install watchmymedia-worker-3.3.0~beta.1" {
		t.Errorf("updates: %s, %s", c.Update.Deb, c.Update.RPM)
	}
	// Without an address the lines name no server, and the worker finds
	// it on the local network.
	c, err = JoinCommands("v3.3.0", Target{ID: to.ID})
	if err != nil {
		t.Fatal(err)
	}
	if c.Linux != "curl -fsSL https://downloads.watchmy.media/worker | sudo sh" ||
		c.Docker != "docker run -d --name watchmymedia-worker --restart unless-stopped --network host -v watchmymedia-worker:/data "+Image+":3.3.0 worker" {
		t.Errorf("no server: %s\n%s", c.Linux, c.Docker)
	}
	for _, v := range []string{"", "3.3.0; rm -rf /", "3.3.0 latest"} {
		if _, err := JoinCommands(v, to); err == nil {
			t.Errorf("version %q was taken", v)
		}
	}
	// With the server's key, which the worker pins before it asks.
	keyed := to
	keyed.Key = "YW4gZXhhbXBsZSBzZXJ2ZXIga2V5LCAzMiBieXRlcyE"
	if c, err := JoinCommands("v3.3.0", keyed); err != nil || !strings.HasSuffix(c.Linux, " --server "+to.ID+","+to.Address+","+keyed.Key) ||
		!strings.Contains(c.Docker, " -e WATCHMYMEDIA_WORKER_SERVER="+to.ID+","+to.Address+","+keyed.Key+" ") {
		t.Errorf("with the server's key: %+v %v", c, err)
	}
	for _, bad := range []Target{{Address: "http://192.0.2.17:27587; rm -rf /"}, {ID: "a,b", Address: to.Address}, {ID: "$(id)", Address: to.Address},
		{ID: to.ID, Address: to.Address, Key: "$(id)"}, {ID: to.ID, Address: to.Address, Key: keyed.Key + ",x"}} {
		if _, err := JoinCommands("v3.3.0", bad); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
}

// PackageVersion names a release's packages as deploy/linux/build.py's
// package_version does, on the cases build.py's own test checks, read
// from that test so the two can't disagree.
func TestPackageVersion(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "linux", "package_test.py"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	start := strings.Index(src, "def test_versions_sort_as_releases_do")
	if start < 0 {
		t.Fatal("package_test.py has no test_versions_sort_as_releases_do")
	}
	src = src[start:]
	if end := strings.Index(src[1:], "\n    def "); end > 0 {
		src = src[:end+1]
	}
	cases := regexp.MustCompile(`\('([^']*)', '([^']*)', '([^']*)'\)`).FindAllStringSubmatch(src, -1)
	if len(cases) < 5 {
		t.Fatalf("found %d cases in build.py's test", len(cases))
	}
	for _, c := range cases {
		if got := PackageVersion(c[1]); got != c[3] {
			t.Errorf("%s: %s, build.py's packages have %s", c[1], got, c[3])
		}
	}
	if got := PackageVersion("v3.3.0"); got != "3.3.0" {
		t.Errorf("v3.3.0: %s", got)
	}
}
