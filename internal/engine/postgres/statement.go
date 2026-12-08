// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"strings"
)

// Execer runs a statement that returns no rows.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) error
}

// Statement is one SQL statement and the policy for handling its failure. It
// implements plan.Step.
type Statement struct {
	// SQL is the statement text. Identifiers are quoted inline because
	// PostgreSQL does not accept a parameter where an identifier is required;
	// everything else is parameterized.
	SQL string

	// Args are the positional parameters for SQL.
	Args []any

	// Why explains the statement, for plan output.
	Why string

	// BestEffort downgrades a failure to a warning.
	BestEffort bool

	// Ignore lists error substrings that are expected for this statement and
	// mean the work was already done.
	Ignore []string

	// note follows the SQL in Describe as a comment. Observe status records
	// only Describe, never Why, so a warning the operator must see before
	// apply goes here (#86).
	note string

	exec Execer

	// verify, when set, runs after the statement succeeds and reports a
	// statement PostgreSQL accepted without doing what it was for.
	verify func(context.Context) error
}

// Describe returns the SQL text, and the note as a trailing comment.
func (s *Statement) Describe() string {
	sql := strings.TrimSpace(s.SQL)
	if !strings.HasSuffix(sql, ";") {
		sql += ";"
	}
	if s.note != "" {
		sql += " -- " + s.note
	}
	return sql
}

// Rationale returns the explanation for the statement.
func (s *Statement) Rationale() string { return s.Why }

// IsBestEffort reports whether a failure is a warning rather than fatal.
func (s *Statement) IsBestEffort() bool { return s.BestEffort }

// Tolerates reports whether err matches one of the expected Ignore substrings.
func (s *Statement) Tolerates(err error) bool {
	if err == nil {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, sub := range s.Ignore {
		if strings.Contains(msg, strings.ToLower(sub)) {
			return true
		}
	}
	return false
}

// Apply runs the statement.
func (s *Statement) Apply(ctx context.Context) error {
	if s.exec == nil {
		// A plan built for inspection only.
		return nil
	}
	if err := s.exec.Exec(ctx, s.SQL, s.Args...); err != nil {
		return err
	}
	if s.verify != nil {
		return s.verify(ctx)
	}
	return nil
}
