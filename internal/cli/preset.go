package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/pflag"
	"go.yaml.in/yaml/v3"
)

// Only project answers belong in presets. Controls such as --force must be explicit.
func applyPreset(path string, answers *pflag.FlagSet) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	decoder := yaml.NewDecoder(file)
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("expected a YAML mapping in preset")
	}
	if decoder.Decode(new(yaml.Node)) != io.EOF {
		return fmt.Errorf("expected only one document in preset")
	}
	seen := map[string]bool{}
	fields := doc.Content[0].Content
	for i := 0; i < len(fields); i += 2 {
		key, value := fields[i], fields[i+1]
		flag := answers.Lookup(key.Value)
		if flag == nil || key.ShortTag() != "!!str" {
			return fmt.Errorf("unknown preset setting on line %d", key.Line)
		}
		if seen[key.Value] {
			return fmt.Errorf("duplicate preset setting %s", key.Value)
		}
		seen[key.Value] = true
		tag := "!!str"
		if flag.Value.Type() == "bool" {
			tag = "!!bool"
		}
		if value.Kind != yaml.ScalarNode || value.ShortTag() != tag {
			return fmt.Errorf("invalid type for %s", flag.Name)
		}
		if !flag.Changed {
			if err := answers.Set(flag.Name, value.Value); err != nil {
				return fmt.Errorf("invalid value for %s", flag.Name)
			}
		}
	}
	return nil
}
