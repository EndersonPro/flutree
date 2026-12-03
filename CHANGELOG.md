# Changelog

All notable changes to this project will be documented in this file.

## [2.5.3](https://github.com/EndersonPro/flutree/compare/v2.5.2...v2.5.3) (2026-12-03)


### Bug Fixes

* **create:** ignore remote-tracking refs in local case checks ([8cefdf2](https://github.com/EndersonPro/flutree/commit/8cefdf2609e63c35a3617d04e034ee4445988c97))

### Deprecated

None.

## [2.5.2](https://github.com/EndersonPro/flutree/compare/v2.5.1...v2.5.2) (2026-12-02)


### Bug Fixes

* **config:** list create.base_source and skip it for reused branches ([64cb5da](https://github.com/EndersonPro/flutree/commit/64cb5da3de267b543c7fb9f71e86db100e00a0f2))
* **create:** refuse ref path case collisions and verify HEAD after create (K1) ([f7638d8](https://github.com/EndersonPro/flutree/commit/f7638d82a3b57d0e51e89efc9074d2637a9dc090))
* **create:** warn about a stale local base and add create.base_source (K4) ([e35bd7e](https://github.com/EndersonPro/flutree/commit/e35bd7ee9be495b647165daf01f038cbe1f63d18))
* **git:** record the base as a branch name and use full refs (K3) ([2123478](https://github.com/EndersonPro/flutree/commit/2123478b796458ad97dc7e3a3c9cc6ec8811c7c5))
* **status:** report a worktree whose HEAD does not resolve as broken (K2) ([8369ee4](https://github.com/EndersonPro/flutree/commit/8369ee4463daad0c44a2661fa9d344b990fdc6b9))

### Deprecated

None.

## [2.5.1](https://github.com/EndersonPro/flutree/compare/v2.5.0...v2.5.1) (2026-12-02)


### Bug Fixes

* close 2.5.0 hands-on gaps J1-J5 ([703ada5](https://github.com/EndersonPro/flutree/commit/703ada5045f0ab16eb6b913c1f54c4a4d277a32d))

### Deprecated

None.

## [2.5.0](https://github.com/EndersonPro/flutree/compare/v2.4.0...v2.5.0) (2026-11-30)


### Features

* **check-unlinked:** print a CI guard that needs no flutree binary ([b9f1f3a](https://github.com/EndersonPro/flutree/commit/b9f1f3a1471e5a90e59aee930e8ab28d95446fb2))
* **cli:** one set of non-interactive options and exit code 4 for plan only ([f657c14](https://github.com/EndersonPro/flutree/commit/f657c14b708e4a3d500783920a29de21d175ea24))
* **create:** branch templates with {ticket}/{desc} and optional branch_pattern ([d882477](https://github.com/EndersonPro/flutree/commit/d88247765cb9322924da3165454e0bad133c828f))
* **join:** resolve case-variant branches and add --branch-for ([23997a3](https://github.com/EndersonPro/flutree/commit/23997a357c5aaacee34c539c1c4b6b22bf4e01de))
* **link-remote:** print the hub release order and pin a hub dependency with unlink-remote --pin-dependency ([d917810](https://github.com/EndersonPro/flutree/commit/d9178100e2a05291a528c9024e61f52293936fd4))
* **mcp:** warn with server_outdated when the binary on disk is newer than the running server ([e4bf7d0](https://github.com/EndersonPro/flutree/commit/e4bf7d0ae458d399355448a4e8e177be8daa0b06))
* **status:** say when origin was not checked and when refs may be stale ([30e317d](https://github.com/EndersonPro/flutree/commit/30e317d425bb94635364199e503067367ed751d2))


### Bug Fixes

* **create:** check branch_pattern against the real spelling of an existing branch ([8dbc375](https://github.com/EndersonPro/flutree/commit/8dbc37589d31039491e8b64b1818a17505811da3))
* **create:** refuse at plan time a branch spelling that collides by case on a case-insensitive repo ([e4404dc](https://github.com/EndersonPro/flutree/commit/e4404dc044448899f14dae5bda87d8a52756a5d5))
* **create:** refuse a branch held by another worktree naming its workspace ([b9ca867](https://github.com/EndersonPro/flutree/commit/b9ca867e41c1a600f9de1014e3044dd789bcfae8))
* **overrides:** regenerate package overrides through one function so linking leaves no trace ([ea447cc](https://github.com/EndersonPro/flutree/commit/ea447cc691dfdcd85ec6efbdc3300d56db6ef304))
* **unlink-remote:** pin flow-style git mappings and re-parse the pubspec before writing ([9ef2065](https://github.com/EndersonPro/flutree/commit/9ef2065ae3e91b8596452a0276edbbc87d811507))

### Deprecated

None. (`--reuse-worktree` was added and removed during this release cycle and was never published.)

## [2.4.0](https://github.com/EndersonPro/flutree/compare/v2.3.0...v2.4.0) (2026-11-29)


### Features

* **add-repo:** relink a linked workspace and report link_refresh ([3c74c1b](https://github.com/EndersonPro/flutree/commit/3c74c1b6566cfd423fca79a3c70f7669c3d90c32))
* **app:** add the sync service and its git capability ([c319827](https://github.com/EndersonPro/flutree/commit/c3198278ca3d75293b7ac7d21636cfe15c825f7e))
* **cli:** add flutree sync with dry-run, strategies and flutree.sync/v1 ([fec9d70](https://github.com/EndersonPro/flutree/commit/fec9d7055b96b90874b5d37cbc37ca40211dddf8))
* **complete:** delete proven squash merges, infer bases and list work at risk ([c01b77d](https://github.com/EndersonPro/flutree/commit/c01b77d415cb079887ba6dc6a92b34d089ebd9a6))
* **create:** add --from-existing to join or restore an existing ticket ([6577450](https://github.com/EndersonPro/flutree/commit/6577450b8f8c82a694fa0ec57749692d5ebc834c))
* **create:** select packages of a repository without a root pubspec as &lt;repo&gt;:<subpath> ([46a15f0](https://github.com/EndersonPro/flutree/commit/46a15f078e0424da95eb9d4b77ce1d583e6566fb))
* **link-remote:** root rule, package overrides, nested blocks, origin check and offline ([c6cee92](https://github.com/EndersonPro/flutree/commit/c6cee92fbdf516b0d41b280bffeb0a947c588b37))
* **mcp:** add sync_workspace and document sync for agents ([74ed3a1](https://github.com/EndersonPro/flutree/commit/74ed3a1f416072254d8116d80483a06e90fe1faf))
* **mcp:** ask link_remote decisions through elicitation ([47a5e70](https://github.com/EndersonPro/flutree/commit/47a5e70088a68b5d44c06b0f2d7728b54b288224))
* **mcp:** expose from_existing and offline on plan_create and create_workspace ([c500583](https://github.com/EndersonPro/flutree/commit/c5005835108cb12295911115e76a18c8a5ee60cc))
* **mcp:** expose link_remote root rule, package overrides and offline to agents ([295a3fd](https://github.com/EndersonPro/flutree/commit/295a3fd06e761da1ebdcd27711e499bd22962580))
* **mcp:** mention clean_worktree, get_version and create_worktree in the instructions and the guide ([519a4f0](https://github.com/EndersonPro/flutree/commit/519a4f0903689312faf881a5b3409e0985888e4c))
* **push:** push the workspace branches in dependency order ([9c8ed1d](https://github.com/EndersonPro/flutree/commit/9c8ed1d9c42297c63746f406683da9ab5f07b63b))
* **remove-repo:** remove one package repository from a workspace ([dadd03a](https://github.com/EndersonPro/flutree/commit/dadd03a6da57265593584ee09485d1c8fe4b48d0))
* **status:** report what is ready to push ([4aed9f4](https://github.com/EndersonPro/flutree/commit/4aed9f41c74b90dd25095291dd848435a3fcd245))
* **unlink-remote:** refuse edited blocks, check pinned tags on origin, flag stale overrides ([da0035c](https://github.com/EndersonPro/flutree/commit/da0035cc85784acf798d336d9327d59afa486d67))


### Bug Fixes

* **cleanup:** resolve orphan worktrees, report removals honestly and flag base ties ([3cfef91](https://github.com/EndersonPro/flutree/commit/3cfef91ad12a3c1238cca4f5276263b2ff35df0c))
* **complete:** name a way that exists to resolve a tied base ([7e852a9](https://github.com/EndersonPro/flutree/commit/7e852a9ec6d8b14a039fa4bb99fa6ceacb42e24d))
* **create:** keep a folder name with a colon as a path in package base keys, describe members in plan_create ([47fd39f](https://github.com/EndersonPro/flutree/commit/47fd39ffe09576f0c99b7ebf9019b06e77d1e294))
* **doctor:** report base_source on inferred bases ([4e1511f](https://github.com/EndersonPro/flutree/commit/4e1511f3e3dc8164b726461b34a2ca8c83742a80))
* **link-remote:** merge a take-over into a single managed block per file ([5a9266b](https://github.com/EndersonPro/flutree/commit/5a9266ba80d82d2e2479958e1551688b56f42eb2))
* **link-remote:** override same-repository siblings declared by git URL, never link the root app in packages with --package-overrides all ([c54590e](https://github.com/EndersonPro/flutree/commit/c54590e4861cedc92b6a1c9e2870d7323bac224a))
* **list:** count package repositories from the whole registry and add member_count for subfolder packages ([29862a4](https://github.com/EndersonPro/flutree/commit/29862a4bef693546919dd2e850623987de8d6fb0))
* **mcp:** edit only the flutree command in place on repair ([2e37985](https://github.com/EndersonPro/flutree/commit/2e37985582c36ed4471802570c7a695f80a3afa0))
* **mcp:** name tool arguments in link_remote error hints ([498b9ff](https://github.com/EndersonPro/flutree/commit/498b9ff8f062a6cc8ea0edd25fc682f027b384dd))
* **mcp:** say that confirmation is required when mcp doctor --fix has no terminal ([c8dfa55](https://github.com/EndersonPro/flutree/commit/c8dfa55edd166f81535e5d9c5431d7d7b11d433a))
* **prune:** keep the real unmerged_commits on an ambiguous base and mark it unverified through base_ambiguous ([709cf41](https://github.com/EndersonPro/flutree/commit/709cf41cc4c3d3ad6558f9b6d469294d22983f72))
* **prune:** keep the registry entry and give a manual fix when git metadata removal fails ([965a643](https://github.com/EndersonPro/flutree/commit/965a643bd4ba6e0db5ec05734080996c053178d9))
* **prune:** report base_source on unregistered entries ([3fa7288](https://github.com/EndersonPro/flutree/commit/3fa728883f3dbc90aad7c5eb6b74f57169326f0e))
* **push:** compare an existing destination with its own remote branch ([2d9f050](https://github.com/EndersonPro/flutree/commit/2d9f050372a0ab141997ebd0de0e051a10c07043))
* **push:** refuse the inferred base branch when none is recorded ([5a3617f](https://github.com/EndersonPro/flutree/commit/5a3617f9b8581dd230295d53bccddccca32ed7be))
* **push:** stop the plan on a real dependency-order error ([cfdff43](https://github.com/EndersonPro/flutree/commit/cfdff438d607d370b298716e36d18064745ae26a))
* **remove-repo:** delete the empty root pubspec_overrides.yaml when the last package leaves ([8802493](https://github.com/EndersonPro/flutree/commit/88024935c580ba79172e8d6922f3759d1cabed6f))
* **status:** do not list zero-commit branches as missing on origin and document on_origin ([4b4992c](https://github.com/EndersonPro/flutree/commit/4b4992c89c5974490c5336ef0afc44e2caf33b05))
* **sync:** give a failed fetch its own hint instead of create's stale-ref wording ([1484f7b](https://github.com/EndersonPro/flutree/commit/1484f7bdd6be4aca8bfa0c069e37e9d0db27914c))
* **sync:** keep offline mode when relinking ([33981d5](https://github.com/EndersonPro/flutree/commit/33981d5b79bb8cf2fb63fb618ed8dab1dea032a2))
* **sync:** set managed blocks aside while syncing a linked workspace ([4c479b1](https://github.com/EndersonPro/flutree/commit/4c479b13e130949d3aa631c14cd42c7d75dc352e))
* **unlink-remote:** accept a branch or sha pin and report what was checked ([3354c9a](https://github.com/EndersonPro/flutree/commit/3354c9ac34cded1a32dfdc3dc1b74117d9c19917))
* **unlink-remote:** report edited checksum lines as such instead of every block line ([b653368](https://github.com/EndersonPro/flutree/commit/b653368c8a5558409964b9775c1d67531c45673c))

### Deprecated

* `flutree mcp doctor --force` is deprecated and has no effect: `--fix` edits the `command` value in place and keeps comments. The flag is still accepted and prints a warning on stderr. Replacement: none, drop the flag. Removal: next major version.
* `flutree mcp install --repair --force` is deprecated in that combination: it prints a warning on stderr and the repair is unchanged. Replacement: none, drop `--force`. `flutree mcp install --force` without `--repair` is not deprecated. Removal of the combination: next major version.

## [2.3.0](https://github.com/EndersonPro/flutree/compare/v2.2.0...v2.3.0) (2026-11-28)


### Features

* **link-remote:** add link-remote, unlink-remote and check-unlinked ([e710f30](https://github.com/EndersonPro/flutree/commit/e710f30b178091317ec4db79d3a557d87cc847a4))
* **link-remote:** add the managed pubspec block engine ([2640110](https://github.com/EndersonPro/flutree/commit/26401106007d994effe500ddb6ec8bb1f9759bcb))
* **mcp:** add link_remote, unlink_remote and check_unlinked tools ([3e834ab](https://github.com/EndersonPro/flutree/commit/3e834ab4583d61be5c5ce66090d35e250be6c75b))
* **mcp:** add mcp install --repair and a doctor repair action ([0c5e51e](https://github.com/EndersonPro/flutree/commit/0c5e51efdd79dbb6af3cf632890232f05eff22d6))
* **mcp:** add the team profile tools and report the applied profile ([595d00d](https://github.com/EndersonPro/flutree/commit/595d00db98cffb66b21e557ea8918a4039b7c938))
* **profile:** add the team profile model, origin matching and the https/file source ([18515b3](https://github.com/EndersonPro/flutree/commit/18515b323f2a6e29276678063fe39f0fad337b4b))
* **profile:** apply team profiles in create, add-repo, link-remote and prune ([328bb44](https://github.com/EndersonPro/flutree/commit/328bb447b8ce408d2302e4fdd3d5626a07339548))
* **prune:** infer the base of records without one and detect squash merges ([cbf6540](https://github.com/EndersonPro/flutree/commit/cbf65407cb95ad4d49950bb2e6c99eb02bc41d79))
* **prune:** remove everything, legacy entries and unregistered folders consistently ([ff26da4](https://github.com/EndersonPro/flutree/commit/ff26da46dce09c9dcdea64f8622623eb5534d024))


### Bug Fixes

* **link-remote:** follow dependencies declared by nested packages ([14878a5](https://github.com/EndersonPro/flutree/commit/14878a510e0e0934abbd2409315b2f701167c4b7))
* **link-remote:** give taken-over entries back exactly where they were ([418396f](https://github.com/EndersonPro/flutree/commit/418396f6beb8969db9ba5228ea08242dfed49bee))
* **link-remote:** write removal-only changes when nothing is linked any more ([2546a07](https://github.com/EndersonPro/flutree/commit/2546a075809add85892c61017135a08d626ddfbf))
* **mcp:** report unreadable client configs in mcp install --repair ([e369fbb](https://github.com/EndersonPro/flutree/commit/e369fbb5cbde783e73b1565962de79d0df7f616a))
* **mcp:** treat an existing file as executable on Windows ([6139f94](https://github.com/EndersonPro/flutree/commit/6139f94f55df1a6e979cef03cb448cd91d1e5353))
* **prune:** accept a merged pull request only when it covers the branch tip ([ad54bde](https://github.com/EndersonPro/flutree/commit/ad54bde9dfc20c5f517bb9a5e2decd0bb4473d3e))

### Deprecated

None.

## [2.2.0](https://github.com/EndersonPro/flutree/compare/v2.1.0...v2.2.0) (2026-11-28)


### Features

* **cleanup:** add prune, delete merged branches on complete, show size and age ([190b8a8](https://github.com/EndersonPro/flutree/commit/190b8a8581ae221b823381ed4702262050080ed3))
* **config:** store per-project defaults in the local config instead of .flutree.yaml ([fd80df9](https://github.com/EndersonPro/flutree/commit/fd80df9594a5ae2e28b1f9440a0f27c51b0b956f))
* **create:** leave no side effects in the repos and keep the local base current ([31521ad](https://github.com/EndersonPro/flutree/commit/31521adeefe42b4badfe1fbe0e83efae700b7cb2))
* **mcp:** expose per-project config and report where to open the agent ([6207397](https://github.com/EndersonPro/flutree/commit/6207397b174484f723e27fed4700ce151878da26))
* report verified worktree state, add status and doctor, type fetch errors ([c84ff52](https://github.com/EndersonPro/flutree/commit/c84ff520d0469a1d713c9c7d557a6cdb6ad51b2f))
* **verify:** add verify-remote to check a workspace against remote refs ([bdbddcf](https://github.com/EndersonPro/flutree/commit/bdbddcf2c3bed92a1b4d86fc4b8c8c5f45aa6793))


### Bug Fixes

* **create,sdk:** keep synced bases per call and rerun the manager on dangling links ([15ba9eb](https://github.com/EndersonPro/flutree/commit/15ba9ebcbd240588041c2dd861b3f4f048b90503))
* **doctor,complete:** scope worktree cleanup to flutree worktrees, keep packages consistent ([6bab06a](https://github.com/EndersonPro/flutree/commit/6bab06a8b1ff3862652bc9913d1e534421efdcde))
* **doctor,status:** report failed inspections and unknown merge state instead of assuming ([b57f357](https://github.com/EndersonPro/flutree/commit/b57f35735012bc77041b9667919f8dfa908f8787))
* **git:** redact credentials from remote URLs in fetch errors ([d6a0d3e](https://github.com/EndersonPro/flutree/commit/d6a0d3e89b6df39239c02b47243626f300af2a7e))
* **mcp,verify:** match package bases by repository, honor empty copy_root_files, restore committed lockfiles ([b40346d](https://github.com/EndersonPro/flutree/commit/b40346d9c17f87eeae9b1bed32a334738ef82621))
* **mcp:** write a stable binary path and repair versioned client entries ([70f1e5f](https://github.com/EndersonPro/flutree/commit/70f1e5fa0e05b50d5c84daf67bed10d424eae832))
* **prune:** never treat a broken workspace with its folder on disk as safe ([4810068](https://github.com/EndersonPro/flutree/commit/4810068c9fc4d5bad674c78bb0f966d66d8b3be0))
* **verify:** keep the user's ssh selection when making git non-interactive ([556bcad](https://github.com/EndersonPro/flutree/commit/556bcadad378b85ce5c1f874453e98af396208fa))
* **verify:** never wait for git credential or ssh prompts in verify-remote ([9ddbe26](https://github.com/EndersonPro/flutree/commit/9ddbe26d5fbbdbf6e854a4f634329341fad19f02))
* **windows:** read config and registry with FILE_SHARE_DELETE so saves can replace them ([5cfacfb](https://github.com/EndersonPro/flutree/commit/5cfacfb92588882ca881bbe65fa2009f07776607))
* **windows:** replace config files with a POSIX-semantics rename ([66f7abf](https://github.com/EndersonPro/flutree/commit/66f7abf7c0952a5c4ddf7485d4d58bda6a048f74))
* **windows:** retry atomic replace, accept forward-slash paths, make the suite portable ([b2316d0](https://github.com/EndersonPro/flutree/commit/b2316d0ca7d1f6e57eb6bdff148000ecf9f2575b))

## [2.1.0](https://github.com/EndersonPro/flutree/compare/v2.0.0...v2.1.0) (2026-11-27)


### Features

* **overrides:** give each package worktree its own pubspec_overrides.yaml ([5a0a6a6](https://github.com/EndersonPro/flutree/commit/5a0a6a65fc853c9aad81274f03c0d183fac1bcc3))


### Bug Fixes

* **overrides:** ignore transitive members' dev_dependencies ([5d03bda](https://github.com/EndersonPro/flutree/commit/5d03bda5bf853427a598d69bc9ba92ffdc438cbe))

## [2.0.0](https://github.com/EndersonPro/flutree/compare/v1.1.1...v2.0.0) (2026-11-27)


### ⚠ BREAKING CHANGES

* **mcp:** MCP complete_worktree and pubget with force=true now require confirmation (elicitation or confirm=true) before acting.
* **cli:** long flags require two dashes; single-dash forms such as `-all` or `-json` accepted by the previous stdlib parser are rejected.
* **cli:** help output is Cobra-formatted, usage hints say [flags] instead of [options], and unknown commands report `unknown command "x" for "flutree"` instead of `No such command 'x'.`

### Features

* **cli:** migrate command layer to spf13/cobra ([a169fa1](https://github.com/EndersonPro/flutree/commit/a169fa155f63eecc627e623859507904006a5964))
* **config:** persist workspace.generate to control VSCode workspace creation ([47a6b54](https://github.com/EndersonPro/flutree/commit/47a6b54bf4b96c8f77c2b241e06385ccb8230922))
* **create:** pick the root repo directly and add packages from any folder ([9fc3a77](https://github.com/EndersonPro/flutree/commit/9fc3a77275b0adc8a366bcba051a7b01c11baf8b))
* **create:** pick the scope folder interactively from anywhere ([62434ec](https://github.com/EndersonPro/flutree/commit/62434ec08852260f89581451949c18b6e07a980a))
* **mcp:** ask the user through elicitation and add guided flow prompts ([b7ea3c8](https://github.com/EndersonPro/flutree/commit/b7ea3c8227cee7c3d0ef65ee44fd6c8f56a8991e))
* **mcp:** install into more agents, scoped, with dry-run, uninstall and doctor ([305a0b8](https://github.com/EndersonPro/flutree/commit/305a0b88051c282938f43a8d898fd175595b50fd))
* **mcp:** record each worktree's base branch and report ahead/behind ([93c0e78](https://github.com/EndersonPro/flutree/commit/93c0e782f0a72e467dd5b57f78f0d013aa8cdd50))
* **mcp:** teach agents the workflow and expose planning and inspection tools ([28df326](https://github.com/EndersonPro/flutree/commit/28df32696569cb81f09e4699daecec98d098d4d7))
* **sdk:** prepare the Flutter SDK with fvm or puro in every new worktree ([a304e77](https://github.com/EndersonPro/flutree/commit/a304e77e4152cd6a4aad26410b009c472d1e40a1))


### Bug Fixes

* address Codex review findings on PR [#56](https://github.com/EndersonPro/flutree/issues/56) ([21a1324](https://github.com/EndersonPro/flutree/commit/21a1324d83992e216cfc68c4f4a5ace6a7f09c86))
* **ci:** retire release-brew job, goreleaser is sole release publisher ([6ba0486](https://github.com/EndersonPro/flutree/commit/6ba0486346cae31e7d2195d12e29afd5d4bd4f5d))
* **cli:** keep stdout to a single JSON document in pubget and create ([6d110e4](https://github.com/EndersonPro/flutree/commit/6d110e451629067789d265d3ab140d4d87856ef1))
* **cli:** route --version through the version command ([3cd035a](https://github.com/EndersonPro/flutree/commit/3cd035a74d473f799c5cd6a37ec977f1a166ad3f))
* **complete:** stop dirtying the root worktree with a .gitignore edit ([3d5e423](https://github.com/EndersonPro/flutree/commit/3d5e42395919be20561ead389b3051e71788cf1b))
* **create:** accept any commit-ish package base and start from origin when only remote ([75dfb36](https://github.com/EndersonPro/flutree/commit/75dfb36ca89c94408403780b3c5588a9c271a788))
* **create:** skip pubspec_overrides.yaml when no packages are selected ([5ac51e7](https://github.com/EndersonPro/flutree/commit/5ac51e7c963f12f89a15d3d10fa69204f184006b))
* **mcp:** follow OpenCode's servers layout, respect JSONC and quiet doctor ([65e0484](https://github.com/EndersonPro/flutree/commit/65e04840236d30b3733b8d7934e6593f287299ff))
* **mcp:** never write on install --dry-run and fail doctor on unreadable configs ([b04491d](https://github.com/EndersonPro/flutree/commit/b04491d23dcfb5d31d3a10fe6cfdbd5ce315e22b))
* **mcp:** treat an elicitation accept without confirm as a decline ([060bf88](https://github.com/EndersonPro/flutree/commit/060bf883c891c886f07df9c96de8a8eb933ebd41))
* **overrides:** carry root pubspec dependency_overrides into pubspec_overrides.yaml ([cbad141](https://github.com/EndersonPro/flutree/commit/cbad1411ba0a4060e34f8eca481de4d009b58e4f))
* **overrides:** keep in-repo path overrides pointing at the worktree copy ([39e5678](https://github.com/EndersonPro/flutree/commit/39e56788eea540b78f7e0133da0086e08b017730))
* **overrides:** resolve the whole dependency graph from the worktrees ([eba99ff](https://github.com/EndersonPro/flutree/commit/eba99ffbe49e16159f72b484ea98d79a1daf7206))
* prune stale worktrees, roll back failed create, align JSON error codes ([d8030dc](https://github.com/EndersonPro/flutree/commit/d8030dcac1a1be8724d87dd4085100b5c97c57f1))


### Tests

* **cli:** pin JSON envelopes and repeatable flags; document single-dash break ([d4cb1e9](https://github.com/EndersonPro/flutree/commit/d4cb1e96217a4b88e91f29afd63f3cf043917f88))

## [1.1.1](https://github.com/EndersonPro/flutree/compare/v1.1.0...v1.1.1) (2026-06-12)


### Bug Fixes

* **ci:** chain goreleaser into release-please workflow since GITHUB_TOKEN tags cannot trigger workflows ([92bf72c](https://github.com/EndersonPro/flutree/commit/92bf72c7ddb8ce9c69fa42e8b6a8de06c1e6b4ec))
* **release:** add missing MIT LICENSE file required by release archives ([88fcb17](https://github.com/EndersonPro/flutree/commit/88fcb17c689cf074e67fc441209e50f3f44d187c))

## [1.1.0](https://github.com/EndersonPro/flutree/compare/v1.0.2...v1.1.0) (2026-06-12)


### Features

* **build:** guard cli_contract_test.go for non-Windows and extract projectRoot helper ([6b78541](https://github.com/EndersonPro/flutree/commit/6b785412176fb6b19bdd542405b3523a944d315e))
* **ci:** add release.yml goreleaser workflow triggered on v* tag push ([41d24b1](https://github.com/EndersonPro/flutree/commit/41d24b117f4fb8c80fc1262ba538c86b325277f3))
* **ci:** add windows-build cross-compile CI job to tests.yml ([bd42331](https://github.com/EndersonPro/flutree/commit/bd4233176f62ea63e18fcf9af46555cacb7c5a47))
* **release:** add .goreleaser.yaml for multi-platform build and publish ([649ee4b](https://github.com/EndersonPro/flutree/commit/649ee4b04d4a99698c76f09c407b5af9e73c9c4d))
* **update:** add GOOS seam to BrewGateway with Scoop update hint on Windows ([0ba4e84](https://github.com/EndersonPro/flutree/commit/0ba4e84a2af1c8c58b26b210ae8ab107c473d50b))


### Bug Fixes

* **release:** align goreleaser assets with existing naming, append mode, and pinned version ([6bb9ac7](https://github.com/EndersonPro/flutree/commit/6bb9ac7e6d0a3c4bc2bbc8a5e6bc745f496cd89a))
* **release:** migrate to goreleaser v2 formats syntax and document brews deprecation decision ([ccd1804](https://github.com/EndersonPro/flutree/commit/ccd1804f0c21686fcd17a5d4f0e27f4e361fa93a))
* **release:** restore linux/arm64 build target per spec ([ce43190](https://github.com/EndersonPro/flutree/commit/ce4319007c033f0526b3bd39d94e4fd7d9e681ec))

## [1.0.2](https://github.com/EndersonPro/flutree/compare/v1.0.1...v1.0.2) (2026-06-12)


### Bug Fixes

* **mcp:** require base_branch and expose sync_with_remote in create_worktree ([931bf0b](https://github.com/EndersonPro/flutree/commit/931bf0be899406fe1926b631c7102bf27e9026b1))

## [1.0.1](https://github.com/EndersonPro/flutree/compare/v1.0.0...v1.0.1) (2026-06-12)


### Bug Fixes

* **app:** carry pubspec.yaml dependency_overrides into pubspec_overrides.yaml ([128c938](https://github.com/EndersonPro/flutree/commit/128c93818b627fefc09e6eef9b85209353706520))
* **cli:** list mcp command in flutree --help ([587a6ee](https://github.com/EndersonPro/flutree/commit/587a6eefc6e6fe90fdcdba8eb630a5d7cfdf4af2))

## [1.0.0](https://github.com/EndersonPro/flutree/compare/v0.17.0...v1.0.0) (2026-06-12)


### Features

* **cli:** add mcp command dispatch for serve and install subcommands ([fd8e02e](https://github.com/EndersonPro/flutree/commit/fd8e02e482c1758fcd3013eceaa3ff495e7c55ea))
* **mcp:** add MCP server adapter with 9 tool handlers and error mapping ([89d8fb4](https://github.com/EndersonPro/flutree/commit/89d8fb49c2da1273e71451ec916730c4d9bee8a8))
* **mcpinstall:** add Claude Code config merger with non-destructive JSON merge ([fbdad8f](https://github.com/EndersonPro/flutree/commit/fbdad8fa2d5ce7e7ff916f96671ce23562eb13d9))
* **mcpinstall:** add Codex TOML config merger for mcp_servers.flutree table ([f528ea0](https://github.com/EndersonPro/flutree/commit/f528ea008b3a51e6073dd705c8cbd473c73650e5))
* **mcpinstall:** add Installer orchestrator with client filter and exec injection ([ad0bc74](https://github.com/EndersonPro/flutree/commit/ad0bc74d3c0a18a07829ccae43d4d9e114860547))
* **mcpinstall:** add OpenCode config merger with JSONC comment detection ([3814a8c](https://github.com/EndersonPro/flutree/commit/3814a8c6a94a0ca83f0868ead4ffcd6d37d84af4))
* **mcpinstall:** add shared types, atomic write helpers, and exec resolver ([5ca225a](https://github.com/EndersonPro/flutree/commit/5ca225ad80f8935fcc7ef9200bbd0ee7d68bef71))
* release flutree 1.0.0 with MCP server support ([76d67a8](https://github.com/EndersonPro/flutree/commit/76d67a8b908a0e3ece3c59f79ce541d069368171))


### Bug Fixes

* **cli:** enforce --json rejection in mcp serve and fix error categories ([baba985](https://github.com/EndersonPro/flutree/commit/baba9859ec33f6538897e943ff73f63a06dff21d))
* **mcpinstall:** preserve config permissions, gate comment loss, surface detect errors ([d39c706](https://github.com/EndersonPro/flutree/commit/d39c706e61bcc11daf9c52d7966d04ffe5c255e8))
* **mcp:** validate required tool args and wire ignored schema fields ([66e9d45](https://github.com/EndersonPro/flutree/commit/66e9d45386bd9d54523945f5d65d1501167d3fe9))

## [0.17.0](https://github.com/EndersonPro/flutree/compare/v0.16.1...v0.17.0) (2026-04-23)


### Features

* **cli:** add --json flag for JSON output in commands and error handling ([3dce97a](https://github.com/EndersonPro/flutree/commit/3dce97aa0bcbde7d2accc13ee6a077b1986f97e5))

## [0.16.1](https://github.com/EndersonPro/flutree/compare/v0.16.0...v0.16.1) (2026-04-22)


### Bug Fixes

* **app:** merge existing pubspec_overrides.yaml instead of overwriting ([f580642](https://github.com/EndersonPro/flutree/commit/f58064224ca02d562c101b5bc77d779b9f06abc7))

## [0.16.0](https://github.com/EndersonPro/flutree/compare/v0.15.1...v0.16.0) (2026-04-22)


### Features

* **app:** add clean/config services and add-repo wizard core ([7acdcdf](https://github.com/EndersonPro/flutree/commit/7acdcdf080e1d470c64beb8ad67186d696234b79))
* **cli:** wire config, clean, interactive add-repo, and table UX ([c98a145](https://github.com/EndersonPro/flutree/commit/c98a1457803c97233b69cc319fbb86b9b1640e2a))


### Bug Fixes

* **test:** set COLUMNS=200 in testEnv for list table tests ([fd94410](https://github.com/EndersonPro/flutree/commit/fd944105e974f5f5d458c236a8a14b2f58d467bd))
* **ui:** terminalWidth reads COLUMNS env var for CI/non-TTY compatibility ([1e671e9](https://github.com/EndersonPro/flutree/commit/1e671e98a774d49caff9e27b85ec7ff9475b475d))

## [0.15.1](https://github.com/EndersonPro/flutree/compare/v0.15.0...v0.15.1) (2026-04-05)


### Bug Fixes

* **version:** output clean semver for CI compatibility ([c07d2d9](https://github.com/EndersonPro/flutree/commit/c07d2d93ab8cda88dfd8cf1708f0bf68e2c9708c))
* **version:** output clean semver for CI compatibility ([b5db14e](https://github.com/EndersonPro/flutree/commit/b5db14ef7b656f17173b25a94de33f0cd39240f7))

## [0.15.0](https://github.com/EndersonPro/flutree/compare/v0.14.0...v0.15.0) (2026-04-05)


### Features

* **sync:** fetch remote branch before creating worktree when it exists on origin ([d94d5f5](https://github.com/EndersonPro/flutree/commit/d94d5f581973379b8e1af07d533456b6fa7d3fb4))

## [0.14.0](https://github.com/EndersonPro/flutree/compare/v0.13.0...v0.14.0) (2026-04-04)


### Features

* add explicit root-only create and global list scopes ([6a50f67](https://github.com/EndersonPro/flutree/commit/6a50f679b8400d1501ec376fca5dcbe5092042da))
* enhance add-repo service with sync policy and branching resolution ([b06b2f5](https://github.com/EndersonPro/flutree/commit/b06b2f5045efa70c3a73d36193bb6bcbe8956f7f))
* flutree go-only baseline v0.7.0 ([6109569](https://github.com/EndersonPro/flutree/commit/6109569e7b17e323cdd0a28376e928672400fe76))
* harden worktree lifecycle and add CLI version/update contracts ([c8dce36](https://github.com/EndersonPro/flutree/commit/c8dce36b832fc15c45eada4c33dfe7433e40336c))
* refine create flow and document recent CLI updates ([5e13925](https://github.com/EndersonPro/flutree/commit/5e13925852ab1ea96e9d6b000e04e9d83934323f))
* release v0.8.0 with interactive workflows and pubget ([0eb1b31](https://github.com/EndersonPro/flutree/commit/0eb1b3139abb60f8f31f80ff1694fb426a6669ee))

## [0.13.0](https://github.com/EndersonPro/flutree/compare/v0.12.0...v0.13.0) (2026-04-04)


### Features

* enhance add-repo service with sync policy and branching resolution ([b06b2f5](https://github.com/EndersonPro/flutree/commit/b06b2f5045efa70c3a73d36193bb6bcbe8956f7f))

## [0.12.0](https://github.com/EndersonPro/flutree/compare/v0.11.0...v0.12.0) (2026-03-26)


### Features

* add explicit root-only create and global list scopes ([6a50f67](https://github.com/EndersonPro/flutree/commit/6a50f679b8400d1501ec376fca5dcbe5092042da))
* flutree go-only baseline v0.7.0 ([6109569](https://github.com/EndersonPro/flutree/commit/6109569e7b17e323cdd0a28376e928672400fe76))
* harden worktree lifecycle and add CLI version/update contracts ([c8dce36](https://github.com/EndersonPro/flutree/commit/c8dce36b832fc15c45eada4c33dfe7433e40336c))
* refine create flow and document recent CLI updates ([5e13925](https://github.com/EndersonPro/flutree/commit/5e13925852ab1ea96e9d6b000e04e9d83934323f))
* release v0.8.0 with interactive workflows and pubget ([0eb1b31](https://github.com/EndersonPro/flutree/commit/0eb1b3139abb60f8f31f80ff1694fb426a6669ee))

## [0.11.0](https://github.com/EndersonPro/flutree/compare/v0.10.0...v0.11.0) (2026-03-26)


### Features

* add explicit root-only create and global list scopes ([6a50f67](https://github.com/EndersonPro/flutree/commit/6a50f679b8400d1501ec376fca5dcbe5092042da))
* flutree go-only baseline v0.7.0 ([6109569](https://github.com/EndersonPro/flutree/commit/6109569e7b17e323cdd0a28376e928672400fe76))
* harden worktree lifecycle and add CLI version/update contracts ([c8dce36](https://github.com/EndersonPro/flutree/commit/c8dce36b832fc15c45eada4c33dfe7433e40336c))
* refine create flow and document recent CLI updates ([5e13925](https://github.com/EndersonPro/flutree/commit/5e13925852ab1ea96e9d6b000e04e9d83934323f))
* release v0.8.0 with interactive workflows and pubget ([0eb1b31](https://github.com/EndersonPro/flutree/commit/0eb1b3139abb60f8f31f80ff1694fb426a6669ee))

## [0.10.0](https://github.com/EndersonPro/flutree/compare/v0.9.2...v0.10.0) (2026-03-26)


### Features

* add explicit root-only create and global list scopes ([6a50f67](https://github.com/EndersonPro/flutree/commit/6a50f679b8400d1501ec376fca5dcbe5092042da))
* flutree go-only baseline v0.7.0 ([6109569](https://github.com/EndersonPro/flutree/commit/6109569e7b17e323cdd0a28376e928672400fe76))
* harden worktree lifecycle and add CLI version/update contracts ([c8dce36](https://github.com/EndersonPro/flutree/commit/c8dce36b832fc15c45eada4c33dfe7433e40336c))
* refine create flow and document recent CLI updates ([5e13925](https://github.com/EndersonPro/flutree/commit/5e13925852ab1ea96e9d6b000e04e9d83934323f))
* release v0.8.0 with interactive workflows and pubget ([0eb1b31](https://github.com/EndersonPro/flutree/commit/0eb1b3139abb60f8f31f80ff1694fb426a6669ee))

## [0.9.0] - 2026-03-25

### Added
- Stable CLI version surface with both `flutree --version` and `flutree version`.
- Brew-only auto-update commands: `flutree update --check`, `flutree update --apply`, and `flutree update` (default apply path), including machine-parseable output.
- Update service and Homebrew gateway with test coverage for check/apply and unavailable-brew failure paths.

### Changed
- `create` now requires explicit confirmation before reusing an existing branch; non-interactive mode requires `--reuse-existing-branch`.
- New-branch creation now syncs the configured base branch before creating worktrees and blocks creation if sync fails.
- Package branch derivation now preserves the exact explicit/default root branch token deterministically.
- Documentation now includes the version/update command contract, update mode behavior, and brew-only scope.

### Fixed
- `complete` now treats missing worktree paths as stale registry drift, performs cleanup, and returns success.
- Integration fixtures now provision a local origin in test repositories so base-branch sync checks run consistently.

## [0.8.0] - 2026-03-25

### Added
- Interactive create wizard using Bubble Tea (TUI) for guided workflow when terminal supports it.
- New `pubget` command to run `pub get` in all package repos for a managed workspace in parallel, with root-final ordering.
- `--force` option for `pubget` command to clean cache and remove pubspec.lock before pub get.
- Tabular terminal output improvements with better formatting and interactive selection features.
- New UI components using Bubble Tea and Lip Gloss for enhanced terminal experience.
- Integration tests for CLI contract, docs contract, and release verification.

### Changed
- Improved workspace lifecycle safety by hiding package rows in list command.
- Enhanced `complete` command to cascade across associated packages and remove managed root containers.
- Auto-ignore `pubspec_overrides.yaml` in .gitignore when creating workspaces.
- Generate per-package branches based on workspace name for better organization.
- Update create dry-run plan to support interactive and non-interactive modes consistently.
- Safer completion flow that handles associated packages and validates container paths.

### Fixed
- Container path validation for worktree completion to prevent unsafe removals.
- Race conditions in parallel package operations during pubget execution.
- Gitignore handling to prevent duplicate entries for pubspec_overrides.yaml.

## [0.7.0] - 2026-03-25

### Added
- New Go CLI entrypoint at `cmd/flutree`.
- Layered Go architecture under `internal/`:
  - `internal/app`
  - `internal/domain`
  - `internal/infra`
  - `internal/runtime`
  - `internal/ui`
- Go test suite bootstrap for core services.
- Release pipeline alignment for Go binary packaging.

### Changed
- Migrated core command flows (`create`, `list`, `complete`) from Python to Go.
- Updated release packaging script to build with `go build`.
- Updated documentation for Go-first development and testing.

### Removed
- Legacy runtime and test stack replaced by Go implementation.
