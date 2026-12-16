package project

import (
	"errors"
	"fmt"
	"go/build"
	"go/format"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func Publish(dir string, files map[string][]byte, force bool, confirm func([]string) error) error {
	info, err := os.Lstat(dir)
	fresh := errors.Is(err, fs.ErrNotExist)
	if !fresh {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("expected a directory at %s", dir)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		if len(entries) > 0 && !force {
			return fmt.Errorf("destination %s is not empty, use --force to merge", dir)
		}
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".kratos-craft-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	names := slices.Sorted(maps.Keys(files))
	if err := stageFiles(stage, names, files); err != nil {
		return err
	}
	if fresh {
		return os.Rename(stage, dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var plan []change
	var collisions []string
	for _, name := range names {
		info, err := inspect(root, name)
		if err != nil {
			return err
		}
		if info != nil {
			if localEnv(name) {
				continue
			}
			collisions = append(collisions, name)
		}
		plan = append(plan, change{name, info})
	}
	if len(collisions) > 0 {
		if confirm == nil {
			return fmt.Errorf("cannot overwrite without explicit confirmation: %s", strings.Join(collisions, ", "))
		}
		if err := confirm(collisions); err != nil {
			return err
		}
	}
	return merge(root, stage, plan)
}

type change struct {
	name     string
	original fs.FileInfo
}

func merge(root *os.Root, stage string, plan []change) (failure error) {
	backup := filepath.Base(stage)
	if err := root.Mkdir(backup, 0700); err != nil {
		return err
	}
	var undo []func() error
	defer func() {
		if failure != nil {
			var rollback error
			for _, revert := range slices.Backward(undo) {
				rollback = errors.Join(rollback, revert())
			}
			if rollback != nil {
				failure = errors.Join(failure, fmt.Errorf("rollback incomplete, check %s: %w", backup, rollback))
				return
			}
		}
		failure = errors.Join(failure, root.RemoveAll(backup))
	}()
	for i, item := range plan {
		name := item.name
		info, err := inspect(root, name)
		if err != nil {
			return err
		}
		if item.original != nil {
			if info == nil || !os.SameFile(info, item.original) {
				return fmt.Errorf("destination changed: %s", name)
			}
			saved := filepath.Join(backup, fmt.Sprint(i))
			if err := root.Rename(name, saved); err != nil {
				return err
			}
			undo = append(undo, func() error { return root.Rename(saved, name) })
		}
		var parent string
		parts := strings.Split(name, "/")
		for _, part := range parts[:len(parts)-1] {
			dir := filepath.Join(parent, part)
			parent = dir
			if err := root.Mkdir(dir, 0755); err == nil {
				undo = append(undo, func() error { return root.Remove(dir) })
			} else if !errors.Is(err, fs.ErrExist) {
				return err
			}
		}
		body, err := os.ReadFile(filepath.Join(stage, name))
		if err != nil {
			return err
		}
		out, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, fileMode(name))
		if err != nil {
			return err
		}
		undo = append(undo, func() error { return root.Remove(name) })
		_, err = out.Write(body)
		if err := errors.Join(err, out.Close()); err != nil {
			return err
		}
	}
	return nil
}

func fileMode(name string) fs.FileMode {
	if localEnv(name) {
		return 0600
	}
	return 0644
}

// Inspect every component. A link within the project could redirect writes into .git.
func inspect(root *os.Root, name string) (fs.FileInfo, error) {
	var path string
	for _, part := range strings.Split(name, "/") {
		path = filepath.Join(path, part)
		info, err := root.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if path == filepath.FromSlash(name) && info.Mode().IsRegular() {
			return info, nil
		}
		if !info.IsDir() || path == filepath.FromSlash(name) {
			return nil, fmt.Errorf("unsafe destination %s", path)
		}
	}
	return nil, nil
}

func localEnv(name string) bool {
	base := filepath.Base(name)
	return base == ".env" || strings.HasPrefix(base, ".env.") && base != ".env.example"
}

// Check packages on disk without resolving imports or downloading dependencies.
func stageFiles(stage string, names []string, files map[string][]byte) error {
	packages := map[string]bool{}
	for _, name := range names {
		if !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.EqualFold(strings.Split(name, "/")[0], ".git") {
			return fmt.Errorf("invalid project path %q", name)
		}
		path := filepath.Join(stage, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		body := files[name]
		if strings.HasSuffix(name, ".go") {
			formatted, err := format.Source(body)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			body = formatted
			packages[filepath.Dir(path)] = true
		}
		if err := os.WriteFile(path, body, fileMode(name)); err != nil {
			return err
		}
	}

	for dir := range packages {
		_, err := build.ImportDir(dir, 0)
		var excluded *build.NoGoError
		if err != nil && !errors.As(err, &excluded) {
			return err
		}
	}
	return nil
}
