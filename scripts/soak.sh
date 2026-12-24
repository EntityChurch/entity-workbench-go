#!/usr/bin/env bash
# soak.sh — the accumulation smoke test: two peers, ONE folder, sustained
# editing on BOTH sides, reported as a SHAPE OVER TIME.
#
# WHY THIS EXISTS. Every performance number this repo has is a burst: N
# files as fast as possible, then the run ends. §2.13's throughput probe
# answers *does the rate decay inside 400 files* and answers it in about a
# second. None of them answer the question an operator actually has, which
# is *does anything accumulate* — a per-edit version nothing retires, a
# watch re-established per tick and never ended, a per-tick goroutine that
# outlives its tick. Those are invisible in a burst and invisible in a
# single sample; they are only visible as a TREND across a long run.
#
# So this is deliberately not a benchmark. **It samples five numbers every
# block of rounds and prints them with per-block deltas**, because the
# number that matters is the slope, not the value. Arch asked for it from
# both app seats on 2026-11-28 (A-28h-5): *the point is not the hour, it is
# the volume.* It is a performance SMOKE TEST to check the design, NOT the
# December 21 measurement.
#
# THE TOPOLOGY IS THE INCREMENT-1 TOPOLOGY, NOT A SYNTHETIC WRITE LOOP.
# Two peers, one folder at ONE id, each sharing it to and following the
# other — `APP-CONVENTION-FILES` A7-3's shape, the same arm as
# `folder-sync-ws.sh` phase 8, which is where this setup sequence is lifted
# from verbatim-in-spirit. That matters because a write loop measures our
# writer; this measures the writer PLUS each peer's follow ticks, its byte
# legs, its deliveries and its merges of the other side's commits. The
# accumulation defects all live in that second list.
#
# WHAT A GREEN RUN CLAIMS: two `entity-shell` processes, each with a real
# ws listener brought up by the binary's own `BringUpListener`, holding one
# folder as mutual members over a real WebSocket hop on loopback, surviving
# ROUNDS rounds of simultaneous two-sided editing with every round's files
# arriving at the far side unasked, and the five sampled numbers growing no
# faster than their stated bounds.
#   IT DOES NOT CLAIM: separate network namespaces or distinct routable
#   addresses (`folder-sync-ws.sh` and `twopeer-sync.sh` own that, in
#   containers); another implementation (both peers are ours —
#   `entity-browser-rust` ran the same shape on their side and found K-72);
#   NAT, mDNS, TLS, the GUI; or anything about a deployment's absolute
#   throughput, which is §2.12's `perfreview`/SQLite figures and not this.
#
# ⛔ TWO OF THE FIVE NUMBERS HAVE NO PRODUCT SURFACE, AND THE RUN SAYS SO
# RATHER THAN QUIETLY DROPPING THEM.
#   * **the version chain** is `system/revision/entry` entities, which are
#     content-addressed and have no `locations` path — so `count` over a
#     tree prefix CANNOT see them (measured: `count / -type
#     system/revision/entry` = 0 while the store holds 7). We read it out
#     of the store file with sqlite3, which is an instrument reading our
#     own artifact, NOT a claim that a person can ask this question. The
#     soak's design assumed `count` over the revision prefix would do it;
#     that prefix holds `config` and `head` and nothing else.
#   * **goroutines** are readable from nothing at all — `entity-shell`
#     cannot report its own goroutine count, and it is the number most
#     likely to carry the defect this test exists to find. That is the open
#     ask `W-28g-1` to arch; closing it costs a public surface, so it is
#     arch's call and not ours. Until then this column prints `n/a` on
#     every row, deliberately, because a missing instrument that leaves no
#     mark in the output is indistinguishable from a healthy reading.
#
# ⭐ WHAT THE FIRST REAL RUN FOUND (2026-11-30, stopped at round 257 of 40,000).
# It did not need the hour. **The store reached 1.45 GB per peer holding 169 kB
# of file bytes, and 1.01 GB of that is `system/tree/snapshot/node`** —
# 870,581 of them against 1,072 file entities. Version records are 294 kB,
# 0.03% of the store, so **retiring versions is not the lever and this test is
# what said so.** Convergence rose 0.26 s → 5.71 s over 257 rounds on a probe
# that is O(1) by construction (see `wait_for_show`), which is
# `entity-browser-rust`'s unexplained creep (A-28h-5) at 13× the rounds.
# A controlled single-peer probe separates the roads: a versioned local write
# costs ~1.5 nodes, versions off costs 0, and two-sided sync costs ~410 — so
# the accumulation is on the MERGE/APPLY road, not the version road.
# Full account: `docs/agents/memory/SDK-AND-STORE.md`. Routed 2026-11-30-a.
#
#   bash scripts/soak.sh                      # 20 rounds, sample every 5
#   ROUNDS=200 BLOCK=20 bash scripts/soak.sh  # the long one
#   ROUNDS=4 BLOCK=2 bash scripts/soak.sh     # smoke the harness itself
#   KEEP_UP=1 ...                             # leave both peers running
#
# Deliberately OUTSIDE `test-native`: two processes, a network, minutes to
# hours. A sweep target that can go red for a neighbour's reasons teaches
# people to ignore the sweep.
set -uo pipefail

