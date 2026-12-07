# DDD Tactical Refactoring Findings

Status (2026-11-22): Phase 1 has landed (see "Phase 1 delivery" below). Items 7
(repository interfaces) and 8 (domain events) are not pursued, by the owner's decision of
2026-11-22. The other items remain open findings.

## Scope and method

This review focused on tactical DDD patterns in the current Go codebase:

- Aggregates and invariants
- Application services vs. HTTP/controller responsibilities
- Repository boundaries
- Value objects and domain policies
- Domain events for cross-aggregate side effects

I reviewed `action/`, `model/`, `common/file_repository.go`, and `ctxx/` with emphasis on high-change and high-complexity files.

Baseline signals, measured on 2026-11-22 while the tree was mid-refactor (counts are
approximate; non-test `.go` files only, with `grep -rn --include=*.go --exclude=*_test.go`):

- `action/` contains many persistence-level operations: 107 `.Query(` call sites in 62
  files, and 76 transaction handle accesses (`.TTx`, `.MainTx`) in 47 files.
- `model/` returns HTTP errors directly: 262 `e.NewHTTPErrorf` call sites in 35 files.
- Several action files are large and mix HTTP, UI composition, domain decisions, and
  persistence logic (line counts with `wc -l`):
  - `action/browse/list_dir_partial.go` (1095)
  - `action/dashboard/dashboard_cards_partial.go` (704)
  - `action/browse/list_filter_properties_partial.go` (492)
  - `action/common/move_file.go` (407)

## Strengths already present

Before refactoring, keep and build on these existing strengths:

- Clear business areas split between `model/main/*` and `model/tenant/*`.
- Some rich domain behavior already exists (for example `model/main/account/account.go`, `model/tenant/space/space.go`).
- Useful value object already present (`model/main/uploadlimit/upload_limit.go`).
- A good policy-style service exists (`model/main/tenantaccess/tenant_access_service.go`).

## Prioritized refactorings

## 1) High: Move workflow logic out of action handlers into application services

### Problem

Many action handlers are currently transaction scripts with business rules and persistence mutations. This makes behavior hard to test and easy to duplicate.

### Evidence

- `action/browse/file_version_from_inbox_cmd.go:95`
- `action/browse/unzip_archive_cmd.go:72`
- `action/inbox/upload_file_cmd.go:66`
- `action/browse/upload_file_cmd.go:76`
- `action/dashboard/dashboard_cards_partial.go:74`

### DDD-oriented refactoring

- Introduce explicit application services (use-case services) in `model/...` or `app/...` packages.
- Keep action handlers thin: parse request -> call use case -> map result to UI events/snackbars.
- Return structured result objects from use cases (for example `MergeFromInboxResult`, `UploadResult`) instead of mutating HTTP behavior directly.

### First slice

Start with `file_version_from_inbox_cmd` because the file already contains `// TODO should be from model` and has a clear business operation boundary.

Done: `model/tenant/file/file_version_from_inbox_service.go`. The service still returns `e.NewHTTPErrorf` errors.

## 2) High: Create a stronger File aggregate boundary

### Problem

File-related invariants are spread across many action files. The same aggregate (`File`, `FileVersion`, `FilePropertyAssignment`, inbox flags, OCR metadata) is mutated from different places.

### Evidence

- `action/browse/set_file_property_cmd.go:75`
- `action/browse/add_file_property_value_cmd.go:79`
- `action/browse/remove_file_property_cmd.go:58`
- `action/inbox/assign_file_cmd.go:108`
- `action/inbox/move_file_cmd.go:47`
- `action/inbox/mark_as_done_cmd.go:61`
- `action/browse/file_version_from_inbox_cmd.go:150`

### DDD-oriented refactoring

- Treat `File` as aggregate root for file lifecycle operations.
- Move operations to domain/application methods such as:
  - `AssignProperty(...)`
  - `RemoveProperty(...)`
  - `MergeVersionFromInbox(...)`
  - `MarkDoneInInbox(...)`
  - `MoveToDirectory(...)`
