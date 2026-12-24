#!/usr/bin/env bash
# folder-sync-ws.sh — the FILES folder road, through the shipped binary,
# over a WebSocket, in two containers.
#
# WHY THIS EXISTS, and it is not a variant of twopeer-sync.
#
# `twopeer-sync.sh` drives the **mount / share** road: `mount`, `share`,
# `accept`, and a file appearing in a host directory. It is green and it is
# a different road. **No harness in this repo has ever driven the `folder`
# verbs** — `folder new / write / share / follow / follows`, the records
# `pull` plus the `app/files` byte leg that `APP-CONVENTION-FILES`
# Amendment 10 specifies. Every gate for that road is an in-process Go test
# in `workbench/`, two peers in one heap on loopback.
#
# That matters because of what in-process gates structurally cannot reach:
# `shellboot.BringUpListener`. The ws `Addr()` defect fixed on 2026-11-27
# lived exactly there — a ws listener advertised and announced nothing,
# while every `workbench` ws test passed, because those tests call
# `ListenWebSocketReady` directly and never go through the binary's own
# bring-up. Same shape as the `-listen` flag that accepted an address and
# bound no socket: *wired everywhere except in the binary an operator runs.*
#
# AND THE TRANSPORT IS THE POINT. FILES increment 1 is one folder held
# between a browser peer and us. **A browser cannot listen; it dials, over
# WebSocket.** Every end-to-end folder run we have ever made used TCP
# (`twopeer-sync.sh` and `threepeer-sync.sh` both pass a bare `host:port`,
# which `parseListenAddr` classifies as `tcp`). So this drives the road the
# joint run must use, on the transport it must use, through the binary it
# must use.
#
# WHAT A GREEN RUN CLAIMS: two `entity-shell` processes in separate network
# namespaces, each with a real `ws://` listener brought up by the product's
# own code path, establishing a folder share and a standing follow; a commit
# on one side reaching the other **with nobody asking**, records AND bytes,
# asserted through `folder follows`' own sentence (*every file is on this
# device*); the declaration surviving a restart of the follower; and
# **phase 8, both peers as MEMBERS of one folder at one id** — each sharing
# to and following the other, edits travelling in both directions at once,
# which is A7-3's shape and the joint run's.
#   IT DOES NOT CLAIM: file sync with another implementation. Both peers
#   here are entity-workbench-go, so this is our own folder road agreeing
#   with itself — exactly what `twopeer-sync.sh`'s header says of itself.
#   It also does not claim NAT traversal, mDNS (container DNS stands in),
#   TLS (`wss` terminates at a proxy in production), or the GUI.
#
#   bash scripts/folder-sync-ws.sh
#   KEEP_UP=1 bash scripts/folder-sync-ws.sh
#
# ⚠ This harness's mounts are `:z` (shared) and cover only its own run
# directory and the binary, so it does not revoke anyone. It used to say
# NOTHING ELSE MAY RUN A PODMAN TARGET WHILE THIS RUNS, because the root
# Makefile mounted the whole shared workspace with `:Z` and took everyone
# else's access — fixed 2026-11-28, see `IN_CONTAINER`'s comment. Running
# it alongside a sweep is still slower, and some failures here are
# load-dependent, so prefer serial.
set -uo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/.." && pwd)"
NET="${SYNC_NET:-entity-folder-ws}"
IMG="${SYNC_IMG:-docker.io/library/alpine:3.20}"
BIN="${SHELL_BIN:-/tmp/entity-shell-folder-ws}"
RUNDIR="${RUNDIR:-/tmp/entity-folder-ws-$$}"
PORT=9000

# Every failure is collected and reported at the end rather than aborting at
# the first one (AP15): a run that stops at the first red tells you one thing
# when the tree may be wrong in four ways.
FAILURES=()
CHECKS=0

log()  { printf '\033[1m::\033[0m %s\n' "$*" >&2; }
ok()   { CHECKS=$((CHECKS+1)); printf '\033[1;32m  ok\033[0m  %s\n' "$*" >&2; }
bad()  { CHECKS=$((CHECKS+1)); FAILURES+=("$*"); printf '\033[1;31m FAIL\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mFATAL:\033[0m %s\n' "$*" >&2; exit 1; }

