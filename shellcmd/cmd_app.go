package shellcmd

// The `app` verb — the exchange plane's first reachable surface.
//
// Until this landed, everything in `entitysdk/application*.go` was unreachable
// by a person: four entity types, a conformant reader and ten tests, with no
// verb and no panel. That is `D23` with the model half-built, and
// `make reachability` cannot see it — the sweep asks whether a model has *a*
// surface, not whether any surface reaches it.
//
// ⚠ **THE VERB SURFACE IS PUBLIC** (`AGENTS.md` Overview: verbs, flags, exit
// codes and `-json` shape are what "breaking" is measured against). So the
// names below stop being free the moment this ships, and they were chosen with
// that in mind:
//
//	app list <publisher>              what this publisher lists
//	app show <publisher> <id>         one app, with its attribution state
//	app payload <publisher> <id>      resolve the payload blob (-out to a file)
//	app audit                         R7: have we become a distributor?
//
// `app` rather than `application` because the convention's own type names use
// `app/application/*` and the operator-facing noun throughout the draft is
// "app". `list`/`show` rather than `ls`/`cat` because those verbs already exist
// at top level and mean tree operations — a sub-op that shadows a top-level
// verb with a different meaning is a trap for exactly the person who has
// learned the shell.
//
// # What the renderer is not allowed to do
//
// ⛔ **Never print a release as attributed without holding the verified
// value.** The three-state enum in `app_op.go` is enforced here by switching
// on it exhaustively and by reading the signature path off
// `outcome.Attributed`, which is nil in both non-attributed arms. A `default:`
// arm that printed something neutral would be the exact collapse the enum
// exists to prevent, so there is no `default:` — a new state added upstream
// becomes a compile-visible gap rather than a silently-neutral row.
//
// ⛔ **Never report "held and not run" as an error.** R4 forbids rejecting a
// release for being unrunnable, and the rendering has to carry that: the run
// refusal prints as a POSTURE line, not as a failure, and the verb exits zero.

import (
	"context"
	"fmt"
	"os"
	"strings"

	"entity-workbench-go/entitysdk"
)

const appUsage = `usage:
  app list <publisher>                  what a publisher lists in its catalog
  app show <publisher> <id>             one app: release, attribution, run posture
  app payload <publisher> <id> [-out F] resolve the payload blob through the
                                        namespace the catalog declares
  app audit                             R7 self-audit: does this peer list
                                        another publisher's app as its own?

<publisher> is a peer-id or a connected alias (@name). This host runs no
payload kinds, so every release is held, shown and served — never executed.`

func cmdApp(sh *Shell, args []string) (Result, error) {
	if len(args) == 0 {
		return MessageResult(appUsage), nil
	}
	switch args[0] {
	case "help", "-h", "--help":
		return MessageResult(appUsage), nil
	case "list":
		return cmdAppList(sh, args[1:])
	case "show":
		return cmdAppShow(sh, args[1:])
	case "payload":
		return cmdAppPayload(sh, args[1:])
	case "audit":
		return cmdAppAudit(sh, args[1:])
	default:
		return Result{}, fmt.Errorf("app: unknown sub-op %q\n%s", args[0], appUsage)
	}
}

// appPeer picks the peer the read is dispatched THROUGH, which is not the
// publisher.
//
// A catalog read is a `tree:get` inside the publisher's namespace, and it works
// against a remote peer we have connected to or against a local hold of that
// namespace — the same property that lets a third party present a publisher's
// catalog at all (APP-17). So the dispatching peer is always the local one;
// the publisher is a namespace, not a connection.
//
// ⚠ This is the distinction that makes the verb work offline against a held
// copy, and it would be easy to get backwards by reaching for
// `sh.Conns[publisher]`. Doing that would make `app list` fail for exactly the
// publishers whose apps we hold but are not talking to.
func appPeer(sh *Shell) (*entitysdk.AppPeer, error) {
	if sh == nil || sh.Local == nil || sh.Local.Peer == nil {
		return nil, fmt.Errorf("app: no local peer")
	}
	return sh.Local.Peer, nil
}

