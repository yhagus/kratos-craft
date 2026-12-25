package main

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// direction is the goose annotation that opens a section of a migration.
type direction string

const (
	directionUp   direction = "Up"
	directionDown direction = "Down"
)

// unfinishedError reports a migration without SQL for a direction.
type unfinishedError struct {
	file      string
	direction direction
}

func (e *unfinishedError) Error() string {
	file := path.Join(migrationsDir, e.file)
	if e.direction == directionDown {
		return fmt.Sprintf("%s: the Down section is not implemented: replace its placeholder with the SQL that undoes the change, then run the rollback again. Nothing was rolled back", file)
	}
	return fmt.Sprintf("%s: the Up section is not implemented: replace its placeholder with the SQL that makes the change, then migrate again. No migration was applied", file)
}

// finishedFS serves migrations to goose, except those whose section for
// direction is unfinished. Goose opens every migration it is about to run
// before running the first, so one unfinished file stops them all.
type finishedFS struct {
	fs.FS
	direction direction
}

func (f finishedFS) Open(name string) (fs.File, error) {
	if path.Ext(name) == ".sql" {
		body, err := fs.ReadFile(f.FS, name)
		if err != nil {
			return nil, err
		}
		sql := section(string(body), f.direction)
		if strings.Trim(sql, "; \t\r\n") == "" || strings.Contains(sql, strings.TrimSuffix(placeholder, ";")) {
			return nil, &unfinishedError{name, f.direction}
		}
	}
	return f.FS.Open(name)
}

var (
	sectionStart = regexp.MustCompile(`(?i)^--\s*\+goose\s+(up|down)\s*$`)
	// MySQL runs /*! comments */, so they count as SQL.
	blockComment = regexp.MustCompile(`(?s)/\*[^!].*?\*/`)
)

// section returns the SQL of migration in the section d opens, without its
// comments and goose annotations.
func section(migration string, d direction) string {
	var sql strings.Builder
	inside := false
	for line := range strings.Lines(migration) {
		if start := sectionStart.FindStringSubmatch(line); start != nil {
			inside = strings.EqualFold(start[1], string(d))
		}
		if inside && !strings.HasPrefix(strings.TrimSpace(line), "--") {
			sql.WriteString(line)
		}
	}
	return blockComment.ReplaceAllString(sql.String(), "")
}
