# AGENTS.md

Rules for AI coding agents working on Ikemen GO. They come from [CONTRIBUTING.md](CONTRIBUTING.md) and from review feedback on agent-made pull requests. Read CONTRIBUTING.md too. When the user's instructions conflict with this file, ask.

## Project

Ikemen GO is an open source fighting game engine written in Go, with menus, modes logic, and screens scripted in Lua. It has its own features well beyond M.U.G.E.N, such as rollback netplay, ZSS, 3D stages and custom shaders, and it also runs M.U.G.E.N 1.1 content.

## Where to make changes

| Change | Start here |
|---|---|
| State controller | `src/compiler_functions.go` (parsing) + `src/bytecode.go` (execution) |
| Trigger | `src/compiler.go` (parsing, `triggerMap`) + `src/bytecode.go` (execution) + `src/script.go` (Lua function) |
| Character logic, hit detection | `src/char.go` |
| Stage, camera, backgrounds | `src/stage.go`, `src/camera.go`, `src/bgdef.go` |
| Lifebar (fight screen) | `src/fightscreen.go` |
| Menus and screenpacks | `src/motif.go`, `src/resources/defaultMotif.ini`, `external/script/*.lua` |
| Lua API | `src/script.go`, `docs/pages/Lua.md` |
| Input | `src/input.go`, then every backend: `input_sdl.go`, `input_js.go` |
| Rendering | `src/render.go`, then every backend: `render_gl33.go`, `render_gles32.go`, `render_vk.go`, `render_webgl2.go` (and their `font_*` files) |
| Netplay, rollback, replays | `src/netplay.go`, `src/rollback.go`, `src/state.go`, `src/state_clone.go` |
| Config options | `src/config.go`, `src/resources/defaultConfig.ini` |
| Engine-side game logic (CNS/ZSS) | `data/*.zss` |

## Before writing code

- Read the code around your change and follow how it's written: naming, structure, error handling, where helpers live.
- Reuse what's already there. Don't write a helper the codebase already has, and don't add files, packages or dependencies the change doesn't need.
- Refactor when it makes the result simpler, for example moving existing code to a better function your change adds instead of keeping two versions. Leave unrelated code alone and mention problems you notice there instead.
- Find out why code exists before removing it. Code that looks unused often covers a less obvious path, such as Turns, netplay, replays or character reloading.
- If the request is unclear, or there are several reasonable designs, ask before implementing.

## Code

- Keep the code plain and readable. Prefer a straightforward solution over a clever or heavily abstracted one.
- Comments are in English, short and to the point, usually 1-2 lines. Say why the code is there or what it prevents, not what each line does, and skip comments the code makes obvious. Write them for a reader of the final code, without references to the change, the task or the conversation. Keep existing comments unless your change makes them wrong. Don't start comments with the function's name.
- Format the code you write, but don't reformat existing lines around it, such as realigning struct fields with gofmt. It clutters the diff, and gofmt runs on `develop` after merge.
- Keep M.U.G.E.N content working. Gate a change that would alter how existing characters or stages play behind `ikemenversion` or a compatibility option.
- Match logic must be deterministic, or netplay, rollback and replays desync. Don't use map iteration order, wall-clock time or `math/rand` there. Use the engine's `Rand`/`RandI`/`RandF`.
- Remove debug prints and temporary code before committing.

## Gotchas

- A state controller or trigger needs both its parsing and its execution side. A missing side fails silently.
- A trigger also needs its Lua function in `triggerFunctions()` (or a skip comment) and an entry in `docs/pages/Lua.md`. CI checks both.
- Lua functions registered in `src/script.go` stay in alphabetical order.
- `state.go` is rollback serialization, not character state. Match state you add must be saved and restored there, and `Clone` functions make full copies. Don't skip fields because of how they're used today.
- The Vulkan backend loads the compiled `.spv` files in `src/shaders/`. After editing a GLSL shader, rebuild its `.spv` too.
- `data/*.zss` is compiled by the engine at load time like character code. It isn't Go.

## Docs

- User-facing changes update the existing pages in `docs/pages/` in the same PR. Follow [docs/EDITING.md](docs/EDITING.md), including the `(nightly build only)` markers.
- New Lua functions get an entry in `docs/pages/Lua.md`. New screenpack parameters are documented by comments in `src/resources/defaultMotif.ini`.
- Breaking changes also go in `docs/pages/Updating-to-X.Y.md` for the version `develop` is heading to, e.g. `Updating-to-1.1.md` before 1.1. Keep them short.
- Don't create new docs pages, READMEs, summaries or reports unless asked.

## Commits and pull requests

- PR titles follow Conventional Commits: `<type>(<scope>): <summary>`. Types: `build`, `chore`, `docs`, `feat`, `fix`, `other`, `perf`, `refactor`, `style`, `test`. The scope is optional. The summary is imperative, lowercase, with no period at the end. CI checks the title. It goes into the changelog, so it should say what changes, even if that makes it longer.
- Commit titles should be at most 72 characters. Conventional Commits is optional for them. A revert starts with `revert: ` and the reverted commit's title, and its body says `This reverts commit <SHA>` and why.
- Put review fixes into the commit they belong to (amend or fixup and rebase) and force push, instead of adding follow-up commits.
- Commit messages and PR descriptions: a few plain sentences or bullets on what changes for users and why. Don't break lines by hand inside a sentence. No headings, file-by-file change lists, checklists, emoji, test plans or tool output.
- If the change fixes a GitHub issue, write `Fixes #<issue number>` in the PR description or commit message, so the issue closes on merge.
- Don't open a PR with code nobody has tested. The person submitting builds the engine ([BUILDING.md](BUILDING.md)), tests the change in the menus and matches it affects, and takes responsibility for it, including bugs found after merge (see Contributor Responsibilities in CONTRIBUTING.md). If that hasn't happened, stop and tell the user.
- Branch from `develop` and open the PR against it. Release branches only take cherry-picked fixes.
- One topic per PR. Link the related issue. Discuss major features first, on [GitHub Discussions](https://github.com/ikemen-engine/Ikemen-GO/discussions) or the [Ikemen Go Dev Discord](https://discord.gg/EKJHdFdXpJ).
