# Acceptance catalog

The acceptance catalog is the list of observable behaviors flutree must keep,
written as Given/When/Then cases with stable IDs (`INS-01`, `LNK-17`, `INV-03`,
`E2E-02`, ...). This page maps every ID to the tests that check it and says how
far each case is covered, so people and agents can see what is proven, what is
partial and what still needs work.

Tags: `[2.3.0]` existing behavior (regression), `[H1]`..`[H5]` specified in the
gaps document, `[NEW]` not specified yet, untagged cases are extra checks.

Status values: `covered` (a test asserts the case), `partial` (part of the case
is asserted, the note says what is not), `untested`, `missing` (the behavior does
not exist yet and is wanted), `needs decision` (catalog and documented behavior
disagree, or the behavior is not specified yet). When in doubt a case is marked
`untested`, never `covered`.

## Fixtures

- F-SINGLE: root repository only.
- F-DIRECT: root depends directly on A and B (git dependencies).
- F-HUB: root depends only on HUB; HUB depends on A and B; A depends on HUB; B is a leaf.
- F-SUBDIR: one repository with `pkg_a/` and `pkg_b/` and no root pubspec.
- F-CYCLE: A and B reach each other through HUB.
- F-CASE: root on `Feature/ABC-1/x`, packages on `feature/abc-1/x`.
- F-MANUAL: root with hand-written git overrides (with comments) for workspace packages.
- F-NET: failing origin URL (closed port or an HTTP 403 stub).
- F-SDK: fake `fvm`/`puro` on `PATH` that rewrite `.fvmrc`.
- F-MCP: client configs (Claude, Codex TOML, Cursor, VS Code, Gemini, OpenCode) with other servers, comments, custom key order and a flutree entry pointing to a deleted versioned path.
- F-SYMLINK: temporary root reached through a symlink.

## How to run

```sh
go test ./integration -run TestACC_   # tests written for the catalog
go test ./...                         # everything
LC_ALL=C go test ./...
./scripts/e2e.sh
```

New acceptance tests are named `TestACC_<ID>_<Behavior>` (for example
`TestACC_LNK17_SurgicalYAMLKeepsEveryByteOutsideTheBlock`) and live in
`integration/acceptance_*_test.go`. Existing tests keep their names; this page
is the map. Update it in the same change whenever you add, rename or remove a
test that covers a catalog ID.

## Needs a decision

These cases cannot be automated until the expected behavior is chosen.

- Every remaining `[NEW]` case: INS-11, VER-05, CMP-07, ROB-10. The other `[NEW]` cases (JON-01..06, ADD-02, RMV-01/02, SYN-01..04, STA-06, PSH-01..04) were decided and are `covered` in the table below with their `TestACC_*` tests.

## Status by ID

### Invariants

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| INV-01 | untagged | covered | `TestCreateLinkAndCompleteLeaveEveryRepoCleanExceptTheManagedBlock` in `integration/clean_status_e2e_test.go`<br>`TestProfileCommandsNeverTouchTheProductRepositories` in `integration/clean_status_e2e_test.go` | Not asserted after every command. |
| INV-02 | untagged | untested |  |  |
| INV-03 | untagged | partial | `TestBugJSONErrorCodeMatchesExitCode` in `integration/bugs_e2e_test.go`<br>`TestE2EJSONOutputIsTheOnlyStdoutContent` in `integration/workflow_e2e_test.go` | Not asserted for every command. |
| INV-04 | untagged | covered | `TestACC_MCP01_EveryMutatingToolNeedsConfirmationAndChangesNothingWithoutIt` in `integration/acceptance_lifecycle_test.go`<br>`TestPruneDryRunAndNoTerminalChangeNothing` in `integration/cleanup_e2e_test.go`<br>`TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes` in `integration/acceptance_noninteractive_test.go` | CLI-wide table: every writing command without `--yes` in non-interactive mode prints the plan, changes nothing and exits 4. |
| INV-05 | untagged | partial | `TestLinkRemoteRelinkIsIdempotent` in `integration/link_remote_e2e_test.go` | `config show` on a fresh HOME writes a scaffold file. |
| INV-06 | untagged | partial | `TestStateFetchFailureIsATypedErrorNamingTheRepoAndTheRemote` in `integration/state_e2e_test.go`<br>`TestVerifyRemoteReportsNetworkFailures` in `integration/verify_remote_e2e_test.go` | Not asserted for every network command. |
| INV-07 | untagged | partial | `TestVerifyRemoteInterruptRemovesTheCopyAndLeavesTheWorkspaceUntouched` in `integration/verify_remote_e2e_test.go` | verify-remote only; create/link-remote SIGINT untested. |
| INV-08 | untagged | partial | `TestACC_CRT13_EnvAndCopyRootFilesAreCopiedAndTheirValuesNeverPrinted` in `integration/acceptance_setup_test.go`<br>`TestStateFetchErrorRedactsRemoteCredentials` in `integration/state_e2e_test.go` | Stack traces not asserted. |

### 1 Installation and MCP

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| INS-01 | [2.3.0] | covered | `TestACC_INS01_ScoopLayoutWritesTheShimNeverTheVersionDirectory` in `integration/acceptance_setup_test.go`<br>`TestStablePathInstallWritesShimNotCellar` in `integration/mcp_stable_path_e2e_test.go` | Homebrew Cellar path in the existing test, scoop layout in the ACC test. |
| INS-02 | [2.3.0] | covered | `TestMCPInstallRepairRewritesVersionedEntryWithDiffAndBackup` in `integration/mcp_repair_e2e_test.go`<br>`TestMCPInstallRepairKeepsEntryMissingFromOtherClients` in `integration/mcp_repair_e2e_test.go` |  |
| INS-03 | [H5] | covered | `TestACC_INS03_RepairKeepsEveryByteOutsideTheFlutreeEntry` in `integration/acceptance_setup_test.go`<br>`TestMCPInstallRepairKeepsEveryOtherByteOfTheConfig` in `integration/mcp_repair_e2e_test.go` | ACC test walks Claude, Codex TOML, Cursor, VS Code, Gemini and OpenCode. |
| INS-04 | untagged | covered | `TestMCPInstallRepairDryRunWritesNothing` in `integration/mcp_repair_e2e_test.go` |  |
| INS-05 | [NEW] | covered | `TestACC_INS05_RepairAppliesWithoutConfirmationAndReportsFilesAndBackups` in `integration/acceptance_decisions_test.go`<br>`TestACC_INS05_HelpExplainsRepairAppliesWithoutAsking` in `integration/acceptance_decisions_test.go` | Decision: `--repair` applies without a terminal or confirmation flag (it is the explicit order) and always reports each changed file and its backup (text and `--json`); documented in `mcp install --help`, docs/mcp.md and docs/usage.md, with the difference from `mcp doctor --fix`. |
| INS-06 | untagged | partial | `TestMCPInstallRepairNothingToDo` in `integration/mcp_repair_e2e_test.go` | Exit code and no-write checked by name; absence of a backup file not asserted separately. |
| INS-07 | untagged | partial | `TestMCPInstallRepairReportsAnUnreadableConfig` in `integration/mcp_repair_e2e_test.go` | Typed error per file; "others repaired, exit non-zero together" not asserted. |
| INS-08 | untagged | partial | `TestMCPInstallNewClientsNotInstalledWhenNotDetected` in `integration/mcp_install_e2e_test.go` | Covers the newer clients only. |
| INS-09 | untagged | covered | `TestMCPDoctorBrokenCommandPathFails` in `integration/mcp_install_e2e_test.go`<br>`TestStablePathDoctorFixRepairsDeletedVersionedPath` in `integration/mcp_stable_path_e2e_test.go` |  |
| INS-10 | untagged | partial | `TestE2EMCPListsToolsResourcesAndTemplate` in `integration/mcp_server_e2e_test.go`<br>`TestGetVersion_ReturnsVersion` in `internal/infra/mcp/tools_test.go`<br>`TestBuildServerRegistersExactlyTheExpectedTools` in `internal/infra/mcp/server_test.go`<br>`TestEveryToolIsMentionedInTheInstructionsAndTheGuide` in `internal/infra/mcp/server_test.go` | Every registered tool is named in the instructions and in `flutree://guide`; get_version == flutree --version is still not asserted. |
| INS-11 | [NEW] | needs decision |  | [NEW] stale-config warning on the first command is not specified. |

