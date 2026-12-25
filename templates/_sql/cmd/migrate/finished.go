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

// unfinishedError reports a migration whose section for a direction is not
// written yet.
type unfinishedError struct {
	file      string
	direction direction
	// placeholder is true when the section still has the placeholder of a new
	// migration, and false when it is missing or empty.
	placeholder bool
}

func (e *unfinishedError) Error() string {
	purpose, action, retry, outcome := "makes the change", "do", "migrate", "No migration was applied"
	if e.direction == directionDown {
		purpose, action, retry, outcome = "undoes the change", "undo", "run the rollback", "Nothing was rolled back"
	}
	problem := "has no SQL: write the SQL that " + purpose + ", or SELECT 1; when there is nothing to " + action
	if e.placeholder {
		problem = "is not implemented: replace its placeholder with the SQL that " + purpose
	}
	return fmt.Sprintf("%s: the %s section %s, then %s again. %s", path.Join(migrationsDir, e.file), e.direction, problem, retry, outcome)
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
		hasPlaceholder := strings.Contains(sql, strings.TrimSuffix(placeholder, ";"))
		if hasPlaceholder || strings.Trim(sql, "; \t\r\n") == "" {
			return nil, &unfinishedError{name, f.direction, hasPlaceholder}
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
