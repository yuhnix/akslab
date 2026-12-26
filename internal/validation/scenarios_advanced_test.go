package validation

import (
	"maps"
	"regexp"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/yuhnix/akslab/internal/labtest"
)

var heredoc = regexp.MustCompile(`(?s)<<'?EOF'?\n(.*?)\nEOF`)

// follows applies the manifests of a tutorial step as the text has them, after
// replacing pairs of strings.
func follows(title string, replace ...string) change {
	return func(t *testing.T, s *site) {
		steps, err := s.Scenario.Steps()
		ok(t, err)
		for _, st := range steps {
			if st.Title != title {
				continue
			}
			found := heredoc.FindAllStringSubmatch(st.Commands, -1)
			if len(found) == 0 {
				t.Fatalf("step %q has no manifest", title)
			}
			for _, m := range found {
				text := strings.NewReplacer(replace...).Replace(m[1])
				if len(replace) > 0 && text == m[1] {
					t.Fatalf("step %q does not contain %q", title, replace[0])
				}
				s.Write(text)
			}
			return
		}
		t.Fatalf("no step %q", title)
	}
}

func written(text string) change { return func(_ *testing.T, s *site) { s.Write(text) } }

func ready(deployment string, n int32) change {
	return func(_ *testing.T, s *site) { s.Ready(deployment, n) }
}

func collected(collection, name string, p object) change {
	return func(_ *testing.T, s *site) {
		s.Clear(labtest.ClusterID + "/providers/" + collection)
		s.Append(labtest.ClusterID+"/providers/"+collection, name, p)
	}
}

func flux(state string) change {
	return collected("Microsoft.KubernetesConfiguration/extensions", "flux", object{"extensionType": "microsoft.flux", "provisioningState": state})
}

func follow(url, state string, suspend bool) change {
	return collected("Microsoft.KubernetesConfiguration/fluxConfigurations", "webshop", object{"complianceState": state, "suspend": suspend, "gitRepository": object{"url": url}})
}

// fromGit creates what Flux creates from a folder of the example.
func fromGit(version string, n int32) change {
	return func(t *testing.T, s *site) {
		raw, err := s.Scenario.ReadFile("gitops/" + version + "/webshop.yaml")
		ok(t, err)
		s.Write(strings.Replace(string(raw), "  labels:\n", "  labels:\n    "+fluxLabel+": app\n", 1))
		s.Ready("webshop", n)
	}
}

func proxied(everywhere bool) change {
	return func(t *testing.T, s *site) {
		pods, err := s.Kube.CoreV1().Pods(ns).List(t.Context(), metav1.ListOptions{})
		ok(t, err)
		for _, p := range pods.Items {
			p.Spec.InitContainers = nil
			if everywhere {
				p.Spec.InitContainers = []corev1.Container{{Name: "istio-proxy"}}
			}
			_, err := s.Kube.CoreV1().Pods(ns).Update(t.Context(), &p, metav1.UpdateOptions{})
			ok(t, err)
		}
	}
}

func finished(job, message string, succeeded int32) change {
	return func(t *testing.T, s *site) {
		j, err := s.Kube.BatchV1().Jobs(ns).Get(t.Context(), job, metav1.GetOptions{})
		ok(t, err)
		j.Status.Succeeded = succeeded
		_, err = s.Kube.BatchV1().Jobs(ns).Update(t.Context(), j, metav1.UpdateOptions{})
		ok(t, err)
		p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: job + "-x", Namespace: ns, Labels: map[string]string{"batch.kubernetes.io/job-name": job}}}
		p.Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: message, ExitCode: 1 - succeeded}}}}
		_ = s.Kube.CoreV1().Pods(ns).Delete(t.Context(), p.Name, metav1.DeleteOptions{})
		_, err = s.Kube.CoreV1().Pods(ns).Create(t.Context(), p, metav1.CreateOptions{})
		ok(t, err)
	}
}

func inGroup(kind, name string, p, more object) change {
	return func(_ *testing.T, s *site) { s.Resource(kind, name, maps.Clone(p), more) }
}

func inResource(kind, name string, edit func(object)) change {
	return func(_ *testing.T, s *site) { edit(s.Properties(labtest.Group + "/providers/" + kind + "/" + name)) }
}