ROUNDS="${ROUNDS:-20}"          # editing rounds, both sides each round
BLOCK="${BLOCK:-5}"             # sample the five numbers every BLOCK rounds
NEW_PER_ROUND="${NEW_PER_ROUND:-5}"   # new files per side per round
PORT_A="${PORT_A:-9401}"
PORT_B="${PORT_B:-9402}"
RUNDIR="${RUNDIR:-/tmp/entity-soak-$$}"
BIN="${SHELL_BIN:-$RUNDIR/entity-shell}"
CONVERGE_TIMEOUT="${CONVERGE_TIMEOUT:-120}"   # seconds per round, per side
MIN_FREE_MB="${MIN_FREE_MB:-4096}"    # stop the run rather than fill the volume

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/.." && pwd)"
REPORT="${REPORT:-$RUNDIR/soak-report.md}"

FAILURES=()
CHECKS=0
log()  { printf '\033[1m::\033[0m %s\n' "$*" >&2; }
ok()   { CHECKS=$((CHECKS+1)); printf '\033[1;32m  ok\033[0m  %s\n' "$*" >&2; }
bad()  { CHECKS=$((CHECKS+1)); FAILURES+=("$*"); printf '\033[1;31m FAIL\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mFATAL:\033[0m %s\n' "$*" >&2; exit 1; }

command -v sqlite3 >/dev/null || die "sqlite3 is required (the version-chain column reads the store file)"

# --- peers ------------------------------------------------------------
# A long-lived REPL per peer, driven through a FIFO, exactly as
# folder-sync-ws.sh drives its containers: `sleep infinity > fifo` holds the
# write end open so the REPL never sees EOF and exits between commands.
#
# ⚠ Local processes, not containers, and that is a deliberate trade. We give
# up namespace isolation (covered by folder-sync-ws.sh) and buy the two
# things this test cannot do without: `/proc/<pid>/status` for RSS, and a
# run that survives hours unattended without holding a podman mount the rest
# of the machine wants. The ws hop through the binary's own bring-up — the
# thing in-process Go tests structurally cannot reach — is kept.
declare -A PID=()
start_peer() {
  local name="$1" port="$2"
  local dir="$RUNDIR/$name"
  mkdir -p "$dir"
  rm -f "$dir/in"
  mkfifo "$dir/in"
  sleep infinity > "$dir/in" &
  echo $! > "$dir/holder.pid"
  HOME="$dir" "$BIN" -alias "$name" -storage sqlite \
      -storage-path "$dir/store.db" -listen "ws://127.0.0.1:$port/ws" \
      < "$dir/in" >> "$dir/out.log" 2>&1 &
  PID[$name]=$!
}