### 2 Config and profiles

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| CFG-01 | [2.3.0] | covered | `TestACC_CFG01_ConfigShowOriginOnAFreshHomeReportsEveryKeyAsDefault` in `integration/acceptance_setup_test.go` | `config show` writes an empty `.flutree_config.json` on a fresh HOME (INV-05 note). |
| CFG-02 | [2.3.0] | covered | `TestACC_CFG02_PrecedenceFlagThenUserThenProfileThenDefault` in `integration/acceptance_setup_test.go`<br>`TestPrecedenceFlagsThenUserSectionThenProfile` in `integration/profile_e2e_test.go` | Documented order: flag > project > profile > global > default. |
| CFG-03 | untagged | partial | `TestProjectConfigSetRejectsInvalidValuesWithoutWritingThem` in `integration/project_config_e2e_test.go`<br>`TestE2EConfigWorkspaceGenerateRejectsNonBoolean` in `integration/workspace_config_e2e_test.go` | Rejection and unchanged config covered; "lists allowed values" asserted only for some keys. |
| CFG-04 | untagged | partial | `TestProfileListShowExportRemove` in `integration/profile_e2e_test.go`<br>`TestProfileJSONDocumentsAreVersioned` in `integration/profile_e2e_test.go` | Export and versioned schema covered; export then import round trip not asserted. |
| CFG-05 | untagged | partial | `TestProfileImportAsksAndRefusesWithoutAYesOrATerminal` in `integration/profile_e2e_test.go` | Refusal without --yes/terminal; an interactive decline is not driven. |
| CFG-06 | untagged | partial | `TestProfileImportRejectsInvalidFilesWithoutWriting` in `integration/profile_e2e_test.go` | Invalid files rejected without writing; unknown schema/version case not singled out. |
| CFG-07 | untagged | covered | `TestProfileSyncFetchFailureIsTypedAndLeavesTheProfileUnchanged` in `integration/profile_e2e_test.go`<br>`TestMCPSyncProfileFailureIsTypedAndLeavesTheProfileUnchanged` in `integration/profile_e2e_test.go` |  |
| CFG-08 | untagged | untested |  |  |
| CFG-09 | untagged | covered | `TestProfilesAreKeyedByNormalizedOriginAndFallBackToThePackageName` in `integration/profile_e2e_test.go`<br>`TestCreateAppliesTheMatchingProfileAndReportsIt` in `integration/profile_e2e_test.go` |  |
| CFG-10 | untagged | untested |  |  |
| CFG-11 | untagged | untested |  |  |
| CFG-12 | [2.3.0] | covered | `TestRepoLevelFlutreeYamlAndProfileFilesAreIgnored` in `integration/profile_e2e_test.go`<br>`TestProjectConfigRepoFlutreeYAMLIsIgnored` in `integration/project_config_e2e_test.go` |  |
| CFG-13 | [2.5.0] | covered | `TestACC_CFG13_TemplateWithTicketAndDescKeepsTheTicketCaseOnTheBranchOnly` in `integration/acceptance_branch_template_test.go`<br>`TestACC_CFG13_TemplateFlagWorksWithoutAnyConfigAndExplicitNameStaysTheFolder` in `integration/acceptance_branch_template_test.go`<br>`TestACC_CFG13_AMissingPlaceholderValueIsAnInputErrorNamingTheFlag` in `integration/acceptance_branch_template_test.go`<br>`TestACC_CFG13_DefaultAndOldNameTemplatesAreUnchanged` in `integration/acceptance_branch_template_test.go`<br>`TestACC_CFG13_ProfileRoundTripKeepsBranchPatternAndTemplate` in `integration/acceptance_branch_template_test.go`<br>`TestACC_CFG13_MCPPlanCreateAndCreateWorkspaceExpandTheTemplate` in `integration/acceptance_branch_template_test.go` | `branch_template` with `{ticket}` (verbatim), `{name}` and `{desc}` (slugs); `create --ticket ABC-123 --desc "refactor taxes"` gives `feature/ABC-123/refactor-taxes`; folder stays lowercase; a missing value names its flag. I4. |
| CFG-14 | [2.5.0] | covered | `TestACC_CFG14_TemplateValidationAcceptsTheNewPlaceholdersAndRejectsUnknownOnes` in `integration/acceptance_branch_template_test.go` | Templates need at least one placeholder, unknown ones are refused; `branch_pattern` must be a valid regular expression. I4. |

### 3 Discovery

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| DSC-01 | [2.3.0] | covered | `TestE2EMCPDiscoverReposAndInspectAndBranches` in `integration/mcp_server_e2e_test.go` |  |
| DSC-02 | [H2] | covered | `TestACC_DSC02_SubdirRepositoryListsEveryPackageAsRepoColonSubpath` in `integration/acceptance_setup_test.go`<br>`TestCreateWithoutASubpathListsTheCandidatesAndCreatesNothing` in `integration/subpath_e2e_test.go` |  |
| DSC-03 | untagged | untested |  |  |
| DSC-04 | untagged | partial | `TestInspectRepoReportsPathDependenciesAndPins` in `internal/app/workspace_status_test.go` | Hub candidate not asserted. |
| DSC-05 | untagged | untested |  |  |
| DSC-06 | untagged | untested |  |  |

### 4 Plan and create

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| CRT-01 | [2.3.0] | covered | `TestE2EMCPPlanCreateHasNoSideEffects` in `integration/mcp_server_e2e_test.go`<br>`TestACC_CRT01_CreateDryRunPrintsThePlanAndWritesNothing` in `integration/acceptance_noninteractive_test.go` | `create --dry-run` too: same plan as `--non-interactive`, exit 0, nothing written. |
| CRT-02 | [2.3.0] | covered | `TestACC_CRT02_SingleRepoCreateMakesWorktreeBranchRegistryAndWorkspaceFileButNoOverrides` in `integration/acceptance_setup_test.go` |  |
| CRT-03 | [2.3.0] | covered | `TestE2EPackageOverridesRealDartResolvesFromWorktrees` in `integration/package_overrides_e2e_test.go`<br>`TestE2ERealDartResolvesMultiRepoWorkspace` in `integration/overrides_e2e_test.go` |  |
| CRT-04 | [2.3.0] | covered | `TestACC_CRT04_HubWorkspaceRootResolvesPackagesFromTheWorktreesThoughReachedViaTheHub` in `integration/acceptance_setup_test.go` |  |
| CRT-05 | [H2] | partial | `TestCreateWithSubpathMembersMakesOneWorktreeForTheRepository` in `integration/subpath_e2e_test.go` | One worktree, several members; overrides subpath asserted partly. |
| CRT-06 | [2.3.0] | partial | `TestRepoPathPackageBaseAcceptsTagAndSHA` in `integration/repo_paths_e2e_test.go` | Tag and SHA bases covered; "each worktree starts from its base" per repo not asserted for all. |
| CRT-07 | [2.3.0] | partial | `TestACC_CRT07_SyncBranchesFromOriginBaseAndFastForwardsTheLocalBaseWhenSafe` in `integration/acceptance_setup_test.go`<br>`TestACC_CRT07_LocalBaseIsSkippedWithAReasonAndNeverRewritten` in `integration/acceptance_setup_test.go` | Local ahead-only case untested. |
| CRT-08 | untagged | partial | `TestStateCreateWithSyncSurfacesAnUnreachableOrigin` in `integration/state_e2e_test.go` | Failure on the second repo with nothing created is not asserted. |
| CRT-09 | untagged | untested |  |  |
| CRT-10 | untagged | untested |  |  |
| CRT-11 | untagged | covered | `TestACC_CRT11_BranchCheckedOutInAnotherWorktreeNamesItAndCreatesNothing` in `integration/acceptance_crt11_test.go` | The error names the worktree; nothing is created. |
| CRT-12 | untagged | partial | `TestBugFailedCreateRemovesItsContainer` in `integration/bugs_e2e_test.go`<br>`TestRepoPathFailedCreateDeletesOnlyBranchesItCreated` in `integration/repo_paths_e2e_test.go` | Failure on the Nth repo with registry entry rollback not asserted. |
| CRT-13 | [2.3.0] | covered | `TestACC_CRT13_EnvAndCopyRootFilesAreCopiedAndTheirValuesNeverPrinted` in `integration/acceptance_setup_test.go` |  |
| CRT-14 | [2.3.0] | covered | `TestSideEffectsFvmRewriteOfSameVersionIsRestored` in `integration/side_effects_e2e_test.go`<br>`TestSideEffectsRealVersionChangeIsKeptAndWarned` in `integration/side_effects_e2e_test.go`<br>`TestSideEffectsAlreadyPinnedSkipsTheManager` in `integration/side_effects_e2e_test.go` |  |
| CRT-15 | untagged | partial | `TestE2ESDKManagerPreference` in `integration/sdk_e2e_test.go`<br>`TestE2ESDKSetupFailureKeepsWorkspaceAndReportsIt` in `integration/sdk_e2e_test.go` | sdk.manager=none not singled out. |
| CRT-16 | [2.3.0] | covered | `TestSideEffectsPostCreateDirtyReportsUnignoredFiles` in `integration/side_effects_e2e_test.go` |  |
| CRT-17 | [2.3.0] | covered | `TestE2ECreateWorkspaceFileFollowsConfigAndFlags` in `integration/workspace_config_e2e_test.go`<br>`TestE2EConfigWorkspaceGenerateRoundTrip` in `integration/workspace_config_e2e_test.go` |  |
| CRT-18 | [2.3.0] | covered | `TestE2ECreateCarriesRootPubspecDependencyOverrides` in `integration/overrides_e2e_test.go`<br>`TestE2EGraphRootPathDepsOutsideWorkspaceAreRebased` in `integration/graph_e2e_test.go` |  |
| CRT-19 | untagged | untested |  |  |
| CRT-20 | untagged | untested |  | SIGINT is tested for verify-remote only. |
| CRT-21 | [2.5.0] | covered | `TestACC_CRT21_PatternRefusesANonMatchingBranchInCreateAndShowsThePattern` in `integration/acceptance_branch_template_test.go` | `create` refuses a branch outside `branch_pattern` (exit 2, pattern shown, nothing created). I4. |
| CRT-22 | [2.5.0] | covered | `TestACC_CRT22_PatternRefusesANonMatchingBranchInFromExisting` in `integration/acceptance_branch_template_test.go` | Same refusal for `create --from-existing`. I4. |
| CRT-23 | [2.5.0] | covered | `TestACC_CRT23_PatternRefusesANonMatchingBranchInAddRepo` in `integration/acceptance_branch_template_test.go` | Same refusal for `add-repo`. I4. |
| CRT-24 | [2.5.0] | covered | `TestACC_CRT24_MixedCaseBranchSurvivesCreateLinkRemoteAndPushDryRun` in `integration/acceptance_branch_template_test.go` | A mixed-case branch is used verbatim by `create`, in `link-remote` block refs and in `push --dry-run`. I4. |
| CRT-25 | [NEW] | covered | `TestGapsJ1DryRunNeverPrompts` in `integration/acceptance_gaps25_create_test.go`<br>`TestGapsJ1DryRunMissingValueNamesFlag` in `integration/acceptance_gaps25_create_test.go` | `create --dry-run` never prompts; detected defaults are marked; nothing detectable is exit 2 naming the flag. J1. |
| CRT-26 | [NEW] | covered | `TestGapsJ2RootBaseDetected` in `integration/acceptance_gaps25_create_test.go`<br>`TestGapsJ2RootBaseRefusedAtPlanTime` in `integration/acceptance_gaps25_create_test.go` | Root base detected like package bases; refused at plan time when missing. J2. |
| CRT-27 | [NEW] | covered | `TestGapsK1RefPathCaseCollisionRefusedAtPlanTime` in `integration/acceptance_gaps251_test.go`<br>`TestGapsK1RefPathCaseCollisionWarnsWhenCaseSensitive` in `integration/acceptance_gaps251_test.go`<br>`TestGapsK1ForcedCollisionNeverLeavesAnUnbornHead` in `integration/acceptance_gaps251_test.go` (case-insensitive volume only)<br>`TestApplyRollsBackAWorktreeWhoseHeadDoesNotResolve` in `internal/app/head_check_test.go`<br>`TestRefCaseCollisions` and `TestRefCaseCollisionsPreferTheExactLocalDirectory` in `internal/domain/ref_case_test.go`<br>`TestGapsL1OnlyLocalRefPathsCanBlockCreate` and `TestGapsL1CollisionReportIsBoundedWithManyMixedCaseRefs` in `integration/acceptance_gaps252_test.go` | Local ref path case collisions (packed or loose): exit 2 on core.ignorecase=true, warning otherwise. Remote-tracking refs never block creation; exact local directory spelling wins; CLI and MCP reports name at most five refs and suggest a local spelling. Post-create HEAD check rolls back. |
| CRT-28 | [NEW] | covered | `TestGapsK3StrayOriginBranchKeepsTheBaseAName` in `integration/acceptance_gaps251_test.go`<br>`TestGapsK3RecordedRemoteBaseIsNormalized` in `integration/acceptance_gaps251_test.go`<br>`TestNormalizeBaseBranch` in `internal/domain/base_branch_test.go` | Stray local origin/develop: base recorded as develop, create warns, sync/status/push --dry-run work; recorded remotes/origin/ or origin/ bases normalized on read. |
| CRT-29 | [NEW] | covered | `TestGapsK4StaleLocalBaseIsWarned` in `integration/acceptance_gaps251_test.go`<br>`TestGapsK4BaseSourceOriginStartsFromOrigin` in `integration/acceptance_gaps251_test.go` | Local base behind origin/<base> warned per repository (--sync-with-remote, flutree sync <ws> --ff-only); create.base_source=origin starts from refs/remotes/origin/<base>, source repositories never move. |

