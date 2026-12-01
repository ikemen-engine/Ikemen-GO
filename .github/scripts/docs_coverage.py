#!/usr/bin/env python3
"""
List what the engine accepts but docs/pages/ doesn't document: state controllers, their
parameters, triggers, and Lua functions from systemScriptInit() in src/script.go.
It also checks that triggerMap lists every compiler trigger, and that every trigger has a
Lua function or a "// name (use ...)" comment in script.go, and that both are listed in Lua.md.

Mugen 1.1 features are skipped (.github/docs/mugen11-baseline.json). Parameters shared
between controllers are handled by inherit markers in the pages and by
.github/docs/coverage-config.json. Exceptions go in .github/docs/coverage-ignore.txt.

    python3 .github/scripts/docs_coverage.py report [--strict] [--root DIR] [--output FILE]
    python3 .github/scripts/docs_coverage.py baseline --mugen-docs DIR
"""

from __future__ import annotations

import argparse
import json
import os
import pathlib
import re
import sys
from dataclasses import dataclass, field
from typing import Dict, List, Optional, Set, Tuple

ROOT = pathlib.Path(__file__).resolve().parents[2]
LUA_PAGE = "docs/pages/Lua.md"
BASELINE = ROOT / ".github/docs/mugen11-baseline.json"
CONFIG = ROOT / ".github/docs/coverage-config.json"
IGNORE = ROOT / ".github/docs/coverage-ignore.txt"

# Accepted by every controller; documented once, globally.
GLOBAL_PARAMS = {"type", "persistent", "ignorehitpause", "redirectid"}


# Go source scanning

def strip_go_comments(text: str) -> str:
    """Blank out comments, keeping strings and offsets intact."""
    out = []
    i, n = 0, len(text)
    while i < n:
        ch = text[i]
        if ch == '"' or ch == "'":
            j = i + 1
            while j < n and text[j] != ch:
                j += 2 if text[j] == "\\" else 1
            out.append(text[i:j + 1])
            i = j + 1
        elif ch == "`":
            j = text.index("`", i + 1)
            out.append(text[i:j + 1])
            i = j + 1
        elif text.startswith("//", i):
            j = text.find("\n", i)
            j = n if j == -1 else j
            out.append(" " * (j - i))
            i = j
        elif text.startswith("/*", i):
            j = text.index("*/", i + 2) + 2
            out.append(re.sub(r"[^\n]", " ", text[i:j]))
            i = j
        else:
            out.append(ch)
            i += 1
    return "".join(out)


def matching(text: str, start: int, open_ch: str, close_ch: str) -> int:
    depth, i = 0, start
    while i < len(text):
        ch = text[i]
        if ch in "\"'":
            j = i + 1
            while text[j] != ch:
                j += 2 if text[j] == "\\" else 1
            i = j
        elif ch == "`":
            i = text.index("`", i + 1)
        elif ch == open_ch:
            depth += 1
        elif ch == close_ch:
            depth -= 1
            if depth == 0:
                return i
        i += 1
    raise ValueError("unbalanced")


def split_args(args: str) -> List[str]:
    parts, depth, cur, i = [], 0, [], 0
    while i < len(args):
        ch = args[i]
        if ch in "\"'`":
            end = args.index(ch, i + 1) if ch == "`" else i + 1
            if ch != "`":
                while args[end] != ch:
                    end += 2 if args[end] == "\\" else 1
            cur.append(args[i:end + 1])
            i = end + 1
            continue
        if ch in "([{":
            depth += 1
        elif ch in ")]}":
            depth -= 1
        if ch == "," and depth == 0:
            parts.append("".join(cur).strip())
            cur = []
        else:
            cur.append(ch)
        i += 1
    if "".join(cur).strip():
        parts.append("".join(cur).strip())
    return parts


@dataclass
class GoFunc:
    name: str
    params: List[str]
    body: str


