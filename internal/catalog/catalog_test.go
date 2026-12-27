package catalog

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	akslab "github.com/yuhnix/akslab"
)

func TestBundledCatalog(t *testing.T) {
	c, err := Load(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Get("AKS-001")
	if err != nil {
		t.Fatal(err)
	}
	hints, _ := s.Hints()
	if len(hints) != 3 {
		t.Fatalf("got %d hints", len(hints))
	}
	img, _ := s.Image("inventory")
	if ref := img.PrivateRef("x.azurecr.io"); !strings.HasPrefix(ref, "x.azurecr.io/inventory/api@sha256:") {
		t.Fatal(ref)
	}
	if _, err := c.Get("aks-999"); err == nil {
		t.Fatal("unknown scenario found")
	}
}

// Learner-facing text must not give away the root cause.
func TestNoSpoilers(t *testing.T) {
	spoilers := map[string][]string{
		"aks-001": {"acrpull", "role assignment create", "attach-acr"},
		"aks-002": {"waitforfirstconsumer", "managed-csi", "delete pvc"},
		"aks-003": {"tolerations:", "--labels workload=apps"},
		"aks-004": {"secrets user", "federated-credential update", "serviceaccount:akslab-app"},
		"aks-005": {"subnet create", "nodepool add", "10.20.4.0"},
		"aks-006": {"rbac writer", "role assignment create"},
		"aks-007": {"minavailable: 1", "patch pdb"},
		"aks-008": {"link vnet create"},
		"aks-009": {"add-filter-collection", "target-fqdns"},
		"aks-010": {"peering create", "route create", "link vnet create"},
		"aks-011": {"readwritemany", "reclaimpolicy: retain", "file.csi.azure.com"},
		"aks-012": {"minavailable", "aksmanaged", "poddisruptionbudget"},
		"aks-015": {"menu-service", "patch service", "selector"},
		"aks-016": {"oomkilled", "out of memory", "limits=memory"},
		"aks-017": {"resourcequota", "exceeded quota", "requests=cpu"},
		"aks-018": {"allowvolumeexpansion", "patch pvc"},
		"aks-019": {"8080", "app: tills"},
		"aks-020": {"requests=cpu", "missing request"},
		"aks-021": {"rolebinding", "role binding", "cluster-admin"},
		"aks-022": {"startupprobe", "startup probe"},
		"aks-023": {"cluster-to-orders", "10.20.0.0/24", "nsg rule update"},
		"aks-024": {"coredns", "data-team.server", "10.20.9.4"},
		"aks-025": {"validatingwebhook", "akslab-image-guard", "failurepolicy"},
		"aks-026": {"network contributor", "role assignment create"},
		"aks-027": {"cronjob", "concurrencypolicy", "timezone:"},
		"aks-028": {"requests.cpu", "pod-security.kubernetes.io"},
		"aks-029": {"stabilization", "horizontalpodautoscaler"},
		"aks-030": {"volumesnapshotclass", "csi-azuredisk"},
		"aks-031": {"secrets user", "secrets-store.csi", "azure-keyvault-secrets-provider"},
		"aks-032": {"donotschedule", "topologyspreadconstraints", "--zones"},
		"aks-013": {"azure-pip-name", "sourceranges", "network contributor"},
		"aks-041": {"model_version", "rollout", "winter", "december"},
		"aks-042": {"sentences-2024", "sentences-2026", "embedding", "rollout"},
		"aks-043": {"cronjob", "concurrencypolicy", "--only-if-better", "timezone:"},
		"aks-044": {"networkpolicy", "podselector", "network policy"},
	}
	c, err := Load(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range c.List() {
		if s.Metadata.Mode == "tutorial" {
			continue // explains everything
		}
		if len(spoilers[s.Metadata.ID]) == 0 {
			t.Errorf("%s has no list of spoilers", s.Metadata.ID)
		}
		challenge, _ := s.Challenge()
		hints, _ := s.ReadFile(s.Spec.Documents.Hints)
		public := strings.ToLower(challenge + s.Metadata.Summary + s.Spec.Infrastructure.Summary + string(hints))
		for _, spoiler := range spoilers[s.Metadata.ID] {
			if strings.Contains(public, spoiler) {
				t.Errorf("%s: %q appears before the solution", s.Metadata.ID, spoiler)
			}
		}
	}
}

func bundle(t *testing.T, mutate func(yaml string) string) fstest.MapFS {
	t.Helper()
	return bundleOf(t, "scenarios/aks-001-acr-auth", mutate)
}

func bundleOf(t *testing.T, dir string, mutate func(yaml string) string) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	_ = fs.WalkDir(akslab.Assets, dir, func(p string, d fs.DirEntry, _ error) error {
		if !d.IsDir() {
			raw, _ := fs.ReadFile(akslab.Assets, p)
			out[p] = &fstest.MapFile{Data: raw}
		}
		return nil
	})
	f := out[dir+"/scenario.yaml"]
	changed := mutate(string(f.Data))
	if changed == string(f.Data) {
		t.Fatal("mutation had no effect")
	}
	f.Data = []byte(changed)
	return out
}

func TestInvalidScenariosAreRejected(t *testing.T) {
	for name, r := range map[string][2]string{
		"unknown key":         {"  estimatedMinutes: 25", "  estimatedMinutes: 25\n  script: rm -rf /"},
		"path traversal":      {"solution: solution.md", "solution: ../../janitor/runbook/Invoke-AksLabJanitor.ps1"},
		"absolute path":       {"manifest: manifests/app.yaml", "manifest: /etc/passwd"},
		"missing file":        {"hints: hints.md", "hints: nohints.md"},
		"unpinned image":      {"@sha256:9628a62d214f693b20697c010ba90288a7b2ba0961ece490526e7a51d5a83877", ":latest"},
		"untrusted registry":  {"source: mcr.microsoft.com/", "source: evil.example.com/"},
		"points":              {"points: 30", "points: 31"},
		"single backend":      {"[terraform, bicep]", "[terraform]"},
		"unknown check type":  {"type: kubernetes.deploymentReady", "type: shell.command"},
		"wrong params":        {"          registry: acr\n      - type: acr.importImage", "          registry: acr\n          image: inventory\n      - type: acr.importImage"},
		"unsupported version": {"akslab.io/v1alpha1", "akslab.io/v9"},
		"image without tag":   {"      tag: ", "      # tag: "},
		"private workload":    {"  estimatedMinutes: 25", "  estimatedMinutes: 25\n  privateCluster: true"},
		"foreign namespace":   {"namespace: akslab-app", "namespace: kube-system"},
	} {
		t.Run(name, func(t *testing.T) {
			fsys := bundle(t, func(y string) string { return strings.Replace(y, r[0], r[1], 1) })
			if _, err := Load(fsys); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestDuplicateIDsAreRejected(t *testing.T) {
	fsys := bundle(t, func(y string) string { return y + "\n" })
	for p, f := range fsys {
		fsys[strings.Replace(p, "aks-001-acr-auth", "copy", 1)] = f
	}
	if _, err := Load(fsys); err == nil || !strings.Contains(err.Error(), "duplicate scenario") {
		t.Fatalf("got %v", err)
	}
}

func TestSymlinksAreRejected(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, bundle(t, func(y string) string { return y + "\n" })); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hostname", filepath.Join(root, "scenarios/aks-001-acr-auth/extra.md")); err != nil {
		t.Skip(err)
	}
	if _, err := Load(os.DirFS(root)); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestTutorial(t *testing.T) {
	c, err := Load(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Get("aks-014")
	if err != nil {
		t.Fatal(err)
	}
	steps, err := s.Steps()
	if err != nil || len(steps) != 6 || !strings.HasPrefix(steps[0].Commands, "```bash") || strings.Contains(steps[0].Text, "```") {
		t.Fatalf("%v %+v", err, steps)
	}
	if img, _ := s.Image("app"); !strings.Contains(steps[4].Commands, "image: "+img.Source+"\n") {
		t.Error("the steps use another image than the check")
	}
	for name, r := range map[string][2]string{
		"title without a step": {"title: Get access", "title: Get in"},
		"with a backend":       {"backends: [manual]", "backends: [terraform, bicep]"},
		"not empty":            {"  startsEmpty: true\n", ""},
		"missing steps":        {"steps: steps.md", "steps: other.md"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(bundleOf(t, s.Dir, func(y string) string { return strings.Replace(y, r[0], r[1], 1) })); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
