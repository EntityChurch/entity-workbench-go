#!/usr/bin/env python3
"""outbox-scan.py — enumerate every counterpart packet dated ON OR AFTER our
watermark, so a session cannot mistake *nothing newer than my date* for
*nothing I have not read*.

WHY THIS IS A SCRIPT AND NOT A PARAGRAPH
----------------------------------------
`AGENTS-STANDARD.md` already states the rule, in these words:

    `on or after`, and enumerate that day's files one by one. *Nothing newer
    than my watermark* and *nothing I have not read* are different questions,
    and a counterpart who sends several packets in one day makes the first
    answer the wrong one. A watermark is a **date**; a packet is a **file**.

**It has been missed three times in two days**, every time by a session that
believed it had scanned:

  * 2026-11-27 — arch's outbox held SEVEN more than our line recorded.
  * 2026-11-28 — `entity-browser-rust` held FOUR for our ONE, and two of the
    three we had not read were addressed to us. **One of them withdrew the run
    spec the other had sent us**, so trusting the date would have cost a
    session's build.
  * 2026-11-28, same pass — arch was FIVE behind and `entity-core-go` TWO.

Per `AGENTS.md`: *an entry that could become a check SHOULD become one.* This
is that check. **It is an instrument, not a gate** — it cannot know which
files a session read, only which ones exist at or after the watermark. The
session still does the reading; this removes the step where the session has to
remember to look, and makes a stale line visible instead of silent.

WHAT IT CHECKS, AND WHAT MAKES IT EXIT NON-ZERO
-----------------------------------------------
Exit 1 only for the states that READ AS CLEAN AND ARE NOT:

  * a tracker whose watermark line is missing or unparseable — an absent
    watermark prints like a current one;
  * a counterpart whose tree cannot be reached — *could not look* is not
    *nothing to see*, and an omitted row reads as clean.

A counterpart with packets on or after the watermark is **not** a failure. It
is the normal state at the start of a session, and the whole point of running
it. Exit 0 and a list to read.

    python3 tools/outbox-scan.py            # all counterparts
    python3 tools/outbox-scan.py --repo entity-browser-rust

⚠ **Both homes are globbed.** `AGENTS-STANDARD.md`: a scanner keyed to one
path *"goes blind the day a counterpart moves, and prints byte-identically to
a clean scan."* So `docs/outbox/` and `docs/archive/outbox/` both, and a
counterpart with neither directory is named as such rather than counted as
zero.
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
SIBLINGS = REPO.parent
TRACKERS = REPO / "docs" / "status"

# The watermark sentence AGENTS-STANDARD specifies. Tolerant of the bold
# markers and of trailing prose, because trackers carry a lot of it; strict
# about the date, because the date is the whole value.
WATERMARK = re.compile(
    r"Last read\s+`?(?P<repo>[a-z0-9-]+)`?'s\s+outbox\s+through\s+\*{0,2}(?P<date>\d{4}-\d{2}-\d{2})",
    re.IGNORECASE,
)
PACKET = re.compile(r"^ROUTING-(?P<date>\d{4}-\d{2}-\d{2})-(?P<letter>[a-z0-9]+)-(?P<rest>.+)\.md$")

OUTBOX_HOMES = ("docs/outbox", "docs/archive/outbox")


class Row:
    def __init__(self, counterpart: str, tracker: Path):
        self.counterpart = counterpart
        self.tracker = tracker
        self.watermark: str | None = None
        self.problem: str | None = None
        self.packets: list[tuple[str, str, Path]] = []
        self.homes_found: list[str] = []


def read_watermark(tracker: Path) -> tuple[str | None, str | None]:
    """(date, problem). Returns a problem when the line is missing or
    unparseable — both of which print like a current watermark."""
    try:
        text = tracker.read_text(encoding="utf-8", errors="replace")
    except OSError as exc:
        return None, f"could not read the tracker: {exc}"
    m = WATERMARK.search(text)
    if not m:
        return None, (
            "no parseable watermark line. AGENTS-STANDARD specifies "
            "_Last read `<counterpart>`'s outbox through `<date>`, at `dev` @ `<short-sha>`._"
        )
    return m.group("date"), None


def scan(row: Row) -> None:
    root = SIBLINGS / row.counterpart
    if not root.is_dir():
        row.problem = f"no sibling checkout at {root} — could not look, which is not nothing to see"
        return
    row.watermark, row.problem = read_watermark(row.tracker)
    if row.problem:
        return
    assert row.watermark
    for home in OUTBOX_HOMES:
        d = root / home
        if not d.is_dir():
            continue
        row.homes_found.append(home)
        for f in sorted(d.iterdir()):
            m = PACKET.match(f.name)
            if not m:
                continue
            # ON OR AFTER. The equal case is the one that bit us: a
            # counterpart who sends several packets on the watermark's own day
            # makes "newer than" the wrong question.
            if m.group("date") >= row.watermark:
                row.packets.append((m.group("date"), m.group("letter"), f))
    if not row.homes_found:
        row.problem = (
            f"{row.counterpart} has neither docs/outbox/ nor docs/archive/outbox/ — "
            "named rather than counted as zero, because a moved home prints like a clean scan"
        )
    row.packets.sort(key=lambda p: (p[0], p[1]))


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--repo", help="scan one counterpart instead of every tracker")
    args = ap.parse_args()

    trackers = sorted(TRACKERS.glob("TRACKER-*.md"))
    if not trackers:
        print(f"!! no TRACKER-*.md under {TRACKERS}", file=sys.stderr)
        return 1

    rows: list[Row] = []
    for t in trackers:
        counterpart = t.name[len("TRACKER-") : -len(".md")]
        if args.repo and counterpart != args.repo:
            continue
        row = Row(counterpart, t)
        scan(row)
        rows.append(row)

    if not rows:
        print(f"!! no tracker for {args.repo!r}", file=sys.stderr)
        return 1

    problems = 0
    to_read = 0
    for row in rows:
        print(f"\n=== {row.counterpart} ===")
        if row.problem:
            problems += 1
            print(f"  !! {row.problem}")
            continue
        print(f"  watermark: {row.watermark}   homes: {', '.join(row.homes_found)}")
        if not row.packets:
            print("  nothing dated on or after the watermark")
            continue
        to_read += len(row.packets)
        print(f"  {len(row.packets)} packet(s) dated ON OR AFTER {row.watermark}:")
        for date, letter, path in row.packets:
            addressed = ""
            try:
                head = path.read_text(encoding="utf-8", errors="replace")[:600]
                to_line = re.search(r"^\*\*To:\*\*\s*(.+)$", head, re.MULTILINE)
                cc_line = re.search(r"^\*\*cc:\*\*\s*(.+)$", head, re.MULTILINE)
                names_us = "entity-workbench-go" in (
                    (to_line.group(1) if to_line else "") + (cc_line.group(1) if cc_line else "")
                )
                if to_line and "entity-workbench-go" in to_line.group(1):
                    addressed = "  <-- TO US"
                elif names_us:
                    addressed = "  <-- cc us"
            except OSError:
                addressed = "  (header unreadable)"
            print(f"    {date}-{letter}  {path.name}{addressed}")

    print("\n--- what this does and does not say ---")
    print("  it says: these files exist at or after your watermark.")
    print("  it does NOT say: you have not read them. Reconcile against the tracker, then")
    print("  move the watermark and record the tip you scanned at.")
    if problems:
        print(f"\n!! {problems} counterpart(s) could not be scanned honestly — see above")
        return 1
    print(f"\nok — {len(rows)} counterpart(s) scanned, {to_read} packet(s) to reconcile")
    return 0


if __name__ == "__main__":
    sys.exit(main())