def parse_methods(text: str) -> Dict[str, GoFunc]:
    methods: Dict[str, GoFunc] = {}
    for m in re.finditer(r"func \(c \*CharCompiler\) (\w+)\(", text):
        open_paren = m.end() - 1
        close_paren = matching(text, open_paren, "(", ")")
        params = []
        for p in split_args(text[open_paren + 1:close_paren]):
            names = p.split()[0] if p.split() else p
            params.append(names)
        # Go allows "a, b string": split_args already separated them.
        brace = text.index("{", close_paren)
        body = text[brace + 1:matching(text, brace, "{", "}")]
        methods[m.group(1)] = GoFunc(m.group(1), params, body)
    return methods


def eval_string(expr: str, env: Dict[str, Optional[str]]) -> Optional[str]:
    """Evaluate a Go string expression made of literals and known identifiers."""
    pieces = []
    for part in re.split(r"\s*\+\s*", expr.strip()):
        lit = re.fullmatch(r'"((?:[^"\\]|\\.)*)"', part)
        if lit:
            pieces.append(lit.group(1))
        elif part in env and env[part] is not None:
            pieces.append(env[part])
        else:
            return None
    return "".join(pieces).lower()


@dataclass
class Params:
    names: Set[str] = field(default_factory=set)
    dynamic: Set[str] = field(default_factory=set)


def collect_params(methods: Dict[str, GoFunc], func: str, env: Dict[str, Optional[str]],
                   seen: Set[Tuple[str, Tuple]], out: Params) -> None:
    key = (func, tuple(sorted(env.items())))
    if key in seen or func not in methods:
        return
    seen.add(key)
    body = methods[func].body

    for m in re.finditer(r"\bis\[([^\]]+)\]", body):
        if m.group(1).strip() in ("k", "key"):
            continue  # loops over all keys
        value = eval_string(m.group(1), env)
        (out.names.add(value) if value else out.dynamic.add(m.group(1).strip()))

    for m in re.finditer(r"\bc\.(\w+)\(", body):
        callee = m.group(1)
        open_paren = m.end() - 1
        args = split_args(body[open_paren + 1:matching(body, open_paren, "(", ")")])
        if not args or args[0] != "is":
            continue
        if callee == "stateParam":
            value = eval_string(args[1], env)
            (out.names.add(value) if value else out.dynamic.add(args[1]))
            continue
        target = methods.get(callee)
        if target is None:
            continue
        child_env = {}
        for name, arg in zip(target.params, args):
            if name in ("is", "sc", "c"):
                continue
            child_env[name] = eval_string(arg, env) if '"' in arg or arg in env else None
        collect_params(methods, callee, child_env, seen, out)


def parse_map_block(text: str, start_marker: str) -> str:
    start = text.index(start_marker)
    return text[start:text.index("\n\t}\n", start)]


def source_inventory(src: pathlib.Path):
    compiler = strip_go_comments((src / "compiler.go").read_text(encoding="utf-8"))
    raw = (src / "compiler.go").read_text(encoding="utf-8")
    functions = strip_go_comments((src / "compiler_functions.go").read_text(encoding="utf-8"))
    methods = {**parse_methods(compiler), **parse_methods(functions)}

    scmap = parse_map_block(raw, "c.scmap = map[string]scFunc{")
    mugen_block, ikemen_block = scmap.split("// Ikemen state controllers")
    entry = re.compile(r'"([a-z0-9]+)":\s*c\.(\w+)')
    sctrls = {}
    for kind, block in (("mugen", mugen_block), ("ikemen", ikemen_block)):
        for name, method in entry.findall(block):
            params = Params()
            collect_params(methods, method, {}, set(), params)
            sctrls[name] = (kind, params)

    tmap = raw[raw.index("var triggerMap"):]
    tmap = tmap[:tmap.index("\n}\n")]
    redir_block, rest = tmap.split("// Mugen triggers")
    _, ikemen_triggers = rest.split("// Ikemen triggers")
    key = re.compile(r'"([a-z0-9]+)":')
    return sctrls, set(key.findall(redir_block)), set(key.findall(ikemen_triggers))


