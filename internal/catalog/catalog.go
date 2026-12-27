// Package catalog loads the trusted, bundled scenarios.
package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/schema"
)

// ErrNotFound means no scenario has the requested ID.
var ErrNotFound = errors.New("scenario not found")

// Scenario is a validated scenario package.
type Scenario struct {
	APIVersion string   `yaml:"apiVersion"`
	Kind       string   `yaml:"kind"`
	Metadata   Metadata `yaml:"metadata"`
	Spec       Spec     `yaml:"spec"`

	Dir  string `yaml:"-"` // path inside the asset tree
	Hash string `yaml:"-"` // SHA-256 over every file in the package
	fsys fs.FS
}

// Metadata describes a scenario in the catalog.
type Metadata struct {
	ID         string `yaml:"id" json:"id"`
	Version    string `yaml:"version" json:"version"`
	Title      string `yaml:"title" json:"title"`
	Category   string `yaml:"category" json:"category"`
	Difficulty string `yaml:"difficulty" json:"difficulty"`
	Mode       string `yaml:"mode" json:"mode"`
	Status     string `yaml:"status" json:"status"`
	Summary    string `yaml:"summary" json:"summary"`
}

// Spec drives provisioning, setup, pricing and validation.
type Spec struct {
	EstimatedMinutes int      `yaml:"estimatedMinutes"`
	Backends         []string `yaml:"backends"`
	Prerequisites    struct {
		Providers          []string `yaml:"providers"`
		MinimumSystemNodes int      `yaml:"minimumSystemNodes"`
		NodeOSDiskSizeGB   int      `yaml:"nodeOsDiskSizeGb"`
		ApprovedNodeSkus   []string `yaml:"approvedNodeSkus"`
		// AdditionalNodes counts 2-vCPU machines of the same series on top of the
		// system nodes: VMs, surge nodes and nodes that the learner adds.
		AdditionalNodes int `yaml:"additionalNodes"`
		// KubernetesVersion is "default" (or empty) or "previousMinor".
		KubernetesVersion string `yaml:"kubernetesVersion"`
	} `yaml:"prerequisites"`
	// PrivateCluster means this workstation cannot reach the Kubernetes API.
	PrivateCluster bool `yaml:"privateCluster"`
	// StartsEmpty means AKSLab creates only the resource group, and the learner the
	// cluster in it. No backend is involved.
	StartsEmpty    bool `yaml:"startsEmpty"`
	Infrastructure struct {
		Terraform string `yaml:"terraform"`
		Bicep     string `yaml:"bicep"`
		Summary   string `yaml:"summary"`
	} `yaml:"infrastructure"`
	Limits struct {
		DefaultTTLMinutes int    `yaml:"defaultTtlMinutes"`
		MaximumTTLMinutes int    `yaml:"maximumTtlMinutes"`
		CostClass         string `yaml:"costClass"`
	} `yaml:"limits"`
	Pricing struct {
		Profile     string             `yaml:"profile"`
		Assumptions map[string]float64 `yaml:"assumptions"`
	} `yaml:"pricing"`
	Workload Workload `yaml:"workload"`
	Images   []Image  `yaml:"images"`
	Setup    struct {
		Operations []Operation `yaml:"operations"`
	} `yaml:"setup"`
	Validation struct {
		Checks []Check `yaml:"checks"`
	} `yaml:"validation"`
	Documents struct {
		Challenge string `yaml:"challenge"`
		Hints     string `yaml:"hints"`
		Solution  string `yaml:"solution"`
		Steps     string `yaml:"steps"`
	} `yaml:"documents"`
}

// Workload identifies the learner-facing application.
type Workload struct {
	Namespace      string `yaml:"namespace"`
	Deployment     string `yaml:"deployment"`
	ServiceAccount string `yaml:"serviceAccount"`
	Replicas       int32  `yaml:"replicas"`
}

// Image is a trusted, digest-pinned image. It is pulled from its source, or from
// the session registry when an operation imports it there.
type Image struct {
	Name       string `yaml:"name"`
	Source     string `yaml:"source"`
	Repository string `yaml:"repository"`
	Tag        string `yaml:"tag"`
}

// Digest returns the pinned sha256 digest.
func (i Image) Digest() string { return i.Source[strings.LastIndex(i.Source, "@")+1:] }

// PrivateRef is the image reference inside a session registry.
func (i Image) PrivateRef(loginServer string) string {
	return loginServer + "/" + i.Repository + "@" + i.Digest()
}

