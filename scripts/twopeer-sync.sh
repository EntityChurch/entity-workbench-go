#!/usr/bin/env bash
# twopeer-sync.sh — the full sharing lifecycle, two peers, two containers,
# one real TCP network. Nobody's laptop required.
#
# WHY THIS EXISTS. Every gate in this repo for the sharing flow ran two
# peers IN ONE PROCESS, on loopback, inside one Go test binary. That is
# enough to establish the protocol works and it cannot see: a restart, a
# real listener bind, DNS between hosts, a file appearing on a disk one
# peer owns and the other does not, or anything that only goes wrong once
# the two halves stop sharing a heap. So the product's own operator was
# the integration test, on two physical machines, by hand — which is not
# a test, because it cannot be re-run and it produces no artifact.
#
# WHAT A GREEN RUN CLAIMS: two peers in separate network namespaces with
# distinct routable addresses, persistent sqlite stores on separate
# volumes, discovering each other by container DNS over a real TCP hop,
# establishing a share, and moving file CREATE / MODIFY / DELETE across
# it — then surviving a shutdown and restart of both, with a change made
# after the restart still arriving.
#   IT DOES NOT CLAIM: two physical machines, the public internet, NAT
#   traversal, mDNS discovery (container DNS stands in), or the GUI. The
#   GUI's panels are covered by the headless suite; this is the substrate
#   underneath them.
#
#   bash scripts/twopeer-sync.sh          # up -> exercise -> down
#   KEEP_UP=1 bash scripts/twopeer-sync.sh
#
#   PHASE=prerestart ...  # stop before the restart work (phases 1-8)
#   PHASE=restart ...     # SKIP phase 8b, go straight to the restarts
#
# ⚠ `PHASE=restart` was documented in this header from the day the harness
# was written and was never implemented — only `prerestart` had a check.
# Anyone who typed the documented invocation got a full run and no warning.
# An unknown PHASE is now a hard error rather than a silent full run, for
# the same reason a `kind` vocabulary is closed: a silently-ignored
# selector is an instrument reporting on something other than what you
# asked it for.
set -uo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/.." && pwd)"
NET="${SYNC_NET:-entity-twopeer}"
IMG="${SYNC_IMG:-docker.io/library/alpine:3.20}"
BIN="${SHELL_BIN:-/tmp/entity-shell-twopeer}"
RUNDIR="${RUNDIR:-/tmp/entity-twopeer-$$}"
PORT=9000

# Every failure is collected and reported at the end rather than aborting
# at the first one (AP15): a run that stops at the first red tells you one
# thing when the tree may be wrong in four ways, and the count it yields
# is a lower bound.
FAILURES=()
LATE=()
CHECKS=0

# ---- the two windows, and why they are not one number ----------------
#
# ⛔ **A WINDOW SHORTER THAN THE MECHANISM'S PERIOD TURNS A LATENCY INTO A
# LOSS, AND THIS HARNESS DID EXACTLY THAT.** Every assertion below used one
# 30-second window. Live delivery lands in about a second, so 30 s is right
# for it — but a change the live path misses is picked up by the CATCH-UP
# SUPERVISOR, whose floor is `DefaultCatchUpInterval` = **60 s**
# (`shellcmd/catchup.go:95`). A 30-second assertion on a catch-up-delivered
# change cannot fail any other way: it expires before the mechanism's first
# opportunity, every time, whatever the product does.
#
# That is not a hypothetical. `FIRST-CHANGE-AFTER-RESTART-IS-LOST`
# (2026-09-03) was written up as a LOSS and repeated in six documents, and
# it is a DELAY — `make twopeer-gui` PHASE 13 later measured the waived file
# landing ~107 s after it was written, with no resync and no operator
# action. The write-up was confidently about the wrong defect for five days
# because the instrument could not tell the two apart.
# (`docs/agents/memory/FOLDER-SHARING-AND-SYNC.md`.)
#
# So there are two windows and a THIRD outcome:
#
#   LIVE_WINDOW_S  — what live delivery is allowed. Unchanged at 30 s.
#   CATCHUP_BUDGET_S — derived from the band, not picked. The band is
#     Base 60 s / Min 5 s / Max 10 min, ×2 per empty pass
#     (`shellcmd/catchup.go:129-150`), and `settledCeiling` for a folder
#     this small is the 60 s base (its own table: 10 files → 60 s). So the
#     worst case for a catch-up-delivered change here is one ceiling
#     interval plus the pass. 180 s is three of those: enough that "a
#     catch-up pass delivered it" and "nothing delivered it" are
#     distinguishable rather than inferred.
#
# `late` is its own bucket on purpose. It is NOT tolerated — a late arrival
# still makes the run non-green — but it is never collapsed into a failure,
# because *arrived in 107 s* and *never arrived* call for different work.
# That is the same rule browser-rust asked us for at the dial (WB-18b-3:
# keep the connection's failure apart from the command's); it applies to our
# own instruments first.
LIVE_WINDOW_S=30
CATCHUP_BUDGET_S=180

