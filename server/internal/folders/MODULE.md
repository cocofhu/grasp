# Folders

## Context

Solo conversations and shared execution.

## Responsibilities

Manage user-owned folders, the default working directory, nested task
workspaces and repository membership. Coordinate confirmed checkout, review
and merge operations with the Git client. Sessions own their conversations.
The sandbox owner supplies a temporary lease for Git operations.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Folder`
- `TaskSpace`
<!-- END GENERATED: owned tables -->

## Public API

- [api](api) declares identifiers, request and response values, and the
  authenticated operations for callers. [schema](schema) provides the owned
  tables to the migration registry.
- Resolve returns relative directories and separates folder clone inputs from
  the workspace's selected repositories. Callers check readiness before use.
- CheckSpace validates confirmed inputs before reserving a workspace.
- Validate checks restored Git metadata before resuming agents.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `project`
<!-- END GENERATED: allowed dependencies -->

## Invariants

- The folder owner is derived from the authenticated identity. A selected
  workspace belongs to the same folder as its parent and target.
- A child is addressable in its own directory, regardless of nesting depth.
  It is ready only after every selected repository has been prepared.
- A missing retry base preserves its resolved commit. Explicitly clearing the
  base resolves the parent commit or the new repository's default branch.
- Retries preserve successful checkouts. A merge targets one repository and
  the exact source and destination branches and commits shown for review.
  Only a completed merge containing the reviewed source counts as success.
- The folder's clone catalog includes descendant repositories. A project
  cannot be deleted while any folder still references it.
- No operation deletes a workspace or silently transfers conversation data.

## In-process state

Folder metadata operations are serialized locally. Request keys, optimistic
revision numbers and per-repository progress survive restarts. Agents editing
files do not acquire a workspace-wide write lock.

## Tests

Run `go test ./internal/folders/...` from the server directory. Git integration
tests use disposable local repositories and the production sandbox script.