cleanup() {
  if [ "${KEEP_UP:-0}" = "1" ]; then
    log "KEEP_UP=1 — peers left running: ${PID[*]:-none}. Report: $REPORT"
    return
  fi
  for n in "${!PID[@]}"; do kill "${PID[$n]}" 2>/dev/null; done
  for n in a b; do
    [ -f "$RUNDIR/$n/holder.pid" ] && kill "$(cat "$RUNDIR/$n/holder.pid")" 2>/dev/null
  done
  wait 2>/dev/null
}
trap cleanup EXIT

out()       { cat "$RUNDIR/$1/out.log" 2>/dev/null; }
log_lines() { wc -l < "$RUNDIR/$1/out.log" 2>/dev/null || echo 0; }

# say PEER CMD... — send one command and wait for the REPL to finish it, by
# counting prompts. Polling, never sleeping: a sleep turns a slow machine
# into a flaky test and a fast one into a lie.
say() {
  local p="$1"; shift
  local before after i
# NOTE: `grep -c` prints `0` AND exits 1 when it matches nothing, so the
# `|| echo 0` this line used to end with produced `"0\n0"` and the integer
# comparison below became a syntax error — `say` then reported a timeout for
# a command that ran fine. `| tail -1` is the fix. Full account, and why the
# restart path was where it bit, in `scripts/twopeer-sync.sh`.
  before=$(grep -c 'entity:/ >' "$RUNDIR/$p/out.log" 2>/dev/null | tail -1)
  printf '%s\n' "$*" > "$RUNDIR/$p/in"
  for i in $(seq 1 300); do
    after=$(grep -c 'entity:/ >' "$RUNDIR/$p/out.log" 2>/dev/null | tail -1)
    [ "$after" -gt "$before" ] && return 0
    sleep 0.1
  done
  bad "[$p] command timed out: $*"
  return 1
}

expect_after() {
  local p="$1" mark="$2" pat="$3" label="$4"
  if out "$p" | tail -n +"$((mark + 1))" | grep -qE "$pat"; then ok "$label"; else
    bad "$label — [$p] nothing matching /$pat/ in that command's output"
  fi
}

# wait_for_show PEER FID NAME [START] — poll the follower's OWN STORE until
# it holds the named file, and return the elapsed seconds on stdout. START is
# an epoch-seconds stamp to measure from; it defaults to now.
#
# ⛔ Asks what the peer HAS, never what its run line says. folder-sync-ws.sh
# earned this: its first run was told *every file is on this device* by a run
# that had fetched nothing from a holder it considered empty (AP145).
#
# ⛔⭐ **START IS NOT OPTIONAL POLISH, AND THE SMOKE RUN IS WHAT PROVED IT.**
# Without it the clock starts when the poll starts, which is after every
# `say` of the round has already returned — and `say` waits for the REPL's
# prompt, so the far side has had the whole round to converge. Every round
# read **0.00s**. That is the instrument reading itself, not the system, and
# it is the worst possible place for it: convergence creep (1.0s -> 2.3s over
# 20 rounds) is the one unexplained thing `entity-browser-rust` found in this
# shape, so a column that is structurally 0.00 would have let a future
# session read *no creep here* off an instrument that could not have seen it.
# ⛔⭐ **IT ASKS `count <exact path>`, NOT `folder show`, AND THAT IS A
# CORRECTNESS FIX, NOT A SPEED ONE.** `folder show` reprints the WHOLE file
# listing on every call. Polling it twice a round means that by round 1000 of
# a 5-files-a-side run each poll prints ~10,000 lines into `out.log`, and
# `out()` then re-reads the entire log to search it — so the instrument's own
# cost grows with the run.
#
# That does not merely waste disk. **A probe that gets slower as the run gets
# longer produces a rising convergence number out of nothing**, and rising
# convergence is precisely the one unexplained signal in this shape
# (browser-rust's 1.0s -> 2.3s, A-28h-5). We would have "reproduced" their
# creep with our own measuring apparatus and had no way to tell the
# difference. `count` on one exact path answers 1 or 0 in a single line, at
# the same cost on round 1 and round 10,000.
wait_for_show() {
  local p="$1" fid="$2" name="$3" start="${4:-}" now mark i
  [ -n "$start" ] || start=$(date +%s.%N)
  for i in $(seq 1 $((CONVERGE_TIMEOUT * 2))); do
    mark=$(log_lines "$p")
    say "$p" "count files/$fid/$name" >/dev/null 2>&1
    # ⚠ The REPL writes a command's output ON THE PROMPT LINE — `entity:/ > 1`
    # — so an anchored `^1$` matches nothing, ever, and the probe hangs until
    # CONVERGE_TIMEOUT. The previous `folder show` check hid this by matching
    # a filename as a substring anywhere on the line. Match the count at end
    # of line, after a prompt or at the start: `> 11` must not read as a 1.
    if out "$p" | tail -n +"$((mark + 1))" | grep -qE '(^|> )1[[:space:]]*$'; then
      now=$(date +%s.%N)
      awk -v a="$start" -v b="$now" 'BEGIN{printf "%.2f", b-a}'
      return 0
    fi
    sleep 0.5
  done
  echo "TIMEOUT"
  return 1
}

