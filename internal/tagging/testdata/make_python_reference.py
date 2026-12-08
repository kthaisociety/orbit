#!/usr/bin/env python3
"""Regenerates python_reference.json: the tags luma-member-tagging's build_tags gives synthetic members.

Run from growth-portal's root, with luma-member-tagging next to it:

    python3 internal/tagging/testdata/make_python_reference.py

It loads build_tags and the functions it calls from ../luma-member-tagging/src/sync_member_tags.py by
parsing the file and executing only those definitions, so nothing else in the script runs: no .env, no
network. The members are made up. Each case gives Luma's raw answer values (what Python reads) and
luma-service's flattened values (what growth-portal reads, luma-service ADR 0001), so the Go test feeds
the second and must produce Python's tags.
"""

import ast
import csv
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
SOURCE = ROOT.parent / "luma-member-tagging" / "src" / "sync_member_tags.py"
MAPPINGS = ROOT / "internal" / "tagging" / "data"
FUNCTIONS = ["get_answers", "get_answer", "as_list", "canonical_programme", "build_tags"]
CONSTANTS = ["PROGRAMME_QUESTION_ID", "GRADUATION_QUESTION_ID"]


def load_python():
    tree = ast.parse(SOURCE.read_text(encoding="utf-8"))
    keep = [
        node
        for node in tree.body
        if (isinstance(node, ast.FunctionDef) and node.name in FUNCTIONS)
        or (isinstance(node, ast.Assign) and any(getattr(t, "id", None) in CONSTANTS for t in node.targets))
    ]
    found = {getattr(n, "name", None) or n.targets[0].id for n in keep}
    missing = set(FUNCTIONS + CONSTANTS) - found
    if missing:
        raise SystemExit(f"{SOURCE} no longer defines {sorted(missing)}")
    namespace = {}
    exec(compile(ast.Module(body=keep, type_ignores=[]), str(SOURCE), "exec"), namespace)
    return namespace


def load_mappings():
    old = {}
    with (MAPPINGS / "old_to_canonical.csv").open(encoding="utf-8") as f:
        for row in csv.DictReader(f):
            o, c = row["old_programme"].strip(), row["canonical_programme"].strip()
            if o and c:
                old[o] = c
    taxonomy = {}
    with (MAPPINGS / "programme_taxonomy.csv").open(encoding="utf-8") as f:
        for row in csv.DictReader(f):
            taxonomy[row["canonical_programme"].strip()] = [v.strip() for v in row["fields"].split("|") if v.strip()]
    return old, taxonomy


def flatten(value):
    """luma-service's answerValues: a string is one value ("" none), a list as is, null none."""
    if value is None:
        return []
    if isinstance(value, bool):
        return ["true" if value else "false"]
    if isinstance(value, str):
        return [] if value == "" else [value]
    if isinstance(value, list):
        return [str(v) for v in value]
    raise ValueError(value)


def main():
    py = load_python()
    old, taxonomy = load_mappings()

    # Real programme names from the CSVs, so the cases exercise the real taxonomy.
    renamed = next(o for o, c in old.items() if o != c)
    single = next(p for p, fs in sorted(taxonomy.items()) if len(fs) == 1)
    multi = next(p for p, fs in sorted(taxonomy.items()) if len(fs) > 1)

    def q(qid, label, value, typ="select"):
        return {"question_id": qid, "label": label, "question_type": typ, "answer": value}

    def full(**over):
        a = {
            "university": q("2ariqd6m", "University", ["KTH Royal Institute of Technology"]),
            "graduation": q("3sktiffj", "Expected graduation year", "2027"),
            "programme": q("imcjrjsp", "Programme", single),
            "gender": q("9wix9hco", "Gender", "Female"),
            "interest": q("gnkczeuz", "Areas of interest", ["Machine Learning", "Robotics & Autonomous Systems"]),
        }
        a.update(over)
        return [v for v in a.values() if v is not None]

    cases = {
        "complete, canonical programme": full(),
        "several universities and interests": full(
            university=q("2ariqd6m", "University", ["KTH Royal Institute of Technology", "Stockholm University"]),
            interest=q("gnkczeuz", "Areas of interest", ["NLP", "Machine Learning", "NLP"]),
        ),
        "old programme name mapped to canonical": full(programme=q("imcjrjsp", "Programme", renamed)),
        "interdisciplinary programme, several fields": full(programme=q("imcjrjsp", "Programme", multi)),
        "unknown programme, no field": full(programme=q("imcjrjsp", "Programme", "A programme nobody offers")),
        "programme with surrounding spaces": full(programme=q("imcjrjsp", "Programme", "  " + single + "  ")),
        "already graduated becomes Alumni": full(graduation=q("3sktiffj", "Expected graduation year", "Already Graduated")),
        "already graduated, other case": full(graduation=q("3sktiffj", "Expected graduation year", "already GRADUATED ")),
        "no answers at all": [],
        "every answer empty or null": [
            q("2ariqd6m", "University", []),
            q("3sktiffj", "Expected graduation year", None),
            q("imcjrjsp", "Programme", ""),
            q("9wix9hco", "Gender", None),
            q("gnkczeuz", "Areas of interest", ["", "  "]),
        ],
        "only text answers to old questions": [q("21lpzosk", "About you", "I like robots", "text")],
        "labels matched without case or spaces": [
            q("x1", "  university ", ["KTH Royal Institute of Technology"]),
            q("x2", "GENDER", "Male"),
            q("x3", "areas of interest", ["Machine Learning"]),
        ],
        "graduation and programme found by label, other IDs": [
            q("old-grad", "expected graduation year", "2030"),
            q("old-prog", "PROGRAMME", single),
        ],
        "graduation and programme found by ID, other labels": [
            q("3sktiffj", "When do you graduate?", "2029"),
            q("imcjrjsp", "Study programme", single),
        ],
        "interest under another label is not matched": [q("gnkczeuz", "Interests", ["Machine Learning"])],
        "first matching answer wins, even empty": [
            q("2ariqd6m", "University", []),
            q("dup", "University", ["Stockholm University"]),
        ],
        "values stripped, empty ones dropped": full(
            university=q("2ariqd6m", "University", ["  KTH Royal Institute of Technology  ", "", "   "]),
            gender=q("9wix9hco", "Gender", "  Other  "),
        ),
        "whitespace-only graduation": full(graduation=q("3sktiffj", "Expected graduation year", "   ")),
        "graduation with several values": full(graduation=q("3sktiffj", "Expected graduation year", ["2027", "2028"])),
        "programme with several values matches nothing": full(programme=q("imcjrjsp", "Programme", [single, multi])),
        "non-ASCII values, sorted by code point": full(
            university=q("2ariqd6m", "University", ["Universität Wien", "Åbo Akademi", "Aalto University"]),
        ),
    }

    out = []
    for name, answers in cases.items():
        member = {"membership": {"registration_answers": answers}}
        out.append({
            "name": name,
            "answers": [
                {"question_id": a["question_id"], "label": a["label"], "type": a["question_type"], "values": flatten(a["answer"])}
                for a in answers
            ],
            "tags": py["build_tags"](member, old, taxonomy),
        })

    digest = hashlib.sha256(SOURCE.read_bytes()).hexdigest()
    path = Path(__file__).with_name("python_reference.json")
    path.write_text(json.dumps({"source_sha256": digest, "cases": out}, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    print(f"{len(out)} cases from {SOURCE.name} ({digest[:12]}) -> {path.name}")


if __name__ == "__main__":
    main()
