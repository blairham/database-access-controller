// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/blairham/database-access-controller/internal/rdsca"
)

// rootCAs supplies the CAs a verify-ca or verify-full connection trusts. A
// variable so tests can substitute a CA they control.
var rootCAs = rdsca.Pool

// TokenSource mints the password used for an IAM-authenticated connection.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// ConnConfig describes an admin connection to PostgreSQL.
type ConnConfig struct {
	Host     string
	Port     int32
	Database string
	User     string
	SSLMode  string

	// Tokens supplies the IAM auth token used as the password. RDS requires
	// TLS for IAM users. Exactly one of Tokens and Password is set.
	Tokens TokenSource

	// Password is a static password, for a PostgreSQL without IAM auth.
	Password string
}

// Conn is a pgx-backed Execer and Inspector.
type Conn struct {
	conn *pgx.Conn
}

var (
	_ Execer    = (*Conn)(nil)
	_ Inspector = (*Conn)(nil)
)

// Connect opens an admin connection, authenticating with an IAM token or a
// static password.
func Connect(ctx context.Context, cfg ConnConfig) (*Conn, error) {
	port := cfg.Port
	if port == 0 {
		port = 5432
	}
	sslMode := cfg.SSLMode
	if sslMode == "" {
		// require would accept any certificate and hand the credential to
		// whoever answers.
		sslMode = "verify-full"
	}

	password := cfg.Password
	switch {
	case cfg.Tokens != nil && password != "":
		return nil, errors.New("both an IAM token source and a static password were supplied; set exactly one")
	case cfg.Tokens != nil:
		var err error
		password, err = cfg.Tokens.Token(ctx)
		if err != nil {
			return nil, fmt.Errorf("minting auth token: %w", err)
		}
	case password == "":
		return nil, errors.New("no credentials: set either an IAM token source or a password")
	}

	pgCfg, err := pgx.ParseConfig(fmt.Sprintf("host=%s port=%d database=%s user=%s sslmode=%s",
		cfg.Host, port, cfg.Database, cfg.User, sslMode))
	if err != nil {
		return nil, fmt.Errorf("parsing connection config: %w", err)
	}
	pgCfg.Password = password
	if sslMode == "verify-ca" || sslMode == "verify-full" {
		pool, caErr := rootCAs()
		if caErr != nil {
			return nil, fmt.Errorf("loading CA certificates: %w", caErr)
		}
		trust(pgCfg, pool)
	}

	conn, err := pgx.ConnectConfig(ctx, pgCfg)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s:%d/%s as %s: %w", cfg.Host, port, cfg.Database, cfg.User, err)
	}
	return &Conn{conn: conn}, nil
}

// Exec runs a statement.
func (c *Conn) Exec(ctx context.Context, sql string, args ...any) error {
	_, err := c.conn.Exec(ctx, sql, args...)
	return err
}

// Close releases the connection.
func (c *Conn) Close(ctx context.Context) error { return c.conn.Close(ctx) }

// RoleExists reports whether the role is present.
func (c *Conn) RoleExists(ctx context.Context, role string) (bool, error) {
	var exists bool
	if err := c.conn.QueryRow(ctx, QueryRoleExists, role).Scan(&exists); err != nil {
		return false, fmt.Errorf("querying pg_roles for %q: %w", role, err)
	}
	return exists, nil
}

// SchemaExists reports whether the schema is present.
func (c *Conn) SchemaExists(ctx context.Context, schema string) (bool, error) {
	var exists bool
	if err := c.conn.QueryRow(ctx, QuerySchemaExists, schema).Scan(&exists); err != nil {
		return false, fmt.Errorf("querying pg_namespace for %q: %w", schema, err)
	}
	return exists, nil
}

// ObjectOwners returns the roles that own relations in the schema, unioned with
// the schema owner.
func (c *Conn) ObjectOwners(ctx context.Context, schema string) ([]string, error) {
	rows, err := c.conn.Query(ctx, QueryObjectOwners, schema)
	if err != nil {
		return nil, fmt.Errorf("querying owners of %q: %w", schema, err)
	}
	defer rows.Close()

	var owners []string
	for rows.Next() {
		var owner string
		if err := rows.Scan(&owner); err != nil {
			return nil, fmt.Errorf("scanning owner of %q: %w", schema, err)
		}
		owners = append(owners, owner)
	}
	return owners, rows.Err()
}

