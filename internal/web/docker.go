package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// dockerTimeout bounds each docker CLI call made for the live view.
const dockerTimeout = 5 * time.Second

// Snapshot is what the learner's Docker currently runs, for the live view.
// It is read with the docker CLI, like the checks, so it sees the same
// daemon and context the learner uses.
type Snapshot struct {
	Error      string      `json:"error,omitempty"` // set when Docker can't be reached
	Containers []Container `json:"containers"`
	Networks   []Network   `json:"networks"`
	Volumes    []Volume    `json:"volumes"`
}

type Container struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Image      string   `json:"image"`
	State      string   `json:"state"` // running, exited, created, restarting, paused, dead
	ExitCode   int      `json:"exit_code"`
	Health     string   `json:"health,omitempty"`
	StartedAt  string   `json:"started_at,omitempty"`
	FinishedAt string   `json:"finished_at,omitempty"`
	Ports      []Port   `json:"ports"`   // published to the host
	Exposed    []string `json:"exposed"` // exposed but not published, e.g. "6379/tcp"
	Networks   []string `json:"networks"`
	Mounts     []Mount  `json:"mounts"`
	Project    string   `json:"project,omitempty"` // Docker Compose project
	Service    string   `json:"service,omitempty"` // Docker Compose service
	Relevant   bool     `json:"relevant"`          // belongs to the selected exercise
}

type Port struct {
	HostIP        string `json:"host_ip"`
	HostPort      string `json:"host_port"`
	ContainerPort string `json:"container_port"`
	Proto         string `json:"proto"`
}

type Mount struct {
	Type        string `json:"type"` // volume, bind, tmpfs
	Name        string `json:"name,omitempty"`
	Source      string `json:"source,omitempty"`
	Destination string `json:"destination"`
	RW          bool   `json:"rw"`
}

type Network struct {
	Name     string `json:"name"`
	Driver   string `json:"driver"`
	Builtin  bool   `json:"builtin"` // bridge, host, none
	Project  string `json:"project,omitempty"`
	Relevant bool   `json:"relevant"`
}

type Volume struct {
	Name      string `json:"name"`
	Driver    string `json:"driver"`
	Anonymous bool   `json:"anonymous"`
	Project   string `json:"project,omitempty"`
	Relevant  bool   `json:"relevant"`
}

// readSnapshot asks the docker CLI for containers, networks and volumes.
func readSnapshot(ctx context.Context) Snapshot {
	ctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()

	ids, err := docker(ctx, "ps", "-aq", "--no-trunc")
	if err != nil {
		return Snapshot{Error: err.Error(), Containers: []Container{}, Networks: []Network{}, Volumes: []Volume{}}
	}

	var (
		wg                         sync.WaitGroup
		inspectOut, netOut, volOut []byte
		inspectErr, netErr, volErr error
		containerIDs               = strings.Fields(string(ids))
	)
	if len(containerIDs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			inspectOut, inspectErr = docker(ctx, append([]string{"inspect"}, containerIDs...)...)
		}()
	}
	wg.Add(2)
	go func() { defer wg.Done(); netOut, netErr = docker(ctx, "network", "ls", "--format", "{{json .}}") }()
	go func() { defer wg.Done(); volOut, volErr = docker(ctx, "volume", "ls", "--format", "{{json .}}") }()
	wg.Wait()

	snap := Snapshot{
		Containers: parseContainers(inspectOut),
		Networks:   parseNetworks(netOut),
		Volumes:    parseVolumes(volOut),
	}
	// Each list fails on its own. A container removed between ps and inspect
	// makes inspect fail, but it still prints the others, so only an inspect
	// that printed nothing is an error.
	switch {
	case inspectErr != nil && len(snap.Containers) == 0:
		snap.Error = inspectErr.Error()
	case netErr != nil:
		snap.Error = netErr.Error()
	case volErr != nil:
		snap.Error = volErr.Error()
	}
	return snap
}

// docker runs the docker CLI and returns its stdout.
func docker(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return out, fmt.Errorf("docker %s: %s", args[0], msg)
	}
	return out, nil
}

