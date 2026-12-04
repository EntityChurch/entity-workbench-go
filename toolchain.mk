# ============================================================================
# Go toolchain pin — the SINGLE committed source of the version this repo
# builds with. Included by the root Makefile and by avalonia/Makefile, which
# forwards it into the podman build as a build-arg.
#
# Same shape as caps.mk, and for the same reason: a number that lives in two
# places drifts in one of them.
#
# WHAT FORCES IT: the sibling kernel's ../entity-core-go/ext/go.mod declares
# `go 1.25.0`, so nothing below that resolves the module graph at all.
#
# WHY A PIN RATHER THAN "whatever the builder image ships" — this is the bug
# that earned the file (measured 2026-11-23). The avalonia builder installed
# fedora:43's `golang` package, which is unversioned and had floated
# 1.25.x -> 1.26.11 underneath us. The tree does not build under 1.26: 1.25
# tolerates an untidy `entitysdk/go.mod` and 1.26 refuses it, and in workspace
# mode that refusal arrives as a dozen `no required module provides package`
# lines naming core-go's imports, which reads like a broken module graph rather
# than a toolchain that moved. Every other build path here was pinned
# (`golang:1.25-bookworm` + GOTOOLCHAIN=local). The GUI build was the one path
# with no pin, and it is the one path that broke.
#
# HONORING IT IS ALSO THE SAFER SUPPLY CHAIN, not just the reproducible one.
# GOTOOLCHAIN fetches the toolchain through GOPROXY and verifies it against the
# Go checksum database, so the bytes are authenticated against a transparency
# log. `dnf install golang` gets whatever the mirror is serving today, and the
# only record of which version that was is the build log.
#
# Per AGENTS-STANDARD, never set GOTOOLCHAIN= inline on the command line; it
# prompts on every invocation. Change it HERE.
# ============================================================================

GO_PIN ?= go1.25.1
