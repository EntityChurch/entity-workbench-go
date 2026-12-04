package entitysdk_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The D28 enforcement point: **a spec we have re-derived against pins the
// version we re-derived at, and this test fails when that version moves.**
//
// # Why this exists
//
// `entitysdk/rendezvous.go` was built against a RULED proposal and its header
// said so, correctly, including the trigger: *"grep it when the fold lands and
// re-derive against the spec text."* The fold landed 2026-08-20
// (`EXTENSION-DISCOVERY` 1.0 → 1.1, arch `1302003`). **Nothing fired.** The
// file went on asserting *"the §6 fold has not landed … no §5.5"* for twelve
// weeks, while `docs/status/TRACKER-entity-system-architecture.md` said in the
// same tree that it had — and the fold had added a reap rule (§3.0.1 rule 5)
// that names `rendezvous` as its first instance and that we did not satisfy.
//
// **A landed fold is invisible to a compiler.** Our own findings appearing in
// normative text is the half a session checks; what the fold ADDED is the half
// that carries the new obligations, and no instrument in this tree looked at
// it. This one does, by the cheapest mechanism that cannot go stale: the spec
// document states its own version in its header, and that header **moves**
// (AP120 — an exit condition must be checkable against something that moves).
//
// # The contract for this table
//
// ⛔ **An entry here is a claim that somebody read the whole document at that
// version**, not that the code compiles. Add an entry **when you perform a
// re-derivation**, and nowhere else — a row added optimistically converts this
// gate into a statement that a reading happened which did not.
//
// When this test fails, the fix is never to bump the number. It is:
//
//  1. Diff the spec both ways — what it carries of your feedback (nice), and
//     **what it added that you never asked about** (the obligations).
//  2. Act on, or explicitly record, every added MUST / default / table move.
//  3. *Then* move the pin, in the same commit as the re-derivation.
//
// Tier: contract test against an upstream document (TESTING-STRATEGY tier 2).
func TestSpecVersionPins(t *testing.T) {
	type pin struct {
		// path relative to the architecture repo root.
		path string
		// the version the re-derivation below was performed against.
		version string
		// draft is true when this document is a PROPOSAL, whose revision
		// is in a `**Status:** DRAFT N` header rather than `**Version**:`.
		//
		// ⚠ Proposals are pinned for the same reason specs are, and arch
		// says so in their own status line — *"a prototype specification:
		// build against it, and it is refined by amendment"*. A document
		// you are told to build against moves under you exactly like a
		// landed one; the only difference is that its revision is counted
		// differently. A proposal that FOLDS also leaves this path
		// (`active/` → `implemented/`), which this gate reports as an
		// unreadable pin — correctly, because a fold is the biggest
		// re-derivation trigger there is.
		draft bool
		// who in this tree re-derived it, when, and what they concluded —
		// so a failure tells the next reader where the old reading lives.
		derivedAt string
	}

	pins := []pin{
		{
			path:    "specs/extensions/EXTENSION-DISCOVERY.md",
			version: "1.2",
			derivedAt: "entitysdk/rendezvous.go file header, re-derived 2026-11-11 item by item " +
				"against §5.5 [v1.1] and §3.0.1 rule 5 [v1.1]. Four sub-rules confirmed.\n" +
				"⭐ rule 5 is NOW SATISFIED (2026-11-12). It was a known non-compliance with a " +
				"named cause — the discovery.Observation contract could not express 'the carrier " +
				"signals departure' — routed to core-go as tracker row 2026-11-11-b3. go added " +
				"Observation.CarrierNativeDeparture; we set it at the one place we build an " +
				"observation, so our real departure signal is no longer followed by a second " +
				"60s grace window on top of it. Gate: TestRendezvous_DepartureIsCarrierNative.",
		},
		{
			path:    "docs/proposals/active/applications/PROPOSAL-APP-CONVENTION-FILES.md",
			version: "6",
			draft:   true,
			derivedAt: "workbench/filesplane (package doc, which carries the DRAFT 3 and DRAFT 4 " +
				"readings in full) + workbench/filesplane/mergerule.go + workbench/files_folder.go. " +
				"§8 addresses this seat by name.\n" +
				"DRAFT 3 (adopted 2026-11-11): F-1. The spike's position (a folder IS its own " +
				"entity) was ruled correct and three specifics were ruled against it — the tag is " +
				"app/files/folder, the record binds INSIDE the prefix at files/{id}/.folder so that " +
				"a pull carries it, and the record drops our id and timestamp members.\n" +
				"DRAFT 4 (read 2026-11-11, second session): our A-62b ask was ANSWERED (.folder is " +
				"reserved at the top level only, which is what FilePath already implemented against " +
				"F-5). F-13 is ADOPTED — FolderData.Merge plus AgreedMergeRule's compare-before-" +
				"merge — and we deliberately WRITE no rule until a second host compares too " +
				"(TestNothingHereWritesAMergeRule is that constraint's enforcement point, and it is " +
				"deleted by a ruling, never because it went stale).\n" +
				"DRAFT 4, BUILT (2026-11-11, fourth session — workbench/files_file.go, files_pull.go, " +
				"files_versions.go, filesplane/filerecord.go, entitysdk/revision_pull_op.go, " +
				"shellcmd/cmd_folder.go; two-peer arms in workbench/files_pull_twopeer_test.go):\n" +
				"  F-2 IMPLEMENTED — filesplane.FileData is {content,size,media_type?,modified_at?}, " +
				"with the forbidden keys asserted absent from the ENCODED entity and both optionals as " +
				"POINTERS so absent stays distinguishable from written-out (F-10).\n" +
				"  F-3 IMPLEMENTED — the comparison re-chunks with the BOUND blob's own chunk_size and " +
				"chunking, driven by a fixture binding a fixed-64KiB blob (neither of our defaults). One " +
				"case open: a chunking algorithm this build cannot reproduce returns a NOTE and writes, " +
				"because we do not claim a sameness we could not establish.\n" +
				"  F-4 IMPLEMENTED as normalize-then-bind, with exactly ONE refusal (invalid UTF-8) and " +
				"nothing stricter than §1.4 plus the .folder reservation; IsNFC exists for the read side, " +
				"which MUST NOT rewrite.\n" +
				"  F-11 IMPLEMENTED on the DISPATCHED op (entitysdk.RevisionClient.PullOp). The " +
				"caller-side Pull stays for callers wanting the loop in-process and is no longer this " +
				"plane's road.\n" +
				"  F-14 MEASURED — after a fast_forward pull the receiver holds the records and NOT the " +
				"blob; the second leg fetches by hash. FilesFolderPull has no field that says the folder " +
				"is on this device.\n" +
				"DRAFT 5 (read and BUILT 2026-11-12, fifth session). Two of our DRAFT 4 readings were " +
				"RULED AGAINST, and both are corrected in code rather than only here:\n" +
				"  ⛔ A-68 WAS WRONG, and the shape of the error is the lesson. We measured that a " +
				"delete travels only with F-7's versions attachment, concluded the marker comes from the " +
				"auto-versioner and not from a manual commit, and offered that as the convention's rule. " +
				"REVISION §6.1 Am. 2 already required the marker from auto-version OR an explicit " +
				"commit; the go kernel's handleCommit was skipping it, as rust's and py's auto-version " +
				"did. We had read ONE KERNEL'S DEFECT AS THE SPEC. arch declined the framing and filed " +
				"it to go, which fixed it. FILES-DELETE-TRAVELS now runs on BOTH version roads " +
				"(…_DeleteTravels, …_DeleteTravelsOnTheCommitRoad), and workbench.FilesDeleteRoad " +
				"replaced a WillTravel bool that a surface was using to tell a person their delete " +
				"stayed on this device while it did not.\n" +
				"  ⭐ A-67 WAS RIGHT and the defect was the proposal's. F-13's merge-config step was " +
				"unperformable — configs are global, the pattern matches prefix-relative paths, so " +
				"nothing could name a folder. The fix is a kernel surface, REVISION 3.17 H-7: pull " +
				"carries strategy + deletion_resolution for ONE call, outranking the whole §5.1 cascade " +
				"and stored nowhere. F-13 now makes writing a merge-config for a folder's rule a MUST " +
				"NOT. The match-all write/delete window, its mutex and its cleanup defer are GONE from " +
				"workbench/files_pull.go; PullOp takes RevisionPullParamsData.\n" +
				"  A-69 ACCEPTED (keep-both is a strategy and never a deletion_resolution) — named in " +
				"MergeRule.Validate rather than left to the unknown-value case. A-63, A-65, A-66 " +
				"accepted; A-64 declined, with TestNothingHereWritesAMergeRule named as the right " +
				"discipline for it.\n" +
				"  §6 FILES-RULE-OUTRANKS-CONFIG is run (…_RuleOutranksConfig) and ⚠ ITS WORDING DOES " +
				"NOT DISCRIMINATE: a non-conflicting edit never reaches applyMergeStrategy, so the " +
				"check as written passes against a host with no per-call rule at all. The third arm is " +
				"the real falsifier — the same collision pulled with no rule comes back " +
				"merged_with_conflicts. Routed.\n" +
				"STILL NOT IMPLEMENTED: F-5 (app/files/directory, declared-not-implemented), F-6 " +
				"(mechanism open upstream), F-9 (imports/ staging), F-12 (a share's grants). F-8 is held " +
				"at every decoder we wrote, but its listing clause — one undecodable row costs that row " +
				"and never the listing — has no arm of its own yet. §7 Q7 is open and owes " +
				"FILES-EDIT-APART, which arch asked this seat to run. A move in any of those is new " +
				"work rather than a correction.\n" +
				"DRAFT 6 (read and BUILT 2026-11-19, and the diff was walked item by item rather than " +
				"the pin being bumped — which this gate's own message forbids):\n" +
				"  ⭐ F-13's DEFAULT MOVED and is adopted: absent `merge` now means `keep-both` with " +
				"`preserve-on-conflict` (Q6 closed, ruled yes). filesplane.DefaultMergeRule carries it; " +
				"FallbackMergeRule is unchanged (`three-way` + `three-way-fallthrough`, which is a " +
				"DIFFERENT rule and not the default). Two arms of " +
				"TestRuleOfNeverConsultsAHostPreference pin the two halves separately, because DRAFT 6 " +
				"moved one of them.\n" +
				"  ⭐ A-D6-2 ANSWERED BY MEASUREMENT, which is what arch asked for before we built: " +
				"their §2 reasoned from our SYNC-LIMITS §5 that our one-way objection does not hold on " +
				"the pull road, and said in their own words that it was reasoning and not a " +
				"measurement. TestFilesFolderPull_TwoPeer_KeepBoth/one-way drives that exact topology: " +
				"the reader's path follows the owner's v2→v3→v4 while the reader's own edit stays " +
				"beside it under ONE stable kept-copy name, no conflict entity, no accumulation, and " +
				"the owner's folder never gains a kept copy. ⇒ arch is right on this road, and the " +
				"property that makes it converge is §2.3's rather than F-13's: the kept copy holds the " +
				"MERGING device's own change and the path takes the side that arrived.\n" +
				"  §6 FILES-KEEP-BOTH is RUN (…_KeepBoth/mutual) and all four of its claims hold at " +
				"the go kernel: both devices end with the file and one kept copy, the same two content " +
				"hashes, zero conflict entities, and ONE head hash after one round. ⚠ One kernel, both " +
				"sides built from the same source — the mechanism, not cross-impl agreement.\n" +
				"  §6 FILES-RULE-OUTRANKS-CONFIG's arm 1 re-based on DRAFT 6's wording (*under the " +
				"default keep-both, both records are bound*); the three-way shape is kept reachable " +
				"because a person who sets `three-way` gets it. ⚠ MEASURED AND REPORTED, not filed: a " +
				"metadata-only collision now binds a kept copy naming the SAME content hash, so a " +
				"file whose bytes never diverged becomes two files. F-13's *skipping three-way costs " +
				"a file record nothing* rests on F-3, which a metadata declaration does not go " +
				"through; reachable in our tree only by a raw put.\n" +
				"  F-12's new [MUST] on the SENTENCE is adopted at both surfaces — " +
				"shellcmd/cmd_direction.go's directionMeaning and avalonia/bridge/status.go now say " +
				"that a two-way folder takes the other person's changes INCLUDING DELETES, where both " +
				"used to say the symmetric and undisclosing *changes flow both ways*. F-12's " +
				"follow-back condition needs `copy_of`, a SHARE amendment arch owes, and we follow no " +
				"copy back today.\n" +
				"  ⛔ NOT ADOPTED, deliberately and with the reason in code: FolderData.Conflict — the " +
				"DELIVERY road's policy — keeps `record` as its absent value. F-13 governs the `pull` " +
				"road, where the kernel's merge binds the kept copy and both devices end identical; a " +
				"delivery has no common ancestor, no merged version, and writes the sender no kept " +
				"copy. The two defaults differ because the two ROADS differ (workbench/" +
				"conflict_record.go and desired_state.go both carry it), and the delivery road is " +
				"itself what F-11 forbids as a way of keeping a folder current, so this default's " +
				"remaining life is the migration to `pull`. Routed as a question.",
		},
	}

	// FLOOR, per AP110: a table-driven gate that walks an absent tree finds
	// nothing and prints identically to a clean run. Assert there is something
	// to measure before measuring it.
	if len(pins) == 0 {
		t.Fatal("the pin table is empty — this gate measures nothing and must not report clean")
	}

	archRoot := filepath.Join("..", "..", "entity-system-architecture")
	if _, err := os.Stat(archRoot); err != nil {
		// Named skip, not a silent pass. The sibling spec tree is not
		// declared a build prerequisite in AGENTS.md (only `../entity-core-go`
		// is), and a gate that goes red because a neighbour is not checked out
		// teaches people to ignore the suite.
		t.Skipf("COULD NOT LOOK, which is not the same as nothing to see: "+
			"no architecture sibling at %q (%v). %d spec version pin(s) went unchecked.",
			archRoot, err, len(pins))
	}

	versionRe := regexp.MustCompile(`(?m)^\*\*Version\*\*:\s*([0-9]+(?:\.[0-9]+)*)`)
	draftRe := regexp.MustCompile(`(?m)^\*\*Status:?\*\*:?\s*DRAFT\s+([0-9]+)`)

	for _, p := range pins {
		t.Run(filepath.Base(p.path), func(t *testing.T) {
			full := filepath.Join(archRoot, p.path)
			raw, err := os.ReadFile(full)
			if err != nil {
				t.Fatalf("pinned document %s is unreadable at %s: %v — it moved or was "+
					"renamed, which is itself a re-derivation trigger (for a proposal, "+
					"`active/` → `implemented/` means it FOLDED)", p.path, full, err)
			}
			re, header := versionRe, "`**Version**:`"
			if p.draft {
				re, header = draftRe, "`**Status:** DRAFT N`"
			}
			m := re.FindSubmatch(raw)
			if m == nil {
				t.Fatalf("pinned document %s declares no %s header this gate can read — "+
					"the header convention changed, and this pin is now unverifiable "+
					"rather than passing", p.path, header)
			}
			got := string(m[1])
			if got == p.version {
				return
			}
			rel := compareVersions(got, p.version)
			if rel < 0 {
				t.Fatalf("pinned document %s reads revision %s but we claim a re-derivation at "+
					"%s — the pin is AHEAD of the document. Either the sibling checkout is "+
					"behind (fetch it) or the pin was written for a revision that never landed.",
					p.path, got, p.version)
			}
			t.Fatalf("⭐ RE-DERIVATION OWED: %s has moved %s → %s.\n\n"+
				"Our last reading: %s\n\n"+
				"⛔ Do NOT fix this by bumping the pin. Diff the document BOTH ways — what it "+
				"carries of our feedback, and what it ADDED that we never asked about — act on "+
				"or explicitly record every added MUST, default or moved table, and move the pin "+
				"in the same commit as the reading (D28). The twelve-week rendezvous miss this "+
				"gate exists for was a fold whose carried half was correct and whose added half "+
				"was a reap rule naming our own backend.",
				p.path, p.version, got, p.derivedAt)
		})
	}
}

