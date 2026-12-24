# ============================================================
# entity-workbench-go Makefile
# ============================================================
#
# All go invocations go through this Makefile. Never call `go test`
# or `go build` directly — the Makefile pins the toolchain (see
# GOTOOLCHAIN below) and forwards ARGS so callers don't have to
# remember the toolchain or test flags every time.
#
# ---------- Workflow targets ----------
#
#   make test                                  Full test sweep (race, count=1)
#   make test ARGS="-run TestE2E_Mount -v"     Narrow + verbose
#   make test-sdk / test-shell                 Per-module sweeps
#   make test-shellcmd / test-workbench / test-programs
#   make build                                 Build all shipped binaries
#                                              (entity-shell + entity-console)
#   make shell-build                           Just the entity-shell binary
#   make shell                                 go run the shell (REPL)
#   make shell ARGS="info"                     go run the shell (one-shot)
#
# ---------- Generic go alias (escape hatch) ----------
#
# When the workflow targets aren't enough, `make go` proxies any go
# subcommand. Pass everything via ARGS="...", including the
# subcommand itself:
#
#   make go ARGS="test -race -count=1 ./entitysdk/..."
#   make go ARGS="build -ldflags '-X main.version=test' -o /tmp/eshell ./shell/cmd/entity-shell"
#   make go ARGS="run ./shell/cmd/entity-shell help"
#   make go ARGS="vet ./..."
#   make go ARGS="mod tidy"
#   make go ARGS="env GOTOOLCHAIN"
#
# Why ARGS= and not positional passthrough: make treats anything
# starting with `-` as its own flag, so `make go test -race` doesn't
# work — make never sees `-race` as an argument. ARGS= is the clean
# workaround and keeps everything in this Makefile.
#
# ---------- Toolchain ----------
#
# Core-go's ext/go.mod declares `go 1.25.0`; workbench's modules
# declare `go 1.24`. The newer requirement wins under the sibling-
# replace setup, so we need a 1.25.x toolchain. Pinned here once so
# callers never have to set GOTOOLCHAIN themselves. Setting it inline
# on the command line triggers a permission prompt every invocation —
# do NOT do that.
# ============================================================

PARENT := $(shell dirname $(CURDIR))
GOMOD_CACHE := $(HOME)/.cache/go-mod-entity-workbench
GOBUILD_CACHE := $(HOME)/.cache/go-build-entity-workbench

# BIN_DIR is where `make build` installs runnable binaries.
# Default: ~/bin (assumes user has it on PATH). Override per
# invocation, e.g. `make build BIN_DIR=./bin` for a project-local
# build. Binaries are always rebuilt fresh — no incremental cache
# checks beyond what `go build` does internally.
BIN_DIR ?= $(HOME)/bin

# Absolutize BIN_DIR against the repo root. The per-module build targets
# `cd` into their own module before `go build -o $(BIN_DIR)/...`, so a
# RELATIVE BIN_DIR — the `BIN_DIR=bin` the bare-box targets pass, or a
# documented `make build BIN_DIR=./bin` — would otherwise be re-rooted
# inside each module and scatter binaries into console/bin,
# entity-publish/bin, … `override` so a command-line BIN_DIR is caught too.
override BIN_DIR := $(abspath $(BIN_DIR))

# The pin itself lives in toolchain.mk — one committed source, shared with
# avalonia/Makefile, which forwards it into the podman build. It used to be
# the literal below, and the GUI builder (which had no pin at all) drifted off
# it; toolchain.mk carries that story.
include toolchain.mk
export GOTOOLCHAIN ?= $(GO_PIN)

# Podman resource caps (committed defaults + per-machine override). The root
# targets here are all native `go` and run no containers, but caps.mk is the
# single committed source of the CAP_*/PODMAN_*_CAPS standard; avalonia/Makefile
# includes the same file and uses the caps on every podman build/run.
include caps.mk

.PHONY: loadtest crossimpl-go twopeer-sync folder-sync-ws threepeer-sync conflict-semantics gui-drive twopeer-gui consume-live workbench-test console-build console-run test test-each test-each-native test-native test-sdk test-shell test-shellboot test-shellcmd test-shellpanel test-workbench test-programs test-inspect test-publish test-fetch test-bridge perfreview build build-native shell shell-test shell-help shell-once shell-build publish-build publish-serve vcs-build fetch-build go clean clean-strays ensure-bindir image help outbox-scan lint fmt check lint-native lint-perfreview fmt-native

# ============================================================
# make + podman — bare-box entry points
# ============================================================
#
# `make build` / `make test` run the native targets below INSIDE the
# stock pinned golang image (which ships go + make + git), with the
# meta repo bind-mounted at /src/entity-systems so the required sibling
# `../entity-core-go/` resolves. Host needs only `make` + `podman`.
#
# On a machine that already has the Go toolchain, run the `-native`
# targets directly (`make build-native` / `make test-native`) to skip
# the container. To run a SINGLE granular target bare-box, append
# `-box` (e.g. `make test-sdk-box`) — see the `%-box` rule below.
TOOLCHAIN_IMAGE := golang:1.25-bookworm

# REPO_DIR is this checkout's own directory NAME, not a constant. The
# container's working directory used to be the literal
# `/src/entity-systems/entity-workbench-go`, which silently required the
# checkout to be named exactly that — true for every developer and false
# for a throwaway git worktree, where the release pipeline replays each
# curated unit in a scratch directory of its own choosing. The failure is
# the bad kind: podman reports a missing workdir, every unit goes red at
# once, and it reads as a broken tree rather than a misplaced one.
# (Raised by meta's oracle-2 prep, 2026-08-24; fixed rather than
# documented, because a constraint you have to remember is one you don't.)
REPO_DIR := $(notdir $(CURDIR))

# ⛔ **MOUNT THIS REPO AND THE ONE SIBLING, NEVER THE PARENT — and do not
# relabel.** This recipe used to bind `$(PARENT)` (the whole shared parent:
# every repo in the workspace, 25 of them) with the `:Z` suffix. Both halves
# of that were wrong, and together they made every containerized build here
# an attack on the rest of the machine:
#
#   * `:Z` relabels the host directory PRIVATE TO THIS CONTAINER, which
#     REVOKES access for every other container already using it — including
#     ones that have been running for days. `:z` (lowercase) is the shared
#     label and does not revoke.
#   * Mounting the PARENT meant the directory we claimed was all 25 repos,
#     so one `make test` here took the whole workspace away from whatever
#     else was building. That is what killed a neighbour's Apalache run
#     (2026-11-28, diagnosed by meta-systems).
#
# **The repo's own documented rule — "nothing else may run a podman target
# while a sweep is running" — was a description of this bug from the losing
# end.** We were the aggressor, not the victim, and the rule asked everyone
# else on the machine to work around two characters of ours.
#
# The fix is organizational first: mount only what the build reads. The go
# build needs this checkout plus `../entity-core-go` (every `go.mod` here
# resolves the kernel through a `replace`), and the container layout has to
# keep their relative positions so `../../entity-core-go/core` still
# resolves from a module directory — hence the two explicit mounts under a
# shared `/src/entity-systems/` rather than one mount of its host parent.
#
# `label=disable` then turns labeling off FOR THIS CONTAINER ONLY, so no
# relabeling happens and no collision is possible. It is the narrow cost of
# a build that cannot kill its neighbours; the machine-wide switch
# (`label = false` in containers.conf) is deliberately NOT set, because that
# drops the backstop for every container to fix a problem that was in this
# file. `entity-browser-rust` already does it this way.
#
# ⭐ The sibling is mounted **`ro`**, which makes AGENTS.md's "never edit the
# sibling from here" a property of the environment instead of a rule to
# remember — the same argument REPO_DIR's comment above makes.
define IN_CONTAINER
	mkdir -p $(GOMOD_CACHE) $(GOBUILD_CACHE)
	podman run --rm \
		--security-opt label=disable \
		-e GOTOOLCHAIN=local \
		-v $(CURDIR):/src/entity-systems/$(REPO_DIR) \
		-v $(PARENT)/entity-core-go:/src/entity-systems/entity-core-go:ro \
		-v $(GOMOD_CACHE):/go/pkg/mod \
		-v $(GOBUILD_CACHE):/root/.cache/go-build \
		-w /src/entity-systems/$(REPO_DIR) \
		$(TOOLCHAIN_IMAGE) \
		$(1)
