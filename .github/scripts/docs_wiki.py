#!/usr/bin/env python3
"""
Check docs/ and build the wiki from it. Each docs/pages/<Page>.md becomes the wiki page <Page>,
and docs/README.md becomes the wiki Home page.

    python3 .github/scripts/docs_wiki.py check --docs docs
    python3 .github/scripts/docs_wiki.py build --docs docs --wiki wiki
"""

from __future__ import annotations

import argparse
import os
import pathlib
import re
import sys
from typing import Callable, Dict, List, Set

# Only docs/pages/ is published to the wiki.
PAGES_DIR = "pages"

# Markdown link target, allowing one level of parentheses: Page-(new).md#x
LINK_RE = re.compile(r"\]\(((?:[^()\s]|\([^()\s]*\))+)\)")
FENCE_RE = re.compile(r"^\s*(```|~~~)")
INLINE_CODE_RE = re.compile(r"`[^`]*`")
HEADING_RE = re.compile(r"^#{1,6}\s+(.*)$")
NAMED_ANCHOR_RE = re.compile(r'<a\s+(?:name|id)="([^"]+)"')

# Parameter line: **name = *value* (type)**, optionally followed by (nightly build only)
PARAM_LIKE_RE = re.compile(r"^\*{0,3}[A-Za-z][\w.<>]*\s*=\s")
PARAM_LINE_RE = re.compile(
    r"^\*\*[A-Za-z][\w.<>]*(, [A-Za-z][\w.<>]*)* = \S.* \([a-z][a-z ,]*\)\*\*( .*)?$"
)
NIGHTLY_HEADING_RE = re.compile(r"(</a>|[^>]) \(nightly build only\)$")


class Report:
    def __init__(self) -> None:
        self.errors = 0
        self.warnings = 0

    def _emit(self, level: str, path: pathlib.Path, line: int, message: str) -> None:
        # GitHub Actions annotation format.
        print(f"::{level} file={path.as_posix()},line={line}::{message}")

    def error(self, path: pathlib.Path, line: int, message: str) -> None:
        self.errors += 1
        self._emit("error", path, line, message)

    def warning(self, path: pathlib.Path, line: int, message: str) -> None:
        self.warnings += 1
        self._emit("warning", path, line, message)


def wiki_pages(docs: pathlib.Path) -> Dict[str, pathlib.Path]:
    return {
        p.stem: p
        for p in sorted((docs / PAGES_DIR).glob("*.md"))
    }


def map_outside_fences(text: str, func: Callable[[int, str], str]) -> str:
    """Apply func(line_no, line) to every line that is not inside a fenced code block."""
    out: List[str] = []
    in_fence = False
    for number, line in enumerate(text.split("\n"), 1):
        if FENCE_RE.match(line):
            in_fence = not in_fence
            out.append(line)
            continue
        out.append(line if in_fence else func(number, line))
    return "\n".join(out)


def heading_slug(heading: str) -> str:
    """Approximation of GitHub's automatic heading anchors."""
    plain = re.sub(r"<[^>]+>", "", heading).strip().lower()
    return re.sub(r"[^\w\- ]", "", plain).replace(" ", "-")


def collect_anchors(text: str) -> Dict[str, List[int]]:
    """Explicit <a name> anchors and heading slugs, with the lines they appear on."""
    anchors: Dict[str, List[int]] = {}

    def visit(number: int, line: str) -> str:
        for name in NAMED_ANCHOR_RE.findall(line):
            anchors.setdefault(name, []).append(number)
        match = HEADING_RE.match(line)
        if match:
            anchors.setdefault("#slug:" + heading_slug(match.group(1)), []).append(number)
        return line

    map_outside_fences(text, visit)
    return anchors


def has_anchor(anchors: Dict[str, List[int]], anchor: str) -> bool:
    return anchor in anchors or ("#slug:" + anchor.lower()) in anchors


def split_page_link(target: str):
    """Return (page_stem, anchor) for a docs page link, or None for anything else."""
    if re.match(r"^[a-z][a-z0-9+.-]*:", target, re.I) or target.startswith("#"):
        return None
    path, _, anchor = target.partition("#")
    if not path.endswith(".md") or "/" in path:
        return None
    return path[: -len(".md")], anchor