- Enforce invariants in one place (same space, inbox-only operations, non-directory rules, deletion rules, etc.).

### First slice

Unify add/set/remove property commands behind one domain method and one repository save path.

Done: the add, set and remove property commands in `action/browse/` call `model/tenant/property/file_property_assignment_service.go`.

## 3) High: Extract query logic from UI partials into query services/specifications

### Problem

Read-model query construction (including SQL predicates and ranking/filter rules) is embedded in UI partials, which couples rendering to query mechanics.

### Evidence

- `action/browse/list_dir_partial.go:413`
- `action/browse/list_dir_partial.go:905`
- `action/inbox/files_list_partial.go:253`
- `action/inbox/list_inbox_assignment_suggestions_partial.go:66`
- `ctxx/main_context.go:63` (cross-tenant query traversal in context object)

### DDD-oriented refactoring

- Introduce query objects/read services, for example:
  - `FileListQuery`
  - `InboxQuery`
  - `AssignmentSuggestionQuery`
- Model filters as criteria/specification objects instead of ad-hoc SQL fragments in views.
- Keep partials responsible only for view state mapping.

### First slice

Extract the `ListDirPartial.filesListItems` query building to a dedicated query service and keep the same output DTOs initially.

## 4) High: Remove HTTP error coupling from domain/model code

### Problem

Many model/domain methods return HTTP-specific errors (`e.NewHTTPErrorf(...)`). This couples domain logic to delivery concerns and blocks reuse (CLI/jobs/tests).

### Evidence

- `model/main/account/account.go:68`
- `model/tenant/space/space.go:82`
- `model/main/uploadlimit/upload_limit.go:20`
- `model/tenant/filesystem/file_system.go:46`

### DDD-oriented refactoring

- Introduce domain error types (`ErrUnauthorizedAction`, `ErrDuplicateName`, `ErrInvalidState`, etc.).
- Map domain errors to HTTP in action/router layers.
- Keep translation/UI text and status-code concerns out of core domain objects.

### First slice

Apply this to one bounded area first (for example `model/tenant/space`) and add an adapter mapper in action handlers.

Done: `model/tenant/space/space_error.go`, mapped in `action/managespaceusers/map_space_error.go`; `model/tenant/space` no longer calls `e.NewHTTPErrorf`.

The model packages that still import `util/e` are listed in `architecture/layering_test.go`; a new model package that imports it fails the test.

## 5) Medium: Strengthen Tag aggregate invariants and consistency rules

### Problem

Tag grouping and assignment rules are partially enforced and partially bypassed via direct action queries.

### Evidence

- `model/tenant/tagging/tag_service.go:171`
- `action/tagging/move_tag_to_group_cmd.go:91`
- `action/tagging/create_and_assign_tag_cmd.go:90`

### DDD-oriented refactoring

- Create explicit aggregate operations for tag hierarchy changes.
- Validate group constraints in one place (group type, self-reference, cycles, cross-space consistency).
- Keep UI forms from querying/manipulating tag hierarchy rules directly.

### First slice

Harden `MoveToGroup` with full invariant checks and route all move operations through it.

## 6) Medium: Split Tenant domain behavior from infrastructure provisioning

### Problem

`Tenant` currently owns both business behavior and infrastructure provisioning/migration concerns, creating a very broad aggregate role.

### Evidence

- `model/main/tenant/tenant.go:56` (init/provisioning)
- `model/main/tenant/tenant.go:154` (migration execution)
- `model/main/tenant/tenant.go:286` (DB init and bootstrap)

### DDD-oriented refactoring

- Keep `Tenant` entity focused on domain state/rules.
- Move DB lifecycle/migration/provisioning into dedicated services, for example:
  - `TenantProvisioningService`
  - `TenantMigrationService`
  - `TenantDatabaseFactory`