endef

.DEFAULT_GOAL := help

# ADR-0019 Tier-1 verbs: help build test lint fmt check clean. build/test/lint/fmt
# self-containerize (the `-native` workers run inside the pinned golang image via
# IN_CONTAINER); `make <verb>-native` runs the worker directly on a Go host.
help:
	@echo "entity-workbench-go — make + podman (host needs only make + podman)"
	@echo
	@echo "  START HERE"
	@echo "    make doctor      check prerequisites + sibling kernel; prints what is wrong"
	@echo "    make run         build and start entity-shell (the CLI; REPL)"
	@echo "    make gui         build and launch the Avalonia desktop app"
	@echo "    make gui-run     launch the desktop app WITHOUT rebuilding (fast loop)"
	@echo "    make demo        one-command tour: a peer, a name, a tree, in one shell"
	@echo
	@echo "  BUILD"
	@echo "    make build       every shipped Go binary, in-container -> ./bin"
	@echo "    make gui-build   the Avalonia container image (podman)"
	@echo "    make clean       remove build outputs (canonical binaries + strays)"
	@echo
	@echo "  TEST"
	@echo "    make test-each   EVERY Go suite to completion + a summary table  <- use this"
	@echo "    make test        full -race sweep; STOPS at the first failing package"
	@echo "    make gui-test    Avalonia headless UI tests (podman)"
	@echo "    make lint        go vet across all modules (read-only)"
	@echo "    make reachability  D23: every bridge export consumed, every model surfaced"
	@echo "    make outbox-scan   SESSION START: counterpart packets dated on/after our watermark"
	@echo "    make crossimpl-go  LIVE cross-impl: consume entity-core-go's signed root (podman)"
	@echo "    make consume-live  LIVE public federation: walk a registry, resolve, follow (network)"
	@echo "    make twopeer-sync  the SHARE flow, two containers, real TCP + grants (entity-shell)"
	@echo "    make folder-sync-ws  the FILES FOLDER road over a WebSocket, through the binary"
	@echo "    make threepeer-sync  fan-out + chain across THREE peers (the topologies 2 cannot express)"
	@echo "    make gui-drive     press buttons in the REAL Avalonia app and read the window back"
	@echo "    make twopeer-gui   the SHARE flow, two REAL GUI apps, two containers, real grants"
	@echo "    make fmt         gofmt -w over the tree (writes)"
	@echo "    make check       lint + test (the green gate)"
	@echo
	@echo "  Why test-each exists: 'make test' is fail-fast, so a count taken from a red"
	@echo "  run covers ONE package and is a lower bound (AP15). test-each runs every"
	@echo "  suite regardless and leaves per-suite logs in .test-logs/."
	@echo
	@echo "  -native variants run on a host Go toolchain; ARGS=… / *-box per the"
	@echo "  Makefile header. Platform: Linux is the only tested host (see README)."

# Pull the toolchain image (optional; `make build`/`test` auto-pull).
image:
	podman pull $(TOOLCHAIN_IMAGE)

# ============================================================
# doctor / run / gui / demo — the "can I actually use this" surface
# ============================================================
#
# These exist because everything below them assumed you already knew the
# answer. The build interface was complete and the ENTRY was not: there
# was no way to ask "is my machine set up", no single command that ran
# every suite to completion, and the GUI was reachable only as
# `make -C avalonia …` from a README line.

# doctor reports the environment instead of failing at module resolution
# twenty seconds into a build. Every check prints ok/WARN/FAIL and the
# target exits non-zero only on FAIL, so it is usable as a CI gate.
#
# The sibling check is the load-bearing one: every go.mod resolves the
# kernel through `replace ../../entity-core-go/{core,ext}`, so without
# that directory nothing in this repo builds, and the error you get is a
# module-resolution wall that does not mention the sibling.
#
# One condition, one predicate — `doctor` reports it, `preflight` refuses
# on it. Written once so the two can never disagree about what "present"
# means.
SIBLING_PRESENT = [ -d "$(PARENT)/entity-core-go/core" ] && [ -d "$(PARENT)/entity-core-go/ext" ]

# preflight — the sibling check, in front of the targets that cannot work
# without it. `doctor` has had this check since the day it was written and
# NOTHING CALLED IT: arch cloned our published mirror alone and got forty
# lines of module-resolution spew, none of which name the cause
# (ROUTING-2026-08-23-d, arch's B-2). The property being bought is not the
# check — we had the check — it is that *the first failure a user sees names
# the cause and the fix*.
#
# It is cheap (two stat calls) and host-side, so it fires before podman is
# invoked, and it is a no-op inside the container, where PARENT is
# /src/entity-systems and the sibling is bind-mounted by construction.
.PHONY: preflight
preflight:
	@if $(SIBLING_PRESENT); then :; else \
		echo "entity-core-go not found at $(PARENT)/entity-core-go"; \
		echo; \
		echo "    git clone https://github.com/EntityChurch/entity-core-go"; \
		echo "    # ...so that entity-core-go/ and entity-workbench-go/ share a parent"; \
		echo; \
		echo "Every go.mod here resolves the kernel through a local 'replace'; without"; \
		echo "the sibling checkout nothing in this repo builds. See README.md section"; \
		echo "\"Repository layout (sibling dependency)\", or run 'make doctor'."; \
		exit 1; \
	fi