### 5 Join or restore existing ticket [NEW]

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| JON-01 | untagged | covered | `TestACC_JON01_CreateFromExistingTracksOriginBranchesWithoutNewBranches` in `integration/acceptance_join_test.go`<br>`TestE2EMCPFromExistingPlansAndJoinsAnExistingTicket` in `integration/mcp_server_e2e_test.go` | `create --from-existing` (MCP `from_existing`). |
| JON-02 | untagged | covered | `TestACC_JON02_PlanShowsExistingVersusNewPerRepoAndAsksBeforeCreating` in `integration/acceptance_join_test.go` | `create --from-existing` (MCP `from_existing`). |
| JON-03 | untagged | covered | `TestACC_JON03_DivergedLocalBranchIsRefusedWithAheadAndBehind` in `integration/acceptance_join_test.go`<br>`TestE2EMCPFromExistingDivergedIsAPreconditionErrorWithDetails` in `integration/mcp_server_e2e_test.go` | `create --from-existing` (MCP `from_existing`). |
| JON-04 | untagged | covered | `TestACC_JON04_CaseInsensitiveMatchUsesAndReportsTheRealBranchNames` in `integration/acceptance_join_test.go`<br>`TestACC_JON04_TwoNamesDifferingOnlyByCaseAreAnError` in `integration/acceptance_join_test.go` | `create --from-existing` (MCP `from_existing`). |
| JON-05 | untagged | covered | `TestACC_JON05_RecreatingAfterCompleteLosesNoLocalWork` in `integration/acceptance_join_test.go`<br>`TestACC_JON05_BehindLocalBranchFastForwardsAndNeverResets` in `integration/acceptance_join_test.go` | `create --from-existing` (MCP `from_existing`). |
| JON-06 | untagged | covered | `TestACC_JON06_PushedManagedBlockMarksTheNewWorkspaceLinked` in `integration/acceptance_join_test.go` | `create --from-existing` (MCP `from_existing`). |
| JON-07 | untagged | covered | `TestACC_JON07_CaseVariantsAtTheSameCommitResolveAsOneBranch` in `integration/acceptance_case_variants_test.go`<br>`TestACC_JON07_OnlyOriginVariantsAtOneCommitCreateTheLocalBranchWithTheRealSpelling` in `integration/acceptance_case_variants_test.go`<br>`TestInspectBranchCaseVariantsAtOneCommitResolveAsOneBranchEvenWhenRefsCollideOnDisk` in `internal/infra/git/join_test.go`<br>`TestInspectBranchKeepsTheRemotesRealSpellingForTheUpstream` in `internal/infra/git/join_test.go`<br>`TestInspectBranchExactRefusesAnOriginSpellingThatCollidesWithALocalBranchOnACaseInsensitiveRepo` in `internal/infra/git/join_test.go` | [gaps-2-4 I1] Case variants at one commit are one branch (`case_variants`, `resolution: same_commit`); refs colliding on disk run on every OS; the two-spellings-on-origin test skips on case-insensitive volumes. On a case-insensitive repo (`core.ignorecase`) an origin spelling colliding with a local branch is refused at plan time. |
| JON-08 | untagged | covered | `TestACC_JON08_CaseVariantsAtDifferentCommitsAreRefusedWithEachRefsDetails` in `integration/acceptance_case_variants_test.go`<br>`TestInspectBranchCaseVariantsAtDifferentCommitsAreRefusedWithCountsEvenWhenRefsCollideOnDisk` in `internal/infra/git/join_test.go` | [gaps-2-4 I1] Different commits: refused, each ref with its commit and ahead/behind. |
| JON-09 | untagged | covered | `TestACC_JON09_BranchForFollowsTheHintAndBranchStillAppliesToTheOthers` in `integration/acceptance_case_variants_test.go`<br>`TestACC_JON09_BranchForRejectsUnknownRepositoriesAndNeedsFromExisting` in `integration/acceptance_case_variants_test.go`<br>`TestACC_JON09_MCPBranchForIsDeclaredAndWorks` in `integration/acceptance_case_variants_test.go`<br>`TestACC_JON09_CaseInsensitiveRepoHintOffersOnlyTheLocalSpelling`, `TestACC_JON09_CaseInsensitiveRepoRefusesTheRemoteSpellingAtPlanTime`, `TestACC_JON09_MCPCaseInsensitiveRepoRefusesTheRemoteSpellingAndAcceptsTheLocalOne` in `integration/acceptance_case_variants_test.go`<br>`TestCaseVariantsHintOnACaseInsensitiveRepoOnlyOffersTheLocalSpelling` in `internal/infra/git/join_test.go` | [gaps-2-4 I1] `--branch-for` (MCP `branch_for`); following the refusal hint works on every OS (on case-insensitive repos the hint offers only the local spelling; simulated with `core.ignorecase=true`). |
| JON-10 | untagged | covered | `TestACC_JON10_BranchCheckedOutOutsideTheRegistryNamesTheWorktree` in `integration/acceptance_case_variants_test.go`<br>`TestACC_JON10_RegisteredWorktreeIsRefusedNamingItsWorkspaceAndNeverCheckedOutTwice` in `integration/acceptance_case_variants_test.go`<br>`TestACC_JON10_ReuseWorktreeFlagIsGone` in `integration/acceptance_case_variants_test.go` | [gaps-2-4 I1] The error names the worktree and, for a registered one, its workspace; never a second checkout (the unreleased `--reuse-worktree` was removed). |