### First slice

Extract `ExecuteDBMigrations` into a separate infrastructure service called from the current flow.

## 7) Not pursued: Introduce repository interfaces beyond `FileRepository`

Decision (2026-11-22): not pursued. The five repository interfaces that existed in `model/`
(`TenantUserRepository`, `AccountLifecycleRepository`, `TagRepository`, `SpaceRepository`,
`file.FileRepository`) had one implementation each and no test double, and were removed.
The concrete `Ent...Repository` structs and `common.FileRepository` remain.

## 8) Not pursued: Use domain events for cross-aggregate side effects

Decision (2026-11-22): not pursued, including an outbox. The one plugin event that existed
(the sign-up event) had no listener outside tests and was removed
(`docs/adrs/2026.11-saas_extension_seam.md`). Side effects stay inline in the services.

## 9) Medium: Centralize authorization policies

### Problem

Role checks are repeated across actions and widgets, increasing risk of drift between command and UI behavior.

### Evidence

- `action/managetenantusers/create_user_cmd.go:68`
- `action/managetenantusers/delete_user_cmd.go:47`
- `action/managespaceusers/assign_user_to_space_cmd.go:63`
- `action/managespaceusers/unassign_user_from_space_cmd.go:58`
- `action/managetenantusers/user_context_menu_widget.go:26`

### DDD-oriented refactoring

- Introduce policy services/value objects (for example `TenantPolicy`, `SpacePolicy`).
- Reuse the same policy checks from command handlers and UI composition.

### First slice

Extract owner checks into one `SpacePolicy.CanManageUsers(...)` and replace duplicated checks in manage-space-users actions.

## 10) Medium: Add aggregate-focused tests before deeper refactors

### Problem

Core behavioral areas have limited direct model-level tests, which increases refactor risk.

### Evidence

Only a small set of model tests currently exist (mainly account rate limiting/upload-limit/filesystem).

### DDD-oriented refactoring

- Add behavior tests around invariants for:
  - file lifecycle transitions
  - space user assignment/unassignment rules
  - tenant membership/account lifecycle

### First slice

Create tests for `FileVersionFromInbox` behavior before moving logic out of action handlers.

Done: `server/file_version_from_inbox_cmd_test.go`.

## Suggested implementation roadmap

### Phase 1 (low risk, high return) - done

- Extract one file workflow use case (`merge from inbox`).
- Introduce domain error mapping in one aggregate (`Space`).
- Add invariant tests for extracted behavior.

### Phase 2

- Extract file list/inbox queries into read services.
- Introduce criteria/value objects for property filters.
- Centralize space/tenant authorization policy checks.

### Phase 3

- Split tenant provisioning/migration from tenant entity.
- Remove the remaining panic paths (`GetX`, `GetWithDeletedX` in `common/file_repository.go`).

## Notes

- Refactor incrementally (vertical slices), not as a big-bang rewrite.
- Keep current UI behavior/HTMX event contracts stable while moving business logic inward.
- Prefer introducing adapters around existing ent queries first, then tightening aggregate boundaries.

## Phase 1 delivery

Done. The PR-by-PR delivery plan that stood here was removed once the work had landed:

- Merge from inbox: `model/tenant/file/file_version_from_inbox_service.go`, called from
  `action/browse/file_version_from_inbox_cmd.go`; characterization tests in
  `server/file_version_from_inbox_cmd_test.go`.
- `Space` domain errors: `model/tenant/space/space_error.go`, mapped to HTTP errors in
  `action/managespaceusers/map_space_error.go`; tests in `server/space_user_assignment_test.go`.
- Property commands: add, set and remove call
  `model/tenant/property/file_property_assignment_service.go`.

Deviations from that plan: the merge service still returns `e.NewHTTPErrorf` errors instead
of file domain errors, and the optional `model/tenant/file/file_repository.go` interface was
later removed (item 7).
