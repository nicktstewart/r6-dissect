"""Build docs/format/hash-names.md: CRC32 names for the hashes the r6-dissect docs use.

python scripts/hash_names.py docs/format MAIN.csv PR2.csv PROPOSED.csv > docs/format/hash-names.md
(data/hashes.csv of r6-rec-reverse main, of its PR #2 branch and of this fork's proposed branch)
Every name is re-checked with zlib.crc32 before it is listed.
"""
import csv, glob, os, re, sys, zlib, collections

docs = sys.argv[1]
tables = [("r6-rec-reverse", sys.argv[2]), ("r6-rec-reverse#2", sys.argv[3]), ("this fork's proposal", sys.argv[4])]

names = {}  # hash -> (name, status, source)
for src, path in tables:
    for row in csv.DictReader(open(path, encoding="utf-8")):
        h = row["hash"].strip().upper().replace("0X", "")
        n = row["name"].strip()
        if not n or len(h) != 8 or row.get("status", "").strip() not in ("decoded", "probable", "uncertain"):
            continue
        if zlib.crc32(n.encode()) != int(h, 16):
            continue  # only names that hash exactly
        if h not in names:
            names[h] = (n, row.get("status", "").strip(), src)

used = collections.defaultdict(set)
for f in sorted(glob.glob(os.path.join(docs, "*.md"))):
    page = os.path.basename(f)
    if page == "hash-names.md":
        continue
    for h in re.findall(r"`([0-9A-F]{8})`", open(f, encoding="utf-8").read()):
        used[h].add(page)

rows = [(h, *names[h], sorted(used[h])) for h in sorted(used) if h in names]
print("# Hash names")
print()
print("Hashes in these pages are u32 values (`CE91504C`). Many are the CRC32 of a property or class name in the game's")
print("code, which [SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) recovers by testing candidate")
print("names (`zlib.crc32(\"PascalCaseName\")`). This page lists the hashes used in this documentation that have such a")
print("name, with the name's status in that project (`decoded`, `probable`, `uncertain`). Every name below was checked to")
print("hash to its value; a matching hash is not proof of the name, so read `probable` and `uncertain` as hints.")
print()
print(f"{len(rows)} of the {len(used)} hashes in these pages are named. Sources: r6-rec-reverse's `data/hashes.csv`,")
print("its open [PR #2](https://github.com/SorrowXXX/r6-rec-reverse/pull/2), and the additions this fork proposes to it" + " (regenerate with `scripts/hash_names.py`).")
print()
print("| Hash | Name | Status | Source | Pages |")
print("| --- | --- | --- | --- | --- |")
for h, n, st, src, pages in rows:
    links = ", ".join(f"[{p[:-3]}]({p})" for p in pages)
    print(f"| `{h}` | `{n}` | {st} | {src} | {links} |")