### 6 Add and remove repositories

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| ADD-01 | [2.3.0] | covered | `TestE2EWorkspaceLifecycleCreateListAddRepoComplete` in `integration/workflow_e2e_test.go`<br>`TestE2EAddRepoRegeneratesPackageOverridesAndKeepsUserEdits` in `integration/package_overrides_e2e_test.go` |  |
| ADD-02 | [NEW] | covered | `TestACC_ADD02_AddRepoOnALinkedWorkspaceRefreshesTheManagedBlocks`, `TestACC_ADD02_NoRelinkLeavesTheManagedBlocksAlone`, `TestACC_ADD02_RelinkFailureKeepsTheAddAndExitsOne`, `TestACC_ADD02_AddRepoOnAnUnlinkedWorkspaceIsUnchanged` and `TestACC_ADD02_MCPAddRepoRelinksUnlessAskedNotTo` in `integration/acceptance_remove_test.go` | Decision L26: relink automatically; `--no-relink` / `relink=false` opts out. |
| ADD-03 | untagged | untested |  |  |
| ADD-04 | [H2] | covered | `TestAddRepoAcceptsSubpathsAndExtendsTheSameWorktree` in `integration/subpath_e2e_test.go` |  |
| ADD-05 | untagged | partial | `TestCreateWithoutASubpathListsTheCandidatesAndCreatesNothing` in `integration/subpath_e2e_test.go` | Covers create; the add-repo error is not asserted. |
| ADD-06 | untagged | covered | `TestACC_ADD06_AddRepoGivesTheOverridesOfAFreshCreateOfTheFinalSelection` in `integration/acceptance_overrides_identity_test.go` | I7: add-repo regenerates through the same function as create. |
| RMV-01 | [NEW] | covered | `TestACC_RMV01_RemovesAPackageFromAnUnlinkedWorkspace`, `TestACC_RMV01_RemovesAPackageOfALinkedWorkspaceAndRefreshesTheBlocks`, `TestACC_RMV01_NoRelinkKeepsTheBlocksAndSaysSo`, `TestACC_RMV01_RelinkFailureIsAPartialReportAndExitsOne`, `TestACC_RMV01_RemovingTheLastPackageUnlinksTheRoot` (also: no empty override file left), `TestACC_RMV01_RemovingTheLastPackageKeepsAnOverridesFileThatCarriesUserEntries`, `TestACC_RMV01_RefusesDirtyOrUnpushedWorkUnlessForced`, `TestACC_RMV01_DryRunAndMissingConfirmationChangeNothing`, `TestACC_RMV01_RemovesAWholeRepositoryWithPackagesInSubfolders` and `TestACC_RMV01_MCPRemoveRepoNeedsConfirmAndHonoursDryRunAndRelink` in `integration/acceptance_remove_test.go` | Decision D6 (L27): the branch is kept and `git branch -d` printed; `--force` removes despite dirty or unpushed work. The refusal is a precondition error (process exit `1`, like `complete`). |
| RMV-02 | [NEW] | covered | `TestACC_RMV02_TheRootCannotBeRemoved` and `TestACC_RMV02_UnknownSelectorAndSubpathMembersAreRefused` in `integration/acceptance_remove_test.go` | Root refused with exit `2` and the `complete` hint; `<repo>:<subpath>` refused in v1. |
| RMV-06 | untagged | covered | `TestACC_RMV06_RemoveRepoGivesTheOverridesOfAFreshCreateOfTheRemainingSelection` in `integration/acceptance_overrides_identity_test.go` | I7: remove-repo regenerates through the same function as create. |

### 7 pub get and SDK

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| PUB-01 | [2.3.0] | covered | `TestE2EPubGetRunsFlutterInPackagesAndRoot` in `integration/pub_e2e_test.go`<br>`TestE2EPubGetToolFailureExitsOne` in `integration/pub_e2e_test.go`<br>`TestStatusAndPubGetCoverEveryMember` in `integration/subpath_e2e_test.go` |  |
| PUB-02 | untagged | untested |  |  |
| PUB-03 | untagged | untested |  |  |

### 8 Status and list

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| STA-01 | [2.3.0] | covered | `TestListShowsSizeAgeAndStaleFlag` in `integration/cleanup_e2e_test.go`<br>`TestStateHealthyWorkspaceIsActiveEverywhere` in `integration/state_e2e_test.go` |  |
| STA-02 | [2.3.0] | covered | `TestStateBrokenWhenTheSourceClonesAreDeleted` in `integration/state_e2e_test.go`<br>`TestStateBrokenWhenTheGitdirIsMissing` in `integration/state_e2e_test.go`<br>`TestStateBrokenWhenTheWorktreeIsNotRegisteredInTheSource` in `integration/state_e2e_test.go` |  |
| STA-03 | [2.3.0] | covered | `TestStateAheadBehindIsMeasuredAgainstOriginWhenTheLocalBaseIsStale` in `integration/state_e2e_test.go` |  |
| STA-04 | [2.3.0] | covered | `TestE2EMCPWorkspaceStatusReportsDirtyWorktrees` in `integration/mcp_server_e2e_test.go` |  |
| STA-05 | [2.3.0] | covered | `TestACC_STA05_StatusListsEveryLinkedRepository` in `integration/acceptance_setup_test.go`<br>`TestACC_STA05_StatusAndDoctorMarkAStaleBlockOverride` in `integration/acceptance_setup_test.go`<br>`TestStatusAndDoctorShowWhetherAWorkspaceIsLinked` in `integration/link_remote_e2e_test.go`<br>`TestACC_STA05_RenamingThePackageBranchMarksItsOverridesStale` in `integration/acceptance_regressions_test.go` | Decision: a block override whose ref differs from the real branch of its repository is a stale override (`stale_overrides`, text, JSON, MCP, doctor item); read-only. Renaming the branch of a package repository (not the root) is stale too. |
| STA-06 | [NEW] | covered | `TestACC_STA06_StatusReportsUnpushedCommitsAndBranchesMissingOnOrigin` in `integration/acceptance_push_test.go`<br>`TestACC_STA06_StatusStaysFetchFreeAndRemoteAsksOrigin` in `integration/acceptance_push_test.go`<br>`TestACC_STA06_ReadyToPushAgreesWithPushOnAZeroCommitWorkspace` and `TestACC_STA06_StatusWithoutRemoteRunsNoFetchOrLsRemote` in `integration/acceptance_regressions_test.go` | Decision (D7): `ready_to_push` in `status --json` and `workspace_status` from local refs (`on_origin: unknown` only when the repository has no origin ref at all; `missing_on_origin` lists only new branches with commits of their own, as `push` does), status stays fetch-free; opt-in `--remote` / `remote=true` uses ls-remote; an origin that cannot be queried degrades per repository (see STA-09). |
| STA-07 | untagged | untested |  |  |
| STA-08 | untagged | untested |  |  |
| STA-09 | [NEW] | covered | `TestACC_STA09_StatusWithAnUnreachableOriginSaysOriginWasNotChecked` in `integration/acceptance_status_remote_test.go`<br>`TestACC_STA09_AnOriginThatIsNotARepositoryIsTypedAndNeverFatal` in `integration/acceptance_status_remote_test.go`<br>`TestACC_STA09_LocalRefsModeSaysItMayBeStale` in `integration/acceptance_status_remote_test.go` | Gaps 2.4 I5: status with an unreachable origin degrades (exit 0): `on_origin: null`, `remote_checked: false`, `remote_error`, text "origin not checked: ...", excluded from `missing_on_origin`; local-refs mode says "based on local refs from <time>, may be stale" (`remote_source`, `local_refs_fetched_at`). Supersedes the typed-error behavior of STA-06 `--remote`. |
| STA-12 | untagged | covered | `TestACC_STA12_StatusShowsTheReleaseOrderWhenTheRootReachesPackagesThroughAHub` in `integration/acceptance_hub_release_test.go` | `status` (and MCP `workspace_status`) carry `release_plan` only with a hub. |
| STA-13 | [NEW] | covered | `TestACC_STA06_NotSeenOnOriginWhenOriginWasNotChecked` in `integration/acceptance_status_remote_test.go` | Origin not checked: "not seen on origin", on_origin null with on_origin_local. J3. |
| STA-14 | [NEW] | covered | `TestGapsK2StatusWithAnUnbornHead` in `integration/acceptance_gaps251_test.go` | Status with an unborn HEAD: broken: HEAD does not resolve (<ref>), never clean, no ahead/behind; JSON head_ok false, head_ref. |