report() {
  echo >&2
  log "================ RESULT ================"
  log "$CHECKS checks, ${#FAILURES[@]} failed"
  if [ ${#FAILURES[@]} -gt 0 ]; then
    for f in "${FAILURES[@]}"; do printf '\033[1;31m  x\033[0m %s\n' "$f" >&2; done
    echo >&2
    log "peer-a log tail:"; out peer-a 2>/dev/null | tail -30 >&2
    log "peer-b log tail:"; out peer-b 2>/dev/null | tail -30 >&2
    return 1
  fi
  log "FOLDER ROAD GREEN over a WebSocket, through the binary, across a restart."
  return 0
}

command -v podman >/dev/null || die "podman is required"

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

mkdir -p "$RUNDIR/a" "$RUNDIR/b"
chmod -R 777 "$RUNDIR"

# --- network ----------------------------------------------------------
podman network rm "$NET" >/dev/null 2>&1 || true
podman network create "$NET" >/dev/null || die "could not create network $NET"
log "network $NET up"

# start_peer NAME HOSTDIR — a long-lived shell with a live ws listener,
# driven through a FIFO. `sleep infinity > fifo` holds the write end open so
# the REPL does not see EOF between commands and exit.
#
# ⚠ **`-listen ws://…` is the whole point of this harness.** A bare
# `host:port` here would silently be a TCP run and would duplicate
# twopeer-sync's coverage while appearing to add some.
start_peer() {
  local name="$1" dir="$2"
  podman run -d --name "$name" --network "$NET" --hostname "$name" \
    -v "$BIN:/entity-shell:z,ro" \
    -v "$dir:/data:z" \
    -e HOME=/data \
    "$IMG" sh -c "
      mkfifo /tmp/in 2>/dev/null;
      sleep infinity > /tmp/in &
      exec /entity-shell -alias $name -storage sqlite \
        -storage-path /data/store.db -listen ws://0.0.0.0:$PORT/ws < /tmp/in > /data/out.log 2>&1
    " >/dev/null || die "could not start $name"
}

# say CONTAINER CMD... — send one command and wait for the REPL to finish
# it, by counting prompts in the log. Polling rather than sleeping is what
# keeps this from flaking on a loaded machine.
say() {
  local c="$1"; shift
  local before after i
# NOTE: `grep -c` prints `0` AND exits 1 when it matches nothing, so the
# `|| echo 0` this line used to end with produced `"0\n0"` and the integer
# comparison below became a syntax error — `say` then reported a timeout for
# a command that ran fine. `| tail -1` is the fix. Full account, and why the
# restart path was where it bit, in `scripts/twopeer-sync.sh`.
  before=$(podman exec "$c" sh -c "grep -c 'entity:/ >' /data/out.log 2>/dev/null" | tail -1)
  podman exec "$c" sh -c "printf '%s\n' \"$*\" > /tmp/in"
  for i in $(seq 1 100); do
    after=$(podman exec "$c" sh -c "grep -c 'entity:/ >' /data/out.log 2>/dev/null" | tail -1)
    [ "$after" -gt "$before" ] && return 0
    sleep 0.2
  done
  bad "[$c] command timed out: $*"
  return 1
}

out() { podman exec "$1" sh -c "cat /data/out.log 2>/dev/null"; }
log_lines() { podman exec "$1" sh -c "wc -l < /data/out.log 2>/dev/null || echo 0"; }

expect() {
  local c="$1" pat="$2" label="$3"
  if out "$c" | grep -qE "$pat"; then ok "$label"; else
    bad "$label — [$c] log has no /$pat/"
  fi
}

# expect_after CONTAINER MARK PATTERN LABEL — assert PATTERN appears BELOW
# line MARK. `expect` greps the whole log, which is right for "did this peer
# ever report X" and WRONG for "what did that command just print": a string
# from an earlier phase satisfies it and the assertion passes without the
# command under test having produced anything.
expect_after() {
  local c="$1" mark="$2" pat="$3" label="$4"
  if out "$c" | tail -n +"$((mark + 1))" | grep -qE "$pat"; then ok "$label"; else
    bad "$label — [$c] nothing matching /$pat/ in the output of that command"
  fi
}

# wait_for_follow_line CONTAINER FOLDER PATTERN LABEL — re-issue
# `folder follows` until its run line matches, or fail.
#
# ⚠ **It polls the FOLLOWER'S OWN accounting, never a sleep.** The thing
# most likely to break is that the far head never wakes the loop, and a
# sleep turns that into a test that passes under load and fails on a quiet
# machine, or the reverse.
wait_for_follow_line() {
  local c="$1" pat="$2" label="$3" i mark
  for i in $(seq 1 40); do
    mark=$(log_lines "$c")
    say "$c" "folder follows" >/dev/null 2>&1
    if out "$c" | tail -n +"$((mark + 1))" | grep -qE "$pat"; then ok "$label"; return 0; fi
    sleep 1.5
  done
  bad "$label — [$c] 'folder follows' never reported /$pat/ in 60s"
  out "$c" | tail -n +"$((mark + 1))" >&2
  return 1
}

# wait_for_show CONTAINER FOLDER NAME LABEL — poll `folder show` until the
# named file is listed.
#
# ⛔ **This exists because the run line is not evidence and this harness
# proved it.** Its first run asserted on `folder follows`' own sentence and
# was told *every file is on this device* by a run that had fetched nothing
# from a holder it considered empty. **Ask the follower what it HAS, not how
# it describes its last run** — the same argument twopeer-sync makes for
# comparing disks rather than counting tree entries.
wait_for_show() {
  local c="$1" fid="$2" name="$3" label="$4" i mark
  for i in $(seq 1 40); do
    mark=$(log_lines "$c")
    say "$c" "folder show $fid" >/dev/null 2>&1
    if out "$c" | tail -n +"$((mark + 1))" | grep -qF "$name"; then ok "$label"; return 0; fi
    sleep 1.5
  done
  bad "$label — [$c] 'folder show $fid' never listed $name in 60s"
  out "$c" | tail -n +"$((mark + 1))" >&2
  return 1
}

# --- phase 1: two peers, two ws listeners -----------------------------
log "PHASE 1 — two peers, two containers, two ws listeners"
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

# ⭐ The listener's own summary line, which is where the ws defect lived. A
# peer that bound but published nothing dialable reports it here and nowhere
# else, and a joint run would then fail at the far side's dial.
for c in peer-a peer-b; do
  expect "$c" "listening on .*:$PORT" "$c reports a bound listener"
  expect "$c" "dialable at ws://" "$c published a ws dial URL (the profile a peer reconnects by)"
done

A_IP=$(podman inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' peer-a)
B_IP=$(podman inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' peer-b)
log "peer-a=$A_IP peer-b=$B_IP"
if [ "$A_IP" != "$B_IP" ]; then
  ok "the two peers have distinct routable addresses"
else
  bad "both peers report the same address — they are not isolated"
fi

# --- phase 2: a folder with a file in it ------------------------------
# ⚠ A folder here is the FILES plane — no mount, no host directory, and
# meaningful on a peer with no filesystem at all. Pre-existing content on
# purpose: a subscription is a future tense (AP65), so a folder that already
# has a file is the case a catch-up run has to handle.
log "PHASE 2 — peer-a makes a folder and writes a file"
MARK=$(log_lines peer-a)
say peer-a "folder new Trip"
FID=$(out peer-a | tail -n +"$((MARK + 1))" | sed -n 's/^  id:[[:space:]]*\([^[:space:]]*\).*/\1/p' | head -1)
if [ -n "$FID" ]; then
  ok "peer-a minted a folder id ($FID)"
else
  die "could not read the folder id out of 'folder new' — the rest of the run would be meaningless"
fi

# ⛔ **VERSIONS ON, AND IT IS NOT OPTIONAL SETUP.** A folder with versions off
# has nothing for a follower to pull: every run answers `remote_empty`, nothing
# converges, and before 2026-11-27 BOTH SIDES REPORTED SUCCESS. This harness's
# own first run forgot this line, and the product told it the share was fine
# and that every file was on the device while `folder show` on the same peer
# answered *its prefix is empty*. That found two defects
# (`shellcmd/cmd_folder_unversioned_test.go`); the line belongs here because
# the road genuinely requires it, and the holder is the peer that sets it.
MARK=$(log_lines peer-a)
say peer-a "folder versions $FID on"
expect_after peer-a "$MARK" "versions are on" "peer-a turned versions on (the folder is now followable)"

say peer-a "folder write $FID notes/a.md first"
MARK=$(log_lines peer-a)
say peer-a "folder show $FID"
expect_after peer-a "$MARK" "notes/a.md" "peer-a's folder holds notes/a.md"

# --- phase 3: connect, both directions, over ws -----------------------
# BOTH peers dial. A dial-by-address authorizes the DIALER only (AP63/§4.4),
# so a one-way dial leaves the other side unable to dispatch.
log "PHASE 3 — connect, both directions, over WebSocket"
say peer-b "connect a ws://peer-a:$PORT/ws"
say peer-a "connect b ws://peer-b:$PORT/ws"
sleep 1
expect peer-b "peer-a|connected|handshake|a " "peer-b dialled peer-a over ws"

# --- phase 4: share the folder ----------------------------------------
log "PHASE 4 — peer-a shares the folder with b"
MARK=$(log_lines peer-a)
say peer-a "folder share $FID b"
expect_after peer-a "$MARK" "shar|grant|b" "peer-a reports the share"

# RE-DIAL, and it is not belt-and-braces. Grants are assembled at HANDSHAKE
# (AP63), so the policy `folder share` just wrote is inert on the connection
# opened in phase 3. **peer-b is the peer that dispatches** — it pulls — so
# peer-b is the peer that must reconnect.
log "PHASE 4b — re-dial, because grants are assembled at handshake"
say peer-b "disconnect a"
sleep 1
say peer-b "connect a ws://peer-a:$PORT/ws"
sleep 1

# --- phase 5: the standing follow, and the catch-up run ---------------
log "PHASE 5 — peer-b follows the folder"
MARK=$(log_lines peer-b)
say peer-b "folder follow $FID a"
expect_after peer-b "$MARK" "follow|run" "peer-b established the follow"

# ⭐ The catch-up run, which is the one a subscription cannot give you: the
# write above already happened, so a follower that only waited for a change
# would hold nothing.
#
# ⚠ **The fetch count is in the pattern deliberately.** *every file is on this
# device* alone was satisfiable by a run that fetched nothing from a holder it
# found empty — which is exactly how this harness passed phase 5 on its first
# run while peer-b held nothing. A count makes the assertion non-vacuous
# whatever the wording does next.
wait_for_follow_line peer-b "1 file\(s\) fetched, every file is on this device" \
  "peer-b's catch-up run converged AND fetched the bytes"
wait_for_show peer-b "$FID" "notes/a.md" "peer-b actually HOLDS notes/a.md"

# --- phase 6: a commit nobody asked about -----------------------------
log "PHASE 6 — peer-a writes a second file; nobody asks peer-b for anything"
say peer-a "folder write $FID notes/b.md second"
# The file first, because it is the evidence; the run line after, because it is
# the description.
wait_for_show peer-b "$FID" "notes/b.md" \
  "peer-b picked up peer-a's new file with nobody asking"
wait_for_follow_line peer-b "every file is on this device" \
  "and peer-b's own accounting agrees the bytes are here"

# --- phase 7: the follower restarts -----------------------------------
# A follow's loop is a goroutine, so the durable declaration alone restores
# nothing — and the failure is silent in the worst way: `folder follows`
# lists the folder, the person believes it is converging, and it has not
# since the restart.
log "PHASE 7 — restart peer-b on the same store"
podman rm -f peer-b >/dev/null 2>&1 || true
start_peer peer-b "$RUNDIR/b"
sleep 4
expect peer-b "Local peer" "peer-b came back up"
MARK=$(log_lines peer-b)
say peer-b "folder follows"
expect_after peer-b "$MARK" "$FID" "the follow declaration survived the restart"

say peer-b "connect a ws://peer-a:$PORT/ws"
sleep 2
say peer-a "folder write $FID notes/c.md third"
wait_for_show peer-b "$FID" "notes/c.md" \
  "peer-b holds the file written after its restart"
wait_for_follow_line peer-b "every file is on this device" \
  "after a restart peer-b converges again, bytes included"

# --- phase 8: both peers are MEMBERS, not a holder and a follower -----
# ⭐⭐ **The shape `APP-CONVENTION-FILES` A6-1/A7-3 actually specifies, and
# the shape the joint run with `entity-browser-rust` has** — their
# `backend/tests/crossimpl_workbench_folder.rs` has our shell create the
# folder, serve their join, AND follow their copy back, all on one folder at
# one id. Everything above this line runs our binary in ONE role per peer:
# peer-a only ever holds, peer-b only ever follows. **Nothing in this repo
# had ever run one peer as both at once**, which is where a role conflict
# would live — an echo between two loops, an auto-versioner racing the
# merge it just caused, or a follow that pulls back the commit it produced.
#
# A7-3: *every member pulls from every other*. So peer-b shares the same
# folder at the same id back to peer-a, peer-a follows it, and then BOTH
# directions must work at once — the new one, and the one that was already
# green, which is the half a regression would land in.
log "PHASE 8 — the symmetric member arm: both peers hold and follow one folder"

# Versions at peer-b, on peer-b's own prefix. The folder arrived by pull, so
# peer-b has revision state for it; what peer-b does NOT necessarily have is
# the auto-versioner, and without it peer-b's own writes never commit and
# peer-a's follow has nothing to see. A joining member versions its own
# prefix — browser-rust's `-28-a` §1 states it as part of a join.
MARK=$(log_lines peer-b)
say peer-b "folder versions $FID on"
expect_after peer-b "$MARK" "versions are on|already" \
  "peer-b's own prefix is versioned, so its writes can travel"

MARK=$(log_lines peer-b)
say peer-b "folder share $FID a"
expect_after peer-b "$MARK" "shar|grant|a" "peer-b shares the same folder back to peer-a"

# ⚠ peer-a is the peer that must re-dial now, because peer-a is the one that
# will dispatch (it pulls). Same handshake rule as phase 4b, other direction.
say peer-a "disconnect b"
sleep 1
say peer-a "connect b ws://peer-b:$PORT/ws"
sleep 1

MARK=$(log_lines peer-a)
say peer-a "folder follow $FID b"
expect_after peer-a "$MARK" "follow|run" "peer-a established a follow of peer-b's copy"

# ⭐ An edit at the peer that used to be only a follower.
say peer-b "folder write $FID from-b.md written-at-b"
wait_for_show peer-a "$FID" "from-b.md" \
  "peer-b's own edit reached peer-a — the reverse direction works"

# ⭐⭐ And the direction that was already green still is, with both follows
# running. This is the assertion the phase exists for: a peer that is now a
# member in both directions has not broken the leg it already served.
say peer-a "folder write $FID notes/d.md fourth"
wait_for_show peer-b "$FID" "notes/d.md" \
  "and peer-a's edit still reaches peer-b with both follows live"

# Both members hold every file, asked of each peer's own store rather than of
# either one's run line (AP145).
for c in peer-a peer-b; do
  MARK=$(log_lines "$c")
  say "$c" "folder show $FID"
  for f in notes/a.md notes/b.md notes/c.md notes/d.md from-b.md; do
    expect_after "$c" "$MARK" "$f" "$c holds $f"
  done
done

# ⚠ Reported, not asserted. Two members merging each other's commits is
# exactly where `oscillation_detected` or a conflict entity would show up,
# and what the right answer is for a mixed ring is still open at both seats
# (`K-70`). Record it; do not gate on it.
for c in peer-a peer-b; do
  MARK=$(log_lines "$c")
  say "$c" "folder follows" >/dev/null 2>&1
  log "--- $c's follow accounting after the symmetric arm ---"
  out "$c" | tail -n +"$((MARK + 1))" | sed 's/^/    /' >&2
done

report