log()  { printf '\033[1m::\033[0m %s\n' "$*" >&2; }
ok()   { CHECKS=$((CHECKS+1)); printf '\033[1;32m  ok\033[0m  %s\n' "$*" >&2; }
bad()  { CHECKS=$((CHECKS+1)); FAILURES+=("$*"); printf '\033[1;31m FAIL\033[0m %s\n' "$*" >&2; }
late() { CHECKS=$((CHECKS+1)); LATE+=("$*");     printf '\033[1;33m LATE\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mFATAL:\033[0m %s\n' "$*" >&2; exit 1; }

report() {
  echo >&2
  log "================ RESULT ================"
  log "$CHECKS checks, ${#FAILURES[@]} failed, ${#LATE[@]} late"
  if [ ${#LATE[@]} -gt 0 ]; then
    for f in "${LATE[@]}"; do printf '\033[1;33m  ~\033[0m %s\n' "$f" >&2; done
    echo >&2
    log "LATE is not GREEN. It means the live path did not deliver and the"
    log "catch-up supervisor did — a delay with no promised bound, not a loss."
    log "Do not quote a late run as green, and do not file it as a loss."
  fi
  if [ ${#FAILURES[@]} -gt 0 ] || [ ${#LATE[@]} -gt 0 ]; then
    for f in "${FAILURES[@]}"; do printf '\033[1;31m  x\033[0m %s\n' "$f" >&2; done
    echo >&2
    log "peer-a log tail:"; out peer-a 2>/dev/null | tail -25 >&2
    log "peer-b log tail:"; out peer-b 2>/dev/null | tail -25 >&2
    return 1
  fi
  log "TWO-PEER SYNC GREEN across create, modify, delete and a restart."
  return 0
}


command -v podman >/dev/null || die "podman is required"

# Validated HERE, before a single container starts, rather than at the
# point the selector is consumed: a typo should cost a second, not the two
# minutes of setup it takes to reach phase 8.
case "${PHASE:-all}" in
  all|prerestart|restart) ;;
  *) die "unknown PHASE '${PHASE}' — expected one of: all, prerestart, restart" ;;
esac

cleanup() {
  if [ "${KEEP_UP:-0}" = "1" ]; then
    log "KEEP_UP=1 — leaving both peers up. Tear down with:"
    log "  podman rm -f peer-a peer-b; podman network rm $NET"
    return
  fi
  log "tearing down"
  podman rm -f peer-a peer-b >/dev/null 2>&1 || true
  podman network rm "$NET" >/dev/null 2>&1 || true
}
trap cleanup EXIT

# --- build ------------------------------------------------------------
# CGO off: the binary has to run in a bare image. modernc.org/sqlite is
# pure Go, so the persistent backend survives this.
log "building entity-shell static (CGO off, linux/amd64)"
( cd "$REPO/shell" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o "$BIN" ./cmd/entity-shell ) \
  || die "build failed"

mkdir -p "$RUNDIR/a" "$RUNDIR/b" "$RUNDIR/photos" "$RUNDIR/received"
chmod -R 777 "$RUNDIR"

# --- network ----------------------------------------------------------
podman network rm "$NET" >/dev/null 2>&1 || true
podman network create "$NET" >/dev/null || die "could not create network $NET"
log "network $NET up"

# start_peer NAME HOSTDIR — a long-lived shell with a live listener,
# driven through a FIFO. `sleep infinity > fifo` holds the write end open
# so the REPL does not see EOF between commands and exit.
start_peer() {
  local name="$1" dir="$2"
  podman run -d --name "$name" --network "$NET" --hostname "$name" \
    -v "$BIN:/entity-shell:z,ro" \
    -v "$dir:/data:z" \
    -v "$RUNDIR/photos:/photos:z" \
    -v "$RUNDIR/received:/received:z" \
    -e HOME=/data \
    "$IMG" sh -c "
      mkfifo /tmp/in 2>/dev/null;
      sleep infinity > /tmp/in &
      exec /entity-shell -alias $name -storage sqlite \
        -storage-path /data/store.db -listen 0.0.0.0:$PORT < /tmp/in > /data/out.log 2>&1
    " >/dev/null || die "could not start $name"
}

# say CONTAINER CMD... — send one command and wait for the REPL to finish
# it, by counting prompts in the log. Polling the log rather than sleeping
# is what keeps this from being flaky on a loaded machine.
# ⛔ **`grep -c` ALREADY PRINTS `0` WHEN IT MATCHES NOTHING, AND IT ALSO
# EXITS 1 — so `grep -c … || echo 0` yields the two-line string `"0\n0"`,
# and `[ "0\n0" -gt 0 ]` is not a false comparison, it is a SYNTAX error
# (`integer expected`). The `&&` then never fires, the loop runs its full
# 100 iterations, and `say` reports *"command timed out"* for a command the
# peer ran correctly.
#
# This bit exactly where it is least affordable: `start_peer` TRUNCATES
# `/data/out.log`, so a freshly restarted peer has zero prompts, so the
# FIRST `say` after every restart was the one that took this path. Two of
# the restart phases' assertions were measuring this helper rather than the
# product. `prompt_count` exists so the idiom appears once.
prompt_count() {
  podman exec "$1" sh -c "grep -c 'entity:/ >' /data/out.log 2>/dev/null" | head -1
}

say() {
  local c="$1"; shift
  local before after i
  before=$(prompt_count "$c"); before=${before:-0}
  podman exec "$c" sh -c "printf '%s\n' \"$*\" > /tmp/in"
  for i in $(seq 1 100); do
    after=$(prompt_count "$c"); after=${after:-0}
    [ "$after" -gt "$before" ] && return 0
    sleep 0.2
  done
  bad "[$c] command timed out: $*"
  return 1
}

# out CONTAINER — the whole log so far.
out() { podman exec "$1" sh -c "cat /data/out.log 2>/dev/null"; }

# expect CONTAINER PATTERN LABEL — assert the log contains PATTERN.
expect() {
  local c="$1" pat="$2" label="$3"
  if out "$c" | grep -qE "$pat"; then ok "$label"; else
    bad "$label — [$c] log has no /$pat/"
  fi
}

# log_lines CONTAINER — how many lines the log has right now. Paired with
# expect_after to scope an assertion to ONE command's output.
log_lines() { podman exec "$1" sh -c "wc -l < /data/out.log 2>/dev/null || echo 0"; }

# expect_after CONTAINER MARK PATTERN LABEL — assert PATTERN appears in
# the log BELOW line MARK.
#
# `expect` greps the whole log, which is right for "did this peer ever
# report X" and WRONG for "what did that command just print": a filename
# mentioned by an earlier phase satisfies it, so the assertion passes
# without the command under test having produced anything. Every listing
# assertion needs this form.
expect_after() {
  local c="$1" mark="$2" pat="$3" label="$4"
  if out "$c" | tail -n +"$((mark + 1))" | grep -qE "$pat"; then ok "$label"; else
    bad "$label — [$c] nothing matching /$pat/ in the output of that command"
  fi
}

# ---- files_match — the assertion that actually matters ---------------
# Compares what peer B has on DISK against what peer A has on disk. A
# tree-count assertion would pass while the operator's folder was empty,
# which is exactly the class of bug this harness exists to catch.
wait_for_file() {
  local path="$1" want="$2" label="$3" i content
  for i in $(seq 1 60); do
    if [ -f "$path" ]; then
      content=$(cat "$path" 2>/dev/null)
      [ "$content" = "$want" ] && { ok "$label"; return 0; }
    fi
    sleep 0.5
  done
  if [ -f "$path" ]; then
    bad "$label — file exists but content is '$(cat "$path" 2>/dev/null)', wanted '$want'"
  else
    bad "$label — $path never appeared (30s)"
  fi
  return 1
}

wait_for_absence() {
  local path="$1" label="$2" i
  for i in $(seq 1 60); do
    [ -f "$path" ] || { ok "$label"; return 0; }
    sleep 0.5
  done
  bad "$label — $path is still present after 30s"
  return 1
}

# wait_for_file_timed PATH WANT LABEL — the restart phases' waiter.
#
# Same assertion as wait_for_file, THREE outcomes instead of two, and it
# always reports the arrival time in seconds, because the number is the
# finding: *landed in 1 s* (live), *landed in 107 s* (a catch-up pass) and
# *never landed in 180 s* are three different defects and the first is not
# one at all. See the LIVE_WINDOW_S / CATCHUP_BUDGET_S note at the top for
# why one 30-second window could not express this and what that cost.
#
# It never sleeps for the full budget on success: it polls, so a healthy
# run costs the same as before.
wait_for_file_timed() {
  local path="$1" want="$2" label="$3" i content elapsed
  for i in $(seq 1 $((CATCHUP_BUDGET_S * 2))); do
    if [ -f "$path" ]; then
      content=$(cat "$path" 2>/dev/null)
      if [ "$content" = "$want" ]; then
        elapsed=$(( i / 2 ))
        if [ "$elapsed" -le "$LIVE_WINDOW_S" ]; then
          ok "$label — live, ${elapsed}s"
        else
          late "$label — arrived in ${elapsed}s, past the ${LIVE_WINDOW_S}s live window: the live path missed it and a catch-up pass carried it"
        fi
        return 0
      fi
    fi
    sleep 0.5
  done
  if [ -f "$path" ]; then
    bad "$label — file exists but content is '$(cat "$path" 2>/dev/null)', wanted '$want' (${CATCHUP_BUDGET_S}s)"
  else
    bad "$label — $path never appeared in ${CATCHUP_BUDGET_S}s, which is past the catch-up ceiling: this one is a LOSS, not a delay"
  fi
  return 1
}

# --- phase 1: bring both peers up -------------------------------------
log "PHASE 1 — two peers, two containers, two stores"
start_peer peer-a "$RUNDIR/a"
start_peer peer-b "$RUNDIR/b"
sleep 3
for c in peer-a peer-b; do
  if podman exec "$c" sh -c "grep -q 'Local peer' /data/out.log"; then
    ok "$c came up with a peer"
  else
    bad "$c did not start — log follows"; out "$c" | tail -20 >&2
  fi
done

A_IP=$(podman inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' peer-a)
B_IP=$(podman inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' peer-b)
log "peer-a=$A_IP peer-b=$B_IP (distinct namespaces, real addresses)"
[ "$A_IP" != "$B_IP" ] && ok "the two peers have distinct routable addresses" \
  || bad "both peers report the same address — they are not isolated"

# --- phase 2: mount a folder with content already in it ---------------
# Pre-existing content on purpose: a subscription is a future tense
# (AP65), so a folder that already has files is the case that used to
# transfer nothing.
log "PHASE 2 — mount, with files already present"
echo "first" > "$RUNDIR/photos/one.txt"
echo "second" > "$RUNDIR/photos/two.txt"
mkdir -p "$RUNDIR/photos/sub"
echo "nested" > "$RUNDIR/photos/sub/three.txt"
chmod -R 777 "$RUNDIR/photos"

# The root name is the DIRECTORY BASENAME, not the tree prefix — so the
# directory is called photos and every later verb names `photos`.
say peer-a "mount /photos archives/photos"
sleep 2
say peer-a "mounts"
expect peer-a "photos" "peer-a reports the mount"

# --- phase 3: connect both directions ---------------------------------
# BOTH peers dial. A dial-by-address authorizes the DIALER only
# (AP63/§4.4), so a one-way dial gives an accepted subscription and an
# empty folder.
log "PHASE 3 — connect, both directions"
say peer-b "connect a peer-a:$PORT"
say peer-a "connect b peer-b:$PORT"
sleep 1
expect peer-b "peer-a|connected|handshake|a " "peer-b dialed peer-a"

# --- phase 4: share and accept ----------------------------------------
log "PHASE 4 — share and accept"
say peer-a "share photos with b"
sleep 2
say peer-b "offers a"
say peer-b "accept a photos /received"
sleep 3
say peer-b "status"

# RE-DIAL, and it is not belt-and-braces. Grants are assembled at
# HANDSHAKE (AP63), so a policy written on a live connection is inert
# until that connection is re-established — and `accept` is what writes
# peer-b's policy authorizing peer-a to deliver. The connections opened
# in phase 3 predate it, so without this the backfill succeeds (it runs
# on authority the RECEIVER holds and pulls) while every subsequent live
# change is refused. Both sides, because the peer that DISPATCHES is the
# peer that must reconnect.
log "PHASE 4b — re-dial, because grants are assembled at handshake"
say peer-a "disconnect b"
say peer-b "disconnect a"
sleep 1
say peer-a "connect b peer-b:$PORT"
say peer-b "connect a peer-a:$PORT"
sleep 3

# --- phase 5: the backfill --------------------------------------------
log "PHASE 5 — the files that were already there"
wait_for_file "$RUNDIR/received/one.txt"       "first"  "backfill: one.txt arrived"
wait_for_file "$RUNDIR/received/two.txt"       "second" "backfill: two.txt arrived"
wait_for_file "$RUNDIR/received/sub/three.txt" "nested" "backfill: nested file arrived"

# --- phase 5b: the receiver's TREE, not just its disk ------------------
# Every assertion above this point is about bytes on disk, and for a long
# time that was every assertion in this harness. It is not enough: a
# delivered file has to become an ENTITY on the receiver, or there is
# nothing for conflict detection to compare against, nothing for
# `revision` to version, and blob-resolve's already-current check can
# never fire.
#
# Ask the SHELL, not the store. The alpine image ships no sqlite3, and
# copying the store out is worse than useless — file-backed stores open
# WAL, so a `podman cp store.db` without its `-wal` sidecar answers a
# question about a database that is missing every recent write, and
# reports the absence as zero rows with no error. That is AP76, and it
# cost a milestone. `shellboot/receive_binds_e2e_test.go` asserts that
# `ls` agrees with the location index, which is what makes asking the
# shell here sound.
log "PHASE 5b — the receiver's TREE, not just its disk"
#
# `@peer-b/` and not a bare relative path: at the REPL root the working
# directory is `/`, which is the CONNECTION list and not a peer
# namespace, so `ls local/files/...` resolves to `/local/files/...` and
# fails with `no connection for path`. The alias form is the pinned
# sigil (AGENTS.md); the peer's own alias is what it was started with.
mark=$(log_lines peer-b)
say peer-b "ls @peer-b/local/files/received/"
expect_after peer-b "$mark" "one\.txt" "tree: the receiver BOUND one.txt, not only wrote it"
expect_after peer-b "$mark" "two\.txt"  "tree: a second delivered file is bound"

# --- phase 6: create --------------------------------------------------
log "PHASE 6 — a file is ADDED on peer-a"
echo "added-after-share" > "$RUNDIR/photos/added.txt"
chmod 666 "$RUNDIR/photos/added.txt"
wait_for_file "$RUNDIR/received/added.txt" "added-after-share" "create: added.txt propagated"

# --- phase 7: modify --------------------------------------------------
log "PHASE 7 — a file is MODIFIED on peer-a"
echo "modified-content" > "$RUNDIR/photos/one.txt"
wait_for_file "$RUNDIR/received/one.txt" "modified-content" "modify: one.txt updated"

# --- phase 8: delete --------------------------------------------------
log "PHASE 8 — a file is REMOVED on peer-a"
rm -f "$RUNDIR/photos/two.txt"
wait_for_absence "$RUNDIR/received/two.txt" "delete: two.txt removed downstream"

case "${PHASE:-all}" in
  prerestart) report; exit $? ;;
  restart)    log "PHASE=restart — skipping 8b, straight to the restarts" ;;
esac

if [ "${PHASE:-all}" != "restart" ]; then

# --- phase 8b: RENAME, and a concurrent edit ---------------------------
# Two cases every mature sync product has an explicit answer for and this
# one has never been asked.
#
# RENAME has no event of its own — a filesystem watcher sees unlink+create
# — so the question is whether the new name arrives AND the old one goes.
# CONCURRENT EDIT is the conflict case: both sides change the same file
# while the link is up. Dropbox and Syncthing both keep a conflicted copy;
# what this product does is undefined and undocumented, and "undefined" on
# an operator's files is the worst outcome in the catalogue.
log "PHASE 8b — rename, and a concurrent edit"
mv "$RUNDIR/photos/one.txt" "$RUNDIR/photos/renamed.txt"
wait_for_file "$RUNDIR/received/renamed.txt" "modified-content" "rename: new name arrived"
wait_for_absence "$RUNDIR/received/one.txt" "rename: old name removed"

echo "edited-on-A" > "$RUNDIR/photos/conflict.txt"
chmod 666 "$RUNDIR/photos/conflict.txt"
wait_for_file "$RUNDIR/received/conflict.txt" "edited-on-A" "conflict: seed file replicated"
# Now change it on BOTH sides, receiver last.
echo "edited-on-A-again" > "$RUNDIR/photos/conflict.txt"
echo "edited-on-B" > "$RUNDIR/received/conflict.txt"
sleep 8
CONFLICT_A=$(cat "$RUNDIR/photos/conflict.txt" 2>/dev/null)
CONFLICT_B=$(cat "$RUNDIR/received/conflict.txt" 2>/dev/null)
log "conflict outcome: sender='$CONFLICT_A' receiver='$CONFLICT_B'"
ls "$RUNDIR/received/" | grep -i conflict | sed 's/^/     received: /' >&2
# THE PREVIOUS COMMENT HERE SAID "there is no specified behaviour to
# assert against yet". THAT WAS FALSE, and it parked this question for
# days — a dismissal written into a comment, where review never re-reads
# it (D27).
#
# DOMAIN-LOCAL-FILES §1.1a specifies it exactly, and credits our own
# WB-25 case with validating it: last-arrival wins at the filesystem
# surface, BOTH writes recorded in the tree at distinct chain positions,
# no automatic merge, and EXTENSION-REVISION is where collaborative-edit
# semantics live.
#
# It IS asserted here now, and the reason it was not is worth recording
# because it was wrong twice over. The old comment said this harness only
# reads the disk (fixed — PHASE 5b reads the tree through the shell) and
# that `make conflict-semantics` had found the receiving peer binds no
# file entity at all. THAT FINDING WAS AN ARTIFACT of reading a `podman
# cp` of a live WAL SQLite store without its sidecar (AP76). The receiver
# binds correctly, and the chain below is the proof an operator can see.
ok "conflict: on-disk outcome recorded"

# The tree-side half of §1.1a: BOTH writes at distinct chain positions,
# so the edit that lost on disk is still addressable. The reconciler
# installs the recording config for a folder that receives
# (shellcmd/folder_history.go), so nothing here turns it on — if this
# fails because no transitions were recorded, that is the finding.
#
# `@peer-b/` for PHASE 5b's reason. Two positions minimum: one authored
# by the WATCHER (peer-b's own edit) and one by the delivery.
mark=$(log_lines peer-b)
say peer-b "history query @peer-b/local/files/received/conflict.txt"
if out peer-b | tail -n +"$((mark + 1))" | grep -qE "no transitions recorded"; then
  bad "conflict: nothing was recorded — the overwritten edit is unrecoverable"
else
  n=$(out peer-b | tail -n +"$((mark + 1))" | grep -cE "(created|updated)")
  if [ "$n" -lt 2 ]; then
    bad "conflict: only $n chain position(s); §1.1a requires both writes recorded"
  else
    ok "conflict: both writes are on the chain ($n positions) — the losing edit is addressable"
  fi
  # A count alone is satisfied by four DELIVERIES. The claim is that both
  # SIDES are represented, and the chain says which is which: a local
  # edit is ingested by the watcher, a delivered one is dispatched by
  # blob-resolve. Without this arm the check above passes on a chain in
  # which peer-b's own edit was never recorded at all.
  if out peer-b | tail -n +"$((mark + 1))" | grep -q "local/files:watch"; then
    ok "conflict: peer-b's OWN edit is on the chain (local/files:watch)"
  else
    bad "conflict: no watcher-authored position — peer-b's own edit was not recorded"
  fi
  if out peer-b | tail -n +"$((mark + 1))" | grep -q "local/files:write"; then
    ok "conflict: the DELIVERED edit is on the chain (local/files:write)"
  else
    bad "conflict: no delivery-authored position on the chain"
  fi
fi

fi  # end: PHASE=restart skips phase 8b

# restart_and_check WHO LABEL N — restart one or both peers, re-dial, then
# assert a change made AFTER the restart arrives. Factored because the
# three permutations differ only in who goes down, and the interesting
# answer is whether they differ in OUTCOME.
#
# Each permutation writes TWO files: the documented open defect
# (FIRST-CHANGE-AFTER-RESTART-IS-LOST, 2026-09-03) is that the FIRST
# change after a restart is silently dropped while every one after it
# lands, so a single file cannot tell "lost the first" from "lost
# everything" from "working".
restart_and_check() {
  local who="$1" label="$2" n="$3"
  log "PHASE $label"
  case "$who" in
    a)    podman rm -f peer-a >/dev/null 2>&1; sleep 1; start_peer peer-a "$RUNDIR/a" ;;
    b)    podman rm -f peer-b >/dev/null 2>&1; sleep 1; start_peer peer-b "$RUNDIR/b" ;;
    both) podman rm -f peer-a peer-b >/dev/null 2>&1; sleep 1
          start_peer peer-a "$RUNDIR/a"; start_peer peer-b "$RUNDIR/b" ;;
  esac
  sleep 5
  for c in peer-a peer-b; do
    podman exec "$c" sh -c "grep -q 'Local peer' /data/out.log" \
      && ok "[$label] $c is up" || bad "[$label] $c did not come back"
  done

  # Re-dial from whichever side went down. A connection is process
  # memory; the peer that DISPATCHES is the peer that must reconnect.
  say peer-b "connect a peer-a:$PORT"
  say peer-a "connect b peer-b:$PORT"
  sleep 3

  echo "${label}-first" > "$RUNDIR/photos/${n}-first.txt"
  chmod 666 "$RUNDIR/photos/${n}-first.txt"
  sleep 4
  echo "${label}-second" > "$RUNDIR/photos/${n}-second.txt"
  chmod 666 "$RUNDIR/photos/${n}-second.txt"

  wait_for_file_timed "$RUNDIR/received/${n}-first.txt"  "${label}-first" \
    "[$label] FIRST change after restart arrived"
  wait_for_file_timed "$RUNDIR/received/${n}-second.txt" "${label}-second" \
    "[$label] SECOND change after restart arrived"
}