### 9 Sync base into workspace [NEW]

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| SYN-01 | untagged | covered | `TestACC_SYN01_FetchAndMergeOriginBasePerRepoWithAReport` in `integration/acceptance_sync_test.go`<br>`TestACC_SYN_MCPToolPlansFirstAndAppliesOnlyWithConfirm` in `integration/acceptance_sync_test.go` | Decision (L24): fast-forward when the branch has no own commits, else `git merge --no-edit origin/<base>`; `--rebase` and `--ff-only` are explicit. Applying needs `--yes` (or the MCP confirmation); the local base branch is never moved. |
| SYN-02 | untagged | covered | `TestACC_SYN02_ConflictInOneRepoIsAbortedReportedAndTheRestIsSynced` in `integration/acceptance_sync_test.go` | Merge or rebase aborted, worktree verified clean, conflicting files in `conflicts[]`, the other repositories still sync; exit `1`. |
| SYN-03 | untagged | covered | `TestACC_SYN03_DirtyDetachedOrBaselessReposAreSkippedWithAReason` in `integration/acceptance_sync_test.go` | Dirty, detached, operation in progress, no base or no origin: skipped with `reason`; decision D4: any skipped repository exits `3`. |
| SYN-04 | untagged | covered | `TestACC_SYN04_PubspecChangedByTheMergeRegeneratesTheOverrides` in `integration/acceptance_sync_test.go`<br>`TestACC_SYN_ManagedBlockOnlyPubspecDiffStillSyncs` in `integration/acceptance_regressions_test.go` | `pubspec_changed` and `overrides_regenerated`; a linked workspace also refreshes its managed blocks (`link_refresh`). |
| SYN-05 | untagged | covered | `TestACC_SYN05_SyncRegeneratesTheSameOverrideBytes` in `integration/acceptance_overrides_identity_test.go` | I7: a sync that regenerates the overrides writes the bytes the workspace already had. |

### 10 link-remote

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| LNK-01 | [2.3.0] | covered | `TestLinkRemoteUsesTheRealBranchOfEveryWorktree` in `integration/link_remote_e2e_test.go` |  |
| LNK-02 | [H1] | covered | `TestLinkRemoteRootOverridesEveryWorkspacePackageEvenWhenReachedThroughAHub` in `integration/link_remote_hub_e2e_test.go` |  |
| LNK-03 | [H1] | covered | `TestLinkRemoteRootOnlyGraphKeepsTheStrictGraphRule` in `integration/link_remote_hub_e2e_test.go` |  |
| LNK-04 | [H1] | covered | `TestLinkRemotePackageGetsAnOverrideForASiblingDetectedFromItsLockfile` in `integration/link_remote_hub_e2e_test.go` |  |
| LNK-05 | [H1] | covered | `TestLinkRemotePackageGetsAnOverrideForASiblingDetectedFromTheCachedHubPubspec` in `integration/link_remote_hub_e2e_test.go` |  |
| LNK-06 | [H1] | covered | `TestLinkRemoteStopsWhenAPackageGraphCannotBeDetected` in `integration/link_remote_hub_e2e_test.go` |  |
| LNK-07 | [H1] | covered | `TestLinkRemotePackageOverridesAllAndNone` in `integration/link_remote_hub_e2e_test.go` |  |
| LNK-08 | [H1] | covered | `TestLinkRemoteReportsCyclesBetweenPackages` in `integration/link_remote_hub_e2e_test.go` |  |
| LNK-09 | [H1] | covered | `TestLinkRemotePushOrderCoversPackagesLeafFirst` in `integration/link_remote_hub_e2e_test.go` |  |
| LNK-10 | [H2] | covered | `TestACC_LNK10_SubfolderPackageOverrideCarriesThePath` in `integration/acceptance_lifecycle_test.go`<br>`TestLinkRemoteLinksSeveralMembersOfOneRepositoryWithOnePushEntry` in `integration/subpath_e2e_test.go` |  |
| LNK-11 | untagged | untested |  |  |
| LNK-12 | [2.3.0] | covered | `TestLinkRemoteWarnsAboutUnpushedBranchesAndAsksToContinueOrAbort` in `integration/link_remote_e2e_test.go` |  |
| LNK-13 | [H3] | covered | `TestACC_LNK13_UnreachableOriginStopsBeforePlanningAndWritesNothing` in `integration/acceptance_lifecycle_test.go`<br>`TestLinkRemoteStopsBeforePlanningWhenOriginCannotBeChecked` in `integration/link_remote_e2e_test.go` |  |
| LNK-14 | [H3] | covered | `TestLinkRemoteOfflinePlansWithoutAskingOrigin` in `integration/link_remote_e2e_test.go` |  |
| LNK-15 | [2.3.0] | covered | `TestACC_LNK15_ManualOverridesAbortKeepAndTakeOver` in `integration/acceptance_lifecycle_test.go`<br>`TestLinkRemoteConflictWithAManualEntry` in `integration/link_remote_e2e_test.go` |  |
| LNK-16 | [H5] | covered | `TestLinkRemoteTakeOverMergesIntoASingleManagedBlockPerFile` in `integration/link_remote_e2e_test.go` |  |
| LNK-17 | [2.3.0] | covered | `TestACC_LNK17_SurgicalYAMLKeepsEveryByteOutsideTheBlock` in `integration/acceptance_lifecycle_test.go`<br>`TestManagedBlockKeepsEverythingOutsideTheBlock` in `internal/app/link_remote_block_test.go` |  |
| LNK-18 | untagged | partial | `TestLinkRemoteRoundTripIsByteIdenticalAndNeverCommits` in `integration/link_remote_e2e_test.go` | Round trip byte-identical; the "no dependency_overrides section" case is not singled out. |
| LNK-19 | untagged | untested |  |  |
| LNK-20 | untagged | covered | `TestLinkRemoteRelinkIsIdempotent` in `integration/link_remote_e2e_test.go` |  |
| LNK-21 | untagged | untested |  |  |
| LNK-22 | [2.3.0] | covered | `TestLinkRemoteKeepsLocalPubGetResolvingToTheWorktrees` in `integration/link_remote_e2e_test.go` |  |
| LNK-23 | [2.3.0] | covered | `TestLinkRemoteReportsRepositoriesThatTrackPubspecLock` in `integration/link_remote_e2e_test.go` |  |
| LNK-24 | [2.3.0] | covered | `TestACC_LNK24_DryRunJSONWritesNothingAndReportsThePlan` in `integration/acceptance_lifecycle_test.go` |  |
| LNK-25 | [H1] | covered | `TestLinkRemoteEmptyPlanWithPackagesIsAnError` in `integration/link_remote_hub_e2e_test.go` |  |
| LNK-26 | [2.3.0] | covered | `TestLinkRemoteViaHubLinksTheHubInsteadOfEveryPackageBehindIt` in `integration/link_remote_e2e_test.go`<br>`TestACC_PSH05_HubAsMemberIsPushedAfterThePackagesAndBeforeTheRoot` in `integration/acceptance_hub_release_test.go` | A hub that is a member (`<repo>:<subpath>`) gets its own block linking the packages; push order packages, hub, root. |
| LNK-27 | [H5] | covered | `TestLinkRemoteNestedPackageGetsItsOwnManagedBlock` in `integration/link_remote_e2e_test.go` |  |
| LNK-28 | untagged | untested |  |  |
| LNK-29 | [2.3.0] | covered | `TestLinkRemoteNeedsConfirmationAndShowsThePlan` in `internal/infra/mcp/tools_link_test.go`<br>`TestLinkRemoteMCPToolsEndToEnd` in `integration/link_remote_e2e_test.go` |  |
| LNK-30 | untagged | covered | `TestACC_LNK30_LinkRemotePrintsTheReleaseOrderWithTheHubStepWhenTheHubIsNotAMember` in `integration/acceptance_hub_release_test.go`<br>`TestACC_LNK30_WithoutAHubTheDeliveryIsUnchanged` in `integration/acceptance_hub_release_test.go` | The delivery section prints the five-step release order when the hub is not a member; without a hub the output is unchanged. |
| LNK-34 | untagged | covered | `TestACC_LNK34_OverridesAreIdenticalWhetherOrNotTheWorkspaceWasLinkedFHub` and `TestACC_LNK34_OverridesAreIdenticalWhetherOrNotTheWorkspaceWasLinkedFDirect` in `integration/acceptance_overrides_identity_test.go` | I7: after create, link-remote and unlink-remote every `pubspec_overrides.yaml` (root and packages) is byte-identical to the one right after create and to a fresh create of the same workspace; F-HUB (a package reaching a sibling only through the hub) and F-DIRECT. |
| LNK-35 | [NEW] | covered | `TestLinkRemotePushOrderCoversPackagesLeafFirst` in `integration/link_remote_hub_e2e_test.go` | Delivery notes name the no-binary CI guard. J5. |

