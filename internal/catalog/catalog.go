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
	} `yaml:"prerequisites"`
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
	} `yaml:"documents"`
}

// Workload identifies the learner-facing application.
type Workload struct {
	Namespace      string `yaml:"namespace"`
	Deployment     string `yaml:"deployment"`
	ServiceAccount string `yaml:"serviceAccount"`
	Replicas       int32  `yaml:"replicas"`
}

// Image is a trusted, digest-pinned image imported into the session registry.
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
	Registry       string `yaml:"registry"`
	Image          string `yaml:"image"`
	Manifest       string `yaml:"manifest"`
	Condition      string `yaml:"condition"`
	TimeoutSeconds int    `yaml:"timeoutSeconds"`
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

	files := map[string]string{
		"documents.challenge": s.Spec.Documents.Challenge, "documents.hints": s.Spec.Documents.Hints,
		"documents.solution": s.Spec.Documents.Solution, "infrastructure.terraform": s.Spec.Infrastructure.Terraform,
		"infrastructure.bicep": s.Spec.Infrastructure.Bicep,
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
		if op.Params.Image != "" && !images[op.Params.Image] {
			add("setup operation %d references unknown image %q", n, op.Params.Image)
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
	if hints, err := s.Hints(); err == nil && len(hints) == 0 {
		add("hints.md has no `## Hint` sections")
	}
	return errors.Join(errs...)
}

// Image returns a declared image by name.
func (s *Scenario) Image(name string) (Image, bool) {
	i := slices.IndexFunc(s.Spec.Images, func(i Image) bool { return i.Name == name })
	if i < 0 {
		return Image{}, false
	}
	return s.Spec.Images[i], true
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
