# Editing the documentation

`docs/pages/<Page>.md` is published as the wiki page `<Page>` when a change lands on `develop`, replacing the wiki content. `docs/README.md` becomes the wiki Home page.

Update the pages in the same pull request as the code change.

## Lua functions

Every Lua function registered in `systemScriptInit()` in `src/script.go` has an entry under "Embedded functions" in `pages/Lua.md`, as a `` ### `name` `` heading, in alphabetical order.

Every trigger needs a Lua function in `triggerFunctions()` or `triggerRedirection()`, or a `// name (use ...)` comment there saying what to use instead. Lua functions go in the "Trigger functions" list in `pages/Lua.md`, the others in the "CNS triggers without a Lua function" table.

## Checks on pull requests

When a PR touches the compiler (`src/compiler*.go`), `src/script.go`, `docs/pages/` or `.github/docs/`, the `Wiki documentation` workflow runs `docs_coverage.py`. It checks that:

- every state controller, parameter and trigger the engine accepts is documented in the pages;
- every Lua function registered in `systemScriptInit()` in `src/script.go` has an entry in `pages/Lua.md`;
- `triggerMap` in `src/compiler.go` lists every trigger the compiler handles, and nothing else;
- every trigger has a Lua function or a skip comment in `src/script.go`, listed in `pages/Lua.md`.

Only when something is missing does it add the `docs-needed` label, comment with the list, and fail. The label and comment clear themselves once the gaps are fixed. Features inherited unchanged from M.U.G.E.N 1.1 are excluded. Deliberate exceptions go in `.github/docs/coverage-ignore.txt`, with the reason.

Maintainers can also add `docs-needed` by hand for changes the coverage check cannot see (screenpack, lifebar, Lua and so on). The PR then passes once it changes files under `docs/`.

The `Docs` workflow runs on PRs that touch `docs/`:

- `docs_wiki.py check` validates page links, anchors, nightly markers and parameter lines.
- The job summary lists the wiki pages the PR would change.

Run them locally from the repository root:

```bash
python3 .github/scripts/docs_wiki.py check --docs docs
python3 .github/scripts/docs_coverage.py report
```

Keep page file names unchanged. They are the wiki page URLs, and external tools such as [ikemen-merged-docs](https://github.com/potsmugen/ikemen-merged-docs) read the pages from there.

## Line breaks

Write one line per line you want displayed. When the pages are published, every line that continues a paragraph gets a Markdown hard line break.

## State controller and trigger entries

The four reference pages (`State-controllers-(new)`, `State-controllers-(changed)`, `Triggers-(new)`, `Triggers-(changed)`) follow the M.U.G.E.N documentation layout. The coverage check and external tools parse them.

````markdown
## <a name="new_examplectrl">ExampleCtrl</a> (nightly build only)

One or two sentences on what the controller does.

**Required parameters:**

**value = *value_name* (int)**
What the parameter does.

**Optional parameters:**

**time = *duration* (int)**
What the parameter does. Defaults to 1.

**Example:**
```ini
[State Example]
type = ExampleCtrl
trigger1 = Time = 0
value = 1
```
````

- One `##` heading per state controller or trigger, with an explicit `<a name="...">` anchor: `new_<name>` on the "new" pages. Anchors must be unique within a page. Links from other pages and tools depend on them, so do not rename existing anchors.
- On the "changed" pages, use `##` for the controller (`## <a name="changed_explod">Explod parameters</a>`) and `###` per new or changed parameter, with the anchor `changed_<controller>_<parameter>`.
- Write every parameter as `**name = *value* (type)**`, with string values as `"*value*"`. Write "none" under **Required parameters:** when there are none.
- Use `ini` for CNS code blocks, `go` for ZSS and `lua` for Lua.

## Parameters documented elsewhere

When a controller takes the parameters of another one, say so with one of these sentences and a marker comment, instead of repeating the parameters:

```markdown
Accepts all [HitDef](State-controllers-(changed).md#changed_hitdef) parameters. <!-- inherit: hitdef -->

Accepts the [PalFX](State-controllers-(changed).md#changed_palfx) parameters with the `palfx.` prefix, for example `palfx.hue`. <!-- inherit: palfx prefix=palfx. -->
```

The comment is invisible on the wiki. It tells the coverage check where the parameters are documented, so they are not reported as missing. The name after `inherit:` is the controller name in lowercase, as used in CNS.

## New features and changes

Mark new features and changed behavior with `(nightly build only)`:

- at the end of the heading, after the anchor: `## <a name="new_bindid">BindID</a> (nightly build only)`;
- after a parameter line: `**index = *index* (int)** (nightly build only)`;
- as a label for a paragraph inside an existing entry: `**Nightly build only:**`.

When behavior changes, keep the text for the stable version and describe the change in a `**Nightly build only:**` paragraph below it.

## Links

Link to other pages with relative links that include `.md`, for example `[HitDef](State-controllers-(changed).md#changed_hitdef)`. The sync converts them to wiki links.