// Params holds operation and check parameters; the schema restricts them per type.
type Params struct {
	Image          string `yaml:"image"`
	Manifest       string `yaml:"manifest"`
	Condition      string `yaml:"condition"`
	TimeoutSeconds int    `yaml:"timeoutSeconds"`

	// Keys under `resources` in the output contract.
	Registry       string `yaml:"registry"`
	Vault          string `yaml:"vault"`
	Identity       string `yaml:"identity"`
	VM             string `yaml:"vm"`
	VNet           string `yaml:"vnet"`
	Hub            string `yaml:"hub"`
	Zone           string `yaml:"zone"`
	Subnet         string `yaml:"subnet"`
	Firewall       string `yaml:"firewall"`
	FirewallPolicy string `yaml:"firewallPolicy"`
	SecurityGroup  string `yaml:"securityGroup"`

	Secret            string `yaml:"secret"`
	Reason            string `yaml:"reason"`
	Pattern           string `yaml:"pattern"`
	Label             string `yaml:"label"`
	Taint             string `yaml:"taint"`
	MinNodes          int    `yaml:"minNodes"`
	MaxNodes          int    `yaml:"maxNodes"`
	FQDN              string `yaml:"fqdn"`
	Port              int    `yaml:"port"`
	AllowMoreReplicas bool   `yaml:"allowMoreReplicas"`
	Volume            string `yaml:"volume"`
	MinGiB            int    `yaml:"minGiB"`
	CIDR              string `yaml:"cidr"`
	Channel           string `yaml:"channel"`
	NodeChannel       string `yaml:"nodeChannel"`
	Schedule          string `yaml:"schedule"`
	Day               string `yaml:"day"`
	Start             string `yaml:"start"`
	UTCOffset         string `yaml:"utcOffset"`
	Hours             int    `yaml:"hours"`
	MaxPrefixLength   int    `yaml:"maxPrefixLength"`

	Deployment  string   `yaml:"deployment"` // other than the workload
	Service     string   `yaml:"service"`
	Namespace   string   `yaml:"namespace"` // other than the workload's
	Kind        string   `yaml:"kind"`
	Name        string   `yaml:"name"`
	TimeZone    string   `yaml:"timeZone"`
	Claim       string   `yaml:"claim"`
	ConfigMaps  []string `yaml:"configMaps"`
	CPU         string   `yaml:"cpu"`
	Memory      string   `yaml:"memory"`
	Pods        string   `yaml:"pods"`
	MinReplicas int32    `yaml:"minReplicas"`
	MaxReplicas int32    `yaml:"maxReplicas"`
	Method      string   `yaml:"method"`
	Path        string   `yaml:"path"`
	Percent     int32    `yaml:"percent"`
	Seconds     int32    `yaml:"seconds"`
	MaxMiB      int      `yaml:"maxMiB"`
	Zones       int      `yaml:"zones"`
	// Allowed and Denied are Kubernetes requests: "verb resource", or "verb
	// resource everywhere" for all namespaces. A resource can have an API group,
	// a part and a name: "pods/log", "deployments.apps:webshop".
	Allowed []string `yaml:"allowed"`
	Denied  []string `yaml:"denied"`
}

// ResourceKeys returns the output resources the parameters refer to.
func (p Params) ResourceKeys() []string {
	all := []string{p.Registry, p.Vault, p.Identity, p.VM, p.VNet, p.Hub, p.Zone, p.Subnet, p.Firewall, p.FirewallPolicy, p.SecurityGroup}
	return slices.DeleteFunc(all, func(k string) bool { return k == "" })
}

// Timeout returns the parameter as a duration.
func (p Params) Timeout() time.Duration { return time.Duration(p.TimeoutSeconds) * time.Second }

// Operation is one typed setup step.
type Operation struct {
	Type   string `yaml:"type"`
	Params Params `yaml:"params"`
}

// Check is one typed validation rule.
type Check struct {
	ID        string   `yaml:"id"`
	Title     string   `yaml:"title"`
	Type      string   `yaml:"type"`
	Points    int      `yaml:"points"`
	Required  bool     `yaml:"required"`
	DependsOn []string `yaml:"dependsOn"`
	Params    Params   `yaml:"params"`
}

// Catalog is the set of available scenarios.
type Catalog struct{ scenarios []*Scenario }

// Load reads every scenario below "scenarios" in the asset tree.
func Load(assets fs.FS) (*Catalog, error) {
	entries, err := fs.ReadDir(assets, "scenarios")
	if err != nil {
		return nil, err
	}
	c := &Catalog{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		s, err := loadScenario(assets, path.Join("scenarios", e.Name()))
		if err != nil {
			return nil, fmt.Errorf("scenario %s: %w", e.Name(), err)
		}
		for _, other := range c.scenarios {
			if other.Metadata.ID == s.Metadata.ID {
				return nil, fmt.Errorf("duplicate scenario ID %s in %s and %s", s.Metadata.ID, other.Dir, s.Dir)
			}
		}
		c.scenarios = append(c.scenarios, s)
	}
	return c, nil
}