.PHONY: doctor
doctor:
	@echo "entity-workbench-go — environment check"
	@echo
	@fail=0; \
	printf '  %-22s ' "podman"; \
	if command -v podman >/dev/null 2>&1; then echo "ok  $$(podman --version 2>/dev/null)"; \
	else echo "FAIL  not found — required for 'make build/test' and ALL Avalonia work"; fail=1; fi; \
	printf '  %-22s ' "go (host, optional)"; \
	if command -v go >/dev/null 2>&1; then echo "ok  $$(go version 2>/dev/null | cut -d' ' -f3) — '-native' targets available"; \
	else echo "warn  not found — fine; containerized targets supply go $(GOTOOLCHAIN)"; fi; \
	printf '  %-22s ' "sibling kernel"; \
	if $(SIBLING_PRESENT); then \
		rev=$$(git -C "$(PARENT)/entity-core-go" rev-parse --short HEAD 2>/dev/null || echo "no-git"); \
		echo "ok  $(PARENT)/entity-core-go @ $$rev"; \
	else \
		echo "FAIL  $(PARENT)/entity-core-go missing (needs core/ and ext/)"; \
		echo "  $(shell printf '%22s' '')     every go.mod replaces the kernel to ../../entity-core-go;"; \
		echo "  $(shell printf '%22s' '')     without it the build dies at module resolution."; \
		echo "  $(shell printf '%22s' '')     fix:  git clone https://github.com/EntityChurch/entity-core-go \\"; \
		echo "  $(shell printf '%22s' '')                 $(PARENT)/entity-core-go"; \
		fail=1; \
	fi; \
	printf '  %-22s ' "avalonia image"; \
	if podman image exists localhost/entity-avalonia:dev >/dev/null 2>&1; then echo "ok  localhost/entity-avalonia:dev built"; \
	else echo "warn  not built — run 'make gui-build' (first build is slow; pulls the .NET SDK)"; fi; \
	printf '  %-22s ' "binaries"; \
	if [ -x "$(CURDIR)/bin/entity-shell" ]; then echo "ok  ./bin/entity-shell present"; \
	else echo "warn  ./bin not populated — run 'make build'"; fi; \
	printf '  %-22s ' "host platform"; \
	case "$$(uname -s)" in \
		Linux) echo "ok  Linux — the only tested host";; \
		*) echo "warn  $$(uname -s) — untested; Linux is what CI and the GUI are exercised on";; \
	esac; \
	printf '  %-22s ' "our own mounts"; \
	if grep -q 'label=disable' $(CURDIR)/Makefile && ! grep -qE '^[[:space:]]*-v [^ ]*:Z' $(CURDIR)/Makefile; then \
		echo "ok  narrowed to this repo + the sibling, and we do not relabel"; \
	else \
		echo "FAIL  IN_CONTAINER relabels or mounts the parent — see its comment"; fail=1; \
	fi; \
	printf '  %-22s ' "build cache mounts"; \
	cf="$(CURDIR)/avalonia/Containerfile"; \
	if [ ! -r "$$cf" ]; then \
		echo "FAIL  cannot read avalonia/Containerfile — could not look is not clean"; fail=1; \
	else \
		total=$$(grep -c -e '--mount=type=cache' "$$cf"); \
		unnamed=$$(grep -e '--mount=type=cache' "$$cf" | grep -vc -e 'id=entity-workbench-go-'); \
		if [ "$$unnamed" -eq 0 ]; then echo "ok  $$total of $$total named id=entity-workbench-go-*"; \
		else \
			echo "FAIL  $$unnamed of $$total cache mount(s) in avalonia/Containerfile carry no id="; \
			echo "  $(shell printf '%22s' '')     an unnamed cache mount is shared by every image on the"; \
			echo "  $(shell printf '%22s' '')     host, and another project's build can poison ours (or ours"; \
			echo "  $(shell printf '%22s' '')     theirs). fix:  --mount=type=cache,id=entity-workbench-go-<purpose>,..."; \
			fail=1; \
		fi; \
	fi; \
	printf '  %-22s ' "competing mounts"; \
	grabbers=$$(for c in $$(podman ps -q 2>/dev/null); do \
		podman inspect "$$c" --format '{{.Name}}|{{range .Mounts}}{{.Source}},{{end}}' 2>/dev/null; \
	  done | grep -F "$(PARENT)," | cut -d'|' -f1); \
	if [ -z "$$grabbers" ]; then echo "ok  nothing else mounts $(PARENT) wholesale"; \
	else \
		echo "warn  $$(echo "$$grabbers" | wc -l) container(s) mount the SHARED PARENT, not one repo:"; \
		echo "$$grabbers" | sed 's/^/  '"$$(printf '%22s' '')"'     /'; \
		echo "  $(shell printf '%22s' '')     if any of those used :Z it has REVOKED every other"; \
		echo "  $(shell printf '%22s' '')     container's access to all of $(PARENT) — including ours."; \
		echo "  $(shell printf '%22s' '')     the tell: a suite that 'failed' in 0s, or a missing"; \
		echo "  $(shell printf '%22s' '')     .test-logs/<suite>.log. Two WEDGED ones sat here for six"; \
		echo "  $(shell printf '%22s' '')     days (2026-11-27) and no instrument named them."; \
		echo "  $(shell printf '%22s' '')     THIS REPO NO LONGER DOES IT (2026-11-28): the check now"; \
		echo "  $(shell printf '%22s' '')     looks outward, because we were the aggressor. It used to"; \
		echo "  $(shell printf '%22s' '')     filter on our OWN toolchain image, so it reported 'ok'"; \
		echo "  $(shell printf '%22s' '')     while nine foreign containers were up and about to lose"; \
		echo "  $(shell printf '%22s' '')     their mounts to us."; \
		echo "  $(shell printf '%22s' '')     fix:  narrow that container's mount, or label=disable it"; \
	fi; \
	echo; \
	if [ $$fail -ne 0 ]; then echo "  -> blocking problems above. Fix those first."; exit 1; fi; \
	echo "  -> ready. Try 'make run' (CLI), 'make gui' (desktop), or 'make demo'."

# run / gui — the two entry points a person actually wants. `run` builds
# first so it is never a stale binary; ARGS forwards a one-shot command
# (`make run ARGS="name ls"`) instead of entering the REPL.
.PHONY: run gui gui-run gui-build gui-test
run: shell-build
	@$(BIN_DIR)/entity-shell $(ARGS)

# Avalonia lives behind podman and its own Makefile. These are thin
# passthroughs so the GUI is discoverable from `make help` at the root
# rather than from a README line — `up` is build + extract + launch.
#
# gui vs gui-run is the distinction worth knowing. `gui` rebuilds the
# image first — correct, and the only safe choice after a Go or C#
# change. `gui-run` launches the already-extracted binary and rebuilds
# NOTHING (extracting first if dist-native is missing). Before it
# existed, "start the thing I built five minutes ago" had no verb at
# the root and cost a full podman build.
gui: preflight
	$(MAKE) -C avalonia up

gui-run:
	$(MAKE) -C avalonia host-run

gui-build: preflight
	$(MAKE) -C avalonia build

gui-test:
	$(MAKE) -C avalonia test

# demo drives the shipped binary through a scripted tour in a throwaway
# HOME, so it validates the ACTUAL product end to end and leaves nothing
# behind. This is the thing to run when you want to see where we are.
#
# It names an -identity explicitly. That is no longer a workaround —
# sqlite without one now uses the "default" identity and persists
# correctly — but a scripted tour should show the peer it is operating
# as rather than rely on a default, and the demo is also the place a
# reader learns the flag exists.
.PHONY: demo
demo: shell-build
	@bash tools/demo.sh "$(BIN_DIR)/entity-shell"

build: preflight
	$(call IN_CONTAINER,make build-native BIN_DIR=bin)

test: preflight
	$(call IN_CONTAINER,make test-native)

# Tier-1 lint/fmt/check — same container-default / -native-opt-in split as
# build/test. lint is read-only (go vet); fmt writes (gofmt -w).
lint: preflight
	$(call IN_CONTAINER,make lint-native)

fmt:
	$(call IN_CONTAINER,make fmt-native)

check: lint test

