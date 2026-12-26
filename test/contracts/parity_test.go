// Package contracts compares the Terraform and Bicep definitions without
// deploying them. Passing here does not prove live parity.
package contracts

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/catalog"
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

// scenarioDirs lists the scenario packages that AKSLab deploys, for example
// "aks-001-acr-auth".
func scenarioDirs(t *testing.T) []string {
	t.Helper()
	entries, err := fs.ReadDir(akslab.Assets, "scenarios")
	if err != nil || len(entries) < 10 {
		t.Fatalf("%d scenarios, %v", len(entries), err)
	}
	var out []string
	for _, e := range entries {
		raw, err := fs.ReadFile(akslab.Assets, "scenarios/"+e.Name()+"/scenario.yaml")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "\n  startsEmpty: true\n") {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestInputContracts(t *testing.T) {
	modules := map[string][2]string{"bootstrap": {"infra/terraform/bootstrap", "../../infra/bicep/bootstrap/main.bicep"}}
	for _, d := range scenarioDirs(t) {
		modules[d] = [2]string{"scenarios/" + d + "/terraform", "../../scenarios/" + d + "/bicep/main.bicep"}
	}
	for name, m := range modules {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tpl := compile(t, m[1])
			var params []string
			for p := range tpl.Parameters {
				params = append(params, terraform.SnakeCase(p))
			}
			for _, p := range bicep.ScopeInputs { // Bicep gets these from its scope
				params = append(params, terraform.SnakeCase(p))
			}
			slices.Sort(params)
			if vars := terraformVariables(t, m[0]); !slices.Equal(vars, params) {
				t.Errorf("inputs differ\nterraform %v\nbicep     %v", vars, params)
			}
			if tpl.Outputs["akslab"] == nil {
				t.Fatal("bicep has no akslab output")
			}
			if name != "bootstrap" {
				sameResources(t, m[0], tpl)
			}
		})
	}
}

var tfOutputResource = regexp.MustCompile(`(?m)^      ([a-zA-Z]+) = \{\n((?:        .*\n)+)`)

// sameResources compares the resources in both output contracts, by key and field,
// with each other and with what the scenario refers to.
func sameResources(t *testing.T, dir string, tpl template) {
	raw, err := fs.ReadFile(akslab.Assets, dir+"/outputs.tf")
	if err != nil {
		t.Fatal(err)
	}
	tf := map[string][]string{}
	for _, m := range tfOutputResource.FindAllStringSubmatch(string(raw), -1) {
		for line := range strings.Lines(m[2]) {
			tf[m[1]] = append(tf[m[1]], strings.Fields(line)[0])
		}
		slices.Sort(tf[m[1]])
	}
	value := tpl.Outputs["akslab"].(map[string]any)["value"].(map[string]any)
	arm := map[string][]string{}
	for key, r := range value["resources"].(map[string]any) {
		arm[key] = slices.Sorted(maps.Keys(r.(map[string]any)))
	}
	if !reflect.DeepEqual(tf, arm) {
		t.Errorf("output resources differ\nterraform %v\nbicep     %v", tf, arm)
	}

	cat, err := catalog.Load(akslab.Assets)
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range cat.List() {
		if sc.Dir+"/terraform" != dir {
			continue
		}
		var used []string
		for _, op := range sc.Spec.Setup.Operations {
			used = append(used, op.Params.ResourceKeys()...)
		}
		for _, c := range sc.Spec.Validation.Checks {
			used = append(used, c.Params.ResourceKeys()...)
		}
		for _, key := range used {
			if tf[key] == nil {
				t.Errorf("the scenario uses resource %q, which is not an output", key)
			}
		}
	}
}

// The input contract is shared, so every scenario has the same variables file.
func TestVariablesAreIdentical(t *testing.T) {
	var first []byte
	for _, d := range scenarioDirs(t) {
		raw, err := fs.ReadFile(akslab.Assets, "scenarios/"+d+"/terraform/variables.tf")
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = raw
		} else if !bytes.Equal(first, raw) {
			t.Errorf("%s has different variables", d)
		}
	}
}