// RelationsNotOwnedBy returns the relations in the schema not owned by owner.
func (c *Conn) RelationsNotOwnedBy(ctx context.Context, schema, owner string) ([]Relation, error) {
	rows, err := c.conn.Query(ctx, QueryRelationsNotOwnedBy, schema, owner)
	if err != nil {
		return nil, fmt.Errorf("querying relations in %q: %w", schema, err)
	}
	defer rows.Close()

	var rels []Relation
	for rows.Next() {
		var r Relation
		if err := rows.Scan(&r.Name, &r.Kind, &r.Owner); err != nil {
			return nil, fmt.Errorf("scanning relation in %q: %w", schema, err)
		}
		rels = append(rels, r)
	}
	return rels, rows.Err()
}

// RoleIsMemberOf reports whether member is directly a member of group.
func (c *Conn) RoleIsMemberOf(ctx context.Context, member, group string) (bool, error) {
	var ok bool
	if err := c.conn.QueryRow(ctx, QueryRoleIsMemberOf, member, group).Scan(&ok); err != nil {
		return false, fmt.Errorf("querying membership of %q in %q: %w", member, group, err)
	}
	return ok, nil
}

// DatabasePrivileges returns grantee's explicit privileges on the database.
func (c *Conn) DatabasePrivileges(ctx context.Context, database, grantee string) ([]string, error) {
	return c.strings(ctx, fmt.Sprintf("privileges of %q on database %q", grantee, database),
		QueryDatabasePrivileges, database, grantee)
}

// DatabasePrivilegeGrantors returns who granted privilege on the database to
// grantee.
func (c *Conn) DatabasePrivilegeGrantors(ctx context.Context, database, grantee, privilege string) ([]string, error) {
	return c.strings(ctx, fmt.Sprintf("grantors of %s on database %q to %q", privilege, database, grantee),
		QueryDatabasePrivilegeGrantors, database, grantee, privilege)
}

// DatabaseOwner returns the database's owner, or "" if it does not exist.
func (c *Conn) DatabaseOwner(ctx context.Context, database string) (string, error) {
	var owner string
	err := c.conn.QueryRow(ctx, QueryDatabaseOwner, database).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("querying the owner of database %q: %w", database, err)
	}
	return owner, nil
}

// SchemaPrivileges returns grantee's explicit privileges on the schema.
func (c *Conn) SchemaPrivileges(ctx context.Context, schema, grantee string) ([]string, error) {
	return c.strings(ctx, fmt.Sprintf("privileges of %q on schema %q", grantee, schema),
		QuerySchemaPrivileges, schema, grantee)
}

// RelationsLackPrivileges reports whether any relation of the given kinds lacks
// one of privs for grantee.
func (c *Conn) RelationsLackPrivileges(
	ctx context.Context,
	schema, grantee string,
	kinds, privs []string,
) (bool, error) {
	var lacks bool
	if err := c.conn.QueryRow(ctx, QueryRelationsLackPrivileges, schema, grantee, kinds, privs).Scan(&lacks); err != nil {
		return false, fmt.Errorf("querying relation privileges of %q in %q: %w", grantee, schema, err)
	}
	return lacks, nil
}

// DefaultPrivileges returns the default privileges owner registered for grantee.
func (c *Conn) DefaultPrivileges(ctx context.Context, owner, schema, objType, grantee string) ([]string, error) {
	return c.strings(ctx,
		fmt.Sprintf("default privileges for role %q in schema %q on %q to %q", owner, schema, objType, grantee),
		QueryDefaultPrivileges, owner, schema, objType, grantee)
}

// AdminAccessTo reports current_user's effective standing with role.
func (c *Conn) AdminAccessTo(ctx context.Context, role string) (AdminAccess, error) {
	var a AdminAccess
	err := c.conn.QueryRow(ctx, QueryAdminAccessTo, role).Scan(&a.Admin, &a.Set, &a.Inherit, &a.Grant)
	if err != nil {
		return AdminAccess{}, fmt.Errorf("querying the admin's membership in %q: %w", role, err)
	}
	return a, nil
}

// strings runs a one-column text query.
func (c *Conn) strings(ctx context.Context, what, query string, args ...any) ([]string, error) {
	rows, err := c.conn.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying %s: %w", what, err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("scanning %s: %w", what, err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// trust makes every TLS configuration pgx will try verify against pool. pgx
// reads RootCAs at handshake time, so setting it after ParseConfig is enough.
func trust(cfg *pgx.ConnConfig, pool *x509.CertPool) {
	if cfg.TLSConfig != nil {
		cfg.TLSConfig.RootCAs = pool
	}
	for _, fb := range cfg.Fallbacks {
		if fb.TLSConfig != nil {
			fb.TLSConfig.RootCAs = pool
		}
	}
}