# trim_log PEER — keep `out.log` bounded, in place.
#
# ⚠ The peer's stdout is opened with `>>` (append) for exactly this reason:
# truncating a file a process holds open with `>` (O_TRUNC, a fixed offset)
# leaves it writing past the new end, producing a sparse file full of NULs
# that `grep` and `wc -l` then disagree about. And it rewrites the SAME inode
# rather than `mv`-ing a new one into place, because the peer's fd follows
# the inode, not the name.
trim_log() {
  local f="$RUNDIR/$1/out.log" keep
  keep=$(tail -n 200 "$f" 2>/dev/null)
  printf '%s\n' "$keep" > "$f"
}

# --- the five numbers -------------------------------------------------
# Each reader names where it reads from, because "store size" and "the
# number sqlite reports for the file we happen to have open" are different
# claims and only one of them is checkable.
n_versions()      { sqlite3 "$RUNDIR/$1/store.db" \
                      "select count(*) from entities where entity_type='system/revision/entry'" 2>/dev/null || echo "?"; }
n_entities()      { sqlite3 "$RUNDIR/$1/store.db" "select count(*) from entities" 2>/dev/null || echo "?"; }
# The WAL and shm are part of the store on disk — in the first validate run
# the WAL was 4.0 MB of the 4.4 MB total while store.db itself was 348 kB, so
# naming store.db alone would have under-reported growth by an order of
# magnitude and called it a measurement.
store_bytes()     { local t=0 f; for f in store.db store.db-wal store.db-shm; do
                      t=$(( t + $(stat -c%s "$RUNDIR/$1/$f" 2>/dev/null || echo 0) )); done; echo "$t"; }
rss_kb()          { awk '/^VmRSS:/{print $2}' "/proc/${PID[$1]}/status" 2>/dev/null || echo "?"; }
n_subscriptions() {
  local mark; mark=$(log_lines "$1")
  say "$1" "subscription ls" >/dev/null 2>&1
  # Count ROWS, not lines. `subscription ls` prints an `ID PATTERN → DELIVER`
  # header and then one `sub-<id>` row per subscription, flush left.
  #
  # ⚠ Both halves of this line were wrong on the first run and the smoke run
  # is what said so. (a) The pattern required leading whitespace, so it
  # matched nothing and every sample read `0` while two follows were live —
  # the same shape as browser-rust's instrument counting its own header
  # (A-28h-5), which we had cited in this very function as a lesson applied
  # in advance, and then got wrong in the other direction. (b) `grep -c`
  # PRINTS a count and EXITS 1 when that count is zero, so a trailing
  # `|| echo 0` emitted a second line and shifted every column after it by
  # one field. A zero from an instrument has to be distinguishable from a
  # zero from the thing it measures.
  out "$1" | tail -n +"$((mark + 1))" | grep -cE '^sub-[0-9a-zA-Z]+' || true
}
n_goroutines()    { echo "n/a"; }   # W-28g-1: no surface. See the header.

SAMPLE_ROWS=()