# --- phase 9a/9b: ONE peer restarts, the other stays up ---------------
# The asymmetric cases, and they are the ones an operator actually hits:
# nobody reboots both laptops at once. They are also where the two roles
# differ — the sender holds the watcher and the receiver holds the
# subscription, and each is derived runtime state over a persistent store
# (D26/AP62) rebuilt by a different code path.
restart_and_check b "9a RECEIVER restarts, sender stays up" r1
restart_and_check a "9b SENDER restarts, receiver stays up" r2

# --- phase 9: restart both --------------------------------------------
# The whole point. Everything above runs in a process that has been alive
# the entire time; a mount, a subscription and a sync binding are all
# derived runtime state over a persistent store (D26/AP62), and each one
# has silently failed to survive a restart at least once in this repo.
log "PHASE 9 — stop BOTH peers, restart both, same stores"
podman rm -f peer-a peer-b >/dev/null 2>&1
sleep 1
start_peer peer-a "$RUNDIR/a"
start_peer peer-b "$RUNDIR/b"
sleep 5
for c in peer-a peer-b; do
  if podman exec "$c" sh -c "grep -q 'Local peer' /data/out.log"; then
    ok "$c restarted"
  else
    bad "$c did not restart"; out "$c" | tail -20 >&2
  fi
done