func cmdAppList(sh *Shell, args []string) (Result, error) {
	if len(args) != 1 {
		return Result{}, fmt.Errorf("usage: app list <publisher>")
	}
	ap, err := appPeer(sh)
	if err != nil {
		return Result{}, err
	}
	publisher, via := resolvePeerRef(sh, args[0])

	out, err := AppCatalog(context.Background(), ap, publisher)
	if err != nil {
		return Result{}, err
	}

	lines := []string{fmt.Sprintf("%s%s", out.Publisher, via)}
	if out.PublisherName != "" {
		// R15: the publisher's name is its own claim and a host MUST NOT
		// present it as verified. The word "claims" is doing normative work
		// here — do not tidy it to "name:".
		lines = append(lines, fmt.Sprintf("  claims the name %q (unverified — R15)", out.PublisherName))
	}
	lines = append(lines, fmt.Sprintf("  content namespace: %s", out.ContentNamespace))
	// R16, said where a person might otherwise infer the opposite from the
	// word "namespace".
	lines = append(lines, "  (a declared namespace is not a confidentiality claim — R16)")

	if len(out.Entries) == 0 {
		// The distinction ReadApplicationCatalog's 404 text also makes: a
		// catalog listing nothing is a different fact from no catalog.
		lines = append(lines, "", "  this catalog lists no apps (which is not the same as having no catalog)")
		return LinesResult(lines), nil
	}

	lines = append(lines, "")
	for _, e := range out.Entries {
		name := e.Name
		if name == "" {
			name = "(no name in the catalog row)"
		}
		row := fmt.Sprintf("  %-24s %s", e.ID, name)
		if e.Category != "" {
			row += "  [" + e.Category + "]"
		}
		lines = append(lines, row, fmt.Sprintf("      release %s", shortHash(e.Release)))
	}
	lines = append(lines,
		"",
		fmt.Sprintf("%d app%s. `app show %s <id>` for one of them.",
			len(out.Entries), pluralSuffix(len(out.Entries)), args[0]))
	return LinesResult(lines), nil
}

func cmdAppShow(sh *Shell, args []string) (Result, error) {
	if len(args) != 2 {
		return Result{}, fmt.Errorf("usage: app show <publisher> <id>")
	}
	ap, err := appPeer(sh)
	if err != nil {
		return Result{}, err
	}
	publisher, via := resolvePeerRef(sh, args[0])

	out, err := AppShow(context.Background(), ap, publisher, args[1])
	if err != nil {
		return Result{}, err
	}
	return LinesResult(renderAppShow(out, via)), nil
}

// renderAppShow is the presentation of one app, and the ordering is
// deliberate: what it is, then whether we can trust it, then what we will do
// with it. Attribution before run posture because R13 governs presentation and
// a person deciding whether to adopt asks about the signature first.
func renderAppShow(out AppShowOutcome, via string) []string {
	rel := out.Release.Data
	lines := []string{
		fmt.Sprintf("%s  —  %s%s", out.ID, out.Publisher, via),
	}
	if rel.Name != "" {
		lines = append(lines, fmt.Sprintf("  %s", rel.Name))
	}
	if rel.Description != "" {
		lines = append(lines, fmt.Sprintf("  %s", rel.Description))
	}
	lines = append(lines,
		"",
		fmt.Sprintf("  release   %s", releaseHex(out.Release.Entity.ContentHash)),
		fmt.Sprintf("  version   %s   (a LABEL — nothing orders two releases by it)", rel.Version),
		fmt.Sprintf("  kind      %s", rel.PayloadKind),
		fmt.Sprintf("  payload   %s", rel.Payload),
	)
	if rel.Replaces != nil {
		// R6: the chain is the only evidence of succession. A release that
		// does not descend from the adopted one is DIFFERENT, not newer, and
		// the wording has to stop a person reading "replaces" as "newer".
		lines = append(lines, fmt.Sprintf("  replaces  %s   (succession is the chain, not a date)",
			shortHash(*rel.Replaces)))
	}
	if len(rel.Requires) > 0 {
		lines = append(lines, fmt.Sprintf("  requires  %s", joinNonEmpty(rel.Requires, ", ")))
	}

	// --- attribution: three states, no default arm ----------------------
	lines = append(lines, "")
	switch out.Attribution {
	case AttributionAttributed:
		// The only arm that may use the word, and it reads the path off the
		// verified value rather than recomputing it.
		lines = append(lines,
			"  ATTRIBUTED to the publisher — the detached signature over this release's own",
			"  hash verified against the publisher's key (R13).",
			fmt.Sprintf("    signature at %s", out.Attributed.SignaturePath))
	case AttributionUnattributed:
		lines = append(lines,
			"  UNATTRIBUTED — no signature was reachable at the R13 path.",
			"  ⚠ This is NOT the same claim as unsigned: it says this reader could not reach",
			"    the evidence, not that the publisher wrote none.")
		if out.AttributionDetail != "" {
			lines = append(lines, "    "+out.AttributionDetail)
		}
	case AttributionFailed:
		lines = append(lines,
			"  ⛔ ATTRIBUTION FAILED — a signature IS bound at the R13 path and it did NOT",
			"  verify against the publisher's key. The bytes and the signature disagree;",
			"  do not adopt this release.")
		if out.AttributionDetail != "" {
			lines = append(lines, "    "+out.AttributionDetail)
		}
	}

	// --- run posture: a posture, never an error -------------------------
	lines = append(lines, "")
	if out.RunRefusal == nil {
		lines = append(lines, fmt.Sprintf("  this build WOULD run this release (kind %q)", rel.PayloadKind))
	} else {
		lines = append(lines,
			"  HELD, NOT RUN — and that is a conformant posture, not a rejection (R4):",
			"    "+out.RunRefusal.Error())
	}
	if len(out.UnknownRequirements) > 0 {
		// R4's two reasons, kept apart. A publisher cannot act on a report
		// that conflates "never heard of it" with "won't provide it".
		lines = append(lines, fmt.Sprintf(
			"  of its requirements, these are words this host does not understand at all: %s",
			joinNonEmpty(out.UnknownRequirements, ", ")))
	}

	// --- R3: where the catalog is wrong about its own app ---------------
	if len(out.Disagreements) > 0 {
		lines = append(lines, "",
			"  ⚠ the catalog row and the release DISAGREE. The release is authoritative (R3);",
			"    everything above is the release's own answer:")
		for _, d := range out.Disagreements {
			lines = append(lines, "      "+d)
		}
	}
	return lines
}

