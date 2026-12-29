#!/usr/bin/env python3
"""Checks the documentation: links, anchors, and that English and Spanish have the same pages (#318).

    python3 scripts/check-docs.py
"""
import json
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
errors = []


def body(text):
    """The text without code blocks and inline code."""
    text = re.sub(r"^(```|~~~).*?^\1", "", text, flags=re.S | re.M)
    return re.sub(r"`[^`\n]*`", lambda m: re.sub(r"[\[\]()#|]", " ", m[0]), text)


def headings(text):
    text = re.sub(r"^(```|~~~).*?^\1", "", text, flags=re.S | re.M)
    return re.findall(r"^(#{1,6}) +(.+?) *$", text, flags=re.M)


def anchors(path):
    """The anchors that GitHub makes from the headings."""
    text, seen, result = path.read_text(), {}, set()
    for _, title in headings(text):
        title = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", title)
        slug = re.sub(r"[^\w\- ]", "", title.lower()).replace(" ", "-")
        count = seen.get(slug, 0)
        seen[slug] = count + 1
        result.add(f"{slug}-{count}" if count else slug)
    return result | set(re.findall(r"""(?:id|name)=["']([^"']+)""", text))


files = subprocess.run(
    ["git", "ls-files", "-co", "--exclude-standard", "*.md"], cwd=ROOT, capture_output=True, text=True, check=True
).stdout.split()
pages = [ROOT / name for name in files if "/archive/" not in name and (ROOT / name).exists()]

for page in pages:
    for target in re.findall(r"\]\(<?([^)\s>]+)", body(page.read_text())):
        if re.match(r"[a-z]+:", target):
            continue
        name, _, anchor = target.partition("#")
        file = (page.parent / name).resolve() if name else page
        if not file.exists():
            errors.append(f"{page.relative_to(ROOT)}: no file for {target}")
        elif file == page and not anchor:
            errors.append(f"{page.relative_to(ROOT)}: links to itself")
        elif anchor and file.suffix == ".md" and anchor not in anchors(file):
            errors.append(f"{page.relative_to(ROOT)}: no heading for {target}")

# Every page of the user guide in both languages, with the same sections.
guide = ROOT / "docs/user"
english, spanish = ({p.name: p for p in folder.glob("*.md")} for folder in (guide, guide / "es"))
for name in sorted(english.keys() ^ spanish.keys()):
    errors.append(f"docs/user: {name} is only in {'English' if name in english else 'Spanish'}")
pairs = [(english[name], spanish[name]) for name in english.keys() & spanish.keys()]
for page in pages:
    if page.name.endswith(".es.md"):
        base = str(page).removesuffix(".es.md")
        # The articles of the website are .en.md and .es.md.
        pairs.append((Path(f"{base}.en.md") if Path(f"{base}.en.md").exists() else Path(f"{base}.md"), page))
# What someone needs to install, operate, report a problem or contribute has a Spanish page.
for name in ("README", "CONTRIBUTING", "SECURITY", "docs/README", "docs/UPGRADE", "docs/UPDATE_AND_UNINSTALL", "docs/AUTH_OIDC_TOTP"):
    if not (ROOT / f"{name}.es.md").exists():
        errors.append(f"{name}.es.md is missing")
for en, es in pairs:
    levels = [[len(mark) for mark, _ in headings(p.read_text())] if p.exists() else None for p in (en, es)]
    if levels[0] != levels[1]:
        errors.append(f"{es.relative_to(ROOT)}: its sections are not the ones of {en.name}: {levels[0]} / {levels[1]}")

# A page of something experimental says it before anything else (#384).
for section in json.loads((ROOT / "site/docs.json").read_text()):
    for name, maturity, *_ in section["items"]:
        for page in (english.get(f"{name}.md"), spanish.get(f"{name}.md")) if maturity == "experimental" else ():
            if not page or "> **Experimental.**" not in page.read_text()[:300]:
                errors.append(f"docs/user: {name} is experimental and its page does not start with it")

print("\n".join(sorted(errors)) or f"{len(pages)} pages, {len(pairs)} in both languages: ok")
sys.exit(bool(errors))