var tfResource = regexp.MustCompile(`(?ms)^resource "([a-z0-9_]+)" "([a-z0-9_]+)" \{\n(.*?)^\}`)

// The plan inspection refuses a resource when it cannot tell where it goes.
func TestEveryTerraformResourceCanBeLocated(t *testing.T) {
	located := regexp.MustCompile(`(?m)^  (resource_group_name|` + strings.Join(terraform.LocatingIDs, "|") + `)\s+=`)
	n := 0
	for _, dir := range []string{"infra/terraform/modules", "scenarios"} {
		err := fs.WalkDir(akslab.Assets, dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(p, ".tf") {
				return err
			}
			raw, err := fs.ReadFile(akslab.Assets, p)
			for _, m := range tfResource.FindAllStringSubmatch(string(raw), -1) {
				n++
				if !located.MatchString(m[3]) {
					t.Errorf("%s: %s.%s has no attribute that shows its scope", p, m[1], m[2])
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if n < 40 {
		t.Errorf("only %d resources found", n)
	}
}

// Private DNS records and links must agree on the names the exercises use.
func TestSharedScenarioLiterals(t *testing.T) {
	for dir, literals := range map[string][]string{
		"aks-004-workload-identity":      {"system:serviceaccount:orders:orders-api", "kv-${"},
		"aks-005-address-space":          {"10.20.0.0/16", "10.20.0.0/26"},
		"aks-006-who-can-deploy":         {"system:serviceaccount:akslab-app:release-agent"},
		"aks-008-private-unreachable":    {"10.20.0.0/24", "10.30.0.0/24", "aks-to-management", "management-to-aks"},
		"aks-009-no-way-out":             {"10.20.0.0/24", "10.20.1.0/26", "10.20.1.64/26", "0.0.0.0/0", "userDefinedRouting"},
		"aks-010-hub-spoke":              {"10.20.0.0/24", "10.30.0.0/26", "10.30.0.64/26", "10.40.0.0/24", "10.40.0.0/16", "data.akslab.internal", "aks-to-hub", "hub-to-aks", "8080"},
		"aks-023-after-the-move":         {"10.20.0.0/24", "10.20.8.0/24", "10.20.100.0/24", "cluster-to-orders", "deny-other-traffic", "8080", "200", "4000"},
		"aks-024-lost-name":              {"10.20.0.0/24", "data.akslab.internal", "customers", "10.20.8.10"},
		"aks-026-waiting-for-an-address": {"10.20.0.0/24", "10.20.4.0/24", "snet-office"},
	} {
		for _, file := range []string{"terraform/main.tf", "bicep/main.bicep"} {
			raw, err := fs.ReadFile(akslab.Assets, "scenarios/"+dir+"/"+file)
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range literals {
				if !strings.Contains(string(raw), l) {
					t.Errorf("%s/%s lacks %s", dir, file, l)
				}
			}
		}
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
			{`run_command_enabled=false`, `'disableRunCommand',true()`},
			{`azure_policy_enabled=false`, `"azurepolicy":{"enabled":false}`},
			{`os_disk_type="Managed"`, `"osDiskType":"Managed"`},
			{`os_sku="Ubuntu"`, `"osSKU":"Ubuntu"`},
			{`variable"network_plugin_mode"{type=stringdefault="overlay"}`, `"networkPluginMode":{"type":"string","defaultValue":"overlay"`},
			{`variable"outbound_type"{type=stringdefault="loadBalancer"}`, `"outboundType":{"type":"string","defaultValue":"loadBalancer"`},
			{`network_data_plane=var.network_policy?"cilium":"azure"`, `"networkDataplane":"[if(parameters('networkPolicy'),'cilium','azure')]"`},
			{`network_policy=var.network_policy?"cilium":null`, `"networkPolicy":"[if(parameters('networkPolicy'),'cilium',null())]"`},
			{`variable"network_policy"{type=booldefault=false}`, `"networkPolicy":{"type":"bool","defaultValue":false`},
			{`managed_outbound_ip_count=1`, `createObject('managedOutboundIPs',createObject('count',1))`},
			{`oidc_issuer_enabled=true`, `"oidcIssuerProfile":{"enabled":true}`},
			{`node_os_upgrade_channel="None"`, `"nodeOSUpgradeChannel":"None"`},
			{`mode="Manual"`, `"nodeProvisioningProfile":{"mode":"Manual"}`},
			{`max_surge="10%"`, `"maxSurge":"10%"`},
			{`b1ff04bb-8a4e-4dc4-8eb5-8693973ce19b`, `b1ff04bb-8a4e-4dc4-8eb5-8693973ce19b`},
			{`private_cluster_public_fqdn_enabled=false`, `'enablePrivateClusterPublicFQDN',false()`},
		}},
		{"infra/terraform/modules/cluster-identity/main.tf", "../../infra/bicep/modules/cluster-identity/main.bicep", [][2]string{
			{`4d97b98b-1d4f-4787-a291-c67834d212e7`, `4d97b98b-1d4f-4787-a291-c67834d212e7`},
		}},
		{"infra/terraform/modules/linux-vm/main.tf", "../../infra/bicep/modules/linux-vm/main.bicep", [][2]string{
			{`disable_password_authentication=true`, `"disablePasswordAuthentication":true`},
			{`storage_account_type="StandardSSD_LRS"`, `"storageAccountType":"StandardSSD_LRS"`},
			{`disk_size_gb=32`, `"diskSizeGB":32`},
			{`offer="ubuntu-24_04-lts"`, `"offer":"ubuntu-24_04-lts"`},
			{`secure_boot_enabled=true`, `"secureBootEnabled":true`},
			{`endswith(var.vm_size,"_v6")`, `endsWith(parameters('vmSize'),'_v6')`},
		}},
		{"infra/terraform/modules/firewall/main.tf", "../../infra/bicep/modules/firewall/main.bicep", [][2]string{
			{`sku_tier="Basic"`, `"sku":{"name":"AZFW_VNet","tier":"Basic"}`},
			{`sku="Basic"`, `"sku":{"tier":"Basic"}`},
			{`destination_fqdn_tags=["AzureKubernetesService"]`, `"fqdnTags":["AzureKubernetesService"]`},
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
			// Defaults of optional settings are part of the baseline.
			variables, err := fs.ReadFile(akslab.Assets, strings.TrimSuffix(m.tf, "main.tf")+"variables.tf")
			if err != nil {
				t.Fatal(err)
			}
			tf, arm := compact(string(raw)+string(variables)), compact(compile(t, m.bicep).raw)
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

// A scenario must never contain the change that is the exercise.
func TestScenariosDoNotContainTheirSolution(t *testing.T) {
	for dir, forbidden := range map[string][]string{
		"aks-004-workload-identity":   {"4633458b-17de-408a-b874-0445c86b69e6", "Key Vault Secrets User", "serviceaccount:akslab-app"},
		"aks-006-who-can-deploy":      {"a7ffa36f-339b-4b5c-8bdf-e2c188b2c0eb", "RBAC Writer", "/namespaces/"},
		"aks-008-private-unreachable": {"virtual_network_link", "virtualNetworkLinks"},
		"aks-009-no-way-out":          {"prices.azure.com"},
		"aks-010-hub-spoke":           {"hub-to-data", "data-to-hub", "NetworkRule", "network_rule_collection"},
		"aks-012-sunday-night":        {"maintenance", "upgrade"},
		"aks-024-lost-name":           {"10.20.9.4"},
		"aks-031-password-as-file":    {"4633458b-17de-408a-b874-0445c86b69e6", "federated", "secrets_provider", "azureKeyvaultSecretsProvider"},
		"aks-032-one-datacenter-down": {"zones", "node_pool", "agentPools"},
		"aks-013-partners-only":       {"public_ip", "publicIPAddresses"},
	} {
		for _, file := range []string{"terraform/main.tf", "bicep/main.bicep"} {
			raw, err := fs.ReadFile(akslab.Assets, "scenarios/"+dir+"/"+file)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range forbidden {
				if strings.Contains(string(raw), f) {
					t.Errorf("%s/%s contains %q", dir, file, f)
				}
			}
		}
	}
}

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
