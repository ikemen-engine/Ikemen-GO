# Contributing to Ikemen GO

We would love for you to contribute to Ikemen GO and help make it even better than it is today!
As a contributor, here are the guidelines we would like you to follow:

 - [Question or Problem?](#question)
 - [Issues and Bugs](#issue)
 - [Feature Requests](#feature)
 - [Branching and Release Strategy](#branching-strategy)
 - [Code Style Guidelines](#style)
 - [Submission Guidelines](#submit)
 - [PR Message Guidelines](#pr)
 - [Commit Message Guidelines](#commit)

## <a name="question"></a> Got a Question or Problem?

Do not open issues for general support questions as we want to keep GitHub issues for bug reports. Q&As are allowed on [discussions section][discussions], but in most cases we prefer that you use the *ikemen-help* section of [our Discord server][discord], which you can find an invitation to on the [Ikemen GO website][website]. This is because many problems can be solved by members of the community who do not use GitHub. Please remember to check the [wiki][wiki] page before asking a question and use the search bar before creating a new feature request topic.

## <a name="issue"></a> Found a Bug?

If you find a bug, you can help us by [submitting an issue](#submit-issue) to our [GitHub Repository][github].
Even better, you can [submit a Pull Request](#submit-pr) with a fix.

A difference from M.U.G.E.N is not necessarily a bug. Some behavior may intentionally differ rather than reproduce M.U.G.E.N bugs or quirks.

## <a name="feature"></a> Missing a Feature?

You can *request* a new feature by [starting a discussion][discussions] about it in our GitHub Repository.
If you would like to *implement* a new feature, please consider the size of the change in order to determine the right steps to proceed:

* For a **Major Feature**, first open a [discussion][discussions] or bring it up on [our Discord server][discord] and outline your proposal so that it can be discussed.
  This process allows us to better coordinate our efforts, prevent duplication of work, and help you to craft the change so that it is successfully accepted into the project.

* **Small Features** can be crafted and directly [submitted as a Pull Request](#submit-pr).

## <a name="branching-strategy"></a> Branching and Release Strategy

- `develop` is the default branch for ongoing development and nightly builds.
- `release/X.Y` is created from `develop` when `X.Y.0` enters feature freeze. It is kept for the entire `X.Y` release line, while development of the next version continues on `develop`.
- Version tags such as `v1.0.0-rc.1`, `v1.0.0`, and `v1.0.1` are permanent.

The release process is:

1. Stabilize `release/X.Y` and tag selected commits as `vX.Y.0-rc.1`, `vX.Y.0-rc.2`, and so on.
2. Tag the approved commit as the stable `vX.Y.0` release.
3. Keep using the same branch for compatible fixes and tag them as `vX.Y.1`, `vX.Y.2`, and so on.

RCs and patch releases are tags on `release/X.Y`; they do not use separate permanent branches.

Maintainers publish a version by running the `releases` workflow from the matching `release/X.Y` branch and entering its tag. Leaving the tag empty creates a disposable test build from the selected branch; pushes to `develop` update the nightly build.

A fix that affects both lines should normally be merged into `develop` first and then cherry-picked with `git cherry-pick -x` through a PR to `release/X.Y`. Release-only fixes should be forward-ported when they also apply to `develop`. Do not merge the complete branches after they diverge.

A fix that affects both lines should normally be merged into `develop` first. A maintainer then decides whether it should be backported and creates, or asks the original contributor to create, a PR that cherry-picks the fix with `git cherry-pick -x` into `release/X.Y`. Release-only fixes should be forward-ported when they also apply to `develop`. Do not merge the complete branches after they diverge.

Only the latest stable minor release line is normally maintained. Exceptions may be announced by the maintainers.

## <a name="style"></a> Code Style Guidelines

To keep the codebase consistent and accessible to all contributors, please follow these rules:

- **Language:** All source code comments must be written in **English**.  
- **Clarity:** Write clear, concise comments that explain the intent of the code, not just what it does. Keep them short and plain, usually 1-2 lines.  
- **Comment style:** Don't start comments with the function's name.  
- **Consistency:** Follow existing formatting and naming conventions in the project.  
- **Simplicity:** Prefer straightforward, readable code over clever but hard-to-understand solutions.  
- **Scope:** Keep a PR focused on its change. Don't rename, refactor or reformat unrelated code in it.  

Additional style or formatting rules may be introduced over time; please check existing code for guidance when in doubt.

## <a name="submit"></a> Submission Guidelines

All GitHub issues, discussions, and pull requests must be written in **English**.
Submissions in other languages may be closed or returned with a request to translate them before review.

Please keep in mind that Ikemen GO is developed by volunteers. Contributors choose what to work on based on availability, interest, and project priorities, so issues, discussions, and pull requests do not guarantee acceptance, prioritization, resolution, or a specific response timeline.

Maintainers may close topics that are out of scope, inactive, duplicated, not reproducible, already answered, or not planned.

### <a name="submit-issue"></a> Submitting an Issue

Before submitting an issue, please check the issue tracker to see if it has already been reported. Existing reports may also contain useful workarounds.

Please report only **one bug per issue**. Issues containing multiple unrelated bugs may be closed by a maintainer or by a pull request that fixes only one of them.

Test your content with the [nightly development release][nightly] and the [latest release][latest], as the problem may already be fixed. Note that only the most recent release is supported.

To resolve bugs, we must be able to reproduce them. A minimal reproduction is essential:
* Include a link to the problematic content.
* Provide clear steps to trigger the bug.
* When possible, use resources included with the engine (e.g. kfm/kfmz character or default screenpack) to maximize reproducibility.

A good minimal reproduction helps us quickly confirm whether an issue is a bug or a coding error, ensures we address the correct problem, and saves valuable development time. Issues without enough information to reproduce the problem cannot be addressed and will be closed.

To create a new issue, please choose from our [new issue templates][templates] and complete the relevant template.

### <a name="submit-pr"></a> Submitting a Pull Request (PR)

Before you submit your Pull Request (PR), please follow these guidelines:

1. Check [GitHub][pulls] for existing PRs that may be similar to your submission.
2. Ensure there's an issue that describes your fix or the feature you're adding. Design discussions should happen before starting your work.
3. [Fork][fork] the Ikemen GO repository.
4. In your fork, create a branch from the appropriate base branch.
   - Normal features and fixes target `develop`:
     ```shell
     git checkout -b my-branch-name develop
     ```
   - Approved backports and release-specific fixes target the applicable release branch:
     ```shell
     git checkout -b my-branch-name release/1.0
     ```

5. Make your changes and commit them:
   
   ```shell
   git commit --all
   ```

6. Push your branch to GitHub:
   
   ```shell
   git push origin my-branch-name
   ```

7. Submit the PR to the branch from which your work was created.

#### Contributor Responsibilities

AI tools are allowed. The same rules apply to every PR, however it was written:

- Understand the code you submit, follow the [Code Style Guidelines](#style), and be able to explain it in review.
- Build the engine and test the change yourself before opening the PR.
- Help fix bugs and regressions your change causes, including ones found after merge.

#### Pull Request Review

All PRs are subject to review by the Ikemen GO dev team, which retains the right to decline any contributions. Merged changes may also be reverted later, for example when they cause regressions that aren't fixed, hurt the stability or quality of the codebase, or no longer fit the project's direction.

##### Documentation

Documentation lives in the [`docs/`][docs] folder, which is published to the [wiki][wiki] automatically when changes land on `develop`.

PRs that add or change user-facing behavior (state controllers, triggers, definition file parameters, Lua API, screenpack/lifebar features, etc.) must update the relevant page(s) under `docs/pages/` in the same PR:

- follow the entry format in [`docs/EDITING.md`][docs-editing];
- mark newly added features with **`(nightly build only)` directly in the relevant heading**;
- document new Lua functions from `systemScriptInit()` in `docs/pages/Lua.md`, in alphabetical order;
- describe breaking changes in `docs/pages/Updating-to-X.Y.md` for the next release (e.g. `Updating-to-1.1.md` while `develop` is heading to 1.1), so users know how to update their content.

PRs that touch the compiler, `src/script.go` or the docs are checked for state controllers, parameters and triggers that the engine accepts but `docs/pages/` does not document, and for `systemScriptInit` Lua functions missing from `docs/pages/Lua.md`. Only when something is missing, the `docs-needed` label is added automatically together with a comment listing it, and the PR cannot be merged until it is documented. Maintainers may also add the label by hand for other user-facing changes; the PR then needs changes under `docs/`.

#### Addressing Review Feedback

If changes are requested:

1. Make the required updates.
2. Add them to the commit they belong to instead of adding follow-up commits. Use `git commit --amend` for the last commit, or `git commit --fixup <commit>` and then `git rebase -i --autosquash develop` for an earlier one (see [interactive rebase][git]).
3. Force push to update your PR:
   
   ```shell
   git push --force-with-lease origin my-branch-name
   ```

Follow-up commits are allowed, but a maintainer may then squash merge the PR into a single commit to keep the history readable.

##### Updating the Commit Message

To update the commit message of the last commit:

1. Check out your branch and amend the commit message.
2. Force push to your repository to update the PR.

## <a name="pr"></a> PR Message Format

We use [Conventional Commits][cc] specification for adding human and machine readable meaning to pull requests.
The expected PR title formatting is:
```
<type>(<scope>): <short summary>
  │       │             │
  │       │             └─⫸ Summary in present tense. Not capitalized. No period at the end.
  │       │
  │       └─⫸ Scope: Scope of changes, e.g.: input|sctrl|trigger etc. Optional, can be skipped.
  │
  └─⫸ Type: build|chore|docs|feat|fix|other|perf|refactor|style|test
```

### <a name="pr-type"> Type

The `<type>` portion of the title must be one of the following:
- **build**: Changes that affect the build system, external dependencies, CI configuration
- **chore**: Routine maintenance that does not change engine behavior
- **docs**: Documentation only changes
- **feat**: A new feature
- **fix**: A bug fix
- **other**: Changes that do not belong to any other category (e.g., fixes for already merged PRs, not meant to show up in the changelog)
- **perf**: A code change that improves performance
- **refactor**: A code change that neither fixes a bug nor adds a feature
- **style**: Changes that do not affect the meaning of the code (white-space, formatting, missing semi-colons, etc)
- **test**: Adding missing tests or correcting existing tests

If you have difficulty determining the appropriate classification for your pull request, the reviewer will assist in doing so before the merge. Please note that the Ikemen GO team reserves the right to modify pull request titles and translate the content of pull request messages to enhance readability for the general audience and developer community.

### <a name="pr-scope"> Scope

The `(<scope>)` portion of the title refers to the scope of changes, such as input, sctrl, trigger, and so on. It is optional and can be skipped.

### <a name="pr-summary"></a> Summary

PR titles go into the automatically generated changelog, so the summary should describe the change clearly, even if that makes it longer than a commit title. Use it to describe the change:

* use the imperative, present tense: "change" not "changed" nor "changes"
* don't capitalize the first letter
* no dot (.) at the end

### <a name="pr-body"></a> Message Body

Just as in the summary, use the imperative, present tense: "fix" not "fixed" nor "fixes".

Explain the motivation for the change in the commit message body. This commit message should explain _why_ you are making the change.
You can include a comparison of the previous behavior with the new behavior in order to illustrate the impact of the change.

Write normal sentences and paragraphs without breaking lines by hand.

### <a name="commit-footer"></a> Message Footer

The footer can contain information about breaking changes and deprecations and is also the place to reference GitHub issues, discussions, and other PRs that this commit closes or is related to. `Fixes #<issue number>` closes the issue automatically when the PR is merged.
For example:

```
BREAKING CHANGE: <breaking change summary>
DEPRECATED: <what is deprecated>
Fixes #<issue number>
```

## <a name="commit"></a> Commit Message Format

Unlike pull requests, which are used for automatic generation of changelogs, there is no strict convention for commit titles. It is optional to follow the Conventional Commits specification described in the [PR Message Format](#pr).

Commit titles should be at most 72 characters. As in PRs, write the body as normal sentences without manual line breaks, and add `Fixes #<issue number>` if the commit fixes an issue.

### Revert commits

If the commit reverts a previous commit, it should begin with `revert: `, followed by the header of the reverted commit.

The content of the commit message body should contain:

- information about the SHA of the commit being reverted in the following format: `This reverts commit <SHA>`,
- a description of the reason for reverting the commit message.

[cc]: https://www.conventionalcommits.org/
[discord]: https://discord.gg/EKJHdFdXpJ
[discussions]: https://github.com/ikemen-engine/Ikemen-GO/discussions
[fork]: https://docs.github.com/en/github/getting-started-with-github/fork-a-repo
[git]: https://git-scm.com/docs/git-rebase#interactive_mode
[github]: https://github.com/ikemen-engine/Ikemen-GO
[latest]: https://github.com/ikemen-engine/Ikemen-GO/releases/latest
[nightly]: https://github.com/ikemen-engine/Ikemen-GO/releases/tag/nightly
[pulls]: https://github.com/ikemen-engine/Ikemen-GO/pulls
[templates]: https://github.com/ikemen-engine/Ikemen-GO/issues/new/choose
[website]: https://ikemen-engine.github.io/
[wiki]: https://github.com/ikemen-engine/Ikemen-GO/wiki
[docs]: https://github.com/ikemen-engine/Ikemen-GO/tree/develop/docs
[docs-editing]: https://github.com/ikemen-engine/Ikemen-GO/blob/develop/docs/EDITING.md