// List returns all scenarios in ID order.
func (c *Catalog) List() []*Scenario {
	out := slices.Clone(c.scenarios)
	slices.SortFunc(out, func(a, b *Scenario) int { return strings.Compare(a.Metadata.ID, b.Metadata.ID) })
	return out
}

// Get returns one scenario.
func (c *Catalog) Get(id string) (*Scenario, error) {
	for _, s := range c.scenarios {
		if strings.EqualFold(s.Metadata.ID, id) {
			return s, nil
		}
	}
	return nil, fmt.Errorf("%w: %q (see `akslab list`)", ErrNotFound, id)
}

func loadScenario(assets fs.FS, dir string) (*Scenario, error) {
	hash, err := hashTree(assets, dir)
	if err != nil {
		return nil, err
	}
	raw, err := fs.ReadFile(assets, path.Join(dir, "scenario.yaml"))
	if err != nil {
		return nil, err
	}
	s := &Scenario{Dir: dir, Hash: hash, fsys: assets}
	if err := schema.DecodeYAML(schema.Scenario, raw, s); err != nil {
		return nil, err
	}
	return s, s.validate()
}

// validate covers the rules a JSON schema cannot express.
func (s *Scenario) validate() error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	needsWorkload := func(kind string) {
		if strings.HasPrefix(kind, "kubernetes.") && (s.Spec.Workload.Deployment == "" || s.Spec.PrivateCluster) {
			add("%s needs a workload in a cluster that this workstation can reach", kind)
		}
	}

	files := map[string]string{
		"documents.challenge": s.Spec.Documents.Challenge, "documents.hints": s.Spec.Documents.Hints,
		"documents.solution": s.Spec.Documents.Solution,
	}
	module := s.Spec.Infrastructure
	if s.Spec.StartsEmpty {
		if !slices.Equal(s.Spec.Backends, []string{Manual}) || module.Terraform+module.Bicep != "" {
			add("a scenario that starts empty has only the backend %q and no modules", Manual)
		}
	} else {
		// Without parity between both backends a scenario is not publishable.
		if len(s.Spec.Backends) != 2 || slices.Contains(s.Spec.Backends, Manual) || module.Terraform == "" || module.Bicep == "" {
			add("both backends and their modules are mandatory")
		}
		files["infrastructure.terraform"], files["infrastructure.bicep"] = module.Terraform, module.Bicep
	}
	if s.Spec.Documents.Steps != "" {
		files["documents.steps"] = s.Spec.Documents.Steps
	}
	images := map[string]bool{}
	for _, i := range s.Spec.Images {
		if images[i.Name] {
			add("duplicate image %q", i.Name)
		}
		images[i.Name] = true
	}
	for n, op := range s.Spec.Setup.Operations {
		if op.Params.Manifest != "" {
			files[fmt.Sprintf("setup.operations[%d].manifest", n)] = op.Params.Manifest
		}
		img, _ := s.Image(op.Params.Image)
		switch {
		case op.Params.Image != "" && !images[op.Params.Image]:
			add("setup operation %d references unknown image %q", n, op.Params.Image)
		case op.Type == "acr.importImage" && (img.Repository == "" || img.Tag == ""):
			add("setup operation %d imports image %q, which has no repository and tag", n, op.Params.Image)
		}
		needsWorkload(op.Type)
		if _, err := regexp.Compile(op.Params.Pattern); err != nil {
			add("setup operation %d: %w", n, err)
		}
	}
	for field, name := range files {
		if _, err := fs.Stat(s.fsys, path.Join(s.Dir, name)); err != nil {
			add("%s: %w", field, err)
		}
	}

	total := 0
	seen := map[string]bool{}
	for _, c := range s.Spec.Validation.Checks {
		total += c.Points
		if seen[c.ID] {
			add("duplicate check %q", c.ID)
		}
		for _, dep := range c.DependsOn {
			if !seen[dep] {
				add("check %q depends on %q, which must be defined earlier", c.ID, dep)
			}
		}
		seen[c.ID] = true
		needsWorkload(c.Type)
		if c.Params.Image != "" && !images[c.Params.Image] {
			add("check %q references unknown image %q", c.ID, c.Params.Image)
		}
	}
	if total != 100 {
		add("check points add up to %d instead of 100", total)
	}
	if s.Spec.Limits.DefaultTTLMinutes > s.Spec.Limits.MaximumTTLMinutes {
		add("default lifetime exceeds the maximum")
	}
	if n := len(s.Spec.Setup.Operations); s.Spec.Setup.Operations[n-1].Type != "expectInitialState" {
		add("the last setup operation must prove the starting state")
	}
	if hints, err := s.Hints(); err == nil && len(hints) == 0 {
		add("hints.md has no `## Hint` sections")
	}
	if steps, err := s.Steps(); err != nil {
		add("steps: %w", err)
	} else if len(steps) > 0 {
		var titles, checks []string
		for _, step := range steps {
			titles = append(titles, step.Title)
		}
		for _, c := range s.Spec.Validation.Checks {
			checks = append(checks, c.Title)
		}
		if !slices.Equal(titles, checks) {
			add("the steps %q must have the titles and order of the checks %q", titles, checks)
		}
	}
	return errors.Join(errs...)
}