### 11 unlink-remote and pin

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| UNL-01 | [2.3.0] | covered | `TestLinkRemoteRoundTripIsByteIdenticalInEveryRepositoryAndThroughASymlinkedHome` in `integration/link_remote_hub_e2e_test.go` |  |
| UNL-02 | untagged | partial | `TestManagedBlockKeepsEverythingOutsideTheBlock` in `internal/app/link_remote_block_test.go` | Unit level only; no end-to-end unlink after outside edits. |
| UNL-03 | untagged | covered | `TestACC_UNL03_UneditedBlockUnlinksByteIdentically` in `integration/acceptance_lifecycle_test.go`<br>`TestACC_UNL03_EditedBlockIsRefusedUnlessForced` in `integration/acceptance_lifecycle_test.go`<br>`TestACC_UNL03_ForceFlagRemovesAnEditedBlockAndOldBlocksStillUnlink` in `integration/acceptance_lifecycle_test.go`<br>`TestManagedBlockEditsDetectsChangedAddedAndRemovedLines` in `internal/app/link_remote_block_test.go`<br>`TestACC_UNL03_TamperedChecksumLineIsReportedAsSuch` in `integration/acceptance_regressions_test.go`<br>`TestACC_UNL03_CRLFOnlyInsideTheBlockIsNotAnEdit` in `integration/acceptance_regressions_test.go`<br>`TestACC_UNL03_EditedLegacyBlockWithoutSumLinesUnlinks` in `integration/acceptance_regressions_test.go` | Decision: refuse unless `--force` (MCP `force`); lists changed lines per file and touches nothing. Detected with `# flutree:sum` fingerprint lines in the block; blocks without them are not checked. Edited `# flutree:sum` lines are reported as "the checksum lines were edited" instead of every block line; CRLF only inside the block is not an edit; a legacy block (no sum lines) unlinks even when edited. |
| UNL-04 | [2.3.0] | covered | `TestACC_UNL04_PinWritesTheTagOverrideOutsideTheBlock` in `integration/acceptance_lifecycle_test.go`<br>`TestACC_UNL04_PinChecksTheTagOnOrigin` in `integration/acceptance_lifecycle_test.go`<br>`TestACC_UNL04_UnreachableOriginIsATypedErrorAndOfflineSkipsTheCheck` in `integration/acceptance_lifecycle_test.go`<br>`TestACC_UNL04_McpPinChecksTheTagAndOfflineSkipsIt` in `integration/acceptance_lifecycle_test.go`<br>`TestUnlinkRemotePinReplacesTheManagedEntryOutsideTheBlock` in `integration/link_remote_e2e_test.go`<br>`TestACC_UNL04_PinAcceptsABranchThatExistsOnOrigin` in `integration/acceptance_regressions_test.go`<br>`TestACC_UNL04_PinAcceptsAShaWithAWarningThatItWasNotChecked` in `integration/acceptance_regressions_test.go`<br>`TestACC_UNL04_PinRefusesARefOriginDoesNotHave` in `integration/acceptance_regressions_test.go`<br>`TestACC_UNL04_RemoteCheckedIsFalseWhenNothingWasChecked` in `integration/acceptance_regressions_test.go` | Decision: the tag is checked on the package origin; a network failure is the typed `could not check tag ... on origin`; `--offline` skips it (`remote_checked: false`). The pin may be a tag or a branch of origin; a full sha is accepted with a warning and reported `checked: false` in `pins`; `remote_checked` is true only when origin was asked about a pin. |
| UNL-05 | untagged | untested |  |  |
| UNL-06 | untagged | untested |  |  |
| UNL-07 | untagged | untested |  |  |
| UNL-08 | [NEW] | covered | `TestACC_UNL11_DropCoveredRemovesOnlyTheCoveredEntries` in `integration/acceptance_hub_release_test.go`<br>`TestACC_UNL09_PinDependencyRoundTripKeepsEveryByteOutsideTheEditedLine` in `integration/acceptance_hub_release_test.go` | Decision: `unlink-remote --pin-dependency <package>=<ref>` edits only the `ref:` of a git dependency of the root and keeps the block; coverage is proven from the pinned hub's pubspec at that ref (declares the package at a ref containing the ticket branch), else `unverified`; `--drop-covered` removes only the covered entries. |
| UNL-09 | untagged | covered | `TestACC_UNL09_PinDependencyRoundTripKeepsEveryByteOutsideTheEditedLine` in `integration/acceptance_hub_release_test.go`<br>`TestACC_UNL09_UnlinkWithoutPinDependencyKeepsItsJSON` in `integration/acceptance_hub_release_test.go` | `--pin-dependency` round trip: byte-identical YAML outside the edited line; plain unlink keeps its JSON. |
| UNL-10 | untagged | covered | `TestACC_UNL10_PinDependencyRefusesATagThatIsMissingOnOrigin` in `integration/acceptance_hub_release_test.go`<br>`TestACC_UNL10_PinDependencyOriginThatCannotBeAskedIsATypedError` in `integration/acceptance_hub_release_test.go` | A missing tag on origin is refused (exit 2, nothing written, tag never created); an unreachable origin is the typed error; `--offline` skips with a warning. |
| UNL-11 | untagged | covered | `TestACC_UNL11_DropCoveredRemovesOnlyTheCoveredEntries` in `integration/acceptance_hub_release_test.go`<br>`TestACC_UNL11_McpPinDependencyAndDropCovered` in `integration/acceptance_hub_release_test.go` | `--drop-covered` removes only the covered entries; offline everything is `unverified` and nothing is dropped. |
| UNL-12 | [NEW] | covered | `TestACC_UNL09_PinDependencyPlanShowsTheDiffAndNeverUnlinking` in `integration/acceptance_hub_release_test.go`<br>`TestACC_UNL11_McpPinDependencyAndDropCovered` in `integration/acceptance_hub_release_test.go` | Plan-only `--pin-dependency`: only its actions, exact diff and checked state. J4. |

### 12 check-unlinked

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| CHK-01 | [2.3.0] | covered | `TestCheckUnlinkedExitCodes` in `integration/link_remote_e2e_test.go` |  |
| CHK-02 | [2.3.0] | covered | `TestCheckUnlinkedExitCodes` in `integration/link_remote_e2e_test.go` |  |
| CHK-03 | untagged | covered | `TestACC_CHK03_NestedPubspecsScannedGeneratedFoldersIgnored` in `integration/acceptance_check_unlinked_test.go`; `TestCheckUnlinkedSkipsGeneratedFoldersAndSymlinks` in `internal/app/link_remote_service_test.go` |  |
| CHK-04 | untagged | covered | `TestACC_CHK04_WorksOnAFreshRunner` in `integration/acceptance_check_unlinked_test.go` | Fresh HOME, no registry, proxy pointing nowhere. |
| CHK-05 | untagged | covered | `TestACC_CHK05_BeginWithoutEndFails` in `integration/acceptance_check_unlinked_test.go` |  |
| CHK-06 | [NEW] | covered | `TestACC_CHK06_CIGuardsMatchCheckUnlinked`, `TestACC_CHK06_PrintCISnippet`, `TestACC_CHK06_CheckUnlinkedKeepsItsBehavior` in `integration/acceptance_check_unlinked_test.go`; `TestDocsEmbedTheCISnippetsAndMarkerContract` in `integration/docs_contract_test.go` | The sh guard (skipped without `sh`) and the pwsh guard (skipped without `pwsh`/`powershell`) find the same files and lines and give the same pass/fail as `check-unlinked`. |

### 13 verify-remote

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| VER-01 | [2.3.0] | covered | `TestVerifyRemoteRunsPubGetInATemporaryCopyAndLeavesTheWorkspaceUntouched` in `integration/verify_remote_e2e_test.go`<br>`TestVerifyRemoteFailingPubGetExitsOneAndStillRemovesTheCopy` in `integration/verify_remote_e2e_test.go`<br>`TestVerifyRemoteInterruptRemovesTheCopyAndLeavesTheWorkspaceUntouched` in `integration/verify_remote_e2e_test.go` |  |
| VER-02 | untagged | untested |  |  |
| VER-03 | [2.3.0] | covered | `TestVerifyRemoteReportsNetworkFailures` in `integration/verify_remote_e2e_test.go`<br>`TestVerifyRemoteReportsCredentialFailuresAndRedactsURLs` in `integration/verify_remote_e2e_test.go` |  |
| VER-04 | untagged | covered | `TestVerifyRemoteAnalyzeRunsDartAndFlutterAnalyze` in `integration/verify_remote_e2e_test.go` |  |
| VER-05 | [NEW] | needs decision |  | [NEW] |