// inspectJSON is the part of `docker inspect` the live view uses.
type inspectJSON struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Config struct {
		Image  string            `json:"Image"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	State struct {
		Status     string `json:"Status"`
		ExitCode   int    `json:"ExitCode"`
		StartedAt  string `json:"StartedAt"`
		FinishedAt string `json:"FinishedAt"`
		Health     *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	NetworkSettings struct {
		Ports    map[string][]struct{ HostIp, HostPort string } `json:"Ports"`
		Networks map[string]json.RawMessage                     `json:"Networks"`
	} `json:"NetworkSettings"`
	Mounts []struct {
		Type, Name, Source, Destination string
		RW                              bool
	} `json:"Mounts"`
}

const (
	labelProject = "com.docker.compose.project"
	labelService = "com.docker.compose.service"
)

func parseContainers(data []byte) []Container {
	out := []Container{}
	var raw []inspectJSON
	if len(bytes.TrimSpace(data)) == 0 || json.Unmarshal(data, &raw) != nil {
		return out
	}
	for _, r := range raw {
		c := Container{
			ID:         shortID(r.ID),
			Name:       strings.TrimPrefix(r.Name, "/"),
			Image:      r.Config.Image,
			State:      r.State.Status,
			ExitCode:   r.State.ExitCode,
			StartedAt:  zeroTime(r.State.StartedAt),
			FinishedAt: zeroTime(r.State.FinishedAt),
			Ports:      []Port{},
			Exposed:    []string{},
			Networks:   []string{},
			Mounts:     []Mount{},
			Project:    r.Config.Labels[labelProject],
			Service:    r.Config.Labels[labelService],
		}
		if r.State.Health != nil {
			c.Health = r.State.Health.Status
		}
		for spec, bindings := range r.NetworkSettings.Ports {
			port, proto, _ := strings.Cut(spec, "/")
			if len(bindings) == 0 {
				c.Exposed = append(c.Exposed, spec)
				continue
			}
			seen := map[string]bool{} // Docker lists 0.0.0.0 and :: separately
			for _, b := range bindings {
				if seen[b.HostPort] {
					continue
				}
				seen[b.HostPort] = true
				c.Ports = append(c.Ports, Port{HostIP: b.HostIp, HostPort: b.HostPort, ContainerPort: port, Proto: proto})
			}
		}
		sort.Slice(c.Ports, func(i, j int) bool { return c.Ports[i].HostPort < c.Ports[j].HostPort })
		sort.Strings(c.Exposed)
		for name := range r.NetworkSettings.Networks {
			c.Networks = append(c.Networks, name)
		}
		sort.Strings(c.Networks)
		for _, m := range r.Mounts {
			c.Mounts = append(c.Mounts, Mount{Type: m.Type, Name: m.Name, Source: m.Source, Destination: m.Destination, RW: m.RW})
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// lsJSON is one line of `docker network ls` or `docker volume ls` with
// --format '{{json .}}'. Labels is a comma-separated k=v list there.
type lsJSON struct {
	Name, Driver, Labels string
}

func (l lsJSON) label(key string) string {
	for _, kv := range strings.Split(l.Labels, ",") {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}
	return ""
}

func parseLines(data []byte) []lsJSON {
	var out []lsJSON
	for _, line := range bytes.Split(data, []byte("\n")) {
		var l lsJSON
		if json.Unmarshal(line, &l) == nil && l.Name != "" {
			out = append(out, l)
		}
	}
	return out
}

var builtinNetworks = map[string]bool{"bridge": true, "host": true, "none": true}

func parseNetworks(data []byte) []Network {
	out := []Network{}
	for _, l := range parseLines(data) {
		out = append(out, Network{Name: l.Name, Driver: l.Driver, Builtin: builtinNetworks[l.Name], Project: l.label(labelProject)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

var anonymousVolume = regexp.MustCompile(`^[0-9a-f]{64}$`)

// randomName matches the names Docker makes up, like quirky_turing.
var randomName = regexp.MustCompile(`^[a-z]+_[a-z]+[0-9]*$`)

func parseVolumes(data []byte) []Volume {
	out := []Volume{}
	for _, l := range parseLines(data) {
		out = append(out, Volume{Name: l.Name, Driver: l.Driver, Anonymous: anonymousVolume.MatchString(l.Name), Project: l.label(labelProject)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// zeroTime drops Docker's "never" timestamp.
func zeroTime(t string) string {
	if strings.HasPrefix(t, "0001-") {
		return ""
	}
	return t
}

// markRelevant flags what belongs to the exercise: resources named in its
// files (names is the set of words from them), Compose resources of the
// exercise's project (its directory name), and what relevant containers use.
func (s *Snapshot) markRelevant(exerciseID string, names map[string]bool) {
	nets, vols := map[string]bool{}, map[string]bool{}
	for i := range s.Containers {
		c := &s.Containers[i]
		c.Relevant = c.Project == exerciseID || names[c.Name] ||
			// A container started without --name gets a random name; its
			// image still gives it away. Only for random names: a named
			// container left from another exercise (my-nginx) is not this
			// one's, nor is another Compose project's redis.
			(c.Project == "" && randomName.MatchString(c.Name) && names[imageRepo(c.Image)])
		if !c.Relevant {
			continue
		}
		for _, n := range c.Networks {
			nets[n] = true
		}
		for _, m := range c.Mounts {
			if m.Type == "volume" {
				vols[m.Name] = true
			}
		}
	}
	for i := range s.Networks {
		n := &s.Networks[i]
		n.Relevant = nets[n.Name] || n.Project == exerciseID || (!n.Builtin && names[n.Name])
	}
	for i := range s.Volumes {
		v := &s.Volumes[i]
		v.Relevant = vols[v.Name] || v.Project == exerciseID || names[v.Name]
	}
}

// imageRepo returns "nginx" for "nginx:1.27" or "docker.io/library/nginx".
func imageRepo(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if i := strings.LastIndex(image, "/"); i >= 0 {
		image = image[i+1:]
	}
	repo, _, _ := strings.Cut(image, ":")
	return repo
}