// TestSpecVersionPins_DetectorFires is the mutation arm, and without it the
// gate above is worth nothing.
//
// AP110's second tooth: *a source-walking gate has two ways to pass while
// measuring nothing — it can walk the wrong tree and find no files, and its
// detector can be broken so it flags nothing, and neither is distinguishable
// from a clean result.* `TestSpecVersionPins` passing tells you the pin
// matches; it does not tell you the comparison would have noticed if it did
// not. This runs the detector over a synthetic document whose version has
// moved, and over one whose header convention has changed.
func TestSpecVersionPins_DetectorFires(t *testing.T) {
	versionRe := regexp.MustCompile(`(?m)^\*\*Version\*\*:\s*([0-9]+(?:\.[0-9]+)*)`)
	draftRe := regexp.MustCompile(`(?m)^\*\*Status:?\*\*:?\s*DRAFT\s+([0-9]+)`)

	// The DRAFT arm, which exists because a proposal's revision is where
	// the FILES pin lives and a regexp that matched nothing would make it
	// pass forever. Both header spellings in the corpus are covered.
	for _, tc := range []struct {
		name, body, want string
	}{
		{"colon inside the bold", "**Status:** DRAFT 3 — 2026-11-10", "3"},
		{"colon outside the bold", "**Status**: DRAFT 4", "4"},
		{"status with trailing prose", "**Status:** DRAFT 12 — a prototype specification", "12"},
	} {
		m := draftRe.FindStringSubmatch(tc.body)
		if m == nil {
			t.Errorf("%s: draft detector read nothing from %q; a proposal pin would never fail",
				tc.name, tc.body)
			continue
		}
		if m[1] != tc.want {
			t.Errorf("%s: draft detector read %q, want %q", tc.name, m[1], tc.want)
		}
	}
	// An ACTIVE (folded) status must not read as a draft number — that is
	// a fold, and the pin should fail on the unreadable header rather than
	// quietly match.
	if m := draftRe.FindStringSubmatch("**Status**: Active"); m != nil {
		t.Errorf("draft detector read %q out of a folded document's status", m[1])
	}

	for _, tc := range []struct {
		name, body, want string
		shouldParse      bool
	}{
		{
			name:        "a moved minor version is read",
			body:        "# EXTENSION-X\n\n**Version**: 1.3\n**Status**: Active\n",
			want:        "1.3",
			shouldParse: true,
		},
		{
			name:        "a three-component version is read",
			body:        "# EXTENSION-X\n\n**Version**: 1.2.1\n",
			want:        "1.2.1",
			shouldParse: true,
		},
		{
			name:        "a changed header convention does NOT silently read as matching",
			body:        "# EXTENSION-X\n\nversion: 1.2\n",
			shouldParse: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := versionRe.FindStringSubmatch(tc.body)
			if !tc.shouldParse {
				if m != nil {
					t.Fatalf("detector read %q out of a document using a different header "+
						"convention — it would report a stale pin as current", m[1])
				}
				return
			}
			if m == nil {
				t.Fatalf("detector found no version in %q; it cannot fail on a moved spec", tc.body)
			}
			if m[1] != tc.want {
				t.Fatalf("detector read %q, want %q", m[1], tc.want)
			}
		})
	}

	// The ordering the failure message depends on: a spec that moved FORWARD
	// must be distinguishable from a pin written ahead of the document, because
	// the two have opposite fixes (re-derive vs. fetch the sibling).
	if compareVersions("1.2", "1.1") <= 0 {
		t.Error("compareVersions does not order a forward move; the gate would name the wrong fix")
	}
	if compareVersions("1.1", "1.2") >= 0 {
		t.Error("compareVersions does not order a pin ahead of the document")
	}
	if compareVersions("1.2", "1.2") != 0 {
		t.Error("compareVersions does not recognise an exact match; the gate would never pass")
	}
	if compareVersions("1.2.1", "1.2") <= 0 {
		t.Error("compareVersions treats a patch bump as not-newer; a fold in a third component would be missed")
	}
	if compareVersions("1.10", "1.9") <= 0 {
		t.Error("compareVersions is comparing lexically, so 1.10 reads as older than 1.9")
	}
}

// compareVersions orders dotted numeric versions: -1 if a < b, 0 if equal,
// +1 if a > b. Non-numeric or ragged components compare by the numeric
// prefix that parsed, with a missing component treated as zero ("1.2" < "1.2.1").
func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(as) {
			av, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			bv, _ = strconv.Atoi(bs[i])
		}
		switch {
		case av < bv:
			return -1
		case av > bv:
			return 1
		}
	}
	return 0
}