### 14 Coordinated push [NEW], optional

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| PSH-01 | [NEW] | covered | `TestACC_PSH01_DryRunPrintsThePushPlanInOrderAndPushesNothing` in `integration/acceptance_push_test.go`<br>`TestACC_PSH_MCPPushWorkspaceNeverPushesWithoutConfirm` in `integration/acceptance_push_test.go`<br>`TestACC_PSH_MCPDeclineAndCancelPushNothing` in `integration/acceptance_regressions_test.go` | Decision (L25): `flutree push` without `--yes` prints the ordered plan; MCP `push_workspace` always asks the user. |
| PSH-02 | [NEW] | covered | `TestACC_PSH02_ConfirmedPushGoesLeafFirstAndStopsAtTheFirstFailure` in `integration/acceptance_push_test.go`<br>`TestACC_PSH02_AFailureStopsTheRunAndReportsPushedFailedNotAttempted` in `integration/acceptance_push_test.go`<br>`TestACC_PSH_OfflinePlansFromLocalRefsAndANonOriginFailureIsTyped` in `integration/acceptance_push_test.go` | Order from `WorkspacePushOrder`; stops at the first failure and reports `pushed`, `failed`, `not_attempted` (exit 1); typed errors rejected/network/credentials/git. |
| PSH-03 | [NEW] | covered | `TestACC_PSH03_NeverForcePushes` in `integration/acceptance_push_test.go`<br>`TestPushBranchPushesWithUpstreamAndNeverForces` in `internal/infra/git/push_test.go`<br>`TestACC_PSH_RefusesTheBaseBranchAndADetachedHead` in `integration/acceptance_push_test.go`<br>`TestACC_PSH_RefusesABaseBranchInferredFromARecordWithoutBaseBranch` in `integration/acceptance_regressions_test.go` | No force flag and no `+` refspec exist; a non-fast-forward rejection hints `flutree sync`; the base branch and a detached HEAD are refused. |
| PSH-04 | [NEW] | covered | `TestACC_PSH04_RepositoriesWithNothingToPushAreSkipped` in `integration/acceptance_push_test.go` | Skipped repositories carry a reason. |
| PSH-05 | untagged | covered | `TestACC_PSH05_PushDryRunShowsTheReleaseOrderWhenTheRootReachesPackagesThroughAHub` in `integration/acceptance_hub_release_test.go`<br>`TestACC_PSH05_HubAsMemberIsPushedAfterThePackagesAndBeforeTheRoot` in `integration/acceptance_hub_release_test.go` | Push dry run prints the release order with a hub, none without. |

### 15 complete

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| CMP-01 | [2.3.0] | covered | `TestE2EWorkspaceLifecycleCreateListAddRepoComplete` in `integration/workflow_e2e_test.go`<br>`TestCompleteWithoutTheFlagStillKeepsEveryBranch` in `integration/cleanup_e2e_test.go` |  |
| CMP-02 | [2.3.0] | covered | `TestACC_CMP02_SquashMergedBranchIsDeletedOnlyWhenTheDetectorProvesIt` in `integration/acceptance_lifecycle_test.go`<br>`TestACC_CMP02_CompleteWithoutTheFlagIsUnchanged` in `integration/acceptance_lifecycle_test.go`<br>`TestCompleteDeleteMergedBranchesDeletesOnlyMergedOnes` in `integration/cleanup_e2e_test.go`<br>`TestCompleteDeleteMergedBranchesKeepsBranchCheckedOutElsewhere` in `integration/cleanup_e2e_test.go`<br>`TestACC_CMP02_SquashThenAnUnpushedCommitIsKept` in `integration/acceptance_regressions_test.go`<br>`TestACC_CMP02_SquashThenAPushedCommitIsKept` in `integration/acceptance_regressions_test.go`<br>`TestACC_CMP02_SquashIntoADifferentBaseThanRecordedIsKept` in `integration/acceptance_regressions_test.go`<br>`TestACC_CMP02_StaleOriginBaseKeepsTheBranch` in `integration/acceptance_regressions_test.go` | Decided: a squash or rebase merge proven by the prune/doctor detector is deleted with `-D` (`merge_method`); anything unproven is kept, `-D` is never used otherwise. Probes: work after the squash, a different base and a stale origin/<base> keep the branch. |
| CMP-03 | [2.3.0] | covered | `TestACC_CMP03_CompleteRefusesDirtyWorktreesUnlessForcedAndKeepsUnpushedWork`, `TestACC_CMP03_ForceSelectsADirtyWorktreeForRemoval`, `TestACC_CMP03_RefusalListsDirtyFilesAndUnpushedCommitsPerRepository` and `TestACC_CMP03_UnpushedBranchWarnsButIsNeverDeleted` in `integration/acceptance_lifecycle_test.go`<br>`TestE2ECompleteDirtyWorktreeNeedsForce` in `integration/workflow_e2e_test.go` | Decided: the refusal and the result list dirty files and unpushed commits per repository (text and JSON `at_risk`); unpushed commits warn but never block; an unpushed branch is never deleted. There is no dry-run for `complete`; `workspace_status` previews dirty state. |
| CMP-04 | untagged | untested |  |  |
| CMP-05 | [2.3.0] | covered | `TestBugCompletePrunesManuallyDeletedWorktree` in `integration/bugs_e2e_test.go`<br>`TestCompleteStillForgetsAWorktreeDeletedByHand` in `integration/cleanup_gaps_e2e_test.go` |  |
| CMP-06 | [H4] | covered | `TestACC_CMP06_CompleteInfersTheBaseOnlyWithoutARecordedBase` and `TestACC_CMP06_TieBetweenBasesKeepsTheBranchAndReportsTheCandidates` in `integration/acceptance_lifecycle_test.go`<br>`TestACC_CMP06_TieMessageOfCompleteNamesAWayThatExists` in `integration/acceptance_regressions_test.go`<br>`TestACC_CMP06_TieBetweenBasesAtDifferentCommitsKeepsTheBranch` in `integration/acceptance_regressions_test.go` | Decided: with `--delete-merged-branches` a record without `base_branch` gets the prune inference; on a tie the branch is kept and `base_candidates` are reported; recorded bases are unchanged. `complete` has no `--base`: its tie message says to record `base_branch` with `config set --project`. |
| CMP-07 | [NEW] | needs decision |  | [NEW] |

### 16 prune

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| PRN-01 | [2.3.0] | covered | `TestPruneDryRunAndNoTerminalChangeNothing` in `integration/cleanup_e2e_test.go` |  |
| PRN-02 | [2.3.0] | partial | `TestPruneStaleDaysFlagAndConfigKey` in `integration/cleanup_e2e_test.go`<br>`TestPruneSelectRemovesDirtyWorkspace` in `integration/cleanup_e2e_test.go` | --all not asserted on its own. |
| PRN-03 | [2.3.0] | covered | `TestPruneYesRemovesOnlySafeCandidatesAndListsWhatWouldBeLost` in `integration/cleanup_e2e_test.go` |  |
| PRN-04 | [2.3.0] | partial | `TestPruneResolvesAnOrphanWorktreeOfARepositoryTheRegistryDoesNotKnow` in `integration/cleanup_gaps_e2e_test.go`<br>`TestPruneKeepsForeignGitWhenTheOwnerCannotBeResolved` in `integration/cleanup_gaps_e2e_test.go` | dead_git and empty_or_non_git classification not asserted together. |
| PRN-05 | [H4] | covered | `TestPruneResolvesAnOrphanWorktreeOfARepositoryTheRegistryDoesNotKnow` in `integration/cleanup_gaps_e2e_test.go` |  |
| PRN-06 | [2.3.0] | covered | `TestPruneBrokenWorkspaceWithFolderNeedsSelect` in `integration/cleanup_e2e_test.go` |  |
| PRN-07 | untagged | partial | `TestPruneNeverDeletesBrokenFoldersOutsideTheWorktreesRoot` in `integration/cleanup_e2e_test.go` | Symlink to $HOME is not asserted explicitly. |
| PRN-08 | [H4] | covered | `TestACC_PRN08_SymlinkedRootMatchesGitPathsAndReportsMetadataFailuresPerEntry` in `integration/acceptance_lifecycle_test.go`<br>`TestPruneRemovesGitMetadataWhenPathsGoThroughASymlink` in `integration/cleanup_gaps_e2e_test.go` |  |
| PRN-09 | untagged | covered | `TestACC_PRN09_PartialFailureRemovesTheOthersAndKeepsTheFailedEntryWithManualFix` in `integration/acceptance_decisions_test.go`<br>`TestPruneKeepsTheEntryAndGivesAManualFixWhenGitRefusesToDropTheMetadata` in `integration/cleanup_gaps_e2e_test.go` | Partial failure: error per entry, non-zero exit, the other entries removed, the failed entry kept with `manual_fix`. |