// Manual is the backend of a scenario in which the learner creates the cluster.
const Manual = "manual"

// Step is one part of a tutorial. The check with the same title completes it.
type Step struct {
	Title    string
	Text     string
	Commands string // one way to do it, shown on request
}

var stepHeading = regexp.MustCompile(`(?m)^## (.+)$`)

// Steps returns the steps of a tutorial in order, or nothing for other scenarios.
func (s *Scenario) Steps() ([]Step, error) {
	if s.Spec.Documents.Steps == "" {
		return nil, nil
	}
	doc, err := s.document(s.Spec.Documents.Steps)
	if err != nil {
		return nil, err
	}
	starts := stepHeading.FindAllStringSubmatchIndex(doc, -1)
	var out []Step
	for i, at := range starts {
		end := len(doc)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		text, commands, found := strings.Cut(doc[at[1]:end], "\n### Commands\n")
		if !found {
			return nil, fmt.Errorf("step %q has no commands", doc[at[2]:at[3]])
		}
		out = append(out, Step{Title: doc[at[2]:at[3]], Text: strings.TrimSpace(text), Commands: strings.TrimSpace(commands)})
	}
	if len(out) == 0 {
		return nil, errors.New("no steps found")
	}
	return out, nil
}

// Image returns a declared image by name.
func (s *Scenario) Image(name string) (Image, bool) {
	i := slices.IndexFunc(s.Spec.Images, func(i Image) bool { return i.Name == name })
	if i < 0 {
		return Image{}, false
	}
	return s.Spec.Images[i], true
}

// Manifests returns the manifests that setup applies, in order.
func (s *Scenario) Manifests() []string {
	var out []string
	for _, op := range s.Spec.Setup.Operations {
		if op.Params.Manifest != "" {
			out = append(out, op.Params.Manifest)
		}
	}
	return out
}

// Uses reports whether the scenario needs a resource provider.
func (s *Scenario) Uses(provider string) bool {
	return slices.Contains(s.Spec.Prerequisites.Providers, provider)
}

// ReadFile reads a file that belongs to the scenario package.
func (s *Scenario) ReadFile(name string) ([]byte, error) {
	if !fs.ValidPath(name) {
		return nil, fmt.Errorf("invalid scenario path %q", name)
	}
	return fs.ReadFile(s.fsys, path.Join(s.Dir, name))
}

// Challenge returns the learner-facing ticket.
func (s *Scenario) Challenge() (string, error) { return s.document(s.Spec.Documents.Challenge) }

// Solution returns the reference solution.
func (s *Scenario) Solution() (string, error) { return s.document(s.Spec.Documents.Solution) }

func (s *Scenario) document(name string) (string, error) {
	raw, err := s.ReadFile(name)
	return string(raw), err
}

var hintHeading = regexp.MustCompile(`(?m)^## Hint .*$`)

// Hints returns the graduated hints in order.
func (s *Scenario) Hints() ([]string, error) {
	doc, err := s.document(s.Spec.Documents.Hints)
	if err != nil {
		return nil, err
	}
	starts := hintHeading.FindAllStringIndex(doc, -1)
	hints := make([]string, len(starts))
	for i, at := range starts {
		end := len(doc)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		hints[i] = strings.TrimSpace(doc[at[1]:end])
	}
	return hints, nil
}

// hashTree identifies the exact package content and refuses anything that is not
// a plain file or directory, so a symlink cannot reach outside the package.
func hashTree(fsys fs.FS, dir string) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", strings.TrimPrefix(p, dir), len(raw))
		h.Write(raw)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}
