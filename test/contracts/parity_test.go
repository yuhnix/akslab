// Package contracts compares the Terraform and Bicep definitions without
// deploying them. Passing here does not prove live parity.
package contracts

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/providers/bicep"
	"github.com/yuhnix/akslab/internal/providers/terraform"
)

var tfVariable = regexp.MustCompile(`(?m)^variable "([a-z0-9_]+)"`)

func terraformVariables(t *testing.T, dir string) []string {
	t.Helper()
	raw, err := fs.ReadFile(akslab.Assets, dir+"/variables.tf")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range tfVariable.FindAllStringSubmatch(string(raw), -1) {
		out = append(out, m[1])
	}
	slices.Sort(out)
	return out
}

type template struct {
	Parameters map[string]any `json:"parameters"`
	Outputs    map[string]any `json:"outputs"`
	raw        string
}

func compile(t *testing.T, file string) template {
	t.Helper()
	name, args := "bicep", []string{"build", "--stdout", file}
	if _, err := exec.LookPath(name); err != nil {
		home, _ := os.UserHomeDir()
		name = filepath.Join(home, ".azure", "bin", "bicep")
		if _, err := os.Stat(name); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatal("bicep is required in CI")
			}
			t.Skip("bicep is not installed")
		}
	}
	cmd := exec.Command(name, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s", err, stderr.String())
	}
	for line := range strings.Lines(stderr.String()) {
		if strings.Contains(line, ": Warning ") || strings.Contains(line, ": Error ") {
			t.Errorf("bicep diagnostics: %s", line)
		}
	}
	var out template
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	out.raw = string(raw)
	return out
}

func TestInputAndOutputContracts(t *testing.T) {
	for _, m := range []struct{ name, tf, bicep string }{
		{"aks-001", "scenarios/aks-001-acr-auth/terraform", "../../scenarios/aks-001-acr-auth/bicep/main.bicep"},
		{"bootstrap", "infra/terraform/bootstrap", "../../infra/bicep/bootstrap/main.bicep"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			tpl := compile(t, m.bicep)
			var params []string
			for p := range tpl.Parameters {
				params = append(params, terraform.SnakeCase(p))
			}
			for _, p := range bicep.ScopeInputs { // Bicep gets these from its scope
				params = append(params, terraform.SnakeCase(p))
			}
			slices.Sort(params)
			if vars := terraformVariables(t, m.tf); !slices.Equal(vars, params) {
				t.Errorf("inputs differ\nterraform %v\nbicep     %v", vars, params)
			}
			if tpl.Outputs["akslab"] == nil {
				t.Error("bicep has no akslab output")
			}
		})
	}
}

// Settings that must be the same on both sides, each as the literal text used in
// the Terraform module and in the compiled ARM template.
func TestSecurityAndCostSettings(t *testing.T) {
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, m := range []struct {
		tf, bicep string
		pairs     [][2]string
	}{
		{"infra/terraform/modules/aks-base/main.tf", "../../infra/bicep/modules/aks-base/main.bicep", [][2]string{
			{`sku_tier="Free"`, `"tier":"Free"`},
			{`local_account_disabled=true`, `"disableLocalAccounts":true`},
			{`azure_rbac_enabled=true`, `"enableAzureRBAC":true`},
			{`run_command_enabled=false`, `"disableRunCommand":true`},
			{`azure_policy_enabled=false`, `"azurepolicy":{"enabled":false}`},
			{`os_disk_type="Managed"`, `"osDiskType":"Managed"`},
			{`os_sku="Ubuntu"`, `"osSKU":"Ubuntu"`},
			{`network_plugin_mode="overlay"`, `"networkPluginMode":"overlay"`},
			{`outbound_type="loadBalancer"`, `"outboundType":"loadBalancer"`},
			{`managed_outbound_ip_count=1`, `"managedOutboundIPs":{"count":1}`},
			{`oidc_issuer_enabled=true`, `"oidcIssuerProfile":{"enabled":true}`},
			{`node_os_upgrade_channel="None"`, `"nodeOSUpgradeChannel":"None"`},
			{`mode="Manual"`, `"nodeProvisioningProfile":{"mode":"Manual"}`},
			{`max_surge="10%"`, `"maxSurge":"10%"`},
			{`b1ff04bb-8a4e-4dc4-8eb5-8693973ce19b`, `b1ff04bb-8a4e-4dc4-8eb5-8693973ce19b`},
		}},
		{"infra/terraform/modules/acr/main.tf", "../../infra/bicep/modules/acr/main.bicep", [][2]string{
			{`sku="Basic"`, `"name":"Basic"`},
			{`admin_enabled=false`, `"adminUserEnabled":false`},
			{`anonymous_pull_enabled=false`, `"anonymousPullEnabled":false`},
			{`role_assignment_mode="LegacyRegistryPermissions"`, `"roleAssignmentMode":"LegacyRegistryPermissions"`},
		}},
		{"infra/terraform/modules/expiry-service/main.tf", "../../infra/bicep/modules/expiry-service/main.bicep", [][2]string{
			{`shared_access_key_enabled=false`, `"allowSharedKeyAccess":false`},
			{`allow_nested_items_to_be_public=false`, `"allowBlobPublicAccess":false`},
			{`min_tls_version="TLS1_2"`, `"minimumTlsVersion":"TLS1_2"`},
			{`local_authentication_enabled=false`, `"disableLocalAuth":true`},
			{`frequency="Hour"`, `"frequency":"Hour"`},
			{`runtime_version="7.4"`, `"version":"7.4"`},
			{`name="akslabsessions"`, `akslabsessions`},
			{`["Microsoft.Resources/subscriptions/resourceGroups/read"]`, `["Microsoft.Resources/subscriptions/resourceGroups/read"]`},
			{`0a9a7e1f-b9d0-4cc4-a60d-0319b160aaa3`, `0a9a7e1f-b9d0-4cc4-a60d-0319b160aaa3`},
		}},
	} {
		t.Run(m.tf, func(t *testing.T) {
			t.Parallel()
			raw, err := fs.ReadFile(akslab.Assets, m.tf)
			if err != nil {
				t.Fatal(err)
			}
			tf, arm := compact(string(raw)), compact(compile(t, m.bicep).raw)
			for _, p := range m.pairs {
				if !strings.Contains(tf, p[0]) {
					t.Errorf("terraform lacks %s", p[0])
				}
				if !strings.Contains(arm, p[1]) {
					t.Errorf("bicep lacks %s", p[1])
				}
			}
		})
	}
}

// The scenario must never grant the permission whose absence is the exercise.
func TestScenarioDoesNotGrantPull(t *testing.T) {
	for _, dir := range []string{"infra", "scenarios/aks-001-acr-auth/terraform", "scenarios/aks-001-acr-auth/bicep"} {
		_ = fs.WalkDir(akslab.Assets, dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, _ := fs.ReadFile(akslab.Assets, p)
			if strings.Contains(string(raw), "AcrPull") || strings.Contains(string(raw), "7f951dda-4ed3-4680-a7ca-43fe172d538d") {
				t.Errorf("%s grants registry pull", p)
			}
			return nil
		})
	}
}