### 17 doctor

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| DOC-01 | [2.3.0] | covered | `TestDoctorHealthyWorkspaceReportIsStableAndReadOnly` in `integration/doctor_e2e_test.go` |  |
| DOC-02 | [2.3.0] | covered | `TestDoctorReportsBrokenWorktrees` in `integration/doctor_e2e_test.go`<br>`TestDoctorReportsRegistryEntriesWithoutAFolder` in `integration/doctor_e2e_test.go`<br>`TestDoctorReportsOrphanWorktreeFolders` in `integration/doctor_e2e_test.go`<br>`TestDoctorReportsPrunableWorktreeEntriesPerSourceRepo` in `integration/doctor_e2e_test.go`<br>`TestDoctorReportsBranchesMergedIntoOrigin` in `integration/doctor_e2e_test.go`<br>`TestDoctorReportsDirtyWorktrees` in `integration/doctor_e2e_test.go`<br>`TestStablePathDoctorWarnsOnVersionedEntry` in `integration/mcp_stable_path_e2e_test.go` | Stale-block severity: see STA-05. |
| DOC-03 | [2.3.0] | covered | `TestDoctorFixYesAppliesOnlySafeActions` in `integration/doctor_e2e_test.go`<br>`TestDoctorFixWithoutYesRefusesWhenThereIsNoTerminal` in `integration/doctor_e2e_test.go` |  |
| DOC-04 | [2.3.0] | covered | `TestACC_DOC04_DoctorMarksInferredBases` in `integration/acceptance_lifecycle_test.go`<br>`TestPruneAndDoctorInferTheBaseOfARecordWithoutBase` in `integration/prune_g3_e2e_test.go` | Doctor items also carry base_source. |
| DOC-05 | untagged | partial | `TestDoctorHealthyWorkspaceReportIsStableAndReadOnly` in `integration/doctor_e2e_test.go` | Schema stability asserted on the healthy report only. |
| DOC-06 | [NEW] | covered | `TestGapsK3StrayOriginBranchKeepsTheBaseAName` in `integration/acceptance_gaps251_test.go`<br>`TestGapsK2StatusWithAnUnbornHead` in `integration/acceptance_gaps251_test.go` | git_refs check: unborn HEAD [ERR] with what to check, stray local origin/<x> branch [WARN], never deleted; shown only when it finds something. |

### 18 Robustness

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| ROB-01 | untagged | untested |  |  |
| ROB-02 | untagged | partial | `TestRepositorySaveUsesAtomicReplaceForReaders` in `internal/infra/config/repository_test.go` | Atomic replace tested for the config repository, not for a kill during a registry write. |
| ROB-03 | untagged | untested |  |  |
| ROB-04 | untagged | untested |  |  |
| ROB-05 | untagged | untested |  |  |
| ROB-06 | untagged | untested |  |  |
| ROB-07 | untagged | untested |  |  |
| ROB-08 | untagged | partial | `TestVerifyRemoteReportsCredentialFailuresAndRedactsURLs` in `integration/verify_remote_e2e_test.go` | verify-remote only; GIT_TERMINAL_PROMPT=0 not asserted for other commands. |
| ROB-09 | untagged | untested |  |  |
| ROB-10 | [NEW] | needs decision |  | [NEW] |

### 19 MCP parity

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| MCP-01 | [2.3.0] | covered | `TestACC_MCP01_EveryMutatingToolNeedsConfirmationAndChangesNothingWithoutIt` in `integration/acceptance_lifecycle_test.go` |  |
| MCP-02 | [2.3.0] | covered | `TestACC_MCP02_UpdateLocalBaseAskUsesElicitation` in `integration/acceptance_lifecycle_test.go`<br>`TestACC_MCP02_ElicitingClientIsAskedConflictsAndUnpushedWithClosedOptions` in `integration/acceptance_decisions_test.go`<br>`TestACC_MCP02_ExplicitArgumentsAreNotAskedAgain` in `integration/acceptance_decisions_test.go`<br>`TestACC_MCP02_DeclinedOrCancelledDecisionChangesNothing` in `integration/acceptance_decisions_test.go`<br>`TestACC_MCP02_NoDetectionSourceAsksPackageOverrides` in `integration/acceptance_decisions_test.go`<br>`TestACC_MCP02_NonElicitingClientKeepsDecisionRequired` in `integration/acceptance_decisions_test.go`<br>`TestACC_MCP02_LinkRemoteDecisionsAreAskedAndNothingIsWrittenUntilAnswered` in `integration/acceptance_lifecycle_test.go` | Decision: eliciting clients get a closed-options form per decision (conflicts, unpushed, no detection source); other clients keep `decision_required`. |
| MCP-03 | untagged | partial | `TestE2EMCPNewToolsReturnStructuredContent` in `integration/mcp_server_e2e_test.go` | No test compares each tool with its CLI --json. |
| MCP-04 | untagged | partial | `TestE2EMCPToolErrorsAreReportedAsToolResults` in `integration/mcp_e2e_test.go`<br>`TestBugJSONErrorCodeMatchesExitCode` in `integration/bugs_e2e_test.go` | No stack-trace assertion across every tool. |
| MCP-05 | untagged | partial | `TestCodexFinding1ConfirmIsInToolSchemas` in `integration/codex_findings_e2e_test.go`<br>`TestLinkToolDescriptionsTellAnAgentWhatToAskAndWhatTheyEdit` in `internal/infra/mcp/tools_link_test.go`<br>`TestE2EMCPInstructionsDescribeAskingTheUser` in `integration/mcp_elicitation_e2e_test.go` | Per-option coverage of every CLI command is not checked. |
| MCP-06 | [NEW] | covered | `TestACC_MCP06_UpgradeUnderARunningServerWarnsOnTheNextToolCall` in `integration/mcp_version_drift_e2e_test.go`<br>`TestACC_MCP06_OlderOrUnreadableBinaryNeverWarns` in `integration/mcp_version_drift_e2e_test.go`<br>`TestMCPDoctorReportsRunningAndInstalledVersions` in `integration/mcp_version_drift_e2e_test.go`<br>`TestVersionDriftWarnsOnlyWhenTheBinaryIsNewer` in `internal/infra/mcp/version_drift_test.go` | Upgrade the binary while a server runs; the next tool call carries `server_outdated`. Cache TTL overridable with test-only `FLUTREE_MCP_VERSION_CHECK_TTL`. |

### 20 End-to-end journeys

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| E2E-01 | untagged | partial | `TestE2EWorkspaceLifecycleCreateListAddRepoComplete` in `integration/workflow_e2e_test.go` | create, list, add-repo and complete; commit, delete-merged-branches and prune not chained. |
| E2E-02 | untagged | untested |  | No journey test yet; pieces are covered by the per-command rows. |
| E2E-03 | untagged | covered | `TestACC_E2E03_HubJourneyPinsTheHubTagAndLeavesTheRootUnlinked` in `integration/acceptance_hub_release_test.go` | F-HUB (hub not a member): link, merge and tag, release the hub, pin it dropping what it covers, unlink the rest, check-unlinked passes. |
| E2E-04 | untagged | untested |  | JON-01 is covered; the second-machine finish is not automated yet. |
| E2E-05 | untagged | untested |  | No journey test yet; pieces are covered by the per-command rows. |
| E2E-06 | untagged | covered | `TestACC_E2E06_AddOnePackageAndRemoveAnotherWhileLinked` in `integration/acceptance_remove_test.go` | add-repo (ADD-02) then remove-repo (RMV-01) on a linked workspace: the managed blocks, `pubspec_overrides.yaml`, registry and worktree folders follow both, then `unlink-remote` leaves no block. |
| E2E-07 | untagged | untested |  | No journey test yet; pieces are covered by the per-command rows. |
| E2E-08 | untagged | untested |  | No journey test yet; pieces are covered by the per-command rows. |
| E2E-09 | untagged | untested |  | No journey test yet; pieces are covered by the per-command rows. |

### 21 Platform matrix and definition of done

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| PLAT-01 | untagged | covered |  | Linux: CI job `tests` runs `go test ./...`; `./scripts/e2e.sh` locally. |
| PLAT-02 | untagged | partial |  | macOS (F-SYMLINK): CI job `tests-macos` runs `go test ./...`; symlinked temp roots are exercised by the PRN-08 and `realPath` helpers. |
| PLAT-03 | untagged | partial | `TestWindowsBuildJobExists` in `integration/release_contract_test.go` | Windows (backslash paths, CRLF, scoop shim): CI job `tests-windows` runs `go test ./...`; several e2e files are `!windows`. |
| PLAT-04 | untagged | untested |  | minimum supported git and latest: CI uses the runner git only. |
| PLAT-05 | untagged | untested |  | `go test -race`: Not part of CI. |

### 22 CLI parity of the non-interactive options [NEW]

| ID | Tag | Status | Test(s) | Note |
| --- | --- | --- | --- | --- |
| PAR-01 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/create` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `create` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |
| PAR-02 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/add-repo` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `add-repo` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |
| PAR-03 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/remove-repo` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `remove-repo` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |
| PAR-04 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/link-remote` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `link-remote` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |
| PAR-05 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/unlink-remote` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `unlink-remote` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |
| PAR-06 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/sync` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `sync` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |
| PAR-07 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/push` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `push` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |
| PAR-08 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/complete` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `complete` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |
| PAR-09 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/prune` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `prune` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |
| PAR-10 | [NEW] | covered | `TestACC_PAR_EveryCommandAcceptsTheSameTwoFlagsAndIsPlanOnlyWithoutYes/doctor_--fix` in `integration/acceptance_noninteractive_test.go`<br>`TestACC_PAR_YesStillAppliesThePlan` in `integration/acceptance_noninteractive_test.go` | `doctor --fix` accepts `--non-interactive` and `--yes`; without `--yes` it prints the plan (text and `--json`: `category: plan_only`, `code: 4`) and changes nothing. |

## Summary

| Status | IDs |
| --- | --- |
| covered | 137 |
| partial | 32 |
| untested | 32 |
| missing | 0 |
| needs decision | 4 |
| total | 205 |

`PLAT-01`..`PLAT-05` are the platform matrix rows of catalog section 21 and carry no catalog ID of their own.