func cmdAppPayload(sh *Shell, args []string) (Result, error) {
	rest, flags, err := splitFlags(args, "out")
	if err != nil {
		return Result{}, fmt.Errorf("app payload: %w\n%s", err, appUsage)
	}
	if len(rest) != 2 {
		return Result{}, fmt.Errorf("usage: app payload <publisher> <id> [-out <file>]")
	}
	ap, aerr := appPeer(sh)
	if aerr != nil {
		return Result{}, aerr
	}
	publisher, via := resolvePeerRef(sh, rest[0])

	out, err := AppPayload(context.Background(), ap, publisher, rest[1])
	if err != nil {
		return Result{}, err
	}

	lines := []string{
		fmt.Sprintf("%s  —  %s%s", out.ID, out.Publisher, via),
		fmt.Sprintf("  release  %s", releaseHex(out.Release)),
		fmt.Sprintf("  kind     %s", out.PayloadKind),
		fmt.Sprintf("  payload  %s  (%d bytes)", out.Payload.Hash, len(out.Payload.Bytes)),
		// The namespace binding is the only namespace evidence in the chain
		// and `ResolveApplicationPayload` is explicit that it is evidence
		// about the publisher's BINDINGS, not about what our read was scoped
		// to. Printed as "bound at" rather than "read from" for that reason.
		fmt.Sprintf("  bound at %s", out.Payload.NamespaceKey),
	}

	if path := strings.TrimSpace(flags["out"]); path != "" {
		// 0o600: a payload is someone else's code and this host will not run
		// it. Writing it group-readable by default would be a quiet decision
		// about a file the operator did not choose the mode of.
		if err := os.WriteFile(path, out.Payload.Bytes, 0o600); err != nil {
			return Result{}, fmt.Errorf("app payload: write %s: %w", path, err)
		}
		lines = append(lines, fmt.Sprintf("  wrote    %s", path))
	}

	lines = append(lines, "")
	if out.RunRefusal == nil {
		lines = append(lines, "  resolved. this build would run this kind.")
	} else {
		// Said at the moment the bytes are in hand, because this is where a
		// person is most likely to assume something ran.
		lines = append(lines,
			"  resolved, NOT run. "+HostRunPostureNote+".")
	}
	return LinesResult(lines), nil
}

func cmdAppAudit(sh *Shell, args []string) (Result, error) {
	if len(args) != 0 {
		return Result{}, fmt.Errorf("usage: app audit")
	}
	ap, err := appPeer(sh)
	if err != nil {
		return Result{}, err
	}
	out, err := AppAudit(ap)
	if err != nil {
		return Result{}, err
	}

	lines := []string{fmt.Sprintf("R7 self-audit — %s", out.PeerID), ""}
	if len(out.SelfListed) == 0 {
		lines = append(lines,
			"  CLEAN: this peer lists nothing under its own app/application/ namespace.",
			"  R7 forbids a host listing or binding an app it holds as its own as a side effect",
			"  of fetching, caching, previewing or adopting it — so an empty list here is the",
			"  refusal working rather than a feature missing.")
	} else {
		// Not automatically a violation: this peer may be a publisher. Said
		// that way round rather than crying wolf, because a publisher running
		// its own audit is the expected case and a verb that calls that a
		// violation gets ignored.
		lines = append(lines, fmt.Sprintf(
			"  ⚠ %d binding%s under this peer's OWN app/application/ namespace:",
			len(out.SelfListed), pluralSuffix(len(out.SelfListed))))
		for _, p := range out.SelfListed {
			lines = append(lines, "    "+p)
		}
		lines = append(lines, "",
			"  If this peer PUBLISHES these apps, that is correct and expected.",
			"  ⛔ If any of them arrived here by fetching, caching, previewing or adopting",
			"    another publisher's app, that is an R7 violation: this peer has become a",
			"    silent distributor of someone else's app under its own name.")
	}
	lines = append(lines, "", "  scope: "+out.Note)
	return LinesResult(lines), nil
}

// pluralSuffix is the "s" in "3 apps". Local to this file; `pluralOf` in
// cmd_feed.go takes explicit singular/plural words for irregulars.
func pluralSuffix(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
