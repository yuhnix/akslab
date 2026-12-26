// Package manifest renders a scenario's workload from verified session values.
package manifest

import (
	"bytes"

	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/session"
)

// Render fills in the placeholders of a scenario manifest:
//
//	${location}                 Azure region of the session
//	${tenantId}                 Entra tenant of the session
//	${image.<name>}             digest-pinned image, from the session registry when
//	                            the operation names one
//	${resource.<key>.<field>}   name, uri, clientId or privateIp of an output
func Render(sc *catalog.Scenario, out session.Outputs, location, file, registry string) ([]byte, error) {
	raw, err := sc.ReadFile(file)
	if err != nil {
		return nil, err
	}
	values := map[string]string{"location": location, "tenantId": out.TenantID}
	for _, img := range sc.Spec.Images {
		values["image."+img.Name] = img.Source
		if registry != "" {
			reg, err := out.Resource(registry)
			if err != nil {
				return nil, err
			}
			values["image."+img.Name] = img.PrivateRef(reg.LoginServer)
		}
	}
	for key, r := range out.Resources {
		for field, v := range map[string]string{"name": r.Name, "uri": r.URI, "clientId": r.ClientID, "privateIp": r.PrivateIP} {
			if v != "" {
				values["resource."+key+"."+field] = v
			}
		}
	}
	// Comments may mention placeholders; only the YAML content is rendered.
	return kubernetes.Render(stripComments(raw), values)
}

// stripComments removes full-line YAML comments.
func stripComments(raw []byte) []byte {
	var out [][]byte
	for line := range bytes.Lines(raw) {
		if !bytes.HasPrefix(bytes.TrimSpace(line), []byte("#")) {
			out = append(out, line)
		}
	}
	return bytes.Join(out, nil)
}

// All renders every manifest that setup applies, as one document stream: the
// environment as the scenario shipped it.
func All(sc *catalog.Scenario, out session.Outputs, location string) ([]byte, error) {
	var all [][]byte
	for _, file := range sc.Manifests() {
		raw, err := Render(sc, out, location, file, "")
		if err != nil {
			return nil, err
		}
		all = append(all, raw)
	}
	return bytes.Join(all, []byte("\n---\n")), nil
}