# Docs scanning

# Parameter line forms used in our pages and in the Mugen docs.
PARAM_LINE = re.compile(
    r"^(?:\*{1,2}\s*([A-Za-z][\w.]*(?:\s*,\s*[A-Za-z][\w.]*)*)\s*(?:=|\((?=[a-z]))|([A-Za-z][\w.]*)\s*=\s*\*)"
)
PARAM_HEADING = re.compile(r"^#{3,4}\s+(.*)$")
PARAM_LIST_LABEL = re.compile(r"^\*\*Supported parameters:\*\*", re.I)


def clean(text: str) -> str:
    text = re.sub(r"<[^>]+>", "", text)
    return re.sub(r"\(nightly build only\)|\*|`", "", text, flags=re.I).strip()


def entry_names(heading: str) -> Set[str]:
    """'AngleDraw, AngleSet, AngleMul parameters' -> {angledraw, angleset, anglemul}."""
    heading = re.sub(r"\s+(parameters?|redirection|trigger)$", "", clean(heading), flags=re.I)
    heading = re.sub(r"\([^)]*\)", "", heading)
    names = set()
    for part in re.split(r",|/|\band\b", heading):
        word = part.strip().split(" ")[0] if part.strip() else ""
        if word:
            names.add(word.lower())
    return names


def param_pattern(name: str) -> str:
    # Docs write numbered families with an uppercase placeholder:
    # paramX, texX.spr, flagN, pXdef. Lowercase x is a real letter (xangle).
    return re.sub(r"(?<=[a-z])[XN](?=$|[a-z._])", "#", name).lower()


INHERIT_RE = re.compile(r"<!--\s*inherit:\s*([A-Za-z]\w*)(?:\s+prefix=([\w.]+))?\s*-->")

Link = Tuple[str, Optional[str]]  # (entry it inherits from, parameter prefix or None)


def doc_entries(path: pathlib.Path, level: int = 2,
                links: Optional[Dict[str, List[Link]]] = None) -> Dict[str, Set[str]]:
    """Map entry name -> documented parameters. Collects inherit markers into links if given."""
    entries: Dict[str, Set[str]] = {}
    current: List[str] = []
    in_fence = False
    in_list = False
    for line in path.read_text(encoding="utf-8").splitlines():
        if line.lstrip().startswith("```"):
            in_fence = not in_fence
            continue
        if in_fence:
            continue
        m = re.match(r"^(#{1,6})\s+(.*)$", line)
        if m and len(m.group(1)) <= level:
            current = sorted(entry_names(m.group(2))) if len(m.group(1)) == level else []
            for name in current:
                entries.setdefault(name, set())
            in_list = False
            continue
        if links is not None:
            for parent, prefix in INHERIT_RE.findall(line):
                for name in current:
                    links.setdefault(name, []).append((parent.lower(), prefix.lower() or None))
        found = []
        if PARAM_LIST_LABEL.match(line.strip()):
            in_list = True
            continue
        if in_list and line.strip():
            # "**Supported parameters:**" followed by a comma-separated list.
            found = [w.strip() for w in line.split(",") if re.fullmatch(r"[A-Za-z][\w.]*", w.strip())]
            in_list = False
        pm = PARAM_LINE.match(line.strip())
        if pm:
            found = [p.strip() for p in (pm.group(1) or pm.group(2)).split(",")]
            # "**pan = *p* OR abspan = *p* (int)**"
            found += re.findall(r"\bOR\s+([A-Za-z][\w.]*)\s*=", line)
        patterns = {param_pattern(p) for p in found}
        hm = PARAM_HEADING.match(line)
        if hm:
            # Headings are CamelCase (LayerNo, ProjXAngle): no placeholders there.
            patterns |= {w.lower() for w in re.split(r"[,/ ]+", clean(hm.group(1)))
                         if re.fullmatch(r"[A-Za-z][\w.]*", w)}
        for name in current:
            entries[name].update(patterns)
    return entries