say peer-a "mounts"
expect peer-a "photos" "the mount survived the restart"
say peer-b "syncs"
expect peer-b "photos" "the sync binding survived the restart"

# Re-dial: a connection is process memory and the reconciler re-establishes
# it, but the addresses are what we typed, so make it explicit here.
say peer-b "connect a peer-a:$PORT"
say peer-a "connect b peer-b:$PORT"
sleep 3

# --- phase 10: the first change after a restart -----------------------
# This is the known-open defect (FIRST-CHANGE-AFTER-RESTART-IS-LOST,
# 2026-09-03): restart a peer and the NEXT file changed never arrives,
# while every one after it does. It is measured here rather than
# described, and BOTH files are asserted so the run distinguishes "the
# first one is lost" from "everything is lost".
log "PHASE 10 — the first change after a restart, and the second"
echo "after-restart-1" > "$RUNDIR/photos/post1.txt"
chmod 666 "$RUNDIR/photos/post1.txt"
sleep 4
echo "after-restart-2" > "$RUNDIR/photos/post2.txt"
chmod 666 "$RUNDIR/photos/post2.txt"

wait_for_file_timed "$RUNDIR/received/post1.txt" "after-restart-1" \
  "FIRST change after restart arrived"
wait_for_file_timed "$RUNDIR/received/post2.txt" "after-restart-2" \
  "SECOND change after restart arrived"

# --- phase 11: resync recovers ----------------------------------------
# resync exists for testability and this is the case it was built for: it
# is the only positive confirmation the flow offers, because "no errors"
# and "nothing happened" render identically.
#
# ⚠ This phase can only ever report on what PHASE 10 left undelivered, and
# PHASE 10 now waits out the catch-up budget. So if PHASE 10 passed, the
# file is already there and this assertion is vacuous — it re-reads a file
# that arrived a minute ago and calls it a recovery. It is kept because the
# case it was built for is real, and it is labelled for what it measures.
log "PHASE 11 — resync recovers whatever the restart lost"
say peer-b "resync a photos"
sleep 3
wait_for_file "$RUNDIR/received/post1.txt" "after-restart-1" \
  "after resync, the change is present (vacuous if PHASE 10 already had it)"

report
exit $?