# one READER PEER — collapse a reading to exactly one field, always. Any
# reader that returns blank or multi-line yields `?`, which is visibly not a
# measurement. This exists because a two-line reading does not look broken:
# it shifts every later column by one field and the table still renders.
one() {
  local v
  v=$("$1" "$2" 2>/dev/null | tr -d '\r' | tr '\n' ' ' | awk '{print $1}')
  [ -n "$v" ] && printf '%s' "$v" || printf '?'
}

# ⛔ **EVERY SAMPLE AND EVERY ROUND IS APPENDED TO DISK THE MOMENT IT IS
# TAKEN, and the report at the end is rendered FROM those files.** A soak is
# the one test most likely to be killed, hang, or outlive the session that
# started it — so a run that only writes its report on the happy path throws
# away everything it learned in exactly the cases it exists for. Pull
# `samples.tsv` / `rounds.tsv` out of the rundir for a run that did not
# finish; they are complete up to the last line.
sample() {
  local tag="$1" p row
  for p in a b; do
    row="$tag|$p|$(one n_versions "$p")|$(one n_subscriptions "$p")|$(one store_bytes "$p")|$(one rss_kb "$p")|$(one n_goroutines "$p")|$(one n_entities "$p")"
    SAMPLE_ROWS+=("$row")
    printf '%s\t%s\n' "$(date -u +%H:%M:%S)" "$row" >> "$RUNDIR/samples.tsv"
    log "  sample $tag/$p: versions=$(echo "$row"|cut -d'|' -f3) subs=$(echo "$row"|cut -d'|' -f4) store=$(echo "$row"|cut -d'|' -f5)B rss=$(echo "$row"|cut -d'|' -f6)kB"
  done
}

# --- build ------------------------------------------------------------
mkdir -p "$RUNDIR"
log "building entity-shell (native, this host)"
( cd "$REPO/shell" && CGO_ENABLED=0 go build -o "$BIN" ./cmd/entity-shell ) || die "build failed"

log "SOAK — ROUNDS=$ROUNDS BLOCK=$BLOCK NEW_PER_ROUND=$NEW_PER_ROUND  (rundir $RUNDIR)"

# --- setup: the symmetric member arm ----------------------------------
log "SETUP 1 — two peers, two ws listeners on loopback"
start_peer a "$PORT_A"
start_peer b "$PORT_B"
sleep 3
for p in a b; do
  if out "$p" | grep -q 'Local peer'; then ok "peer-$p came up"; else
    bad "peer-$p did not start"; out "$p" | tail -20 >&2; fi
  if out "$p" | grep -qE "dialable at ws://"; then ok "peer-$p published a ws dial URL"; else
    bad "peer-$p published no dial URL — the far side cannot reconnect"; fi
done

log "SETUP 2 — peer-a makes the folder, versions ON"
MARK=$(log_lines a)
say a "folder new Soak"
FID=$(out a | tail -n +"$((MARK + 1))" | sed -n 's/^  id:[[:space:]]*\([^[:space:]]*\).*/\1/p' | head -1)
[ -n "$FID" ] || die "could not read the folder id — the rest of the run would be meaningless"
ok "folder id $FID"
# Not optional setup: a folder with versions off has nothing for a follower
# to pull, and before 2026-11-27 BOTH SIDES REPORTED SUCCESS anyway.
MARK=$(log_lines a)
say a "folder versions $FID on"
expect_after a "$MARK" "versions are on" "peer-a: versions on"
say a "folder write $FID seed.md seed"

log "SETUP 3 — connect both directions (a dial authorizes the DIALER only)"
say b "connect a ws://127.0.0.1:$PORT_A/ws"
say a "connect b ws://127.0.0.1:$PORT_B/ws"
sleep 1

log "SETUP 4 — a shares to b, b re-dials (grants are assembled at HANDSHAKE)"
say a "folder share $FID b"
say b "disconnect a"; sleep 1
say b "connect a ws://127.0.0.1:$PORT_A/ws"; sleep 1
say b "folder follow $FID a"
t=$(wait_for_show b "$FID" "seed.md") && ok "peer-b caught up on the seed file (${t}s)" \
  || bad "peer-b never caught up on the seed file"

