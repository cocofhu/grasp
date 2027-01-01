# Projects

## Context

Project workspaces and shared execution.

## Responsibilities

Manage user-owned projects, the default working directory, independent task
workspaces and repository membership. Coordinate checkout, setup, review,
merge and removal operations with the Git client. Sessions own their conversations.
The sandbox owner supplies a temporary lease for Git operations.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Project`
- `ProjectLifecycle`
- `ProjectMember`
- `TaskSpace`
<!-- END GENERATED: owned tables -->

## Public API

- [api](api) declares identifiers, request and response values, and the
  authenticated operations for callers. [schema](schema) provides the owned
  tables to the fresh installation registry. The [worktree contracts](api/worktree/worktree.go) restrict a lease to checkout, setup, Git review, merge and removal. Recovery can only validate trees and refresh Git credentials.
- List is read-only. Only CreateProject adds a project and its root workspace.
  Registration reserves the creation key before any checkout. An empty project
  needs no guest. Otherwise the workspace records each checkout result. Retrying
  the creation key returns current state without rerunning Git.
- [RenameProject](projects.go) changes only the active owner's project
  display name and revision. A matching name is safe to retry. A different
  name requires the current project revision. Workspaces keep their names,
  paths and independent revisions.
- The project form prefills catalog branches. An empty root branch follows
  the remote HEAD. Omitting a branch when retrying keeps the saved selection.
  The first checkout of a new repository validates the requested starting
  commit and branch in a private clone before publishing it in the project.
  A retry can correct failed branches or
  drop failed repositories, including the last one. Only a new task checkout can specify a
  starting ref. Reallocation uses the confirmed root checkouts. A failed
  checkout must never prevent allocation of a guest to repair the selection.
- [ExecutionOwner](execution.go) resolves the active project's canonical
  owner for an authenticated actor with a current execution grant.
  SharedExecutionProjects limits chat queries to executable projects from
  other owners. CollaborationEnabled determines sharing at publication.
  Existing private sessions retain their original visibility.
- Resolve requires a project ID. It returns relative directories and separates
  project clone inputs from the workspace's selected repositories. Callers
  check readiness before use.
- [CreateSpace](spaces.go) checks the actor and sharing policy before
  reserving a workspace. An omitted repository list inherits ready checkouts
  from the source. An explicit empty list creates an empty directory.
  The request ID and selection must match on retry. LockSession
  rechecks the selection and locks the workspace in the same transaction
  that admits a new or resumed chat.
- RemovalPreview lists affected workspaces and chats for a task or one
  isolated copy without waking a sandbox. DeleteSpace asks the conversation
  owner to check active sessions and handle retained history.
- Validate checks directories and Git metadata before release and again before
  resuming agents. The logical project root `.` maps to the sibling source mount. Each task
  resolves to `.grasp-spaces/<id>`. An isolated copy must have its publication
  receipt at `.grasp-spaces/.snapshots/<id>`. Recovery accepts later edits
  without recopying the source. A regular worktree rejects a copy receipt.
  The live check is read-only. Recovery can repair worktree links and refresh
  credentials. The first checkout receipt verifies the base
  object. Routine health checks validate the linked worktree and its branch
  even after Git has collected the original base. Both checks use the project's original URL
  for existing checkouts. A different catalog URL cannot supply credentials
  to an existing checkout or replace its remote. Both checks accept a paused rebase if its
  recorded branch and original tip match the managed checkout. Review, merge
  and removal still require the attached branch.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `repositories`
<!-- END GENERATED: allowed dependencies -->

## Invariants

- Creation binds the project to the authenticated actor. [Project access](internal/store/access.go)
  scopes lookups and creation keys by owner. Conditional project writes keep
  the original owner and check the revision or the catalog lease.
- Only the owner grants execution to an admin or developer. Existing roles
  remain metadata-only until the owner opts in. The grant is persisted
  alongside the role in ProjectMember. Shared views omit setup scripts,
  logs and credentials. An executing member can still read files accessible
  to the sandbox user. Owner-only configuration and deletion continue to
  require the original owner. A legacy chat owned by a different account
  blocks permanent project deletion.
- Member changes, setup changes and lifecycle transitions are audited in
  the writing transaction. Lifecycle decisions use one operation ID across
  retries and controller changes. Denials are recorded after rollback.
  Never include script text, confirmation values or session titles.
- Resolve returns the persisted project owner for sandbox allocation. Session
  admission checks the actor against the project again in the caller's
  transaction and confirms the owner still matches the resolved binding.
  A selected workspace belongs to the same project as the source and target.
- Each new task has a default workspace. An isolated copy keeps the task
  ID and receives its own workspace ID. Chat grouping uses the task ID.
  A snapshot copies the source workspace, including ordinary files, staged
  and unstaged edits, deletions and untracked files that Git does not ignore.
  All repositories must pass validation before the copy is published.
  New receipts identify the source checkout and copied contents even if
  the repository's default branch changes before a retry. Unversioned
  receipts still require the original default branch.
- A new task with repositories needs all required checkouts and at least one
  successful checkout. Sessions see only successful members. An explicitly
  empty selection still needs a prepared directory.
- A missing retry base preserves its resolved commit. Explicitly clearing the
  base selects main or the configured default branch. Automatic branch
  names come from the workspace name and avoid collisions. A private detached
  checkout completes before branch creation. If publishing fails, the private
  checkout releases its new branch only while its tip is unchanged and no
  other worktree uses it. Published checkouts keep their retry receipt.
  Review includes changes to existing submodule commits
  even when the repository normally hides them.
- Retries preserve successful checkouts. Before each retry, invalidate the
  previous failure so an interrupted attempt must be checked for a Git
  receipt before changing the selection. A time-limited checkout reservation
  blocks selection changes and removal without holding a database connection
  across sandbox operations. Only its revision can publish the result.
  Checkout, Git catalog publication and setup all use the primary database
  clock to set and check deadlines.
- A merge targets one repository and the exact source and destination
  branches and commits shown for review. For divergent histories, review
  checks additions against the computed merge tree in a private repository.
  Both review and publication use the same merge strategy. Review reports
  blocking paths and sparse targets separately. A sparse target cannot accept
  merges. Review and publication check for edits hidden by manual
  skip-worktree and assume-unchanged flags using a private index. A sparse
  source can omit skipped files. Its checked-out files still need to be clean.
  Publication verifies every incoming file in the staged checkout
  before moving originals. A failed publication leaves new files in place
  because other writers may already hold open descriptors.
  Only a completed merge containing the reviewed source counts as success.
- The project's clone catalog includes repositories selected by tasks. A repository
  cannot be deleted while any project still references it. Catalog
  publication takes a project lease and rereads ready members and live
  bindings. A checkout publishes its binding only after validation.
  If installation or cloning fails, release the checkout reservation
  before rebuilding the catalog. Neither the publication lease nor a
  database transaction spans the clone. Cold restore uses only confirmed
  members, even if an interrupted checkout still holds a reservation.
  Inside the guest, clones share a lock on the workspace root while
  the installer needs exclusive access to replace account files.
- Setup is tracked per repository independently of checkout readiness.
  Queueing saves the configured command with the workspace. Claiming
  consumes that snapshot and starts the execution budget. Explicit retries
  use the latest configuration. Lost replies leave the attempt leased.
  A guest lock on the worktree covers copies and the lifetime of Bash,
  even if the SSH session ends before the command exits.
  A short row lock serializes each transition with checkout publication.
  Checkout keeps the latest setup results for previously ready members.
  The owner configures commands per project. Agents cannot inject a command
  into a workspace creation request. Setup and removal use the same 512 KiB
  limit on the encoded list of ignored paths, including one NUL per path.
- Removal requires a non-root workspace with no active setup or open chat.
  An isolated copy can be removed on its own. Removing a task with copies
  requires confirmation of every affected workspace. Session history stays
  read-only unless the owner explicitly requests permanent deletion.
  Git branches remain available, including any unmerged commits.
- DeleteSpace requires the full workspace ID list for task removal
  and the full chat ID list for permanent chat deletion. An empty chat
  list is an explicit confirmation. The service rechecks chats inside
  the reservation transaction. A conflict rolls back all reservations
  before the first worktree is moved.
- An interrupted removal reserves the selected workspaces and options for
  retry. If chat deletion already committed, a retry can finish with the
  original confirmation. Both the preflight and the final removal acquire
  the same guest directory locks as setup. The final removal holds them
  until Git finishes moving the worktrees and detaching their branches.
  A deleted workspace keeps its creation request key so a delayed retry
  cannot recreate it.
- After restoring an archive at a different root, only a matching checkout
  retry or reserved removal may relink unfinished work. Check both Git
  links against the recorded workspace and its actual removal phase,
  then verify the receipt and branch using the restored metadata. Never
  invoke Git through a stale link to the original workspace.

## In-process state

Project metadata operations are serialized locally. Request keys, optimistic
revision numbers and per-repository progress survive restarts. Agents editing
files do not acquire a workspace-wide write lock. Stop cancels setup workers
and waits for their sandbox leases to be released. An interrupted attempt
remains leased until expiry so its command cannot be immediately repeated.

## Tests

Run `go test ./plugins/projects/workspaces/...` from the server directory. Git integration
tests use disposable local repositories and the production sandbox script.
Workspace admission and removal tests use SQLite. Set `TEST_MYSQL_DSN` and
`TEST_POSTGRES_DSN` to run the same checks against disposable databases on
the test servers. `TestColdRestoreWorkspaceModes` uses a fresh PostgreSQL
schema and the S3 client. Set `GRASP_TEST_S3` to run against the test server's
`grasp-test` bucket. By default it starts a private loopback fixture.
