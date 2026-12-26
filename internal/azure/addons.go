package azure

import (
	"context"
	"slices"
	"strings"
)

// API versions of the services around a cluster.
const (
	apiKubernetesConfiguration = "2023-05-01"
	apiDataCollection          = "2022-06-01"
	apiRuleGroups              = "2023-03-01"
	apiGrafana                 = "2023-09-01"
	apiCognitive               = "2024-10-01"
)

// OfType lists the resources of one type in a resource group.
func OfType(ctx context.Context, r Reader, groupID, kind string) ([]GenericResource, error) {
	all, err := GroupResources(ctx, r, groupID)
	return slices.DeleteFunc(all, func(g GenericResource) bool { return !strings.EqualFold(g.Type, kind) }), err
}

// Extension is a cluster extension, such as Flux.
type Extension struct {
	Name       string `json:"name"`
	Properties struct {
		Type              string `json:"extensionType"`
		ProvisioningState string `json:"provisioningState"`
	} `json:"properties"`
}

// Extensions lists the extensions of a cluster.
func Extensions(ctx context.Context, r Reader, clusterID string) ([]Extension, error) {
	return readList[Extension](ctx, r, clusterID+"/providers/Microsoft.KubernetesConfiguration/extensions", apiKubernetesConfiguration)
}

// FluxConfiguration connects a cluster to a Git repository.
type FluxConfiguration struct {
	Name       string `json:"name"`
	Properties struct {
		SourceKind      string `json:"sourceKind"`
		Suspend         bool   `json:"suspend"`
		ComplianceState string `json:"complianceState"`
		GitRepository   struct {
			URL string `json:"url"`
		} `json:"gitRepository"`
		Kustomizations map[string]struct {
			Path  string `json:"path"`
			Prune bool   `json:"prune"`
		} `json:"kustomizations"`
	} `json:"properties"`
}

// FluxConfigurations lists the Git repositories a cluster follows.
func FluxConfigurations(ctx context.Context, r Reader, clusterID string) ([]FluxConfiguration, error) {
	return readList[FluxConfiguration](ctx, r, clusterID+"/providers/Microsoft.KubernetesConfiguration/fluxConfigurations", apiKubernetesConfiguration)
}

// Grafana is a managed Grafana.
type Grafana struct {
	Properties struct {
		ProvisioningState string `json:"provisioningState"`
		Endpoint          string `json:"endpoint"`
		APIKey            string `json:"apiKey"`
		Integrations      struct {
			Workspaces []struct {
				ID string `json:"azureMonitorWorkspaceResourceId"`
			} `json:"azureMonitorWorkspaceIntegrations"`
		} `json:"grafanaIntegrations"`
	} `json:"properties"`
}

// GetGrafana reads a managed Grafana.
func GetGrafana(ctx context.Context, r Reader, id string) (*Grafana, error) {
	var out Grafana
	return &out, r.Read(ctx, id, apiGrafana, &out)
}

// MetricDestinations lists the Azure Monitor workspaces that receive the metrics of a
// cluster.
func MetricDestinations(ctx context.Context, r Reader, clusterID string) ([]string, error) {
	type association struct {
		Properties struct {
			RuleID string `json:"dataCollectionRuleId"`
		} `json:"properties"`
	}
	all, err := readList[association](ctx, r, clusterID+"/providers/Microsoft.Insights/dataCollectionRuleAssociations", apiDataCollection)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, a := range all {
		if a.Properties.RuleID == "" { // connects an endpoint, not a rule
			continue
		}
		var rule struct {
			Properties struct {
				Destinations struct {
					Accounts []struct {
						ID string `json:"accountResourceId"`
					} `json:"monitoringAccounts"`
				} `json:"destinations"`
			} `json:"properties"`
		}
		if err := r.Read(ctx, a.Properties.RuleID, apiDataCollection, &rule); err != nil {
			return nil, err
		}
		for _, d := range rule.Properties.Destinations.Accounts {
			out = append(out, d.ID)
		}
	}
	return out, nil
}

// RuleGroup is a set of Prometheus rules that Azure evaluates.
type RuleGroup struct {
	Name       string `json:"name"`
	Properties struct {
		Enabled *bool    `json:"enabled"`
		Scopes  []string `json:"scopes"`
		Rules   []struct {
			Alert      string `json:"alert"`
			Expression string `json:"expression"`
			Enabled    *bool  `json:"enabled"`
		} `json:"rules"`
	} `json:"properties"`
}

// GetRuleGroup reads a group of Prometheus rules.
func GetRuleGroup(ctx context.Context, r Reader, id string) (*RuleGroup, error) {
	var out RuleGroup
	return &out, r.Read(ctx, id, apiRuleGroups, &out)
}

// ModelAccount is an Azure OpenAI or Foundry resource.
type ModelAccount struct {
	Kind       string `json:"kind"`
	Properties struct {
		ProvisioningState string `json:"provisioningState"`
		Endpoint          string `json:"endpoint"`
		DisableLocalAuth  bool   `json:"disableLocalAuth"`
	} `json:"properties"`
}

// GetModelAccount reads an Azure OpenAI or Foundry resource.
func GetModelAccount(ctx context.Context, r Reader, id string) (*ModelAccount, error) {
	var out ModelAccount
	return &out, r.Read(ctx, id, apiCognitive, &out)
}

// ModelDeployment is a model that answers requests.
type ModelDeployment struct {
	Name       string `json:"name"`
	Properties struct {
		ProvisioningState string `json:"provisioningState"`
		Model             struct {
			Name string `json:"name"`
		} `json:"model"`
	} `json:"properties"`
}

// ModelDeployments lists the models of an account.
func ModelDeployments(ctx context.Context, r Reader, accountID string) ([]ModelDeployment, error) {
	return readList[ModelDeployment](ctx, r, accountID+"/deployments", apiCognitive)
}