func advanced() map[string]exercise {
	properties := func(edit func(object)) change {
		return func(_ *testing.T, s *site) { edit(s.Cluster()) }
	}
	const (
		repo    = "https://github.com/yuhnix/akslab"
		allow   = "Let only the web shop in"
		split   = "Send one in ten to version two"
		read    = "Let the shop only read"
		outside = "Open one address outside"
		doors   = "Close every door"
		orders  = "Measure the orders"
		action  = "Allow one action"
	)
	mesh := properties(func(p object) {
		p["serviceMeshProfile"] = object{"mode": "Istio", "istio": object{"revisions": list{"asm-1-30"}}}
	})
	acns := func(level string) change {
		return properties(func(p object) {
			p["networkProfile"] = object{"advancedNetworking": object{"enabled": true, "security": object{"enabled": true, "advancedNetworkPolicies": level}}}
		})
	}
	workspace := labtest.Group + "/providers/" + typeWorkspace + "/amw"
	rule := labtest.Group + "/providers/Microsoft.Insights/dataCollectionRules/r"
	sendsTo := func(id string) change {
		return func(_ *testing.T, s *site) {
			s.Put(rule, object{"destinations": object{"monitoringAccounts": list{object{"accountResourceId": id}}}})
		}
	}
	alert := func(expression string, more object) object {
		r := object{"alert": "OrdersFail", "expression": expression}
		for k, v := range more {
			r[k] = v
		}
		return object{"enabled": true, "scopes": list{workspace}, "rules": list{r}}
	}
	const failing = "sum(rate(shop_order_errors_total[5m])) / sum(rate(shop_orders_total[5m])) > 0.05"
	setAlert := func(p object) change {
		return func(_ *testing.T, s *site) { s.Put(labtest.Group+"/providers/"+typeRules+"/orders", p) }
	}
	model := labtest.Group + "/providers/" + typeModels + "/oai"
	agentID := labtest.Group + "/providers/" + typeIdentity + "/id-agent"
	trust := func(name, account string) change {
		return func(_ *testing.T, s *site) {
			s.Append(agentID+"/federatedIdentityCredentials", name, labtest.Credential(ns, account))
		}
	}
	return map[string]exercise{
		"aks-033": {
			repairs: map[string]change{
				"reference": then(flux("Succeeded"), follow(repo, "Compliant", false), fromGit("v2", 3)),
				"own fork":  then(flux("Succeeded"), follow("https://github.com/somebody/fork", "Compliant", false), fromGit("v2", 4)),
			},
			shortcuts: map[string]shortcut{
				"still installing": {flux("Creating"), []string{"flux"}},
				"suspended":        {follow(repo, "Compliant", true), []string{"repository"}},
				"not in step":      {follow(repo, "Non-Compliant", false), []string{"repository"}},
				"unsafe address":   {follow("http://github.com/x/y", "Compliant", false), []string{"repository"}},
				"by hand": {func(t *testing.T, s *site) {
					raw, err := s.Scenario.ReadFile("gitops/v2/webshop.yaml")
					ok(t, err)
					s.Write(string(raw))
					s.Ready("webshop", 3)
				}, []string{"in-step"}},
				"version one":    {fromGit("v1", 2), []string{"version-two"}},
				"nothing pruned": {written("{apiVersion: apps/v1, kind: Deployment, metadata: {name: christmas-banner, namespace: akslab-app}}"), []string{"version-two"}},
			},
		},
		"aks-034": {
			repairs: map[string]change{
				"reference": then(mesh, proxied(true), follows("Encrypt everything"), follows(split), follows(allow)),
				"service accounts": then(mesh, proxied(true), follows("Encrypt everything"), follows(split, "host: prices\n", "host: prices.akslab-app.svc.cluster.local\n", "hosts: [prices]", "hosts: [prices.akslab-app.svc.cluster.local]"),
					follows(allow, "principals: [cluster.local/ns/akslab-app/sa/webshop]", "serviceAccounts: [webshop]")),
			},
			shortcuts: map[string]shortcut{
				"no restart":           {proxied(false), []string{"sidecars"}},
				"still permissive":     {follows("Encrypt everything", "STRICT", "PERMISSIVE"), []string{"encrypted"}},
				"half and half":        {follows(split, "weight: 90", "weight: 50", "weight: 10", "weight: 50"), []string{"canary"}},
				"the wrong way round":  {follows(split, "weight: 90", "weight: 10", "weight: 10", "weight: 90"), []string{"canary"}},
				"empty subset":         {follows(split, "version: v2", "version: v3"), []string{"canary"}},
				"unknown subset":       {follows(split, "subset: v2", "subset: v9"), []string{"canary"}},
				"visitor too":          {follows(allow, "sa/webshop]", "sa/webshop, cluster.local/ns/akslab-app/sa/visitor]"), []string{"callers"}},
				"everybody":            {follows(allow, "    - from:\n        - source:\n            principals: [cluster.local/ns/akslab-app/sa/webshop]", "    - {}"), []string{"callers"}},
				"only the old version": {follows(allow, "app.kubernetes.io/name: prices", "version: v1"), []string{"callers"}},
				"any namespace":        {follows(allow, "cluster.local/ns/akslab-app/sa/webshop", "'*'"), []string{"callers"}},
			},
		},
		"aks-035": {
			repairs: map[string]change{
				"reference": then(acns("L7"), follows(doors), follows(read), follows(outside), running("system-0")),
				"all in Cilium": then(acns("L7"), written("{apiVersion: cilium.io/v2, kind: CiliumNetworkPolicy, metadata: {name: d, namespace: akslab-app}, spec: {endpointSelector: {}, ingress: [{}], egress: [{}]}}"),
					follows(read, "path: /stock", "path: ^/stock$"), follows(outside), running("system-0")),
			},
			untouched: nil,
			shortcuts: map[string]shortcut{
				"only names":            {acns("FQDN"), []string{"extras"}},
				"way out open":          {follows(doors, "[Ingress, Egress]", "[Ingress]"), []string{"closed"}},
				"any request":           {follows(read, "          rules:\n            http:\n              - method: GET\n                path: /stock\n", ""), []string{"read-only"}},
				"deleting too":          {follows(read, "              - method: GET\n", "              - method: DELETE\n                path: /stock\n              - method: GET\n"), []string{"read-only"}},
				"everybody reads":       {follows(read, "    - fromEndpoints:\n        - matchLabels:\n            app.kubernetes.io/name: webshop\n", "    - fromEndpoints:\n        - {}\n"), []string{"read-only"}},
				"plain rule next to it": {written(`{apiVersion: networking.k8s.io/v1, kind: NetworkPolicy, metadata: {name: x, namespace: akslab-app}, spec: {podSelector: {matchLabels: {app.kubernetes.io/name: stock}}, ingress: [{}]}}`), []string{"read-only"}},
				"every website":         {follows(outside, "matchName: mcr.microsoft.com", `matchPattern: "*"`), []string{"one-name"}},
				"the whole world":       {follows(outside, "    - toFQDNs:\n        - matchName: mcr.microsoft.com\n", "    - toEntities: [world]\n"), []string{"one-name"}},
				"no DNS rule":           {follows(outside, "          rules:\n            dns:\n              - matchPattern: \"*\"\n", ""), []string{"one-name"}},
				"every port":            {follows(outside, "\n      toPorts:\n        - ports:\n            - port: \"443\"\n              protocol: TCP", ""), []string{"one-name"}},
				"shop still stuck":      {func(_ *testing.T, s *site) { s.Stuck("Unhealthy", "x") }, []string{"application-ready"}},
			},
		},
		"aks-036": {
			repairs: map[string]change{"reference": then(
				inGroup(typeWorkspace, "amw", object{}, nil),
				inGroup(typeGrafana, "amg", object{"provisioningState": "Succeeded", "apiKey": "Disabled", "endpoint": "https://amg", "grafanaIntegrations": object{"azureMonitorWorkspaceIntegrations": list{object{"azureMonitorWorkspaceResourceId": workspace}}}}, nil),
				properties(func(p object) { p["azureMonitorProfile"] = object{"metrics": object{"enabled": true}} }),
				collected("Microsoft.Insights/dataCollectionRuleAssociations", "a", object{"dataCollectionRuleId": rule}), sendsTo(workspace),
				follows(orders), inGroup(typeRules, "orders", alert(failing, nil), nil))},
			shortcuts: map[string]shortcut{
				"stored keys":     {inResource(typeGrafana, "amg", func(p object) { p["apiKey"] = "Enabled" }), []string{"grafana"}},
				"still creating":  {inResource(typeGrafana, "amg", func(p object) { p["provisioningState"] = "Creating" }), []string{"grafana"}},
				"default place":   {sendsTo("/subscriptions/x/resourceGroups/DefaultRG/providers/microsoft.monitor/accounts/d"), []string{"connected"}},
				"not linked":      {inResource(typeGrafana, "amg", func(p object) { delete(p, "grafanaIntegrations") }), []string{"connected"}},
				"metrics off":     {properties(func(p object) { delete(p, "azureMonitorProfile") }), []string{"connected"}},
				"wrong labels":    {follows(orders, "name: orders\n  podM", "name: order\n  podM"), []string{"orders"}},
				"wrong port":      {follows(orders, "port: metrics", "port: http"), []string{"orders"}},
				"switched off":    {setAlert(alert(failing, object{"enabled": false})), []string{"alarm"}},
				"without a limit": {setAlert(alert("rate(shop_order_errors_total[5m])", nil)), []string{"alarm"}},
				"about CPU":       {setAlert(alert("node_cpu > 1", nil)), []string{"alarm"}},
			},
		},
		"aks-037": {
			repairs: map[string]change{"reference": then(follows("Run the server"), ready("mcp", 1), follows("Let it look"), follows("Keep strangers out"),
				follows("Ask a question"), finished("assistant", `[{"pod": "webshop-7d77b99bd5-499zv", "ready": true}]`, 1), follows(action))},
			shortcuts: map[string]shortcut{
				"other image":      {follows("Run the server", "azurelinux/base/python", "x/python"), []string{"server"}},
				"reads passwords":  {follows("Let it look", "[pods, pods/log, events]", "[pods, pods/log, events, secrets]"), []string{"look"}},
				"may do anything":  {follows("Let it look", "[get, list]", `["*"]`), []string{"look"}},
				"no logs":          {follows("Let it look", "pods/log, ", ""), []string{"look"}},
				"open to all":      {follows("Keep strangers out", "              role: assistant", "              {}"), []string{"callers"}},
				"other namespaces": {follows("Keep strangers out", "        - podSelector:", "        - namespaceSelector: {}\n          podSelector:"), []string{"callers"}},
				"refused":          {finished("assistant", "pods is forbidden", 0), []string{"question"}},
				"only a hello":     {finished("assistant", "", 1), []string{"question"}},
				"every Deployment": {follows(action, "    resourceNames: [webshop]\n", ""), []string{"look"}},
				"itself":           {follows(action, "[webshop]", "[webshop, mcp]"), []string{"one-action"}},
				"may delete":       {follows(action, "[patch]", "[patch, delete]"), []string{"one-action"}},
			},
		},
		"aks-038": {
			repairs: map[string]change{"reference": then(
				running("system-0", "system-0"), // replaces all Pods, so before the Job
				inGroup(typeModels, "oai", object{"provisioningState": "Succeeded", "disableLocalAuth": true, "endpoint": "https://oai"}, object{"kind": "OpenAI"}),
				func(_ *testing.T, s *site) {
					s.Append(model+"/deployments", "gpt", object{"provisioningState": "Succeeded", "model": object{"name": "gpt"}})
				},
				inGroup(typeIdentity, "id-agent", object{"principalId": labtest.Principal}, nil), trust("agent", "agent"),
				grant("Cognitive Services OpenAI User", model, "Microsoft.CognitiveServices/accounts/OpenAI/responses/*"),
				follows("Send the agent to work"), finished("investigate", `{"tools": ["list_pods", "list_events"], "answer": "a ConfigMap is missing"}`, 1))},
			shortcuts: map[string]shortcut{
				"keys still work": {func(_ *testing.T, s *site) { s.Properties(model)["disableLocalAuth"] = false }, []string{"model"}},
				"no model":        {func(_ *testing.T, s *site) { s.Clear(model + "/deployments") }, []string{"model"}},
				"other account": {then(func(_ *testing.T, s *site) { s.Clear(agentID + "/federatedIdentityCredentials") }, trust("default", "default")),
					[]string{"identity"}},
				"two accounts":      {trust("webshop", "default"), []string{"identity"}},
				"no role":           {func(_ *testing.T, s *site) { s.Grants = nil }, []string{"identity"}},
				"role on the group": {grant("Cognitive Services OpenAI User", labtest.Group, "Microsoft.CognitiveServices/accounts/OpenAI/*"), []string{"identity"}},
				"may manage":        {func(_ *testing.T, s *site) { s.Grants = append(s.Grants, labtest.Role("Contributor", model, "*")) }, []string{"identity"}},
				"guessed":           {finished("investigate", `{"tools": [], "answer": "no idea"}`, 1), []string{"investigated"}},
				"not repaired":      {deployment(func(d *appsv1.Deployment) { d.Status.ReadyReplicas = 1 }), []string{"application-ready"}},
			},
		},
	}
}