def check(docs: pathlib.Path) -> int:
    report = Report()
    pages = wiki_pages(docs)
    texts = {name: path.read_text(encoding="utf-8") for name, path in pages.items()}
    anchors = {name: collect_anchors(text) for name, text in texts.items()}

    for name, path in pages.items():
        text = texts[name]

        if "\r" in text:
            report.error(path, 1, "Use LF line endings.")

        for anchor, lines in anchors[name].items():
            if not anchor.startswith("#slug:") and len(lines) > 1:
                report.error(
                    path, lines[1],
                    f'Duplicate anchor "{anchor}" (also on line {lines[0]}); links jump to the first one.',
                )

        def visit(number: int, line: str) -> str:
            for match in LINK_RE.finditer(INLINE_CODE_RE.sub("", line)):
                target = match.group(1)
                if "/Ikemen-GO/wiki" in target:
                    report.warning(path, number, f"Link to the wiki URL; use a relative Page.md link: {target}")
                    continue
                parsed = split_page_link(target)
                if parsed is None:
                    if not re.match(r"^([a-z][a-z0-9+.-]*:|#|\.\./)", target, re.I) and "." not in target.rsplit("/", 1)[-1]:
                        report.error(path, number, f"Page link without .md suffix: {target}")
                    elif target.startswith("#") and not has_anchor(anchors[name], target[1:]):
                        report.error(path, number, f"Anchor not found on this page: {target}")
                    continue
                page, anchor = parsed
                if page not in pages:
                    report.error(path, number, f"Link to a page that does not exist in docs/: {target}")
                elif anchor and not has_anchor(anchors[page], anchor):
                    report.error(path, number, f"Anchor not found in {page}.md: #{anchor}")
            stripped = line.strip()
            if HEADING_RE.match(stripped) and "nightly" in stripped.lower() and not NIGHTLY_HEADING_RE.search(stripped):
                report.error(path, number, 'Write the marker as "(nightly build only)" at the end of the heading, after the anchor.')
            if name.startswith("State-controllers-") and PARAM_LIKE_RE.match(stripped) and not PARAM_LINE_RE.match(stripped):
                report.error(path, number, "Write parameters as **name = *value* (type)**, see docs/EDITING.md.")
            return line

        map_outside_fences(text, visit)

    for extra in sorted(docs.glob("*.md")):
        text = extra.read_text(encoding="utf-8")

        def visit_extra(number: int, line: str) -> str:
            for match in LINK_RE.finditer(INLINE_CODE_RE.sub("", line)):
                target = match.group(1)
                if re.match(r"^([a-z][a-z0-9+.-]*:|#)", target, re.I):
                    continue
                path_part, _, anchor = target.partition("#")
                resolved = (extra.parent / path_part).resolve()
                if not resolved.exists():
                    report.error(extra, number, f"Link to a file that does not exist: {target}")
                elif anchor and resolved.parent == (docs / PAGES_DIR).resolve() and resolved.stem in anchors:
                    if not has_anchor(anchors[resolved.stem], anchor):
                        report.error(extra, number, f"Anchor not found in {resolved.name}: #{anchor}")
            return line

        map_outside_fences(text, visit_extra)

    print(f"docs check: {len(pages)} pages, {report.errors} error(s), {report.warnings} warning(s)")
    return 1 if report.errors else 0


# Lines that start a new block instead of continuing the previous paragraph.
BLOCK_START_RE = re.compile(
    r"^\s{0,3}("
    r"#{1,6}(\s|$)"          # ATX heading
    r"|```|~~~"              # fence
    r"|[-*+]\s"              # bullet list item
    r"|\d+[.)]\s"            # ordered list item
    r"|\|"                   # table row
    r"|<"                    # HTML block
    r"|([-*_=])\s*\2\s*\2[\s\2]*$"  # thematic break / setext underline
    r")"
)


