// Package kubernetes contains the bounded cluster operations AKSLab performs with
// client-go: connecting, applying trusted manifests, observing the workload and
// running the pull probe.
package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"
)

// Endpoint is the verified API server of the session cluster.
type Endpoint struct {
	Server string
	CA     []byte
}

// ParseEndpoint extracts the API server from an AKS kubeconfig and verifies that
// it is the cluster ARM reported. Kubeconfigs with embedded credentials are
// refused.
func ParseEndpoint(kubeconfig []byte, fqdn string) (Endpoint, error) {
	cfg, err := clientcmd.Load(kubeconfig)
	if err != nil {
		return Endpoint{}, fmt.Errorf("kubeconfig: %w", err)
	}
	for _, a := range cfg.AuthInfos {
		if a.Token != "" || a.Password != "" || len(a.ClientKeyData) > 0 {
			return Endpoint{}, errors.New("cluster returned static credentials; expected Entra authentication only")
		}
	}
	kctx := cfg.Contexts[cfg.CurrentContext]
	if kctx == nil || cfg.Clusters[kctx.Cluster] == nil {
		return Endpoint{}, errors.New("kubeconfig has no current cluster")
	}
	c := cfg.Clusters[kctx.Cluster]
	u, err := url.Parse(c.Server)
	if err != nil || u.Scheme != "https" || fqdn == "" || !strings.EqualFold(u.Hostname(), fqdn) {
		return Endpoint{}, fmt.Errorf("API server %q does not match the session cluster %q", c.Server, fqdn)
	}
	if len(c.CertificateAuthorityData) == 0 {
		return Endpoint{}, errors.New("kubeconfig has no certificate authority")
	}
	return Endpoint{Server: c.Server, CA: c.CertificateAuthorityData}, nil
}

// TokenFunc returns a current API server token.
type TokenFunc func(ctx context.Context) (string, error)

type tokenTransport struct {
	token TokenFunc
	next  http.RoundTripper
}

func (t tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	tok, err := t.token(r.Context())
	if err != nil {
		return nil, err
	}
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+tok)
	return t.next.RoundTrip(r)
}

// Connect returns a client that authenticates with the operator's Entra token.
func Connect(ep Endpoint, token TokenFunc) (kubernetes.Interface, error) {
	cfg := &rest.Config{
		Host:            ep.Server,
		TLSClientConfig: rest.TLSClientConfig{CAData: ep.CA},
		Timeout:         30 * time.Second,
		UserAgent:       "akslab",
		WrapTransport:   func(rt http.RoundTripper) http.RoundTripper { return tokenTransport{token, rt} },
	}
	typed, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	custom, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	return Client{typed, custom}, nil
}

// LearnerKubeconfig builds a credential-free kubeconfig that signs in through
// kubelogin and the learner's Azure CLI session.
func LearnerKubeconfig(ep Endpoint, sessionID, namespace, tenantID, serverAppID string) ([]byte, error) {
	name := "akslab-" + sessionID
	cfg := api.NewConfig()
	cfg.Clusters[name] = &api.Cluster{Server: ep.Server, CertificateAuthorityData: ep.CA}
	cfg.AuthInfos[name] = &api.AuthInfo{Exec: &api.ExecConfig{
		APIVersion: "client.authentication.k8s.io/v1beta1", Command: "kubelogin", InteractiveMode: api.IfAvailableExecInteractiveMode,
		Args:        []string{"get-token", "--login", "azurecli", "--server-id", serverAppID, "--tenant-id", tenantID},
		InstallHint: "kubelogin is required to sign in to this cluster: run `az aks install-cli`",
	}}
	cfg.Contexts[name] = &api.Context{Cluster: name, AuthInfo: name, Namespace: namespace}
	cfg.CurrentContext = name
	return clientcmd.Write(*cfg)
}