def documented(param: str, patterns: Set[str]) -> bool:
    for pattern in patterns:
        if pattern == param:
            return True
        if "#" in pattern and re.fullmatch(re.escape(pattern).replace("\\#", r"\d+"), param):
            return True
    return False


# M.U.G.E.N baseline

def build_baseline(mugen_docs: pathlib.Path) -> int:
    sctrl = doc_entries(mugen_docs / "sctrl_mugen11.md")
    sctrl.pop("about", None)
    sctrl.pop("controller", None)
    triggers = set(doc_entries(mugen_docs / "triggers_mugen11.md"))
    redirections = set(doc_entries(mugen_docs / "redirections_mugen11.md"))
    data = {
        "source": "Names only, extracted from M.U.G.E.N 1.1 docs as published in "
                  "https://github.com/potsmugen/ikemen-merged-docs static/*_mugen11.md. "
                  "Regenerate with: docs_coverage.py baseline --mugen-docs <static dir>",
        "state_controllers": {k: sorted(v) for k, v in sorted(sctrl.items())},
        "triggers": sorted(triggers),
        "redirections": sorted(redirections),
    }
    BASELINE.parent.mkdir(parents=True, exist_ok=True)
    BASELINE.write_text(json.dumps(data, indent=1) + "\n", encoding="utf-8")
    print(f"wrote {BASELINE.relative_to(ROOT)}: {len(sctrl)} controllers, "
          f"{len(triggers)} triggers, {len(redirections)} redirections")
    return 0


# Report

def go_func_lines(text: str, name: str) -> List[str]:
    """Body lines of a top-level Go function (up to its closing '}' line)."""
    lines = text.split("\n")
    start = next(i for i, l in enumerate(lines) if re.match(rf"^func (\([^)]*\) )?{name}\(", l))
    end = next(i for i in range(start + 1, len(lines)) if lines[i] == "}")
    return lines[start + 1:end]


def lua_functions(src: pathlib.Path, func: str = "systemScriptInit") -> List[str]:
    """Names passed to luaRegister(l, "name", ...) in a script.go function."""
    body = go_func_lines((src / "script.go").read_text(encoding="utf-8"), func)
    return [m.group(1) for l in body for m in [re.match(r'^\tluaRegister\(l, "([^"]+)"', l)] if m]


# Skip comment in triggerFunctions/triggerRedirection: // name[, name...] (use ...)
SKIP_RE = re.compile(r"^\t// ?([A-Za-z]\w*(?:, ?[A-Za-z]\w*)*) \(")


def lua_skipped(src: pathlib.Path) -> List[str]:
    """Triggers without a Lua function, marked with a // name (use ...) comment."""
    text = (src / "script.go").read_text(encoding="utf-8")
    out = []
    for func in ("triggerRedirection", "triggerFunctions"):
        for l in go_func_lines(text, func):
            m = SKIP_RE.match(l)
            if m:
                out += [n.strip() for n in m.group(1).split(",")]
    return out


def trigger_map_check(src: pathlib.Path) -> Tuple[List[str], List[str], List[str]]:
    """triggerMap names, compiler triggers missing from it, and entries the compiler doesn't handle."""
    text = (src / "compiler.go").read_text(encoding="utf-8")
    block = text[text.index("var triggerMap"):]
    tmap = re.findall(r'"([a-z0-9]+)":', block[:block.index("\n}\n")])
    body = go_func_lines(text, "expValue")
    cases = [re.findall(r'"([^"]+)"', l.split("//")[0])[0] for l in body if re.match(r'^\tcase "[a-z0-9]+"', l)]
    literals = set(re.findall(r'"([a-z0-9]+)"', "\n".join(body)))
    return tmap, sorted(set(cases) - set(tmap)), sorted(n for n in tmap if n not in literals)


def lua_documented(page: pathlib.Path) -> Set[str]:
    """Function names with a ### `name` heading in Lua.md."""
    return set(re.findall(r"^### `([A-Za-z_][\w.]*)`", page.read_text(encoding="utf-8"), re.M))