def add_line_breaks(text: str) -> str:
    """Strip trailing spaces and add hard line breaks, because the wiki joins the lines of a paragraph."""
    lines = [line.rstrip() for line in text.split("\n")]
    in_fence = False
    for i, line in enumerate(lines):
        if FENCE_RE.match(line):
            in_fence = not in_fence
            continue
        if in_fence or i + 1 >= len(lines):
            continue
        nxt = lines[i + 1]
        if not line.strip() or not nxt.strip():
            continue
        if BLOCK_START_RE.match(line) and not re.match(r"^\s{0,3}([-*+]|\d+[.)])\s", line):
            continue  # headings, tables, HTML, fences (list items can continue)
        quote = line.lstrip().startswith(">")
        if nxt.lstrip().startswith(">") and not quote:
            continue  # a block quote starts on the next line
        if re.match(r"^\s*>\s*\[![A-Za-z]+\]\s*$", line):
            continue  # GitHub alert marker (> [!NOTE]) must stay on its own
        if BLOCK_START_RE.match(nxt.lstrip().lstrip(">").lstrip()):
            continue
        if re.search(r"(<br\s*/?>|\\)$", line, re.I):
            continue  # already an explicit break
        if "|" in line and re.match(r"^\s*:?-{3,}", nxt.lstrip()):
            continue  # table header without outer pipes
        if re.match(r"^\s*:?-{3,}:?\s*\|", line):
            continue  # table delimiter row
        lines[i] = line + "  "
    return "\n".join(lines)


def to_wiki_links(text: str, pages: Set[str]) -> str:
    def rewrite(match: re.Match) -> str:
        parsed = split_page_link(match.group(1))
        if parsed is None or parsed[0] not in pages:
            return match.group(0)
        page, anchor = parsed
        return f"]({page}" + (f"#{anchor}" if anchor else "") + ")"

    return map_outside_fences(text, lambda _n, line: LINK_RE.sub(rewrite, line))


def home_from_readme(text: str) -> str:
    """docs/README.md as the wiki Home page: page links become wiki links, other files link to the repo."""
    repo = os.environ.get("GITHUB_REPOSITORY", "ikemen-engine/Ikemen-GO")

    def rewrite(match: re.Match) -> str:
        target = match.group(1)
        if target.startswith(PAGES_DIR + "/"):
            return f"]({target[len(PAGES_DIR) + 1:]})"
        if re.match(r"^([a-z][a-z0-9+.-]*:|#)", target, re.I):
            return match.group(0)
        return f"](https://github.com/{repo}/blob/develop/docs/{target})"

    return map_outside_fences(text, lambda _n, line: LINK_RE.sub(rewrite, line))


def build(docs: pathlib.Path, wiki: pathlib.Path) -> int:
    pages = wiki_pages(docs)
    readme = docs / "README.md"
    if not wiki.is_dir():
        print(f"wiki checkout not found: {wiki}", file=sys.stderr)
        return 1

    removed = []
    for existing in sorted(wiki.glob("*.md")):
        if existing.stem not in pages and not (existing.stem == "Home" and readme.exists()):
            existing.unlink()
            removed.append(existing.name)

    for name, path in pages.items():
        text = add_line_breaks(path.read_text(encoding="utf-8"))
        (wiki / path.name).write_text(to_wiki_links(text, set(pages)), encoding="utf-8")

    if readme.exists():
        home = home_from_readme(readme.read_text(encoding="utf-8"))
        (wiki / "Home.md").write_text(to_wiki_links(add_line_breaks(home), set(pages)), encoding="utf-8")

    print(f"docs build: wrote {len(pages)} pages to {wiki}")
    for name in removed:
        print(f"docs build: removed {name} (not in docs/)")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)

    p_check = sub.add_parser("check", help="validate docs/")
    p_check.add_argument("--docs", default="docs", type=pathlib.Path)

    p_build = sub.add_parser("build", help="mirror docs/ into a wiki checkout")
    p_build.add_argument("--docs", default="docs", type=pathlib.Path)
    p_build.add_argument("--wiki", required=True, type=pathlib.Path)

    args = parser.parse_args()
    if args.command == "check":
        return check(args.docs)
    return build(args.docs, args.wiki)


if __name__ == "__main__":
    os.environ.setdefault("PYTHONUTF8", "1")
    sys.exit(main())