# textual — a tracked source may not carry a raw C0 control byte.
#
# Seventeen of them (NUL, SOH, STX) were typed literally into
# BrowserPanel.cs as list-signature separators. The compiler does not
# care; git does — a NUL in the first 8000 bytes makes the file BINARY,
# so a 1513-line file reviewed as `Bin 36537 -> 64640 bytes` and had no
# diff, no blame and no merge resolution.
#
# Not a grep, and that is the whole point: GNU grep cannot match a NUL in
# a pattern at all, so `grep -P '\x00'` reports a file clean that `od -c`
# shows the NUL sitting in. A sweep that is structurally unable to see
# the defect it is named for is worse than no sweep. The script reads
# bytes. Host-side and instant, like `reachability`.
# ⭐ Run this FIRST, every session. A watermark is a DATE and a packet is a
# FILE: *nothing newer than my watermark* and *nothing I have not read* are
# different questions, and a counterpart who sends several packets in one day
# makes the first answer the wrong one. The prose rule (AGENTS-STANDARD) was
# missed three times in two days by sessions that each believed they had
# scanned — once costing us a withdrawn run spec we would have built against.
# Host-side and instant; no podman, no network beyond the sibling checkouts.
.PHONY: outbox-scan
outbox-scan:
	@echo "==> counterpart packets dated ON OR AFTER our watermark"
	@python3 tools/outbox-scan.py

.PHONY: textual
textual:
	@echo "==> textual sweep (no raw control bytes in tracked sources)"
	@# *.c/*.h joined the sweep on 2026-09-06 with altstack-preload.c. They
	@# had been outside it since bridge_smoke.c, and AP51 is not a C#
	@# problem — it is a "git decides a tracked source is binary" problem,
	@# and a C file is exactly as capable of going silently undiffable.
	@git ls-files -z -- '*.go' '*.cs' '*.c' '*.h' '*.md' '*.toml' '*.csproj' '*.sh' '*.py' \
	    'Makefile' '*/Makefile' \
	  | xargs -0 python3 scripts/no-control-bytes.py \
	  || { echo "  -> see scripts/no-control-bytes.py for why escapes are the fix."; exit 1; }
	@echo "  ok  every tracked text source is textual"
	@# `grep -c PATTERN FILE || echo 0` — grep -c PRINTS `0` and ALSO exits 1
	@# when it matches nothing, so the fallback appends a second line and the
	@# value becomes "0\n0". Every arithmetic test on it is then an
	@# `integer expected` syntax error, the `&&` never fires, and the helper
	@# reports a timeout for a command that ran correctly. It was copied into
	@# FIVE harnesses and bit hardest in the restart phases, where
	@# `start_peer` truncates the log so the count is legitimately zero —
	@# i.e. it made the product look broken exactly where we were hunting a
	@# product bug. Prose in a script is not an enforcement point; this is.
	@# Comment lines are excluded, or this gate fires on the four scripts that
	@# now EXPLAIN the bug — a check that forbids documenting itself.
	@hits=$$(git ls-files -z -- '*.sh' \
	  | xargs -0 grep -nE 'grep -c[^|]*\|\| *echo 0' \
	  | grep -vE ':[0-9]+:[[:space:]]*#' || true); \
	 if [ -n "$$hits" ]; then \
	   echo "$$hits"; \
	   echo "  -> grep -c already prints 0; pipe through 'tail -1' instead of '|| echo 0'."; \
	   exit 1; \
	 fi
	@echo "  ok  no 'grep -c … || echo 0' double-zero in any harness"

