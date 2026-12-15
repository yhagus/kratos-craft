package layer

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"reflect"

	"go.yaml.in/yaml/v3"

	"github.com/yhagus/kratos-craft/templates"
)

type Relocation struct{ Dir, Package string }

type Manifest struct {
	Relocate    map[string]Relocation
	Require     map[string]string
	Environment map[string]string
	// Container replaces Environment entries when the application runs as a
	// Compose service and reaches its dependencies by service name.
	Container map[string]string
	Services  map[string]map[string]any
	Targets   map[string]string
	Sections  map[string]string
}

func (m *Manifest) include(root string) error {
	body, err := templates.Files.ReadFile(root + "/manifest.yaml")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var next Manifest
	decoder := yaml.NewDecoder(bytes.NewReader(body))
	decoder.KnownFields(true)
	if err := decoder.Decode(&next); err != nil {
		return err
	}
	return errors.Join(
		merge("relocate", &m.Relocate, next.Relocate),
		merge("require", &m.Require, next.Require),
		merge("environment", &m.Environment, next.Environment),
		merge("container", &m.Container, next.Container),
		merge("services", &m.Services, next.Services),
		merge("targets", &m.Targets, next.Targets),
		merge("sections", &m.Sections, next.Sections),
	)
}

func merge[T any](group string, dst *map[string]T, src map[string]T) error {
	if *dst == nil {
		*dst = make(map[string]T)
	}
	for k, v := range src {
		if prev, ok := (*dst)[k]; ok && !reflect.DeepEqual(v, prev) {
			return fmt.Errorf("conflicting %s contribution %q", group, k)
		}
		(*dst)[k] = v
	}
	return nil
}