def load_ignore(path: pathlib.Path) -> Set[str]:
    if not path.exists():
        return set()
    items = set()
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.split("#", 1)[0].strip().lower()
        if line:
            items.add(line)
    return items


def report(strict: bool, root: pathlib.Path = ROOT, output: Optional[pathlib.Path] = None) -> int:
    """Print the report. With strict, return 2 if anything is undocumented."""
    rel = lambda path: root / path.relative_to(ROOT)
    baseline = json.loads(rel(BASELINE).read_text(encoding="utf-8"))
    config = json.loads(rel(CONFIG).read_text(encoding="utf-8"))
    mugen_sctrl = {k: set(v) for k, v in baseline["state_controllers"].items()}
    ignore = load_ignore(rel(IGNORE))
    sctrls, redirections, ikemen_triggers = source_inventory(root / "src")

    # Inheritance: M.U.G.E.N's own "same as X" statements, plus the
    # <!-- inherit: ... --> markers in our pages.
    links: Dict[str, List[Link]] = {
        name: [(parent, None) for parent in parents]
        for name, parents in config["mugen_inherits"].items()
    }
    new_sc = doc_entries(root / "docs/pages/State-controllers-(new).md", links=links)
    changed_sc = doc_entries(root / "docs/pages/State-controllers-(changed).md", links=links)
    new_tr = doc_entries(root / "docs/pages/Triggers-(new).md")

    def own(name: str) -> Set[str]:
        return mugen_sctrl.get(name, set()) | new_sc.get(name, set()) | changed_sc.get(name, set())

    def is_documented(name: str, param: str, seen: Optional[Set[str]] = None) -> bool:
        seen = seen if seen is not None else set()
        if name in seen:
            return False
        seen.add(name)
        if documented(param, own(name)):
            return True
        for parent, prefix in links.get(name, []):
            if prefix is None:
                if is_documented(parent, param, seen):
                    return True
            elif param.startswith(prefix) and is_documented(parent, param[len(prefix):], set()):
                return True
        return False

    missing_entries: List[str] = []
    missing_params: Dict[str, List[str]] = {}
    dynamic: Dict[str, List[str]] = {}

    for name, (kind, params) in sorted(sctrls.items()):
        if params.dynamic:
            dynamic[name] = sorted(params.dynamic)
        if kind == "ikemen" and name not in new_sc:
            if name not in ignore:
                missing_entries.append(f"State controller `{name}` (State-controllers-(new).md)")
            continue
        gaps = sorted(
            p for p in params.names - GLOBAL_PARAMS
            if not is_documented(name, p) and f"{name}.{p}" not in ignore
        )
        if gaps:
            missing_params[name] = gaps

    mugen_redirections = set(baseline["redirections"])
    for name in sorted((redirections - mugen_redirections) | ikemen_triggers):
        if name not in new_tr and name not in ignore:
            missing_entries.append(f"Trigger `{name}` (Triggers-(new).md)")

    lua_docs = lua_documented(root / LUA_PAGE)
    missing_lua = [
        f"`{name}`" for name in sorted(set(lua_functions(root / "src")) - lua_docs, key=str.lower)
        if f"lua.{name.lower()}" not in ignore
    ]

    tmap, not_in_map, stale_map = trigger_map_check(root / "src")
    lua_trig = lua_functions(root / "src", "triggerRedirection") + lua_functions(root / "src", "triggerFunctions")
    skipped = lua_skipped(root / "src")
    known = {n.lower() for n in lua_trig + skipped}
    all_triggers = sorted(set(tmap))
    no_lua = [f"`{t}`" for t in all_triggers
              if t not in known and not any(t + axis in known for axis in "xyz") and f"lua.{t}" not in ignore]
    md = (root / LUA_PAGE).read_text(encoding="utf-8")
    listed = set(re.findall(r"^- `([^`]+)`", md, re.M))
    table = md[md.find("### CNS triggers without a Lua function"):]
    in_table = {n for row in re.findall(r"^\| ([^|]+) \|", table, re.M) for n in re.findall(r"`([^`]+)`", row)}
    not_listed = [f"`{n}`" for n in sorted(set(lua_trig) - listed, key=str.lower)]
    not_in_table = [f"`{n}`" for n in sorted(set(skipped) - in_table, key=str.lower)]
    trigger_gaps = (
        [f"Compiler trigger missing from triggerMap in src/compiler.go: `{n}`" for n in not_in_map]
        + [f"triggerMap entry the compiler doesn't handle: `{n}`" for n in stale_map]
        + [f"Trigger without a Lua function or skip comment in src/script.go: {n}" for n in no_lua]
        + [f"Lua trigger function missing from the Lua.md \"Trigger functions\" list: {n}" for n in not_listed]
        + [f"Trigger missing from the Lua.md \"CNS triggers without a Lua function\" table: {n}" for n in not_in_table]
    )

    total_params = sum(len(v) for v in missing_params.values())
    lines = [
        "## Documentation coverage",
        "",
        f"- Source: {sum(1 for k, _ in sctrls.values() if k == 'ikemen')} Ikemen + "
        f"{sum(1 for k, _ in sctrls.values() if k == 'mugen')} M.U.G.E.N state controllers, "
        f"{len(ikemen_triggers)} Ikemen triggers, {len(redirections)} redirections",
        f"- Missing entries: {len(missing_entries)}",
        f"- Undocumented parameters: {total_params} across {len(missing_params)} state controllers",
        f"- Undocumented Lua functions: {len(missing_lua)}",
        f"- Trigger list problems: {len(trigger_gaps)}",
        "",
    ]
    if missing_entries:
        lines += ["### Missing entries", ""] + [f"- {e}" for e in missing_entries] + [""]
    if missing_params:
        lines += ["### Undocumented parameters", "", "| State controller | Kind | Parameters |", "|---|---|---|"]
        for name, gaps in missing_params.items():
            page = "new" if sctrls[name][0] == "ikemen" else "changed"
            lines.append(f"| `{name}` | {page} | {', '.join(f'`{g}`' for g in gaps)} |")
        lines.append("")
    if missing_lua:
        lines += ["### Undocumented Lua functions", "",
                  "Functions registered in `systemScriptInit()` in `src/script.go` without a "
                  "``### `name` `` entry in `docs/pages/Lua.md`:", ""]
        lines += [f"- {e}" for e in missing_lua] + [""]
    if trigger_gaps:
        lines += ["### Trigger lists", ""] + [f"- {e}" for e in trigger_gaps] + [""]
    gaps_text = "\n".join(lines[lines.index("") + 1:])  # everything after the summary bullets
    if output is not None:
        output.write_text(gaps_text, encoding="utf-8")
    if dynamic:
        lines += ["### Skipped (parameter names built at run time)", ""]
        lines += [f"- `{k}`: {', '.join(f'`{d}`' for d in v)}" for k, v in dynamic.items()] + [""]

    text = "\n".join(lines)
    print(text)
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a", encoding="utf-8") as fh:
            fh.write(text + "\n")
    return 2 if strict and (missing_entries or missing_params or missing_lua or trigger_gaps) else 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    p_report = sub.add_parser("report")
    p_report.add_argument("--strict", action="store_true", help="exit 2 when anything is undocumented")
    p_report.add_argument("--root", type=pathlib.Path, default=ROOT,
                          help="checkout to read src/, docs/pages/ and .github/docs/ from (default: this repository)")
    p_report.add_argument("--output", type=pathlib.Path,
                          help="also write the missing entries and parameters, as Markdown, to this file")
    p_base = sub.add_parser("baseline")
    p_base.add_argument("--mugen-docs", required=True, type=pathlib.Path)
    args = parser.parse_args()
    if args.command == "baseline":
        return build_baseline(args.mugen_docs)
    return report(args.strict, args.root.resolve(), args.output)


if __name__ == "__main__":
    sys.exit(main())