# reachability — D23's enforcement point. Three times now a
# renderer-neutral model has been complete, tested, and green with NO
# user-reachable path to it (the name arc's unregistered handler, the
# handler browser only tview drove, the PeerLiveness export no C# file
# referenced). Every layer's tests pass in that state, because the
# defect is the ABSENCE of an edge between two correct layers, and no
# test starting inside either one can see it.
#
# Two sweeps, both pure grep, both fast. Underscores are stripped from
# both sides in the second: the model is peer_liveness_model.go and its
# consumer is LivenessRender, so a literal snake_case match reports
# every model as orphaned — and a sweep that cries wolf gets ignored,
# which is this same failure one level up.
# The second arm (added 2026-11-11) asks the NOUN-level question: does any
# door exist into a workbench noun at all? It was added because the first
# arm could not see the case that motivated it — `workbench/files_folder.go`
# implements the whole `files/` plane and matches no `*_model.go` glob, so
# `CreateFilesFolder`, `ListFilesFolders` and `LoadFilesFolder` had no verb
# and no panel while this target printed "every model has a surface".
# **A gate scoped to one corpus reads, to everybody downstream, as a gate on
# the rule** (AP110), and a clean scan of the wrong corpus is byte-identical
# to a clean one.
#
# ⚠ WHAT THIS ARM CANNOT DO, stated because a gate whose limit is unwritten
# gets trusted past it: it follows ONE hop. A noun reached from a surface, or
# from any other non-test file in `workbench/`, passes. A noun reached only
# through two internal hops is invisible to it — which is a false POSITIVE
# risk, not a false negative, so each one is excluded BY NAME with the route
# written down rather than by loosening the predicate:
#
#   Mirror — `publish/content_set.go` → `workbench.ReadFeed` (feed_read.go)
#            → `GatherTimeline`/`WriteMirror`/`LoadMirror` (feed_gather.go).
#            Two hops, both inside workbench. Reachable; unfollowable here.
#
# ⛔ THE FALLBACK COUNTS CODE LINES, NOT PROSE, and it did not at first.
# The one-hop fallback asks "does this noun appear in a SECOND non-test
# workbench file", and the first form of it grepped the whole file — so a
# `[WriteFilesFile]` in another file's DOC COMMENT satisfied it. Measured, not
# theorised: renaming all three `files/`-plane calls out of `shellcmd/` left
# this sweep printing `ok` at the same subject count, because two doc
# references stood in for the surface that had just been removed. A gate whose
# positive can be produced by a sentence is a gate on documentation. Whole-line
# comments are stripped before the match.
#
# The FLOOR exists for the other half of AP110's tooth: a table-driven sweep
# that walks an absent or renamed corpus finds nothing and exits 0. The
# number is a lower bound against measuring nothing, NOT a target — raise it
# only if the real count moves far above it.
.PHONY: reachability
reachability:
	@echo "==> D23 reachability sweep"
	@miss=0; \
	for e in $$(grep -h '^//export ' avalonia/bridge/*.go | awk '{print $$2}' | sort -u); do \
	  grep -rq "\b$$e\b" avalonia/frontend/ avalonia/tests/ || { echo "  bridge export with no C# consumer: $$e"; miss=1; }; \
	done; \
	n=0; \
	for f in workbench/*_model.go; do \
	  case "$$f" in *_test*) continue;; esac; \
	  m=$$(basename "$$f" _model.go); \
	  n=$$((n+1)); \
	  cat avalonia/frontend/Panels/*.cs console/*.go shellcmd/*.go 2>/dev/null \
	    | tr -d '_' | grep -qi "$$(echo $$m | tr -d '_')" \
	    || { echo "  workbench model no renderer or verb drives: $$m"; miss=1; }; \
	done; \
	for noun in $$(grep -hoE '^func (Create|List|Load|Save|Remove|Write|Delete|Enable|Pull)[A-Z][A-Za-z0-9]*' \
	                 workbench/*.go 2>/dev/null | awk '{print $$2}' \
	               | sed -E 's/^(Create|List|Load|Save|Remove|Write|Delete|Enable|Pull)//; s/s$$//' \
	               | sort -u); do \
	  [ -n "$$noun" ] || continue; \
	  case "$$noun" in \
	    Mirror) continue;; \
	  esac; \
	  n=$$((n+1)); \
	  if grep -rqE "\b(Create|List|Load|Save|Remove|Write|Delete|Enable|Pull)$$noun" \
	          shellcmd/ console/ avalonia/bridge/ programs/ shellboot/ 2>/dev/null; then \
	    continue; \
	  fi; \
	  files=0; \
	  for g in $$(ls workbench/*.go | grep -v '_test\.go'); do \
	    sed -E 's,^[[:space:]]*(//|\*).*,,' "$$g" \
	      | grep -qE "\b(Create|List|Load|Save|Remove|Write|Delete|Enable|Pull)$$noun" \
	      && files=$$((files+1)); \
	  done; \
	  [ "$$files" -ge 2 ] \
	    || { echo "  workbench NOUN reached only by its own file and its tests: $$noun"; miss=1; }; \
	done; \
	if [ $$n -lt 25 ]; then \
	  echo "  -> FLOOR: only $$n subjects scanned (expected >= 25); this sweep is reading the"; \
	  echo "     wrong corpus and a clean result from it means nothing (AP110)."; \
	  exit 1; \
	fi; \
	if [ $$miss -ne 0 ]; then \
	  echo "  -> a model or export with no shipped surface is not shipped (D23)."; \
	  exit 1; \
	fi; \
	echo "  ok  every bridge export is consumed; $$n workbench subjects have a surface"

# --- Single granular target, bare-box --------------------------------
#
# `make build` / `make test` self-containerize, but the granular targets
# (test-sdk, test-shell, test-shellcmd, shell-build, publish-build, …)
# call `go` directly: fine on a native-toolchain host, but
# `go: command not found` on a bare box (only make + podman). The `%-box`
# pattern rule runs ANY target inside the toolchain image, so a bare box
# runs the granular targets too:
#
#   make test-sdk-box                      # was: make test-sdk
#   make test-shellcmd-box                 # was: make test-shellcmd
#   make publish-build-box BIN_DIR=bin     # was: make publish-build
#   make test-shell-box ARGS="-run TestFoo"
#
# It mirrors the build/build-native split: the bare `test-sdk` stays the
# native worker (used directly on a Go host AND re-invoked inside the
# container by this rule); `test-sdk-box` is the containerized entry.
# NOT for the interactive/host targets (shell, publish-serve, console-run)
# — those need a tty / display / host LAN and stay host-side by design.
%-box:
	$(call IN_CONTAINER,make $* BIN_DIR=bin ARGS="$(ARGS)")

# --- Entity Shell (REPL + one-shot) ---
#
# `make shell` runs the entity-shell from source via `go run`, so you
# always get the latest code without managing a stale binary. Pass
# extra flags or one-shot args via ARGS, e.g.:
#
#   make shell                          # interactive REPL
#   make shell ARGS="ls"                # one-shot
#   make shell ARGS="--json info"       # JSON output, one-shot
#   make shell ARGS="-version"          # print build-stamped version + exit
#   make shell-build                    # produce a ./entity-shell binary with stamped version
#   make shell-test                     # run shellcmd + entitysdk tests
#
# See docs/architecture/USAGE-SHELL.md for usage examples.
#
# SHELL_VERSION is derived from git for stamp injection at build/run
# time via -ldflags. `--dirty` annotates if the worktree has uncommitted
# changes — useful for distinguishing "this is exactly v1.2.3" from
# "this is v1.2.3 plus local edits."
SHELL_VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "(no-git)")
SHELL_LDFLAGS := -ldflags "-X main.version=$(SHELL_VERSION)"

shell:
	go run $(SHELL_LDFLAGS) ./shell/cmd/entity-shell $(ARGS)

shell-once: shell

shell-help:
	go run $(SHELL_LDFLAGS) ./shell/cmd/entity-shell help

shell-build: preflight ensure-bindir
	go build $(SHELL_LDFLAGS) -o $(BIN_DIR)/entity-shell ./shell/cmd/entity-shell

shell-test:
	cd entitysdk && go test ./...
	cd shellcmd && go test ./...

# --- Workbench (shared library) ---

workbench-test:
	cd workbench && go test -v ./...

# --- Console (TUI, no CGo) ---

console-build: ensure-bindir
	cd console && go build -v -o $(BIN_DIR)/entity-console .

console-run: console-build
	$(BIN_DIR)/entity-console

# --- CDN corridor binaries (publish + vcs + fetch) ---
#
# Same posture as shell-build / console-build: each cd's into its own
# module so the per-module go.mod replace directives win cleanly, then
# emits the binary into BIN_DIR. Run `make build` to rebuild all of
# them; run any single one for a targeted rebuild.

publish-build: ensure-bindir
	cd entity-publish && go build -o $(BIN_DIR)/entity-publish .

# publish-serve — publish a peer's tree + serve the output dir over
# HTTP via python3 -m http.server so cohort validators on this LAN
# can fetch the http-poll origin and verify hash/manifest behaviour.
# Sits in the foreground until Ctrl-C.
#
# entity-publish prints the full §6.5.3 manifest, peer-id, and URL
# patterns on every run — share that block with the cohort so their
# validate-peer harnesses know what to target.
#
# Usage:
#   make publish-serve IDENTITY=alice
#   make publish-serve IDENTITY=alice PREFIX=docs/ PORT=8080
#   make publish-serve IDENTITY=alice IP=10.0.0.5
#
# Variables:
#   IDENTITY (required)  Named identity under ~/.entity/identities/.
#   PREFIX               Tree prefix to publish; default "" = whole tree.
#   PORT                 HTTP listen port. Default 8080.
#   IP                   Advertised LAN IP. Auto-detected from
#                        `hostname -I`; pass explicitly to override.
#   PUBLISH_OUT          Output directory. Default ./publish-out.
PORT ?= 8080
PUBLISH_OUT ?= ./publish-out
PREFIX ?=
IP ?= $(shell hostname -I 2>/dev/null | awk '{print $$1}')

publish-serve: publish-build
ifndef IDENTITY
	$(error IDENTITY is required, e.g. `make publish-serve IDENTITY=alice`)
endif
	@if [ -z "$(IP)" ]; then \
		echo "publish-serve: could not auto-detect LAN IP; pass IP=... explicitly"; \
		exit 1; \
	fi
	@rm -rf $(PUBLISH_OUT)
	$(BIN_DIR)/entity-publish \
		-identity $(IDENTITY) \
		-prefix '$(PREFIX)' \
		-out $(PUBLISH_OUT) \
		-origin http://$(IP):$(PORT)
	@echo ""
	@echo " serving $(PUBLISH_OUT) at http://$(IP):$(PORT) — Ctrl-C to stop"
	@echo ""
	@if ss -lnt 2>/dev/null | awk '{print $$4}' | grep -qE ':$(PORT)$$'; then \
		echo "publish-serve: port $(PORT) is already in use — clear it with:"; \
		echo "    pkill -f 'http.server $(PORT)'   # or"; \
		echo "    fuser -k $(PORT)/tcp"; \
		exit 1; \
	fi
	cd $(PUBLISH_OUT) && exec python3 -m http.server $(PORT)

vcs-build: ensure-bindir
	cd entity-vcs && go build -o $(BIN_DIR)/entity-vcs .

fetch-build: ensure-bindir
	cd entity-fetch && go build -o $(BIN_DIR)/entity-fetch .

ensure-bindir:
	@mkdir -p $(BIN_DIR)

# --- Canvas removed (Phase I Session 1) ---
# Raylib-based canvas renderer deleted; the workbench-go family is now
# console (TUI, frozen as discipline enforcer) + avalonia (primary GUI).
# See PHASE-I-MULTI-PEER-PLAN.md §3 and feedback-no-forced-renderer-parity.

# --- Top-level test + build (race-enabled, count=1 by default) ---
#
# See the docs at the top of this Makefile for usage examples.

# -timeout=30m: the default `go test` per-package timeout is 10m. The heavy
# multi-peer E2E convergence suite in shellcmd (TestE2E_Bidirectional_*,
# TestE2E_Burst*, …) is collectively slow under `-race` — individual cases run
# many seconds (e.g. TestE2E_Bidirectional_BurstThenTrigger ≈ 22.7s), and the
# documented ~17× modernc.org/sqlite-under-race penalty (see AGENTS.md "Perf
# measurement") compounds it, pushing the cumulative package runtime past the
# 10m default and panicking the suite (exit 2). Give generous headroom; this
# matches the perfreview target's -timeout=20m precedent.
GOTEST_FLAGS := -race -count=1 -timeout=30m

# `test-bridge` is in this list as well as in TEST_SUITES below, and it was
# missing here for a day. A suite in `test-each` but not in `test-native` runs
# only for someone who asks for the state of the whole tree and never for
# `make test` — which is the fail-fast sweep people actually type — so the gate
# it carries is absent from the check that gates a change. That is AP21/D22
# exactly, which is the shape `test-bridge`'s own header cites as its reason
# for existing. **Both lists, or neither.**
test-native: test-sdk test-shell test-shellboot test-shellcmd test-shellpanel test-workbench test-programs test-inspect test-publish test-fetch test-bridge
	@echo "--- full sweep passed ---"

# ============================================================
# test-each — every suite to completion, then a summary
# ============================================================
#
# `test-native` is a prerequisite list, so make stops at the first suite
# that fails and every later suite is simply never run. That is correct
# fail-fast behavior and it is the wrong tool for "what is the state of
# the tree" — a failure count read through it covers ONE package and is
# a lower bound, which is AP15 in the discipline charter: we once
# reported two suites green that had 26 failures between them, and
# routed the numbers to another repo.
#
# The workaround has been a for-loop in AGENTS.md that every contributor
# had to know. This is that loop, as a target: it runs every suite
# regardless of failures, keeps per-suite logs, prints a table, and
# exits non-zero if any suite failed.
TEST_SUITES := sdk inspect shell shellboot shellcmd shellpanel workbench programs publish fetch bridge
TEST_LOG_DIR := .test-logs

test-each: preflight
	$(call IN_CONTAINER,make test-each-native)

test-each-native:
	@mkdir -p $(TEST_LOG_DIR)
	@# Clear the logs FIRST. Each suite's log is written when that suite
	@# finishes, so without this a run in progress — or one that was
	@# interrupted — leaves $(TEST_LOG_DIR) holding a mixture of this run
	@# and the last one, with nothing to tell them apart. Read mid-sweep,
	@# a stale FAIL from a defect that was fixed hours ago is
	@# indistinguishable from a live one, and it is the more alarming
	@# reading, so it wins. Same rule as `bin/` — build output is not the
	@# tree. (Cost paid 2026-09-03, reviewing a sweep against stale logs.)
	@rm -f $(TEST_LOG_DIR)/*.log
	@echo "running $(words $(TEST_SUITES)) suites to completion (logs: $(TEST_LOG_DIR)/)"
	@echo
	@failed=""; \
	for t in $(TEST_SUITES); do \
		printf '  %-11s ' "$$t"; \
		start=$$(date +%s); \
		if $(MAKE) --no-print-directory test-$$t > $(TEST_LOG_DIR)/$$t.log 2>&1; then \
			printf 'PASS  %ss\n' "$$(( $$(date +%s) - start ))"; \
		else \
			printf 'FAIL  %ss\n' "$$(( $$(date +%s) - start ))"; \
			failed="$$failed $$t"; \
		fi; \
	done; \
	echo; \
	if [ -n "$$failed" ]; then \
		echo "FAILED:$$failed"; \
		for t in $$failed; do \
			echo; echo "  --- $$t: failing tests ---"; \
			grep -E '^\s*--- FAIL' $(TEST_LOG_DIR)/$$t.log | head -20 || true; \
			echo "  (full log: $(TEST_LOG_DIR)/$$t.log)"; \
		done; \
		exit 1; \
	fi; \
	echo "all $(words $(TEST_SUITES)) suites green"

# Native lint/fmt workers (used directly on a Go host AND re-invoked inside the
# toolchain image by the containerized lint/fmt targets above). lint = go vet
# across test-native's module set plus `publish`; fmt = gofmt -w over the whole
# tree (gofmt operates on files, so one pass covers every module). Note: the
# shipped-binary modules console/entity-{publish,vcs,fetch} are not vetted here
# — widen LINT_MODULES if lint should track the full `make build` ship set.
LINT_MODULES := entitysdk inspect shell shellboot shellcmd shellpanel workbench programs publish fetch

lint-native: lint-perfreview
	@for m in $(LINT_MODULES); do \
		echo "== vet $$m =="; (cd $$m && go vet $(ARGS) ./...) || exit 1; \
	done
	@echo "--- vet clean ---"

# perfreview rot guard. Every file in perfreview/ is `//go:build perfreview`, so
# it is invisible to `make test` and to the plain `go vet ./...` above — it once
# rotted silently against a kernel surface change and nothing caught it. This is
# compile-only ON PURPOSE: the benches take ~20m and must not run under -race
# (modernc.org/sqlite is ~17x slower there, so the numbers would be garbage —
# AGENTS.md). Vetting with the tag proves the module still compiles against the
# current kernel without paying for a run.
lint-perfreview:
	@echo "== vet perfreview (tagged) =="
	@cd perfreview && go vet -tags=perfreview ./... || exit 1

fmt-native:
	gofmt -w .
	@echo "--- gofmt -w done ---"

test-sdk:
	cd entitysdk && go test $(GOTEST_FLAGS) $(ARGS) ./...

test-inspect:
	cd inspect && go test $(GOTEST_FLAGS) $(ARGS) ./...

test-shell:
	cd shell && go test $(GOTEST_FLAGS) $(ARGS) ./...

test-shellboot:
	cd shellboot && go test $(GOTEST_FLAGS) $(ARGS) ./...

test-shellcmd:
	cd shellcmd && go test $(GOTEST_FLAGS) $(ARGS) ./...

test-shellpanel:
	cd shellpanel && go test $(GOTEST_FLAGS) $(ARGS) ./...

test-workbench:
	cd workbench && go test $(GOTEST_FLAGS) $(ARGS) ./...

# The entity-native programs track (generic host + descriptors + the
# Life/Snake/Asteroids/heavyfield programs). Extracted out of `workbench`
# so the app's renderer-neutral model layer stays the model layer.
test-programs:
	cd programs && go test $(GOTEST_FLAGS) $(ARGS) ./...

# The CDN corridor, both halves. `publish` was outside the sweep and
# `fetch` had no target at all until 2026-08-19 — which is how the two
# halves of one corridor drifted four ways apart while every suite in the
# sweep stayed green. A corridor with an untested end is an untested
# corridor.
test-publish:
	cd publish && go test $(GOTEST_FLAGS) $(ARGS) ./...

test-fetch:
	cd fetch && go test $(GOTEST_FLAGS) $(ARGS) ./...

# test-bridge — the cgo bridge's OWN Go tests.
#
# It joined the sweep on 2026-09-17. Before that `avalonia/bridge` was a
# go.work module with no suite target, so a gate written there would have
# run for whoever typed `go test` in that directory and for nobody else —
# the same shape as `publish`/`fetch` before 2026-08-19 (AP21/D22), where
# two halves of one corridor drifted four ways apart with every suite green.
#
# What lives here is the field-NAME boundary: the panel reads JSON keys the
# Go side emits, System.Text.Json drops an undeclared one in silence (AP49),
# and the C# suite cannot reach a per-entry field without a populated
# timeline it is not allowed to build (AP70, no network). Requires cgo — the
# package is built `-buildmode=c-shared` — so it is not in LINT_MODULES'
# plain-vet set.
test-bridge:
	cd avalonia/bridge && CGO_ENABLED=1 go test $(GOTEST_FLAGS) $(ARGS) ./...

# crossimpl-go — the LIVE cross-impl federation consume leg (C-7 / §1b).
#
# Deliberately NOT in `test-native`: it stands containers up on a podman
# bridge and needs the `entity-core-go` sibling checked out and buildable.
# A sweep target that needs a network and a neighbour's tree is a sweep
# target that goes red for reasons that are nobody's defect.
#
# What it does: their publisher (their script, unmodified) in its own
# container; OUR verifying consumer in a second container on the same
# bridge; manifest -> signature -> CHAMP walk -> leaves. See the script
# header for what a green run claims and — more importantly — what it
# does not.
crossimpl-go:
	bash scripts/crossimpl-go.sh

# twopeer-sync — the sharing flow end to end, two peers, two containers,
# one real TCP network. THE INTEGRATION GATE FOR THE SHARE FEATURE.
#
# Every other gate for this flow runs two peers in ONE PROCESS on
# loopback. That is enough for the protocol and it cannot see a restart,
# a real listener bind, host-to-host DNS, or a file on a disk one peer
# owns and the other does not — so the product's own operator was the
# integration test, by hand, on two machines. It found things the suite
# could not, which is exactly the problem: a test that only a person can
# run is not re-runnable and leaves no artifact.
#
# It exercises: mount with content already present, share, accept,
# backfill, CREATE, MODIFY, DELETE, then stops BOTH peers, restarts them
# against the same sqlite stores, and asserts a change made after the
# restart still arrives. Assertions are on BYTES ON DISK on the receiving
# side, never on a tree count — a count passes while the operator's
# folder is empty.
#
# Deliberately OUTSIDE `test-native`: it needs podman and ~2 minutes, and
# a sweep target that can go red for the container runtime's reasons
# teaches people to ignore the sweep. Same argument as crossimpl-go.
# It found two shipped defects on its first run.
twopeer-sync:
	bash scripts/twopeer-sync.sh

# soak — the ACCUMULATION smoke test. Two peers, one folder held as mutual
# members, sustained editing on both sides, five numbers sampled every block
# of rounds and reported as a SHAPE OVER TIME with per-block deltas.
#
# NOT a benchmark and not a throughput number: §2.12's perfreview/SQLite
# figures are what you quote for a deployment, and §2.13's probe answers
# whether a rate decays inside one burst. This answers the different question
# of whether anything ACCUMULATES across a long run — a version nothing
# retires, a watch re-established per tick, a per-tick task that outlives its
# tick. Those are invisible in a burst and in any single sample.
#
# Deliberately OUTSIDE test-native: two processes, a network, minutes to
# hours. Local processes rather than containers, on purpose — RSS needs
# /proc, and an unattended overnight run should not hold podman.
#
#   make soak                               # 20 rounds, sample every 5
#   make soak ROUNDS=200 BLOCK=20           # the long one
#   make soak ROUNDS=4 BLOCK=2              # smoke the harness itself
#
# ⛔ Two of its five numbers have no product surface and the report says so
# on every row: the version chain is read out of the sqlite store file
# (`system/revision/entry` is content-addressed, so `count` cannot see it),
# and goroutines are readable from NOTHING — that is the open ask W-28g-1 to
# arch, and the column prints `n/a` rather than being quietly dropped.
ROUNDS        ?= 20
BLOCK         ?= 5
NEW_PER_ROUND ?= 5

.PHONY: soak
soak:
	ROUNDS=$(ROUNDS) BLOCK=$(BLOCK) NEW_PER_ROUND=$(NEW_PER_ROUND) \
	  bash scripts/soak.sh

# folder-sync-ws — the FILES FOLDER road, over a WebSocket, through the
# shipped binary. THE INTEGRATION GATE FOR FILE SYNC, and it is NOT a
# variant of twopeer-sync.
#
# twopeer-sync above drives the MOUNT / SHARE road. This drives the
# `folder` verbs — `folder new / versions / write / share / follow /
# follows` — which is the records `pull` plus the `app/files` byte leg
# that APP-CONVENTION-FILES Amendment 10 specifies. Before this existed,
# NO harness in this repo had ever driven those verbs: every gate for the
# road FILES increment 1 turns on was an in-process Go test in
# `workbench/`, two peers in one heap on loopback.
#
# Two reasons that mattered, both measured rather than argued:
#
#   1. In-process gates cannot reach `shellboot.BringUpListener`. The ws
#      `Addr()` defect fixed 2026-11-27 lived exactly there — a ws peer
#      advertised and announced nothing — while every `workbench` ws test
#      passed, because those call `ListenWebSocketReady` directly. Same
#      shape as the `-listen` flag that accepted an address and bound no
#      socket: wired everywhere except in the binary an operator runs.
#   2. The transport. FILES increment 1 is one folder held between a
#      browser peer and us; a browser cannot listen, it dials, over ws.
#      Every end-to-end folder run we had ever made used TCP.
#
# It found two defects on its FIRST run, both in how the product reports
# a folder with versions off: `folder follows` rendered `remote_empty, 0
# file(s) fetched` as "every file is on this device", and `folder share`
# promised the counterpart could "keep it current by watching its head"
# for a folder that has no head. Both ends green, nothing transferred —
# the worst failure available in a cross-implementation run.
#
# Outside `test-native` for twopeer-sync's reason: podman, minutes, and a
# sweep that can go red for the container runtime teaches people to
# ignore the sweep.
#
#   KEEP_UP=1 bash scripts/folder-sync-ws.sh   # leave both peers up
folder-sync-ws:
	bash scripts/folder-sync-ws.sh

# threepeer-sync — the topologies two peers cannot express.
#
# Two peers are one edge, so every sharing gate in this repo has been
# blind to the question that begins "and then the third machine…".
# This runs three peers in three containers on one real TCP network and
# asks three of them:
#
#   FAN-OUT  one folder, two receivers — does `share ... with c` leave
#            the row `share ... with b` wrote intact? The per-peer
#            policy row is a union with exactly one writer (AP68), and
#            this is the first time two declarations touch two rows in
#            one reconcile pass. The assertion that catches a clobber is
#            a change reaching B *after* C was added.
#   CHAIN    A -> B -> C — does a file that ARRIVED at B propagate
#            onward from it? B forwards by publishing its own mount, not
#            by republishing A's folder (which is mode=receive), so the
#            forward is an operator act rather than an emergent one.
#            PHASE 4 asserts the safety half: a write at B must not
#            travel back to A.
#   LOOP     Mode: both across a network — MEASURED, NOT ASSERTED.
#            It is shipped and has never been exercised two-way, so this
#            records what happens rather than encoding today's behaviour
#            as the requirement. The one assertion is CONVERGENCE.
#
# Every file assertion is on BYTES ON DISK at the far end. Outside
# `test-native` for twopeer-sync's reason: podman, minutes, and a sweep
# that can go red for the container runtime teaches people to ignore it.
#
#   PHASE=fanout|chain bash scripts/threepeer-sync.sh   # stop early
#   KEEP_UP=1 ...                                       # leave them up
threepeer-sync:
	bash scripts/threepeer-sync.sh

# conflict-semantics — what happens when two peers change the same file,
# measured against DOMAIN-LOCAL-FILES §1.1a rather than against a guess.
#
# The spec SPECIFIES this and we drove the ruling (WB-25): last-arrival
# wins at the FS surface, both writes recorded in the tree at distinct
# chain positions, no automatic merge, and EXTENSION-REVISION is where
# collaborative-edit semantics live. twopeer-sync's PHASE 8b said "there
# is no specified behaviour to assert against yet" — that sentence was
# false and is why this sat parked.
#
# The harness answers the guarantee that decides what we are looking at:
# are the superseded bytes still in the loser's tree (divergence
# recorded, conflict tracking buildable) or gone (data destroyed)?
#
# It found something larger: the receiving peer binds NO file entity for
# a delivered file, by either the backfill or the live path. See
# reviews/CONFLICT-SEMANTICS-LANDSCAPE-2026-09-06.md.
conflict-semantics:
	bash scripts/conflict-semantics.sh

# gui-drive — press buttons in the REAL Avalonia app from outside the
# process, and read back what the window says.
#
# THE GAP THIS CLOSES. `twopeer-sync` above drives **entity-shell**. The
# operator opens the **GUI**. Everything above the bridge call — the
# cgo/JSON boundary (AP49's home, shipped twice), the panel layer, the
# app's process lifecycle, its default peer configuration — had no gate
# of any kind, because nothing could command the running app and observe
# it. `SmokeDriver` is compiled in, fires once, reports an exit code and
# calls the model methods UNDER the controls; the headless xunit suite
# presses real buttons but has no X11, no render thread and wildcard
# grants.
#
# There is no Selenium for this stack and it is measured, not assumed:
# Avalonia 11.2.3's X11 backend ships no AT-SPI bridge, so the
# accessibility tree dogtail/pyatspi would drive does not exist.
# `avalonia/frontend/UiDriver.cs` is the answer — the app resolves a
# NAMED control to a screen rectangle and xdotool does the pressing, so
# the input is the real X server's and never a fabricated event.
#
# This target is the DRIVER's proof, not the flow's: one peer, one
# container, no network, no grants, no restart. `scripts/twopeer-gui.sh`
# is what owes those and does not exist yet.
#
# Outside `test-native` for twopeer-sync's reason: podman, ~1 minute.
#   SKIP_BUILD=1 reuses avalonia/dist-native · KEEP_UP=1 leaves it running
gui-drive:
	bash scripts/gui-drive.sh

# twopeer-gui — the sharing flow performed by PRESSING BUTTONS in two real
# Avalonia apps, on two containers, over one real TCP network.
#
# This is `twopeer-sync` aimed at the binary the operator actually opens.
# The business logic underneath is shared (avalonia/bridge/share.go is a
# thin envelope), so what this adds over the shell harness is everything
# ABOVE the bridge call: the cgo/JSON boundary where an undeclared field
# is dropped in silence (AP49, shipped twice), the panel layer and the
# prose on it, the app's process lifecycle, and its default peer config.
#
# The address is TYPED into the Connections panel with real keystrokes;
# the share and the accept are real clicks on the buttons an operator
# clicks. No `--open-access`: a wildcard grant deletes the permission
# stage from the run entirely (AP63) while everything downstream stays
# green, which is why the in-process panel test says nothing about
# authorization. Assertions are on BYTES ON DISK on the receiving side.
#
# The known-open restart defect (FIRST-CHANGE-AFTER-RESTART-IS-LOST) is
# waived by NAME and reported separately, and the waiver announces itself
# loudly if the check ever starts passing.
#
# Outside `test-native`: podman, two GUI containers, several minutes.
#   PHASE=connect|share|accept|backfill|live stops early
#   SKIP_BUILD=1 reuses dist-native · KEEP_UP=1 leaves both apps running
twopeer-gui:
	bash scripts/twopeer-gui.sh

# consume-live — drive our consumer at the LIVE public federation:
# enumerate a registry by walking its signed root, resolve every name
# per §6a.4, and follow one through to verified page bytes on a second
# domain under a different key.
#
# Outside `test-native` for the same reason as crossimpl-go, one step
# stronger: it reaches the public internet, so it can go red for a
# domain's reasons. What a green run claims — and what it does not —
# is in the script header; do not restate it looser anywhere else.
consume-live: fetch-build
	bash scripts/consume-live.sh

# perfreview — production-readiness measurement harness. Gated by the
# `perfreview` build tag (files use `//go:build perfreview`) so default
# `make test` skips them. No -race here: modernc.org/sqlite slows ~17×
# under the race detector per feedback_race_detector_vs_sqlite memo,
# which would distort every measurement.
# `make loadtest` — the burst/backlog characterisation. Outside the sweep
# because it is minutes and because it MEASURES rather than asserts: it
# drops a directory into a share and reports what arrived, how fast, what
# it cost in the store, and whether the documented remedy recovers it.
#
# LOAD_FILES / LOAD_BYTES tune the burst. Native (no podman), so it does
# not collide with a running sweep.
loadtest:
	cd shellboot && go test -tags=loadtest -count=1 -v -timeout=40m \
	  -run 'TestLoad_' $(ARGS) .

perfreview:
	cd perfreview && go test -v -count=1 -tags=perfreview -timeout=20m $(ARGS) ./...

# `make build` builds every shipped binary (entity-shell, entity-console,
# CDN corridor tools). The Avalonia bridge .so is built separately by
# avalonia/bridge/build.sh; see avalonia/README.md.
#
# clean-strays runs first to nuke any dir-named binaries that `go
# build` drops when invoked directly inside a module dir without
# `-o`. The Makefile always uses `-o`, but past invocations + habit
# leave artifacts that get mistaken for current builds (cf. the
# `./console/console` incident where a May-9 binary was
# silently launched instead of today's `entity-console`).
build-native: clean-strays shell-build console-build publish-build vcs-build fetch-build
	@echo "--- built into $(BIN_DIR): entity-shell entity-console entity-publish entity-vcs entity-fetch ---"

# Nuke any binary named after its directory in a module dir. These
# are never produced by the Makefile — they only appear when someone
# (or a past version of this Makefile) ran `go build` without `-o`.
# Listing them out explicitly so it's obvious what's being removed.
clean-strays:
	@for p in console/console shell/shell workbench/workbench workbench/entity-console \
	         entity-publish/entity-publish entity-vcs/entity-vcs entity-fetch/entity-fetch \
	         entity-seed-site/entity-seed-site entity-serve-cors/entity-serve-cors \
	         canvas/canvas canvas/entity-canvas \
	         avalonia/bridge/bridge \
	         entity-shell; do \
		if [ -f "$$p" ]; then \
			echo "removing stray binary: $$p"; \
			rm -f "$$p"; \
		fi; \
	done

# Wipe all build outputs — canonical binaries + strays. Use after a
# rename or when you're unsure what's stale.
clean: clean-strays
	@rm -f entity-shell console/entity-console
	@rm -f $(BIN_DIR)/entity-shell $(BIN_DIR)/entity-console \
	       $(BIN_DIR)/entity-publish $(BIN_DIR)/entity-vcs $(BIN_DIR)/entity-fetch
	@echo "--- cleaned ($(BIN_DIR) + strays) ---"

# --- Generic go alias (escape hatch for any go subcommand) ---
#
# `make go ARGS="subcommand <flags> <pkgs>"` — see docs at the top of
# the Makefile for examples. Covers test/build/run/vet/mod/fmt/env/...
# without needing a separate target per subcommand.

go:
	go $(ARGS)
