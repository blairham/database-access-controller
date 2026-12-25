# Changelog

All notable changes to database-access-controller are recorded here. The
release workflow publishes a tag's section as that GitHub release's notes, and
fails a release whose section is missing: before tagging, move `[Unreleased]`
under `## [X.Y.Z] - <date>`.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and the project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
The sections for v0.0.7 and earlier were reconstructed from those releases'
generated notes when this file was started. v0.0.1 to v0.0.6 were published as
`database-controller`; install v0.0.7 or later from
`ghcr.io/blairham/database-access-controller`.

## [Unreleased]

### Security

- Built with Go 1.27.5, which fixes GO-2026-7049, GO-2026-7051 and
  GO-2026-7052 in the standard library's `net/http` and HTTP/2.
- Built with golang.org/x/net v0.64.0, which fixes GO-2026-7051 in IDNA
  processing.

## [0.0.8] - 2026-12-08

### Security

- `CREATE` on the database is no longer granted to every role, which let a
  read-only or DML-only service create schemas in a shared database. It is
  granted only with the new `spec.createSchema: true`, and a `CREATE` granted
  directly to a role without it is revoked (the database owner keeps its own).
  **Upgrading revokes it from every existing role that does not set the
  field**, including `ownerOf` roles. Before rolling out, set
  `createSchema: true` on every role whose migrations run `CREATE SCHEMA`
  (even `IF NOT EXISTS`), `ALTER SCHEMA ... RENAME`, `ALTER SCHEMA ... OWNER TO`
  (the new owner needs it) or `CREATE PUBLICATION`, or its next migration
  fails. List every role holding a direct `CREATE`, and who granted it:

  ```sql
  SELECT r.rolname AS role, pg_get_userbyid(a.grantor) AS granted_by
    FROM pg_database d, aclexplode(d.datacl) a
    JOIN pg_roles r ON r.oid = a.grantee
   WHERE d.datname = '<db>' AND a.privilege_type = 'CREATE'
     AND a.grantee <> d.datdba AND NOT r.rolsuper
   ORDER BY 1;
  ```

  The list is a superset of what the upgrade revokes: it includes roles that
  will set `createSchema: true` and roles no DatabaseAccess manages, so match
  it against your DatabaseAccess objects. The controller can revoke only a
  grant its admin role made (or the owner made, when the admin acts as the
  owner). For any other `granted_by`, the apply records a warning naming that
  grantor and the statement to run as it. `CREATE` held through membership in
  another role is not revoked and is not in this list. `mode: Observe` and
  `dbctl plan` show each `REVOKE` before it runs, and name any grantor whose
  grant it will not remove. Two Enforce resources for one role and database
  that disagree on `createSchema` now raise an `OverlappingAccess` warning.
  (#72, #74, #75, #76, #77, #78, #79, #85, #86)
- Built with Go 1.27.4 and golang.org/x/net v0.60.0, which fix GO-2026-6603
  to GO-2026-6617 in HTTP/2 and TLS. (#41, #58, #62)

### Changed

- CI and release run blairham/.github's shared workflows. Release signatures
  and provenance now carry the shared workflow's identity
  (`blairham/.github/.github/workflows/go-release.yml`); `SECURITY.md` shows
  the new verify commands, and how to verify v0.0.7 and earlier. (#41)
- Release notes come from this file instead of a generated commit list. (#41)

### Fixed

- An `OverlappingAccess` warning no longer hides another: each kind of overlap
  is its own event with the other resource as the related object. Before, the
  events API folded a second warning for the same resource into the first and
  dropped its text. A resource in `mode: Observe` no longer counts as
  overlapping, since it changes nothing. (#84, #85)
- The GitHub release is created without naming a commit, so a release whose
  range touches `.github/workflows` no longer fails with a 403. (#39)

## [0.0.7] - 2026-10-08

### Changed

- Renamed from `database-controller` to `database-access-controller`: the
  module, image, chart and binaries all carry the new name. (#36)
- The reconcile loop is built on
  [k8s-controller-kit](https://github.com/blairham/k8s-controller-kit). (#28)
- The Helm chart is published to `oci://ghcr.io/blairham/charts` as a signed
  OCI artifact. (#29)

### Added

- Single hyphens are allowed in role and database names. (#32)
- A warning when two resources share a role and database under
  `revokeOnDelete`. (#34)

### Fixed

- Any catalog relation name is accepted under `ownerOf`. (#33)

## [0.0.6] - 2026-10-05

### Fixed

- Finalizers are patched from a fresh read, so a conflict cannot re-run the
  revoke. (#25)

## [0.0.5] - 2026-10-04

### Added

- Per-resource Ready, pending and freshness metrics, with optional alerts.
  (#19)

## [0.0.4] - 2026-10-04

### Fixed

- The controller acts as `ownerOf` roles the admin creates, and stops
  re-granting owners. (#17)

## [0.0.3] - 2026-10-03

### Added

- Observe mode; the plan is a diff against the database's current state.
  (#15)
- SLSA provenance for the container image, attested in the release job
  rather than through slsa-github-generator. (#11, #14)

## [0.0.2] - 2026-10-03

### Security

- **Breaking:** the server certificate is verified by default. (#9)

### Added

- SLSA provenance for the `dbctl` archives. (#8)

## [0.0.1] - 2026-10-02

### Fixed

- `instance.region` is required only on the IAM auth path. (#1)

## [0.0.0] - 2026-10-02

First published image.

[Unreleased]: https://github.com/blairham/database-access-controller/compare/v0.0.8...HEAD
[0.0.8]: https://github.com/blairham/database-access-controller/compare/v0.0.7...v0.0.8
[0.0.7]: https://github.com/blairham/database-access-controller/compare/v0.0.6...v0.0.7
[0.0.6]: https://github.com/blairham/database-access-controller/compare/v0.0.5...v0.0.6
[0.0.5]: https://github.com/blairham/database-access-controller/compare/v0.0.4...v0.0.5
[0.0.4]: https://github.com/blairham/database-access-controller/compare/v0.0.3...v0.0.4
[0.0.3]: https://github.com/blairham/database-access-controller/compare/v0.0.2...v0.0.3
[0.0.2]: https://github.com/blairham/database-access-controller/compare/v0.0.1...v0.0.2
[0.0.1]: https://github.com/blairham/database-access-controller/compare/v0.0.0...v0.0.1
[0.0.0]: https://github.com/blairham/database-access-controller/tree/v0.0.0
