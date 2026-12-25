// Package migration numbers and names new migration files. It knows nothing
// about their content, which depends on the database.
package migration

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// lockName is the file that marks a creation in progress in a migrations
// directory.
const lockName = ".create.lock"

const maxNameLength = 100

var validName = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// Create adds the migration called name to dir, numbered after the newest
// one there. It calls write with the ID that names the migration's files,
// such as 00008_add_phone_to_users.
//
// Create fails without calling write when name is not snake_case or already
// used, when two migrations in dir share a number, and while another Create
// runs on dir. When write fails it must leave dir as it found it.
func Create(dir, name string, write func(id string) error) (err error) {
	if len(name) > maxNameLength || !validName.MatchString(name) {
		return fmt.Errorf("invalid migration name %q: use up to %d lower-case letters, digits and single underscores, such as add_phone_to_users", name, maxNameLength)
	}
	lock := filepath.Join(dir, lockName)
	if err := WriteFile(lock, nil); errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("another migration is being created: try again, or delete %s if no other command is running", lock)
	} else if err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}
	defer func() { err = errors.Join(err, os.Remove(lock)) }()
	id, err := nextID(dir, name)
	if err != nil {
		return err
	}
	return write(id)
}

// nextID returns the ID of a new migration called name in dir.
func nextID(dir, name string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var newest int64
	files := map[int64]string{}
	for _, entry := range entries {
		file := entry.Name()
		number, used, ok := parse(file)
		if !ok {
			continue
		}
		if other, taken := files[number]; taken {
			return "", fmt.Errorf("%s and %s share number %d: renumber one that has not been applied anywhere", other, file, number)
		}
		if used == name {
			return "", fmt.Errorf("%s already uses the name %s: choose another", file, name)
		}
		files[number] = file
		newest = max(newest, number)
	}
	return fmt.Sprintf("%05d_%s", newest+1, name), nil
}

// parse splits a migration's file name, such as 00001_roles.sql, into its
// number and name. ok is false for the other files in the directory.
func parse(file string) (number int64, name string, ok bool) {
	ext := filepath.Ext(file)
	if ext != ".sql" && ext != ".go" || strings.HasSuffix(file, "_test.go") {
		return 0, "", false
	}
	digits, name, found := strings.Cut(strings.TrimSuffix(file, ext), "_")
	number, err := strconv.ParseInt(digits, 10, 64)
	return number, name, found && err == nil && number > 0
}

// WriteFile creates the file at path with body. It fails with fs.ErrExist
// rather than replace a file, and leaves nothing behind when it fails.
func WriteFile(path string, body []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(body)
	if err := errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
