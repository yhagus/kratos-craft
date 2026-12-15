package options

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/mod/module"
)

type Project struct {
	Settings
	InstallerVersion string
	Directory        string
	Name             string
	Module           string
}

func NewProject(dir, modulePath string) (Project, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Project{}, err
	}
	name := filepath.Base(abs)
	if modulePath == "" {
		modulePath = name
	}
	// Local modules can omit the domain required for a published module.
	host, _, _ := strings.Cut(modulePath, "/")
	if strings.Contains(host, ".") {
		if err := module.CheckPath(modulePath); err != nil {
			return Project{}, err
		}
	} else {
		if err := module.CheckImportPath(modulePath); err != nil {
			return Project{}, err
		}
		if strings.Contains(modulePath, "+") {
			return Project{}, fmt.Errorf("invalid module path %q", modulePath)
		}
	}
	return Project{Directory: abs, Name: name, Module: modulePath}, nil
}
