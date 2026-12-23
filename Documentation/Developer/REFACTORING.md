# NoX Yard application audit

Reviewed December 23, 2026 on `230dd36` (1.4.3). This report records findings and proposed regression checks for that revision. The original evidence, priorities and line references below describe that revision.

## Refactor progress

**64 of 64 DONE** on `yard-refactor` (21 P1, 37 P2 and 6 P3). Each finding records the implemented change immediately below its heading. The original reproduction steps, priorities and line references describe the audited revision. DONE records implementation and local verification. The live acceptance checks below remain separate.

### Changes to review before deployment

- **Sync and adoption.** A known URL first offers a choice. Sync lists removals before confirmation and can retain unreferenced files. Existing adoption files must match the final bytes, including interpolation assignments. See [Managed updates](Managed-Updates.md#file-and-metadata-commit).
- **Network access.** A web binding change needs confirmation that the same public address will remain reachable. A different public URL requires the existing Compose enrollment step. See [Network changes](../User/Configuration.md#apply-network-changes-from-settings).
- **Log exports.** New exports go into a target-specific folder. Earlier flat files remain in place and are excluded from the per-target timestamp. See [Projects directory](../User/Configuration.md#projects-directory).

### Refactor checks

| Check                                                              | Result                                                                                                                                                                           |
| ------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `go test -count=1 ./...` and `go test -race -count=1 ./...`        | Passed. Includes temporary SQLite databases, native Compose resolution, callback registration fixtures and local direct and proxied login with a subsequent authenticated write. |
| `sh scripts/check.sh`                                              | Passed Go formatting, vet, Python syntax, actionlint and Compose configuration.                                                                                                  |
| `npm --prefix web run check:code` and `npm --prefix web run build` | Passed. Vite still warns about the main minified JavaScript chunk (724.90 kB).                                                                                                   |
| `npm --prefix web test`                                            | All 13 [Chrome scenarios](../../scripts/browser-fixtures.mjs) passed against the production build with controlled API responses.                                                 |
| Node release, CI policy, formatting and browser fixture tests      | 189 passed.                                                                                                                                                                      |
| `python3 -m unittest discover -s scripts -p 'test_*.py'`           | 18 passed and 3 Linux Docker cleanup tests skipped.                                                                                                                              |

The [log window test](../../scripts/smoke-log-window.cjs) delivered 40,000 short events with search off and 40,000 with search on in batches of 400 per animation frame. One local run measured 1,669 ms and 1,670 ms respectively, with 10 ms from changing the search text to locating the highlighted result. The viewer rendered 72 rows and exported all 56,679 retained rows byte for byte. Timings depend on the machine and display refresh rate.

**Remaining acceptance work.** Run the disposable [Docker fixtures](Development.md) on an isolated host before release. Local checks did not exercise a live registry, worker interruption, host file ownership, image rollback, Suite registration or replacement of a running Yard installation. The direct and proxied login tests use a local identity provider. No existing installation was changed.

## Findings by workflow

**64 findings** across seven workflows. Local Go or browser checks demonstrated at least one step of **47** findings. The remaining **17** come from code review alone. Priority reflects potential impact. It does not measure frequency or the strength of the evidence.

| Workflow                                                                         |     P1 |     P2 |    P3 |  Total | Checked locally | Code review only |
| -------------------------------------------------------------------------------- | -----: | -----: | ----: | -----: | --------------: | ---------------: |
| [Editing and saving configuration](#editing-and-saving-configuration)            |      5 |      5 |     1 |     11 |               7 |                4 |
| [Creating and reviewing projects](#creating-and-reviewing-projects)              |      3 |      8 |     0 |     11 |              10 |                1 |
| [Source sync and adoption](#source-sync-and-adoption)                            |      4 |      2 |     0 |      6 |               3 |                3 |
| [Recreate, removal and network settings](#recreate-removal-and-network-settings) |      4 |      3 |     0 |      7 |               3 |                4 |
| [Automatic updates and recovery](#automatic-updates-and-recovery)                |      4 |      4 |     0 |      8 |               6 |                2 |
| [Navigation, actions and settings](#navigation-actions-and-settings)             |      1 |      9 |     3 |     13 |              12 |                1 |
| [Logs and export](#logs-and-export)                                              |      0 |      6 |     2 |      8 |               6 |                2 |
| **Total**                                                                        | **21** | **37** | **6** | **64** |          **47** |           **17** |

## Original remediation priorities

1. **Protect saved work.** A reload can attach a fresh fingerprint to a conflicting draft (CFG-01). A slow read can revert a committed file selection (CFG-02). Source sync can replace edits made after confirmation or delete files it no longer references (SYNC-01 and SYNC-02).
2. **Make the target explicit.** Opening a stopped container's terminal can open a shell on a sibling (UI-01). A service edit can change a second service (CFG-03). Project recreation can start replicas that the operator left stopped (RUN-01).
3. **Deploy what the operator reviewed.** An extra `compose.yml` can replace the primary document in the host file map (NEW-09). Losing a selected interpolation file can change the image even when the YAML is identical (SYNC-06). The recreation review omits new services (RUN-03).
4. **Keep the operator in control.** Fix the blank application after reading an include (NEW-01), the direct-access port change that leaves the old public URL in place (NET-01) and the missing route to recovery in a busy history (JOB-01).
5. **Verify automatic updates against the shipped installation.** Exercise the completed setup service (SCH-03), a single member removal (SCH-01) and a successful manual retry after rollback (SCH-06).

## Reading this report

- **P1** indicates possible loss of work, unintended changes, loss of access, or a blocked core workflow. **P2** indicates a wrong result or a broken workflow with a narrower impact or a workaround. **P3** indicates lower-impact feedback, navigation or usability issues.
- **Browser** means the production web build reproduced the behavior in Chrome against controlled HTTP, event stream or WebSocket responses. Requests were intercepted. A browser result establishes what the client displayed or sent.
- **Go** means an isolated call to the actual Go implementation with temporary data, local Compose resolution, or a stubbed runtime. Where a probe covered only part of a path, the entry states what was measured.
- **Code** means the indicated control flow was traced. The trigger is a proposed reproduction for a fixture or disposable deployment. Live effects on Docker or on another user's files were not exercised.
- Links point to the source at the reviewed line numbers. The [validation notes](#validation-notes) describe coverage and limits.

## Editing and saving configuration

### CFG-01 · P1 · Browser · Reload can turn a conflict into an overwrite

**DONE** Each draft keeps its original contents and presence. Reload shows conflicting host text and requires an explicit decision before another save. Covered by `smoke-configuration.cjs`.

[Editor reload and drafts](../../web/src/ProjectConfiguration.tsx#L42-L123) · [File form](../../web/src/ProjectConfiguration.tsx#L315-L394) · [Save precondition](../../internal/managed/configuration_files.go#L538-L543)

**Reproduction.** Edit `compose.yaml` and append `# local`. Change the host copy to include `# host change`, then return HTTP 409 on Save. Select **Reload files**. The editor still showed only the local change. The next Save sent the old draft with the refreshed fingerprint and the fixture accepted it, losing the host change. Fetching revealed values also refreshes configuration.

**Fix and check.** Store the base bytes and fingerprint with each draft. On reload, present a comparison and require an explicit merge or discard when the base changed. Test two editors and ensure an untouched stale draft cannot use the new token.

### CFG-02 · P1 · Go · A late configuration read can undo a newer selection

**DONE** Discovery checks the previously observed SQLite record before updating it. `configuration_observation_test.go` replays the delayed write after a newer selection.

[Read path](../../internal/managed/configuration_files.go#L445-L521) · [Location upsert](../../internal/store/configuration.go#L49-L62) · [Edit commit](../../internal/managed/overrides.go#L240-L263)

**Evidence.** A read obtains a snapshot, inspects containers, then writes its location, ordered files and context back to SQLite. Replaying those writes in completion order reproduced the problem. After committing revision 2 with an override, completing the old write put the row back at revision 1 with only `compose.yaml`. The host override may still exist while future actions omit it. This was an ordered store test, without concurrent Docker requests.

**Fix and check.** Limit discovery to inserting an absent record or updating missing fields with an expected revision. Pause a read after snapshotting, commit an override, finish the read and assert that the selected files, profiles and revision remain current.

### CFG-03 · P1 · Go · A service variable edit can change sibling services

**DONE** A resolved-model comparison protects other keys and services. A shared definition falls back to a literal override on the requested service. Both forms of sharing are covered in `configuration_edits_test.go`.

[Variable resolution and write](../../internal/managed/configuration_files.go#L581-L683) · [Inline editor](../../web/src/ProjectConfiguration.tsx#L434-L504)

**Reproduction.** Point `web` and `worker` at `shared.env` containing `VAR=old`. Edit `VAR` for `web`. The real edit function and Compose resolution produced `VAR=new` for `worker` too. The writer also follows direct references into `.env`. Validation checks the requested service and key only. The extra change takes effect when the other service is recreated.

**Fix and check.** Compare all resolved service environments before committing. Offer a service-local override or obtain confirmation listing every affected service and key, without exposing values. Test a shared env file and a shared interpolation variable.

### CFG-04 · P1 · Browser · Switching views discards edits without the close warning

**DONE** Closing and changing panels ask before discarding drafts. Container navigation guards the schedule or inline editor that will unmount. File drafts stay mounted within Details.

[Navigation](../../web/src/App.tsx#L793-L869) · [Conditional panels](../../web/src/App.tsx#L1095-L1101) · [Editor cleanup](../../web/src/ProjectConfiguration.tsx#L146-L166) · [Schedule form](../../web/src/ProjectSchedule.tsx#L15-L30)

**Reproduction.** Type into a file, switch from **Details** to **Logs**, return and reopen the file. The draft vanished and closing the drawer no longer prompted. Editing a container variable and selecting **Back to project** also discarded the edit. Changing the schedule from 03:00 to 17:45 and visiting a container reset the field to 03:00.

**Fix and check.** Keep drafts above the panels, keyed by project, service and field. Apply the same discard decision to tab changes, child navigation and closing. Test each route, including keyboard navigation, and verify an explicit discard clears just the intended draft.

### CFG-05 · P1 · Browser · A completed save discards typing that occurred in flight

**DONE** The file and variable editors lock submitted fields while saving. The browser test holds the response open and checks the submitted draft.

[Save completion](../../web/src/ProjectConfiguration.tsx#L174-L185) · [Editable form](../../web/src/ProjectConfiguration.tsx#L315-L394) · [Variable form](../../web/src/ProjectConfiguration.tsx#L462-L504)

**Reproduction.** Delay a successful save by 500 ms. Submit a file with `# first`, then type `# second` before the response. The request contained the first version. The editor removed the newer draft, showed the first version and indicated success. The inline variable editor also accepts input while waiting and closes on success.

**Fix and check.** Clear only the submitted draft generation or make submitted fields read-only until completion. With delayed success and failure responses, verify that newer text remains visible and marked unsaved.

### CFG-06 · P2 · Code · Restoring a missing selected file fails the host comparison

**DONE** The precondition includes dependencies read from disk and preserves the absence of user-created files. A Go test restores a missing override and checks both snapshots.

[Missing file UI](../../web/src/ProjectConfiguration.tsx#L309-L342) · [Snapshot change](../../internal/managed/configuration_files.go#L557-L579) · [Host comparison](../../internal/managed/configuration_files.go#L376-L392)

**Trigger and impact.** Remove a selected override on the host. Paste valid replacement content into its missing-file editor. The save path copies every newly present file from `after.Files` into `before.Files`, including the file just created in memory. The helper now expects an old copy and runs `cmp` against a missing host file. The user gets a conflict even when nobody else edited anything.

**Fix and check.** Track files loaded from disk separately from files created by the edit. Test restoring an absent override, creating a previously absent `.env` through interpolation, and refusing to replace a file another writer created during review.

### CFG-07 · P2 · Browser · Editing a saved empty value restores the old running value

**DONE** The response identifies unset variables. The editor preserves a saved empty string and consults the running value only when the saved key is absent.

[Wire format](../../internal/managed/configuration_files.go#L43-L48) · [Variable editor](../../web/src/ProjectConfiguration.tsx#L434-L455)

**Reproduction.** Set a saved variable to an empty string while the running container still has `KEY=runtime`. The revealed saved value displayed as empty. **Edit KEY** loaded `runtime`. Go omits the empty value in JSON and the editor falls back to the container. Saving can silently undo an intentional clear.

**Fix and check.** Distinguish an empty saved string, an unset variable and a redacted field. Round-trip all three states before and after recreation and avoid fetching the runtime value for a known saved empty string.

### CFG-08 · P2 · Code · Pending changes depend on which replica was inspected last

**DONE** Pending state includes every inspected replica. Details also lists saved-only keys. Go tests reverse the replica order.

[Environment comparison](../../internal/managed/configuration_files.go#L486-L508) · [Container environment rows](../../web/src/App.tsx#L2625-L2651)

**Trigger and impact.** Run two replicas of a service with different values after a partial rollout. The comparison recreates `actual[service]` for each container. If the last one matches disk, the other replica can appear up to date. A new saved key missing from the runtime list also lacks an inline row.

**Fix and check.** Compare per container and aggregate drift across replicas. Render the union of saved and runtime keys with their origin. Reverse the inspect order and verify identical status for modified, added and removed keys.

### CFG-09 · P2 · Code · A settings-only save rewrites unchanged host files

**DONE** The helper compares all originals, then skips byte-identical writes. A temporary shell fixture checked file identity and conflict detection. The optional Docker ownership test also checks a settings-only save.

[Write helper and file list](../../internal/managed/configuration_files.go#L376-L437) · [Profile selection](../../internal/managed/configuration_files.go#L553-L557)

**Trigger and impact.** Change profiles without editing file contents. The helper compares the full snapshot, then replaces every present file through a temporary file and rename. This can change inodes and timestamps, reassign root-owned files to the configured owner and leave a single-file bind mount referencing an old inode. Unrelated files also enter the failure path.

**Fix and check.** Continue checking the whole read set for conflicts, then write only the byte-level changes. Verify that a profile-only save preserves file identity, ownership, permissions and modification times and that a single-file edit leaves its siblings intact.

### CFG-10 · P2 · Code · A committed save can be reported as failed

**DONE** Save and override confirmation consume the committed revision directly. A failed runtime refresh returns a saved view and a read-only retry warning. Covered by the committed snapshot test.

[Commit and response](../../internal/managed/configuration_files.go#L590-L597) · [Runtime lookup](../../internal/managed/configuration_files.go#L483-L487)

**Trigger and impact.** Let the file and SQLite commit succeed, then fail Docker inspection in the follow-up `Configuration` call. The write returns that read error. An operator can retry a successful change using an obsolete fingerprint.

**Fix and check.** Return the committed revision independently of runtime refresh and show a retry for the read. Inject a failure after commit and verify a single write, an accurate saved state and a recoverable refresh warning.

### CFG-11 · P3 · Browser · The editor asks users to cancel a file edit but offers no Cancel action

**DONE** Each edited file has a separate cancel action. The browser fixture checks that a second draft survives.

[File actions](../../web/src/ProjectConfiguration.tsx#L315-L366)

**Reproduction.** Change a file and try **Add override**. The disabled action advises saving or canceling file edits. The tested primary file form offered only **Save**. Reverting a large change requires reconstructing the original text or leaving the view and risking other drafts.

**Fix and check.** Add a per-file discard action that restores the correct base and clears its dirty marker. Edit two files, discard one and verify the other remains dirty. Reenable overrides only when all blocking drafts are resolved.

## Creating and reviewing projects

### NEW-01 · P1 · Go + Browser · Reading a local include can blank the whole application

**DONE** Variable discovery returns an array even before local includes are available. The drawer accepts legacy null responses. Go and browser fixtures validate a supplied include.

[Variable discovery](../../internal/managed/preview.go#L140-L143) · [Source response](../../internal/application/service.go#L203-L225) · [New Project rendering](../../web/src/NewProjectDrawer.tsx#L421-L438)

**Reproduction.** Choose **New Project → Paste YAML**, enter `include: [stack.yml]` and select **Read source**. With the included file still to be supplied, the Go source preparation returned `"variables":null` and listed `stack.yml` as required. Replaying that response in Chrome raised `Cannot read properties of null (reading 'length')` and left the page body empty. The user cannot supply the requested file.

**Fix and check.** Return an array on every successful response and handle deferred discovery explicitly. Guard the client boundary and keep failures local to the drawer. Test reading the include before upload, supplying the dependency and completing validation without reloading.

### NEW-02 · P1 · Go + Code · After a definite launch failure, the normal retry paths require files that were never written

**DONE** Initial metadata and job ownership are reserved together. A definite failure before worker registration releases only that provisional row and permits a fresh review. Uncertain launches keep the reservation. Tested with both launcher results in `creation_test.go`.

[Enqueue](../../internal/managed/worker.go#L77-L104) · [Creation guard](../../internal/managed/manager.go#L380-L396) · [Start guard](../../internal/managed/worker.go#L203-L215) · [File check](../../internal/managed/deployment_files.go#L103-L111) · [Retry contract](Managed-Updates.md#L43)

**Evidence.** A stub launcher returned a definite error before worker startup. The job failed, yet SQLite retained the name and submitted YAML. Keeping metadata for retry is intentional. The gap comes before the first file commit. New submission under that name is blocked, while Start checks for the saved YAML on disk. A fresh directory cannot satisfy that check. The inventory can show a stopped project with no containers even though the initial worker never ran.

**Fix and check.** Distinguish a failed pre-launch record from a deployment with resources. Offer a reviewed retry of the original creation or a safe discard of the provisional record. Test both a clean directory and an uncertain launch where ownership must remain reserved.

### NEW-03 · P2 · Go · The review hides changes to network exposure and mount access

**DONE** Review strings and source comparisons include specific IP bindings, bracketed IPv6, mount kind and read/write mode. Covered by the native Compose review test.

[Review projection](../../internal/managed/preview.go#L195-L230) · [Review UI](../../web/src/NewProjectDrawer.tsx#L711-L750)

**Reproduction.** Compare `127.0.0.1:8080:80` with `./data:/opt:ro` against `0.0.0.0:8080:80` with `./data:/opt:rw`. Both validations rendered the same port `8080:80/tcp` and the same absolute source and target. The operator cannot see the change from loopback to all IPv4 interfaces or the added write access.

**Fix and check.** Include bind address, mount kind and read/write mode in the review model and change comparison. Assert that both differences are visible before confirmation, including IPv6 and read-only named volumes.

### NEW-04 · P2 · Go · Fixed host port collisions pass preflight within one service

**DONE** Validation checks fixed ports against the same service and its replicas before host inspection. Tests retain dynamic bindings and separate protocols or addresses.

[Claim construction](../../internal/managed/ports.go#L48-L89) · [Collision check](../../internal/managed/ports.go#L113-L126)

**Reproduction.** Declare both `8181:80` and `8181:81` on one service. Alternatively request two replicas publishing the same fixed `8181:80`. Validation and the host-port check returned no error in both cases. The check ignores overlaps with the same owner and builds only one claim per declared mapping. Docker can reject the bind after deployment starts.

**Fix and check.** Detect incompatible same-service claims and fixed bindings repeated across replicas. Keep ephemeral ports, separate protocols and nonoverlapping bind addresses valid. Cover both cases before any deployment work is queued.

### NEW-05 · P2 · Go · A project with zero active services passes validation

**DONE** An empty set of deployable services fails validation and reports available profiles. The same file validates with its profile selected.

[Service filter](../../internal/managed/preview.go#L183-L201) · [Profile selection](../../internal/managed/compose_context.go#L586-L604) · [Confirmation guard](../../web/src/NewProjectDrawer.tsx#L312-L319)

**Reproduction.** Define one service with `profiles: [debug]` and leave profiles empty. Validation succeeded with an empty service list and no expected runtime. The guard checks for declared services before filtering. The review does not explain that the user has selected nothing to deploy.

**Fix and check.** Require at least one active target for deployment, identify the available profiles and offer a way back to edit them. Test both the inactive file and the same file with `debug` selected.

### NEW-06 · P2 · Browser · Reopening the drawer leaves values revealed and a new source inherits old profiles

**DONE** Closing masks environment values. Reading a source initializes a new profile selection. `smoke-creation.cjs` covers Escape, the close button and a second source.

[Drawer lifetime](../../web/src/App.tsx#L734-L742) · [Source reset](../../web/src/NewProjectDrawer.tsx#L151-L185) · [Fields](../../web/src/NewProjectDrawer.tsx#L411-L448)

**Reproduction.** Read source A, enter a test variable, enable **Show environment values** and select `debug`. Close and reopen the drawer. The value remained in a plain text input. Read source B. The variables reset but `debug` remained and could activate extra services on B.

**Fix and check.** Mask values on every close, keep drafts explicitly scoped to their source and reset profiles when switching sources. Test reopening with Escape, the close button and two unrelated sources sharing a profile name.

### NEW-07 · P2 · Browser · A delayed preview opens after the user has closed New Project

**DONE** The preview belongs to an open drawer generation. Confirmation submits its frozen request. The browser test completes a delayed response after closing and reopening the form.

[Modal effect](../../web/src/NewProjectDrawer.tsx#L121-L128) · [Validation and submission](../../web/src/NewProjectDrawer.tsx#L242-L305)

**Reproduction.** Delay preview by 450 ms, select **Validate and preview**, then close the drawer. A **Review test** modal opened by itself. The effect checks for a preview even if the drawer is closed. Submission also reconstructs the request from mutable fields, so edits during review preparation can invalidate the confirmation.

**Fix and check.** Tie the response to an open drawer instance and an immutable request. Invalidate outdated responses on close or edit. Test that a delayed response cannot open a dialog or replace a newer review.

### NEW-08 · P2 · Code · Reading another source detaches an in-progress deployment

**DONE** Source intake is disabled while a job is running. Polling prevents overlap and clears transient errors on recovery. The browser test checks failure followed by completion.

[Polling and reset](../../web/src/NewProjectDrawer.tsx#L129-L157) · [Read source button](../../web/src/NewProjectDrawer.tsx#L385-L389) · [Job display](../../web/src/NewProjectDrawer.tsx#L576-L584)

**Trigger and impact.** Start deployment and select **Read source** while the job runs. The form clears `job`, stopping the poll and removing its status even if reading the next source fails. The worker continues independently. A transient polling error also survives subsequent successful polls.

**Fix and check.** Keep progress attached to the job ID independently of source editing or defer reading a second source. Simulate a slow job, one polling failure and a second read. Verify that progress recovers and the terminal result is shown once.

### NEW-09 · P1 · Go · An extra file named compose.yml changes the source prepared for the host

**DONE** Review and persistence share a file map builder which reserves compose.yml and rejects path aliases. Tests exercise both paths before any host mutation.

[Additional files](../../web/src/NewProjectDrawer.tsx#L877-L916) · [Validation input](../../internal/managed/preview.go#L164-L174) · [Host file map](../../internal/managed/deployment_files.go#L17-L28) · [Archive construction](../../internal/managed/deployment_files.go#L166-L179)

**Reproduction.** Supply a primary document defining `web` with image `alpine:3.22` and an additional file named `compose.yml` defining `worker` with image `busybox`. Validation resolved only `web`. Given the same inputs, `projectFiles` returned the `worker` document at the primary host path. Validation assigns the primary YAML last. The file writer assigns dependencies last and exempts the primary name from its path check. The mismatch was reproduced before any host write. It can leave the persisted project inconsistent with the reviewed runtime.

**Fix and check.** Reserve the primary path at input validation and build a single canonical file map for review, worker execution and persistence. Reject collisions before enqueueing. Assert that the bytes reviewed and written agree for every path.

### NEW-10 · P2 · Go · An occupied project name can pass review and fail only at confirmation

**DONE** Preview rejects a conflicting managed name while retaining Sync discovery for a matching URL. Creation also rechecks name ownership transactionally.

[Preview lookup](../../internal/managed/manager.go#L107-L123) · [Submit checks](../../internal/managed/manager.go#L380-L396) · [Client guard](../../web/src/NewProjectDrawer.tsx#L312-L319)

**Reproduction.** Store a managed project `demo` and preview a new pasted source with the same name. The result had no URL duplicates and `externalMatch: false`. The client can enable confirmation. Submitting the same fingerprint returned a conflict suggesting Copy, Sync or adoption. None of those choices is offered for this pasted source.

**Fix and check.** Return a name conflict during preview and direct the user to the name field. Cover paste, upload, a different URL under an occupied name and a matching URL where Sync is appropriate.

### NEW-11 · P2 · Browser · Two uploads for the same dependency silently choose the older content

**DONE** A discovered dependency and additional file cannot supply the same path. The browser test verifies that validation sends no request until the duplicate is removed.

[Request assembly](../../web/src/NewProjectDrawer.tsx#L190-L214) · [Discovered files](../../web/src/NewProjectDrawer.tsx#L466-L497) · [Additional files](../../web/src/NewProjectDrawer.tsx#L877-L916)

**Reproduction.** Upload a discovered `.env` with `PARAM=first`. Then add `.env` under **Additional project files** with `PARAM=second`. Both inputs remained present. The preview request contained only `PARAM=first` because the discovered-files loop overwrites the additional-files map. The review hides values, so the operator has no visible indication of the choice.

**Fix and check.** Use one dependency list keyed by normalized path. Reject duplicates or explicitly confirm replacement. Test both upload orders and a conflict between a manually entered variable row and an uploaded file.

## Source sync and adoption

### SYNC-01 · P1 · Code · A host edit between submission and worker startup can be overwritten

**DONE** Sync binds the reviewed host source, files, directory and saved selection to the private job. The worker checks that baseline at startup, after pull and before publishing files, including recovery of a pending file commit.

[Reviewed fingerprint](../../internal/managed/manager.go#L213-L219) · [Queued payload](../../internal/managed/manager.go#L405-L412) · [Worker baseline](../../internal/managed/deployment.go#L436-L456) · [Commit](../../internal/managed/deployment.go#L600-L608)

**Trigger and impact.** Confirm a URL sync, pause the worker before loading the previous project and add a host comment that leaves the runtime unchanged. The worker reads the edited files as its comparison baseline. Later checks compare against that baseline, while the candidate still comes from the earlier submission. The reviewed file fingerprint is checked for adoption but goes unused in this sync path.

**Fix and check.** Compare the hydrated baseline to the submitted fingerprint before any mutation, including the selected file context. Repeat the check immediately before commit. Inject a change before worker startup and another during pull. Both must preserve the newer host contents and request a fresh review.

### SYNC-02 · P1 · Go + Code · The sync review omits the names of host files scheduled for deletion

**DONE** Review lists each removal by path. Choosing to keep unreferenced files builds a new review. Nested dependencies remain selected and byte-identical files keep their existing inodes.

[Retained inputs](../../internal/managed/sync_inputs.go#L16-L35) · [Previous files](../../internal/managed/configuration_files.go#L326-L350) · [Commit helper](../../internal/managed/deployment_files.go#L115-L162) · [Review](../../web/src/NewProjectDrawer.tsx#L711-L737)

**Evidence.** Start with `env_file: app.env`. Sync a source that drops that reference. The merge probe omitted `app.env` from the candidate. The host helper iterates the union of old and new names and removes paths absent from the new archive. [Removing tracked env files](Managed-Updates.md#L37) is documented. The confirmation does not list the deletion by path. A user can approve what looks like a YAML edit without knowing a file used elsewhere will be deleted.

**Fix and check.** Display the precise removal list and bind that choice to the review. Offer a way to retain files still used elsewhere. Verify file contents after successful sync, canceled sync and rollback.

### SYNC-03 · P1 · Code · Adoption can change an existing file after promising to preserve it

**DONE** Adoption compares the final interpolated file contents and only creates missing files. The worker no longer performs a separate write to `.env`.

[Adoption message](../../web/src/NewProjectDrawer.tsx#L611-L617) · [File check](../../internal/managed/manager.go#L258-L265) · [Worker](../../internal/managed/worker.go#L179-L195) · [Materialization](../../internal/managed/deployment_files.go#L31-L68)

**Trigger and impact.** Adopt a matching project with an existing `.env` supplied verbatim and an additional interpolation value. The adoption comparison uses the supplied files. A separate write then appends interpolation assignments to `.env` and replaces it. Even supplying the same logical value can append a duplicate assignment. The review promises that existing files will remain untouched.

**Fix and check.** Materialize the final bytes before preview and compare those exact bytes during adoption. Reject an overwrite or make it a separately reviewed edit. Verify a matching adoption leaves every existing file byte-for-byte identical.

### SYNC-04 · P2 · Go · An unchanged source is reported as changed

**DONE** Source changes compare the hydrated project and its original Compose selection. An identical candidate now has an empty change list.

[URL lookup](../../internal/managed/manager.go#L221-L231) · [Change comparison](../../internal/managed/manager.go#L296-L320) · [Persisted metadata](../../internal/store/managed.go#L118-L150)

**Reproduction.** Commit a file-backed project, retrieve it through `ManagedByURL` and compare it with its original source. The result included “Compose YAML changed” and “Previous configuration could not be compared”. Successful commit clears inline configuration. The comparison receives this metadata record despite the hydrated project already being available.

**Fix and check.** Compare the resolved, hydrated source and its selected context against the candidate. Verify an identical URL response gives an empty change list, then change one image and check that only its real differences appear.

### SYNC-05 · P2 · Code · Required saved inputs can prevent the user from reaching Sync

**DONE** A known URL and project name return a choice without a deployment token. Explicit Sync resolves the saved dependencies, while a copy still needs its own inputs.

[Initial mode](../../web/src/NewProjectDrawer.tsx#L170-L182) · [Sync choice](../../web/src/NewProjectDrawer.tsx#L646-L657) · [Validation order](../../internal/managed/manager.go#L184-L231)

**Trigger and impact.** Revisit a known URL whose YAML requires a value or file present only in the saved project. The drawer starts in `new` mode. Only `sync` merges existing inputs. Validation occurs before duplicate discovery, while the Sync choice appears only inside a successful duplicate preview. The operator has to resupply an already saved dependency just to reach that choice.

**Fix and check.** Discover the matching project before demanding all inputs for new creation. Allow explicit sync validation using saved inputs without revealing them. Test a required `app.env`, an omitted value, an explicit empty override and an unrelated copy.

### SYNC-06 · P1 · Go + Code · The same YAML can resolve to a different image after Sync

**DONE** The job carries ordered interpolation files, profiles and the next revision. Rollback retains the original selection, including the distinction between omitted and explicitly empty values.

[Saved snapshot](../../internal/managed/configuration_files.go#L326-L350) · [Sync inputs](../../internal/managed/sync_inputs.go#L16-L35) · [Preview context](../../internal/managed/manager.go#L184-L190) · [Rollback assessment](../../internal/managed/deployment.go#L204-L220)

**Reproduction.** Use `image: alpine:${TAG:-latest}` with `TAG=3.22` in the explicitly selected `stage.env` and `TAG=3.23` in `.env`. Resolve using the saved selection, then run input merging and validation as the browser does for Sync with no new selection. The same source changed from `alpine:3.22` to `alpine:3.23`. Only `.env` remained in the merged files. Hydration retains file contents but loses the selection context. A later rollback assessment may also reject the project because it reconstructs the previous selection from runtime service names.

**Fix and check.** Carry the saved ordered interpolation files, explicit profiles and revision through preview, rollback assessment and execution. Preserve the distinction between omitted and explicitly empty selections. Test a no-op sync with conflicting defaults and a user-requested change of selection.

## Recreate, removal and network settings

### RUN-01 · P1 · Go · Project recreation can start deliberately stopped replicas

**DONE** Project scope rejects mixed replica states before review. Startup planning blocks implicit restarts of stopped dependencies while preserving service-only isolation. Covered by `configuration_scope_test.go`.

[Scope checks](../../internal/managed/configuration_scope.go#L56-L76) · [Start selection](../../internal/managed/configuration_deployment.go#L422-L451) · [Preservation claim](../../internal/managed/configuration_deployment.go#L69-L83)

**Reproduction.** Provide two replicas of `web`, one running and one stopped, with scale 2. Selecting the service rejected the mixed state. Selecting the project accepted the same inputs and expected two running replicas. The worker starts a service if any previous replica ran. Project-level startup can also follow dependencies of a running service.

**Fix and check.** Reject a mixed group before confirmation unless a per-replica restoration plan exists. Test both scopes and a running service with a stopped dependency. The recorded running and stopped counts must survive recreation or the review must block it.

### RUN-02 · P1 · Go · Verification can accept the wrong count and state for a stopped service

**DONE** Verification rebuilds the full plan independently of readiness filtering. A stopped service must retain the exact configured count, image and stopped state. Go fixtures check missing, extra and running replicas.

[Verification model](../../internal/managed/configuration_deployment.go#L563-L580) · [Expected services](../../internal/managed/readiness.go#L51-L73) · [Final check](../../internal/managed/configuration_scope.go#L137-L164) · [Image comparison](../../internal/managed/deployment.go#L182-L199)

**Reproduction.** Build verification for a previously stopped `web` service configured with two replicas. Return one running container with the expected image from the runtime reader. The project verifier returned success. The verification model sets scale to zero to skip readiness, which also removes the expected count check. Matching image IDs alone cannot prove the desired stopped state.

**Fix and check.** Track desired container count, desired running count and readiness independently. Fail verification for one running replica, missing stopped replicas or extra replicas. Accept exactly the planned stopped containers.

### RUN-03 · P1 · Code · Recreate review omits newly activated services and shows the old image

**DONE** File-backed review lists the resolved services, including newly activated profiles, image references, old and new replica counts and start decisions. The worker uses the same planner to select services to start.

[Preview items](../../internal/managed/configuration_deployment.go#L69-L93) · [Creation and startup](../../internal/managed/configuration_deployment.go#L420-L451) · [Confirmation](../../web/src/RecreateConfirmation.tsx#L157-L179)

**Trigger and impact.** Save a file that adds `worker` and changes `web` from v1 to v2. Open project **Recreate**. The list comes from existing container inspections and shows the current image. The worker creates from the resolved configuration and explicitly starts services that did not previously exist. The operator can approve a list that omits an entire new workload.

**Fix and check.** Build review and execution from the same plan. Show additions, changed image references, scale changes, retained services and planned start state. Compare the reviewed set against the commands for a new service and a newly enabled profile.

### RUN-04 · P2 · Code · A local tag can point to a different image after review

**DONE** Recreate resolves cached IDs and platforms during review and checks the plan again before retaining images or changing containers. A missing image fails review. Update still discovers images by pulling.

[Fingerprint](../../internal/managed/configuration_scope.go#L37-L53) · [Confirmation](../../internal/managed/configuration_deployment.go#L117-L138) · [Image resolution](../../internal/managed/configuration_deployment.go#L537-L560)

**Trigger and impact.** Preview a file-backed **Recreate** using a mutable local tag. Change only the image cached under that tag before execution. The fingerprint covers the files, current containers, operation and service. The worker resolves the candidate image ID later. Both preconditions can still pass for a different candidate. A missing cached image is also discovered only after confirmation.

**Fix and check.** Resolve local image IDs and platforms during Recreate review, include them in the fingerprint and recheck before mutation. Test retagging and eviction. Keep intentional image discovery during Update separate.

### RUN-05 · P2 · Code · “Replacement order” is container ID order

**DONE** The browser lists affected services once, separately from current containers. The plan is stable under reversed runtime ordering. Compose controls the actual startup order.

[Runtime ordering](../../internal/managed/readiness.go#L22-L41) · [Order construction](../../internal/managed/configuration_deployment.go#L69-L85) · [Order display](../../web/src/RecreateConfirmation.tsx#L157-L170)

**Trigger and impact.** Give `web` a dependency on `db` and two replicas with IDs sorting before the database ID. The preview appends a service name per container in ID order, which can read `web → web → db`. Compose controls the actual dependency order. The repeated service names also produce duplicate React keys.

**Fix and check.** Show the dependency plan once per service with replica counts, or label an unordered list as affected services. Reverse the container IDs and verify the review remains stable and accessible.

### RUN-06 · P2 · Code · Removal review omits the forced stop fallback

**DONE** Removal confirmation explains when Docker can force-remove the reviewed container IDs. A stubbed failed stop checks the reported fallback and preservation of shared resources. The browser test checks both messages.

[Dialog](../../web/src/App.tsx#L2072-L2084) · [Engine removal](../../internal/lifecycle/removal.go#L98-L120) · [External updates](External-Updates.md#L39) · [Architecture](Architecture.md#L121)

**Trigger and impact.** When a graceful stop or ordinary removal fails with a live context, Yard can force-remove the specifically confirmed container. The dialog says Yard will stop and remove it. The two developer references disagree about this fallback. The operator learns about the escalation only from the outcome, after the opportunity to shut down cleanly has passed.

**Fix and check.** Explain the fallback and the scope of the confirmed IDs before submission. Align the references. Stub a failed graceful stop and assert that the preview and result communicate the fallback, while shared resources remain protected.

### NET-01 · P1 · Go + Code · Changing the direct web port can leave login pointing at the old origin

**DONE** Changing the Yard web binding now requires an explicit decision about the public URL on both manual and automatic apply. A new origin goes through the existing Compose enrollment workflow. For an unchanged URL, the worker checks the confirmed origin against NoX Login and the resolved services before writing and after recreation. Tests cover callback re-registration and a fresh login followed by an authenticated write directly and through a local proxy.

[Shipped services](../../compose.yaml#L3-L41) · [Network rewrite](../../internal/managed/machine_network.go#L165-L203) · [Network verification](../../internal/managed/machine_network.go#L389-L415) · [Origin check](../../internal/httpapi/server.go#L546-L557) · [Login registration](../../internal/noxlogin/setup.go#L35-L48)

**Evidence.** Resolve the shipped Compose file with `NOX_PUBLIC_URL=http://127.0.0.1:8095`. Apply the network transformation for port 9012 and resolve it again. The published port became 9012 while the application origin remained on 8095. The worker recreates Yard with `--no-deps` and checks ports and health. Direct browser requests from the new port can fail the origin comparison, and the registered login callback still points to the old address. This was a configuration test. An installation behind a proxy with an unchanged public origin has a different requirement.

**Fix and check.** Ask whether the public origin changes, validate the resulting callback and require a supported registration or migration step before switching direct access. Preserve unchanged proxy origins. Verify a fresh login and an authenticated write from the final URL in both deployment modes.

## Automatic updates and recovery

### SCH-01 · P1 · Go · Removing one container disables updates for the whole Compose project

**DONE** Removal disables only the target schedule or its original key. Store tests cover partial and full removal plus standalone replacement lineage.

[Container removal](../../web/src/App.tsx#L1233-L1243) · [Operation target](../../internal/application/service.go#L162-L199) · [Reservation keys](../../internal/jobs/resources.go#L16-L28) · [Schedule update](../../internal/store/schedules.go#L263-L266)

**Reproduction.** Enable a schedule for `compose:sample`. Finish a successful `remove` job targeting `container:child` with `compose:sample` among its reserved resources. The project row became disabled. The project reservation prevents concurrent changes, but is also treated as an identity to remove from scheduling. The remaining services lose their updates.

**Fix and check.** Disable the removed target's schedule and valid standalone aliases only. Keep the parent schedule after removing one member. Test a partial removal, a full project removal and a replaced standalone container with lineage.

### SCH-02 · P1 · Go · A matching name can change Yard's own update setting

**DONE** Only the discovered project and exact running Yard container can synchronize or dispatch self-updates. The application test covers a namesake service, a standalone container, a custom installation name and a changed ID.

[Self classification](../../internal/application/schedules.go#L37-L56) · [Setting mutation](../../internal/application/schedules.go#L146-L165) · [Dispatch](../../internal/application/schedules.go#L196-L212)

**Reproduction.** Supply a healthy project `compose:other` containing a service named `nox-yard`. Enable its schedule through the application service. The independent self-update setting changed to enabled. A project named `nox-yard` also qualifies by name alone. Dispatch then selects the Yard updater for an unrelated project.

**Fix and check.** Match the actual discovered Yard project and container identity at admission and dispatch. Test a namesake service, a namesake standalone container and a legitimate Yard installation under a nondefault project name. Only the installation should change the global setting.

### SCH-03 · P1 · Go · A completed setup service prevents the file-backed automatic Yard update

**DONE** The file worker matches the admitted Yard ID and requires healthy Yard plus the exact declared, successfully exited initializers. Tests reject a failed setup, an extra peer, an unexpected ID and unhealthy Yard.

[Shipped setup](../../compose.yaml#L3-L29) · [Runtime collection](../../internal/managed/readiness.go#L19-L41) · [Updater delegation](../../internal/selfupdate/manager.go#L299-L313) · [Worker check](../../internal/managed/configuration_deployment.go#L334-L342) · [Eligibility](../../internal/managed/configuration_deployment.go#L583-L595)

**Reproduction.** The automatic runtime predicate returned true for one healthy Yard container. Adding the exited, successful `auth-setup` service from the shipped file made it return false. The runtime reader includes exited Compose services. A scheduled file-backed update reaching this guard can therefore pull an image and then skip replacement with a stopped, unstable or protected message. No live release was installed.

**Fix and check.** Identify the real Yard process, recognize declared successful initializers and reject failed or unexpected peers. Exercise the shipped two-service topology with success, failure and a genuinely unhealthy Yard instance.

### SCH-04 · P2 · Go · A standalone schedule can be assessed against a same-name Compose project

**DONE** Standalone assessment and dispatch bypass Compose file controllers. An application fixture checks identity routing and stopped-target rejection.

[Inventory identities](../../internal/inventory/inventory.go#L283-L292) · [Eligibility](../../internal/application/schedules.go#L165-L191) · [Dispatch](../../internal/application/schedules.go#L214-L230) · [Target guard](../../internal/store/schedules.go#L164-L170)

**Evidence.** Supply a stopped standalone container named `demo` and a separate running Compose project named `demo`. With an eligible file controller for the Compose project, the application enabled the standalone schedule and invoked the file update by name. The store checks target identity when admitting the real job, so the expected downstream failure is a skipped occurrence. The probe did not establish a replacement of the wrong workload.

**Fix and check.** Gate file assessment and dispatch on a Compose target ID. Verify a stopped standalone remains ineligible and a running one uses its own Engine identity in a colliding namespace.

### SCH-05 · P2 · Code · Disabling a queued file update does not stop its pull

**DONE** The file worker checks schedule enablement before opening its deployment payload and again before replacement. The disabled-job test finishes without accessing Docker or source files.

[Schedule contract](Project-Schedules.md#L19) · [File worker](../../internal/managed/configuration_deployment.go#L307-L342) · [Enablement check](../../internal/store/schedules.go#L215-L245)

**Trigger and impact.** Admit an automatic file-backed job, disable its schedule, then let its worker start. It retains images and pulls before the first `UpdateCandidate` call checks enablement. Later checks can stop replacement. The registry traffic and local cache changes have already occurred.

**Fix and check.** Check enablement before image preparation and pull, and retain the final pre-replacement check. Gate worker startup in a test and assert zero pulls when disabled before execution.

### SCH-06 · P2 · Go + Code · A successful manual file update can leave the failed image suppressed

**DONE** File updates record candidates for manual retries before the unchanged-image shortcut. The existing candidate and completion tests cover suppression, manual bypass and successful clearing.

[Candidate recording](../../internal/managed/configuration_deployment.go#L326-L349) · [Completion logic](../../internal/store/schedules.go#L263-L278) · [Retry contract](Project-Schedules.md#L17)

**Evidence.** File workers record candidates only for scheduled jobs. After a rolled-back update, the store probe completed a successful manual `update` without a candidate fingerprint. The failed fingerprint remained. A second verified update with the candidate recorded cleared it. A later automatic check can keep reporting a previously failed image after successful manual recovery.

**Fix and check.** Record candidates for manual file updates too. Apply suppression only during automatic admission. Test verified and unchanged manual retries, another failure and a subsequent scheduled check after reopening the store.

### JOB-01 · P1 · Go · An unresolved recovery can fall out of the only visible history

**DONE** History returns all running and unresolved jobs in addition to the 30 most recent completed jobs. A store test inserts 35 newer skipped checks and then acknowledges the original recovery.

[History query](../../internal/store/jobs.go#L242-L260) · [Skipped jobs](../../internal/store/schedules.go#L181-L189) · [History endpoint logic](../../internal/application/jobs.go#L22-L26) · [Recovery controls](../../web/src/OperationHistory.tsx#L55-L114)

**Reproduction.** Finish a manual job with `recovery_required` and add 30 newer skipped occurrences for the same project. The active query returned one unresolved job. The history query returned 30 records and omitted it. The browser searches that limited list for the acknowledgement control. A project can remain reserved with no way to review the blocking record in its drawer.

**Fix and check.** Always return active and recovery records alongside paginated completed history. Deduplicate by job ID. Test more than 30 skips, reopen the drawer and verify the exact blocking record remains visible until reviewed.

### JOB-02 · P2 · Code · An interrupted Compose pull can lose its recovery signal

**DONE** A started Compose helper preserves typed cancellation alongside its sanitized error. An isolated child-process test covers cancellation after startup and failure before launch.

[Compose helper](../../internal/managed/deployment_files.go#L209-L228) · [File pull](../../internal/managed/configuration_pull.go#L39-L45) · [Operation completion](../../internal/application/operations.go#L154-L188) · [Outcome classification](../../internal/application/jobs.go#L70-L86)

**Trigger and impact.** Cancel a synchronous file-backed pull while the Docker command is running. The command wrapper converts the failure to a text-only error. The caller forwards that error without joining `ctx.Err()`. The classifier relies on typed timeout or cancellation errors and may mark an uncertain operation as an ordinary failure, releasing its reservation before helper completion is known.

**Fix and check.** Preserve cancellation internally while keeping the public error sanitized. Simulate cancellation after the helper starts, then verify uncertainty stays reserved until helper state is established. Cover a definite pre-launch failure separately.

## Navigation, actions and settings

### UI-01 · P1 · Browser · Terminal can open a shell on a different container

**DONE** Terminal preserves the requested ID. `smoke-targets.cjs` intercepts WebSockets and checks that stopped and shell-less selections open no connection.

[Preferred target](../../web/src/App.tsx#L1313-L1321) · [Initial selection](../../web/src/TerminalPanel.tsx#L21-L39) · [Socket creation](../../web/src/TerminalPanel.tsx#L70-L89)

**Reproduction.** Open stopped `job-1` in a project that also has running `web-1`. Select **Terminal**. The first WebSocket request targeted `web-1` without an explicit container change. The selector showed the sibling while the drawer still held the original selection. A command typed on arrival would go to the sibling. The test intercepted the socket before any real command ran.

**Fix and check.** Honor an explicit target even when it cannot start a shell. Explain why it is unavailable and require an explicit choice before connecting elsewhere. Assert zero socket attempts for a stopped or shell-less preferred container.

### UI-02 · P2 · Browser · Removing the terminal target strands the panel

**DONE** Terminal and Logs retain missing target IDs, disconnect and offer an explicit choice of surviving containers. The browser test removes the selected ID in both panels.

[Selected ID](../../web/src/TerminalPanel.tsx#L39-L48) · [Early return](../../web/src/TerminalPanel.tsx#L186-L207) · [Logs fallback](../../web/src/LogsPanel.tsx#L73-L74)

**Reproduction.** Open a running container's terminal, then remove that ID from inventory while leaving another running container. The panel said “No containers are available for a terminal” and removed its selector. Logs handle the same missing ID by falling back to the first container, potentially changing the source of the displayed output.

**Fix and check.** Show which target disappeared, disconnect and keep the remaining choices visible. Synchronize selection across Details, Logs and Terminal. Verify removal, replacement under a new ID and a genuinely empty project.

### UI-03 · P2 · Browser · Pull from an external container targets the whole project

**DONE** Container Pull uses the container endpoint, including external Compose members. The browser fixture checks the exact request path.

[Action routing](../../web/src/App.tsx#L1221-L1232) · [Application pull](../../internal/application/operations.go#L137-L188) · [Service pull](../../internal/managed/configuration_pull.go#L14-L44)

**Reproduction.** Open `web-1` in a multi-service external Compose project. Select **Pull** from the container's menu. The browser posted to `/api/projects/compose%3Asample/pull`, allowing sibling images into the operation. The button gives no indication that scope changed. The server already supports a container request that resolves its service.

**Fix and check.** Send the container ID from a container action. If a separate project-wide pull is offered, label it accordingly. Assert request path and pulled references for standalone, external and managed targets.

### UI-04 · P2 · Browser · Restart results appear on the next project

**DONE** The drawer is scoped to the current project. A selection change invalidates late action feedback. A delayed restart is completed while a different drawer is open.

[Shared drawer state](../../web/src/App.tsx#L803-L817) · [Action and maintenance completion](../../web/src/App.tsx#L880-L937)

**Reproduction.** Delay a restart on A by 650 ms. Close A and open B before the response returns. B reported that two containers had restarted, although the request went to A. The target change clears existing feedback, then the old promise updates the reused drawer.

**Fix and check.** Associate feedback and pending state with project, target and request ID. Keep the actual job observable in A's history. Complete A during B's operation and assert it cannot change B's message or clear B's busy state.

### UI-05 · P2 · Browser · Missing or stale inventory still exposes live actions

**DONE** The drawer reports stale inventory, provides Refresh inventory and blocks lifecycle actions on missing or stale targets. Drafts remain available. The browser fixture exercises failure, disappearance and recovery.

[Refresh errors](../../web/src/useProjects.ts#L76-L95) · [Retained selection](../../web/src/App.tsx#L725-L732) · [Missing notice](../../web/src/App.tsx#L1004-L1013) · [Controls](../../web/src/App.tsx#L1134-L1153)

**Reproduction.** Remove the open project from the fixture and refresh. The missing-project warning appeared beside an enabled **Restart**. Separately, return 503 after an initial successful inventory. The dashboard showed an error, but the drawer still offered **Stop** without showing the outage inside it. A backend rejection remains possible.

**Fix and check.** Preserve drafts while distinguishing last-known details from live inventory. Show a refresh action inside the drawer and require fresh target confirmation before a mutation. Test disappearance, a failed refresh and a replacement under the same name.

### UI-06 · P2 · Browser · Settings initialization overwrites a directory typed by the user

**DONE** The directory input waits for its initial value, locks while saving and ignores late responses from earlier drawer openings. A reopen waits for a pending write before reading.

[Settings request](../../web/src/App.tsx#L2207-L2225) · [Directory form](../../web/src/App.tsx#L2410-L2437)

**Reproduction.** Delay the settings response by 500 ms, open **Settings** and type `/typed` immediately. The delayed response replaced the input with `/srv/projects`. The editor is interactive before its initial value is known.

**Fix and check.** Load the baseline before enabling the field or update only a pristine draft. Test typing during a delayed read, editing during save and closing before a response arrives.

### UI-07 · P2 · Browser · A machine status failure discards unsaved settings

**DONE** The settings editor keeps a separate draft and original revision. A failed refresh allows retry without losing edits. A newer revision shows the saved settings for comparison and blocks stale writes until the draft is discarded.

[Status polling](../../web/src/App.tsx#L271-L310) · [Draft synchronization](../../web/src/MachineSettings.tsx#L64-L86)

**Reproduction.** In **MCP & access**, change Yard's port from 8095 to 9102 without saving. Fail the next machine status refresh, then let the following refresh succeed. The input disappeared and returned with 8095. A changed server revision also replaces the draft unconditionally.

**Fix and check.** Keep the last confirmed settings and the operator's draft separate from availability. On recovery or revision change, offer a comparison and require a decision. Test a transient outage and a concurrent edit from a second browser.

### UI-08 · P2 · Browser · Login renewal interrupts an active edit

**DONE** An authenticated renewal check now offers time to save or an explicit decision to discard and renew. The prompt shows server expiry and rechecks after five minutes. Expiration and revocation still close the protected UI.

[Hourly session refresh](../../web/src/App.tsx#L80-L102) · [Return path](../../web/src/App.tsx#L186-L191) · [Renewal signal](../../internal/httpapi/server.go#L484)

**Reproduction.** Edit a Compose file, trigger the hourly refresh and return an authenticated bootstrap response with `renewLogin: true`. The browser navigated directly to `/auth/nox/start?return_to=%2F`. The editor disappeared without a draft decision. The return URL retains the page path but carries no editor state.

**Fix and check.** Coordinate voluntary renewal with unsaved edits while the session is valid. Provide a clear deadline and a safe way to finish or explicitly discard work. Keep mandatory expiration effective and avoid persisting plaintext configuration in browser storage. Test renewal and hard expiration separately.

### UI-09 · P2 · Go + Browser · An unsupported time zone can blank the dashboard

**DONE** Schedule dates fall back to an explicit GMT timestamp when the browser rejects the configured time zone. The schedule remains editable with the server zone visible.

[Location parser](../../internal/schedule/schedule.go#L15) · [Schedule response](../../internal/application/schedules.go#L70) · [Time formatting](../../web/src/ProjectSchedule.tsx#L81-L87) · [Rendering](../../web/src/ProjectSchedule.tsx#L150-L163)

**Reproduction.** Go's schedule location loader accepted `Local`. Replaying an enabled schedule with `timezone: "Local"` and a nonzero `nextAt` in Chrome threw “Invalid time zone specified” and the entire body became empty. The formatter assumes every server location is understood by the browser. The documented IANA default is unaffected.

**Fix and check.** Validate the server's display zone and catch formatting errors. Fall back to an explicitly labeled UTC timestamp while retaining the configured server time in the form. Test an unsupported identifier, `Etc/UTC` and `Europe/Lisbon`.

### UI-10 · P3 · Browser · Sort menu focus disagrees with the selected order

**DONE** Sort focuses the checked option first. `smoke-dashboard.cjs` reopens descending order with the keyboard and presses Enter.

[Focus selector](../../web/src/ProjectBrowser.tsx#L163-L169) · [Menu choices](../../web/src/ProjectBrowser.tsx#L552-L577)

**Reproduction.** Select **Name: Z to A** and reopen the menu. The checked option remained Z to A but keyboard focus went to A to Z. A comma-separated selector returns the first matching node in document order, so the general option wins.

**Fix and check.** Query the checked item first and fall back only when absent. Open with the keyboard in each mode, press Enter and verify the current choice is preserved. Escape should return focus to the trigger.

### UI-11 · P3 · Code · The saved manual order cannot be reselected from Sort

**DONE** Sort offers Manual order when preferences contain an order. The dashboard fixture restores it after reload with a filter active.

[Stored preferences](../../web/src/ProjectBrowser.tsx#L18-L29) · [Manual reorder](../../web/src/ProjectBrowser.tsx#L138-L148) · [Sort menu](../../web/src/ProjectBrowser.tsx#L552-L569)

**Trigger and impact.** Arrange several projects manually, then sort alphabetically. The stored order remains available in preferences, but the menu only offers ascending and descending options. Another drag rebuilds the order from the currently displayed sort.

**Fix and check.** Offer **Manual order** whenever a saved order exists. Verify manual → alphabetical → manual restores the original arrangement after a reload and with a search filter.

### UI-12 · P3 · Browser · Machine settings can look healthy while MCP is unavailable

**DONE** The settings indicator now requires an operational listener for a green dot. It distinguishes an enabled but unavailable listener from disabled access or a failed status read.

[Listener status](../../internal/httpapi/machine.go#L82-L87) · [Navigation indicator](../../web/src/MachineSettings.tsx#L15-L44) · [Settings indicator](../../web/src/MachineSettings.tsx#L194-L214)

**Reproduction.** Return `mcpEnabled: true` and `operational: false`. Navigation reported “MCP unavailable”. Settings showed a green “Enabled” indicator driven solely by the saved preference. The summary gives no sign that the listener is down.

**Fix and check.** Present desired state and observed readiness together, for example “Enabled, listener unavailable”. Use a consistent status across the sidebar and settings, with text independent of color. Cover disabled, starting, operational and unreachable states.

### UI-13 · P2 · Browser · An older Suite response can replace a newer status

**DONE** Initial load, polling and manual Suite refresh share one request sequence. A retry invalidates earlier responses and obtains a fresh deployment revision.

[Refresh paths](../../web/src/SuiteSettings.tsx#L8-L49) · [Retry revision](../../internal/suite/reconcile.go#L170-L191)

**Reproduction.** Delay the first Suite request with a disabled response. Use **Refresh** and immediately return a ready response. The settings section showed a connected Backend, then switched back to disabled when the older request finished. Initial loading, polling and manual refresh issue independent reads. An obsolete deployment revision can also make the next retry fail.

**Fix and check.** Use a single request sequence for all three reads and invalidate older requests after a retry. Complete two requests in reverse order and verify the latest status, message and deployment revision remain visible.

## Logs and export

### LOG-01 · P2 · Browser · A rejected live log request stays on “Connecting…”

**DONE** A closed EventSource reports Disconnected and allows a new request. `smoke-targets.cjs` covers 503, 404, manual reconnect and a normal stream end.

[HTTP failures](../../internal/httpapi/logs.go#L20-L40) · [Unavailable driver](../../internal/inventory/logs.go#L43-L54) · [EventSource state](../../web/src/LogsPanel.tsx#L185-L236)

**Reproduction.** Return HTTP 503 before the event stream opens. Chrome closed the EventSource and the panel stayed on “Connecting…” without an error. The handler ignores `CLOSED`. The real endpoint can return 503 when the logging driver offers no logs or 404 when a container disappears.

**Fix and check.** Distinguish an intentional close, a retryable interruption and a failed initial connection. Show a terminal error with a working retry. Cover HTTP 404, HTTP 503, normal end of stream and a successful reconnect.

### LOG-02 · P2 · Browser · A failed history query leaves the previous range exportable

**DONE** Changing the loaded range clears stale output, pagination and export state. Bounds are committed with successful responses. A failed page turn keeps the previous page in its original interval.

[Request state](../../web/src/LogsPanel.tsx#L265-L301) · [Page controls](../../web/src/LogsPanel.tsx#L385-L432) · [Export](../../web/src/LogsPanel.tsx#L563-L575)

**Reproduction.** Load a page with a next cursor, switch to **Last hour** and fail the new request. An error appeared, but the old lines, **Next page** and **Export log** stayed active. Bounds had changed before success while the page and cursor still belonged to the old request. An operator could export the wrong time interval.

**Fix and check.** Commit bounds, container, lines and cursor stack together on success. If previous results remain visible, label their actual range and disable conflicting actions. Test failure during a range change, an initial history failure from live mode and a failed page turn.

### LOG-03 · P3 · Browser · Reconnect does nothing in history mode

**DONE** Reconnect is a live-only action. Returning to live output restores the previous follow setting. The fixture checks the request count and checkbox.

[Stream effect](../../web/src/LogsPanel.tsx#L185-L193) · [Reconnect](../../web/src/LogsPanel.tsx#L331-L339) · [Live mode](../../web/src/LogsPanel.tsx#L385-L398)

**Reproduction.** Load history and press **Reconnect logs**. The live request count did not change. The button increments a retry counter but the stream effect immediately exits in history mode. Returning via **Live logs** also left **Follow output** unchecked even when it had been enabled on entry.

**Fix and check.** Hide the live reconnect action during history or make its transition explicit. Remember the previous follow preference. Assert the exact request count and follow state on return from history.

### LOG-04 · P2 · Browser · Search misses visible text across a log fragment

**DONE** Search and rendering join consecutive fragments from the same stream. A browser check covers a split Unicode match, a real newline and a change of stream.

[Fragment encoder](../../internal/inventory/logs.go#L148-L195) · [Search](../../web/src/LogsPanel.tsx#L116-L140) · [Rendering](../../web/src/LogsPanel.tsx#L517-L537)

**Reproduction.** Return `audit-fi` with `lineEnd: false` followed by `xture` as its continuation. The display showed `audit-fixture` but searching that exact text produced zero highlights. The renderer joins fragments visually while search processes each event separately. Docker log lines can be split at the 64 KiB transport boundary.

**Fix and check.** Search logical lines and map matched ranges back to their fragments. Cover a match crossing a split, multibyte text, an actual newline and distinct output streams.

### LOG-05 · P2 · Go · A backward timestamp can drop or repeat history records

**DONE** History checks timestamp order before pagination, including the lookahead record, and reports unreliable pagination on a backward step. Tests cover both sides of the page boundary and repeated equal timestamps.

[Cursor and boundary counts](../../internal/inventory/log_history.go#L35-L115)

**Reproduction.** Feed the log reader 1,000 records stamped `01:55:00Z` followed by a record stamped `01:54:50Z`. The first page filled and the next was empty despite the fixture returning the entire stream. In a second fixture, placing the earlier record at the end of page one caused 999 records to repeat on page two. The cursor assumes monotonic timestamps and retains counts only for the last timestamp.

**Fix and check.** Detect timestamp regression across the requested window. Use a stable source position if available or report that reliable pagination is unavailable. Test both boundary positions, repeated equal timestamps and a backward host clock adjustment. This is separate from local daylight saving time.

### LOG-06 · P2 · Code · Same-name projects share the export directory and last-export state

**DONE** Storage now derives a subdirectory from the verified project ID. Compose and standalone snapshots and their last-export times are isolated. Earlier files remain under the parent `logs` folder without guessing their source.

[Inventory identity](../../internal/inventory/inventory.go#L283-L292) · [Export routing](../../internal/application/log_export.go#L24-L57) · [Host path](../../internal/managed/log_export.go#L34-L54)

**Trigger and impact.** Create a standalone container `demo` and a separate Compose project `demo` whose member containers have distinct names. Inventory separates them by ID. Export validates membership but forwards only the display name to storage. Both use `BASE/demo/logs` and report the same last export, which makes the origin of a diagnostic file ambiguous.

**Fix and check.** Disambiguate collisions with a stable project identity or require a distinct export destination for the colliding target. Preserve access to existing exports. Verify each target sees its own status and clearly attributable files.

### LOG-07 · P3 · Go · The last export can move backward during the repeated local hour

**DONE** Export status compares the actual filesystem modification instants, with filename sequence as a tie-breaker. The Go test sets two distinct UTC instants in a repeated local hour.

[Local timestamp](../../internal/managed/log_export.go#L39-L54) · [Filename selection](../../internal/logexport/files.go#L132-L166)

**Reproduction.** Write `2026-10-25-01-55` and then `2026-10-25-01-05` in the same project, simulating a clock falling back. Reading status returned the first filename. The name encodes local minutes without an offset. Numeric suffixes distinguish equal minutes but cannot establish order between two different minutes in a repeated hour.

**Fix and check.** Retain an unambiguous creation instant or sequence for ordering and use local time only for display. Verify both exports survive, the second is shown as newest and existing names remain readable.

### LOG-08 · P2 · Code · Every live event copies and rescans the retained buffer

**DONE** The live buffer evicts by accumulated byte cost and publishes changed blocks once per frame. Search reuses unchanged blocks, the viewport renders a limited row range and export still uses the full retained text. The 80,000-line browser fixture checks scrolling, distant matches, eviction and exact export content.

[Window management](../../web/src/LogsPanel.tsx#L16-L35) · [Event ingestion](../../web/src/LogsPanel.tsx#L197-L212) · [Search and render](../../web/src/LogsPanel.tsx#L116-L140)

**Trigger and impact.** Follow a busy container emitting many short lines. Each event copies the array, walks backward over the retained window and slices another array. New line state also invalidates the search projection. The byte limit bounds retained memory but permits tens of thousands of small events. This is an algorithmic performance risk. No production latency was measured.

**Fix and check.** Maintain a running byte count and evict incrementally. Batch updates per frame and render the visible range. Benchmark a sustained short-line stream with search on and off, checking input responsiveness, bounded memory and unchanged export content.

## Validation notes

### Checks on the reviewed revision

The local environment was macOS on Apple silicon with Go 1.27.3, Node.js 26.13.1, Docker Compose 5.8.1 and Chrome. The repository checks below passed unless a skip or warning is listed.

| Check                                                                                                                             | Result                                                                                                |
| --------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| `go test -count=1 ./...` and `go test -race -count=1 ./...`                                                                       | Passed for the default package set. Integration cases requiring external fixtures remain conditional. |
| `go vet ./...` and `gofmt -l` on tracked Go files                                                                                 | No diagnostics or unformatted Go files.                                                               |
| `npm --prefix web run check:code`                                                                                                 | Format, lint and type checks passed.                                                                  |
| `npm --prefix web run build`                                                                                                      | Build succeeded. Vite warned about the 711.66 kB minified JavaScript chunk.                           |
| `npm --prefix web test`                                                                                                           | All 10 repository browser scenarios passed.                                                           |
| `node --test scripts/release.test.mjs scripts/ci-policy.test.mjs scripts/browser-fixtures.test.mjs scripts/format-files.test.mjs` | 189 passed.                                                                                           |
| `python3 -m unittest discover -s scripts -p 'test_*.py'`                                                                          | 18 passed. Three native Linux Docker cleanup checks were skipped on macOS.                            |
| `docker compose config --quiet` with example values for `NOX_PUBLIC_URL` and `NOX_AUTH_PUBLIC_URL`                                | The shipped Compose file resolved successfully.                                                       |

The bundle warning is a measurement to track separately from the 64 findings. [App.tsx](../../web/src/App.tsx#L52) imports the [terminal and xterm dependencies](../../web/src/TerminalPanel.tsx#L1-L4) on initial load. Measure first-load cost on a throttled device before deciding whether to defer the terminal code.

### Additional checks and limits

- The browser checks used the production build, fresh Chrome contexts and intercepted requests. Cases included delayed, failed and out-of-order responses, container disappearance, project switching, editor conflicts, file uploads, session renewal, terminal selection, history and settings. The narrow layout check used 320 × 640 with long service and project names. It found no off-screen controls in the panels checked. Real touch hardware, screen readers and other browser engines remain unverified.
- Temporary Go tests used overlays outside the repository. They exercised local Compose resolution, temporary SQLite databases, the actual store and application functions, a simulated job launcher, synthetic container inspections and controlled log streams. Results reported above describe the observed calls. The temporary probes are not part of the checked-in regression suite.
- No live workload was removed, restarted or upgraded. Host-file changes, independent worker crashes, forced rollback, real registry pulls, a complete NoX Login round trip and a live Suite Backend were outside this run. The [isolated Docker acceptance procedures](Development.md#explicit-durable-job-acceptance) are the next place to validate the proposed failure cases.
- Coverage is bounded by the reviewed revision, paths and fixtures. A passing default suite does not establish that the remaining workflows are defect-free.

### Original regression priorities

| First test to add                                                         | Required observation                                                                                                   |
| ------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| Two editors plus a delayed save and refresh                               | A stale token never overwrites a host edit. Text entered after submission remains dirty.                               |
| One reviewed file manifest from creation through Sync                     | Primary bytes, ordered interpolation files, intended service images and every planned deletion match the confirmation. |
| A project containing two replicas, a stopped dependency and a new service | The review identifies each affected service and verification catches any deviation in count, image or running state.   |
| A stopped target and a running sibling                                    | No shell opens until a specific eligible container is chosen. A container Pull keeps its selected scope.               |
| Scheduled Yard update with a completed initializer                        | The healthy installation proceeds, a disabled schedule performs no pull and a failed initializer blocks the update.    |
| A recovery record followed by 30 skipped checks                           | Recovery remains visible and the operation stays blocked until explicit acknowledgement.                               |
| A failed history refresh after a successful page                          | The visible interval, exported lines and pagination all belong to the same successful query.                           |