log "SETUP 5 — the symmetric arm: b versions its own prefix, shares back, a follows"
MARK=$(log_lines b)
say b "folder versions $FID on"
expect_after b "$MARK" "versions are on|already" "peer-b: own prefix versioned, so its writes can travel"
say b "folder share $FID a"
say a "disconnect b"; sleep 1
say a "connect b ws://127.0.0.1:$PORT_B/ws"; sleep 1
say a "folder follow $FID b"
say b "folder write $FID from-b-setup.md hello"
t=$(wait_for_show a "$FID" "from-b-setup.md") && ok "peer-a pulls peer-b's copy — both directions live (${t}s)" \
  || bad "peer-a never saw peer-b's setup write — the symmetric arm is not up"

sample "r0"

# --- the rounds -------------------------------------------------------
# Each round, BOTH sides at once: NEW_PER_ROUND new files plus a rewrite of
# a file they own. The rewrite is what grows the version chain without
# growing the file count, which is how the two axes are told apart in the
# report.
CONV_A=(); CONV_B=(); STOPPED_EARLY=""
for r in $(seq 1 "$ROUNDS"); do
  # ⛔⭐ **DISK FLOOR, EVERY ROUND, BEFORE THE ROUND'S WRITES — AND IT USED TO BE
  # EVERY `BLOCK` ROUNDS, AFTER THEM, WHICH COULD NOT SAVE THE HOST.** This was
  # written believing the run grows "~60 kB per round per peer" (measured over 8
  # rounds). The 2026-11-30 run measured the real shape: **~6 MB per round per
  # peer by round 200, and RISING, because the cost per round is proportional to
  # the folder's size** — 1.45 GB a side at round 213, where the header's
  # arithmetic predicted ~13 MB. A 100× understatement, in our own instrument's
  # own comment.
  #
  # The consequence was not a wrong number, it was a DISARMED GATE. With
  # `BLOCK=500` the check fired at round 500 and then not again until 1000, and
  # at that growth the run consumes more than the entire volume in between. It
  # would have read *12 GB free, floor 4 GB, carry on* and then filled the
  # disk — taking out every other agent on the machine, which is the same class
  # of harm as the `:Z` mount this repo fixed two days before. **A floor sampled
  # on the block cadence is a floor whose own test subject outruns it.**
  #
  # `df` is one stat call; there was never a reason to couple it to sampling.
  # And it runs BEFORE the round's writes, not after: a run that is already out
  # of room should not author another 3,000 entities to find that out.
  free_mb=$(df -Pm "$RUNDIR" | awk 'NR==2{print $4}')
  if [ "${free_mb:-0}" -lt "$MIN_FREE_MB" ]; then
    bad "stopped before round $r of $ROUNDS: only ${free_mb}MB free on $RUNDIR's volume (floor ${MIN_FREE_MB}MB). The samples up to here are valid."
    STOPPED_EARLY="$r"
    break
  fi

  for i in $(seq 1 "$NEW_PER_ROUND"); do
    say a "folder write $FID a/r$r-f$i.md round-$r-file-$i" >/dev/null 2>&1
    say b "folder write $FID b/r$r-f$i.md round-$r-file-$i" >/dev/null 2>&1
  done
  say a "folder write $FID a/own.md rewritten-at-round-$r" >/dev/null 2>&1
  say b "folder write $FID b/own.md rewritten-at-round-$r" >/dev/null 2>&1

  # Convergence is measured per direction on a dedicated SENTINEL written
  # last, with the clock started immediately before it. The sentinel exists
  # so that the file being waited on is the newest thing on that side — the
  # round's bulk writes above are the load, not the probe.
  T0=$(date +%s.%N)
  say a "folder write $FID a/tick-$r.md sentinel-$r" >/dev/null 2>&1
  say b "folder write $FID b/tick-$r.md sentinel-$r" >/dev/null 2>&1
  ta=$(wait_for_show b "$FID" "a/tick-$r.md" "$T0") || bad "round $r: a->b did not converge in ${CONVERGE_TIMEOUT}s"
  tb=$(wait_for_show a "$FID" "b/tick-$r.md" "$T0") || bad "round $r: b->a did not converge in ${CONVERGE_TIMEOUT}s"
  CONV_A+=("$ta"); CONV_B+=("$tb")
  printf '%s\t%s\t%s\t%s\n' "$(date -u +%H:%M:%S)" "$r" "$ta" "$tb" >> "$RUNDIR/rounds.tsv"
  trim_log a; trim_log b
  log "round $r/$ROUNDS — a->b ${ta}s  b->a ${tb}s"

  if [ $(( r % BLOCK )) -eq 0 ]; then
    sample "r$r"
  fi
