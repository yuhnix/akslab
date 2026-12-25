// Package schema validates documents against the embedded JSON schemas.
package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"

	akslab "github.com/yuhnix/akslab"
)

// Embedded schema files.
const (
	Scenario         = "scenario-v1.schema.json"
	Outputs          = "outputs-v1.schema.json"
	BootstrapOutputs = "bootstrap-outputs-v1.schema.json"
	PricingProfile   = "pricing-profile-v1.schema.json"
	Report           = "report-v1.schema.json"
)

// ValidateJSON checks a JSON document against an embedded schema.
func ValidateJSON(name string, doc []byte) error {
	raw, err := fs.ReadFile(akslab.Assets, "schemas/"+name)
	if err != nil {
		return err
	}
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("schema %s: %w", name, err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource(name, parsed); err != nil {
		return err
	}
	compiled, err := c.Compile(name)
	if err != nil {
		return fmt.Errorf("schema %s: %w", name, err)
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return compiled.Validate(value)
}

// DecodeYAML validates a YAML document against a schema and decodes it strictly:
// duplicate and unknown keys are errors.
func DecodeYAML(name string, doc []byte, out any) error {
	var generic any
	if err := yaml.Unmarshal(doc, &generic); err != nil {
		return err
	}
	asJSON, err := json.Marshal(generic)
	if err != nil {
		return err
	}
	if err := ValidateJSON(name, asJSON); err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(doc))
	dec.KnownFields(true)
	return dec.Decode(out)
}