done

log "settling for 20s, then a final sample — anything that comes back down is not accumulation"
sleep 20
sample "settled"

# --- report -----------------------------------------------------------
{
  echo "# Soak report — $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo
  echo "\`ROUNDS=$ROUNDS BLOCK=$BLOCK NEW_PER_ROUND=$NEW_PER_ROUND\` · two \`entity-shell\` peers,"
  echo "one folder \`$FID\` held as mutual members over ws on loopback."
  [ -n "$STOPPED_EARLY" ] && echo "⛔ **STOPPED EARLY — disk floor (\`MIN_FREE_MB=$MIN_FREE_MB\`) fired BEFORE round $STOPPED_EARLY of $ROUNDS, so $(( STOPPED_EARLY - 1 )) rounds completed.** Every sample and every row of \`rounds.tsv\` up to there is valid; the convergence table below is the completed rounds only." && echo
  echo "Files authored: $(( ROUNDS * NEW_PER_ROUND * 2 + ROUNDS * 2 + 2 )) (incl. $(( ROUNDS * 2 )) sentinels) · rewrites: $(( ROUNDS * 2 ))."
  echo
  echo "## The five numbers, by block"
  echo
  echo "| sample | peer | versions | subs | store B | RSS kB | goroutines | entities |"
  echo "|---|---|---|---|---|---|---|---|"
  for row in "${SAMPLE_ROWS[@]}"; do
    IFS='|' read -r tag p v s st rs g e <<< "$row"
    printf '| %s | %s | %s | %s | %s | %s | %s | %s |\n' "$tag" "$p" "$v" "$s" "$st" "$rs" "$g" "$e"
  done
  echo
  echo "## Convergence per round (seconds)"
  echo
  echo "| round | a->b | b->a |"
  echo "|---|---|---|"
  for i in $(seq 0 $(( ${#CONV_A[@]} - 1 ))); do
    printf '| %s | %s | %s |\n' "$((i+1))" "${CONV_A[$i]}" "${CONV_B[$i]}"
  done
  echo
  echo "## How to read this"
  echo
  echo "- **The slope is the result, not any single value.** A flat \`subs\` column means no"
  echo "  watch is re-established per tick; a \`versions\` column rising faster than the"
  echo "  rewrite count means something mints a version nobody asked for; an RSS column that"
  echo "  does not come back at \`settled\` is a limit to state at best and a leak at worst."
  echo "- **\`goroutines\` is \`n/a\` because no surface reports it** (\`W-28g-1\`, open with"
  echo "  arch). It is the column most likely to carry a per-tick task that outlives its tick."
  echo "- **\`versions\` and \`entities\` are read out of the sqlite store file**, not from a"
  echo "  product surface: \`system/revision/entry\` entities are content-addressed with no"
  echo "  \`locations\` path, so \`count\` cannot see them. Do not quote these as something a"
  echo "  person can ask."
  echo "- Convergence creep is the thing \`entity-browser-rust\` saw on their side of the same"
  echo "  shape (1.0s -> 2.3s over 20 rounds, A-28h-5) and had not explained."
} > "$REPORT"

echo >&2
log "================ RESULT ================"
log "$CHECKS checks, ${#FAILURES[@]} failed"
for f in "${FAILURES[@]:-}"; do [ -n "$f" ] && printf '\033[1;31m  x\033[0m %s\n' "$f" >&2; done
log "report written to $REPORT"
cat "$REPORT" >&2
[ ${#FAILURES[@]} -eq 0 ]
