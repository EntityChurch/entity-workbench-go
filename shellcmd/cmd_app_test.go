package shellcmd

// Gates for the `app` verb — the exchange plane's operator surface.
//
// What these cover, and why each one is here rather than in
// `entitysdk/application_test.go`: that file gates the CONVENTION (the types,
// the refusals, the conformance cases). These gate the SURFACE — that the
// distinctions the SDK fought to keep survive being rendered to a person.
// Every one of them is a defect that would be invisible to the SDK's own
// tests, because the SDK returns the right value and the renderer throws it
// away.
//
// ⭐ The headline is `TestApp_ThreeAttributionStatesRenderDistinctly`. R13's
// substance is that *no signature reachable* and *signature present and
// invalid* are different facts, and a surface that renders them the same way
// has lost the rule while every SDK test still passes.
//
// ⚠ **The substring trap is live in this file and it is not hypothetical.**
// "UNATTRIBUTED" CONTAINS "ATTRIBUTED". A gate asserting
// `strings.Contains(out, "ATTRIBUTED")` to mean *attributed* passes on the
// unattributed rendering, so the whole test reads green while measuring
// nothing. The markers below are chosen to be mutually exclusive as strings,
// and `TestApp_AttributionMarkersAreMutuallyExclusive` asserts that property
// directly so a future reword cannot quietly re-open the hole. (This is the
// same mistake the local-files probe made while counting log lines; it is
// cheap to make and invisible afterwards.)
//
// Tier: integration (TESTING-STRATEGY) — real peer, real tree, real
// signatures, no network.

import (
	"context"
	hexenc "encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.entitychurch.org/entity-core-go/core/crypto"
	"go.entitychurch.org/entity-core-go/core/entity"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
	"go.entitychurch.org/entity-core-go/ext/content"
	"go.entitychurch.org/entity-core-go/ext/content/chunker"

	"entity-workbench-go/entitysdk"
)

// The three attribution markers, as the renderer emits them. Named here so a
// gate and the renderer cannot drift, and so the mutual-exclusion property
// below has something to assert over.
const (
	markerAttributed   = "ATTRIBUTED to the publisher"
	markerUnattributed = "UNATTRIBUTED"
	markerFailed       = "ATTRIBUTION FAILED"
)

// appFixture is a peer that is its own publisher: it authors a catalog, a
// release and (optionally) the R13 signature into its own namespace, then
// reads them back through the verb.
//
// Publisher == reader is not a shortcut around the interesting case. The read
// is a `tree:get` inside the publisher's namespace and takes the same path
// whether those bytes arrived by publication or by sync — which is the
// property that lets a third party present a publisher's catalog at all
// (APP-17). What a local fixture cannot test is the transport, and the
// transport is not what this file is about.
type appFixture struct {
	t         *testing.T
	ap        *entitysdk.AppPeer
	sh        *Shell
	kp        crypto.Keypair
	publisher string
	payload   hash.Hash
	release   hash.Hash
	relEntity entity.Entity
}

func newAppFixture(t *testing.T, kind string, requires []string) *appFixture {
	t.Helper()
	kp, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{Keypair: &kp})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ap.Close() })

	ws := NewShellWorkspace(ap, "self", "")
	sh := &Shell{ShellWorkspace: ws}

	f := &appFixture{t: t, ap: ap, sh: sh, kp: kp, publisher: ap.PeerID()}

	// The payload is real bytes in the content store, bound in the namespace
	// the catalog will declare — otherwise `app payload` would be measuring
	// the 404 arm rather than the resolve arm.
	f.payload = f.storePayload([]byte("<!doctype html><title>probe</title>"))

	rel := entitysdk.ReleaseData{
		Publisher:   f.publisher,
		ID:          "probe-app",
		Version:     "1.0.0",
		Name:        "Probe App",
		Description: "the release's own description",
		Category:    "tools",
		PayloadKind: kind,
		Requires:    requires,
		Payload:     f.payload,
	}
	if err := rel.Validate(); err != nil {
		t.Fatalf("fixture release is invalid: %v", err)
	}
	relEnt, err := rel.ToEntity()
	if err != nil {
		t.Fatal(err)
	}

	// §3's path: the hex segment IS the release's own hash, so the entity has
	// to be hashed before it can be bound. Computed here rather than taken
	// from the put, because the path the put goes to is derived from it.
	relEnt.ContentHash, err = hash.ComputeFormat(hash.AlgorithmSHA256, relEnt.Type, relEnt.Data)
	if err != nil {
		t.Fatal(err)
	}
	f.release = relEnt.ContentHash
	f.relEntity = relEnt
	if _, err := ap.PutEntity(entitysdk.ApplicationReleaseKey("probe-app", f.release), relEnt); err != nil {
		t.Fatalf("bind release: %v", err)
	}

	cat := entitysdk.CatalogData{
		ContentNamespace: fixtureNamespace,
		PublisherName:    "Probe Publisher",
		Entries: []entitysdk.CatalogEntry{{
			ID:       "probe-app",
			Release:  f.release,
			Name:     "Probe App",
			Category: "tools",
		}},
	}
	if err := cat.Validate(); err != nil {
		t.Fatalf("fixture catalog is invalid: %v", err)
	}
	catEnt, err := cat.ToEntity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ap.PutEntity(entitysdk.ApplicationCatalogPath, catEnt); err != nil {
		t.Fatalf("bind catalog: %v", err)
	}
	return f
}

// fixtureNamespace is the catalog's declared `content_namespace`.
//
// ⚠ Deliberately NOT `system/content`. A §6.4.2 namespace is a tree prefix,
// and `system/*` prefixes route to their kernel handlers rather than to the
// plain tree — so binding the fixture's payload under `system/content/{hex}`
// would be dispatching a put at the content handler and measuring that,
// instead of authoring the tree binding the reader actually checks.
const fixtureNamespace = "app/probe/content"

// storePayload chunks bytes into the content store and binds the blob at the
// §6.4.2 key the declared namespace implies — `{namespace}/{hex(H)}` — which
// is exactly what `ResolveApplicationPayload` checks before it fetches.
//
// Authored here rather than through an SDK helper because there isn't one: the
// SDK reads payloads and does not publish them. (That asymmetry is worth
// noticing — publishing an app from this seat is the `WGO-5` work and it will
// want this to exist properly.)
func (f *appFixture) storePayload(body []byte) hash.Hash {
	f.t.Helper()
	ranges := chunker.ChunkFastCDC(body, types.DefaultChunkSize)
	blobEnt, chunks, err := content.BuildBlob(body, ranges, types.ChunkingFastCDC, types.DefaultChunkSize)
	if err != nil {
		f.t.Fatalf("BuildBlob: %v", err)
	}
	cs := f.ap.RawContentStore()
	for _, c := range chunks {
		if _, err := cs.Put(c); err != nil {
			f.t.Fatalf("put chunk: %v", err)
		}
	}
	bh, err := cs.Put(blobEnt)
	if err != nil {
		f.t.Fatalf("put blob: %v", err)
	}
	// The namespace binding, peer-relative (our own namespace).
	key := fixtureNamespace + "/" + hexenc.EncodeToString(bh.Bytes())
	if _, err := f.ap.PutEntity(key, blobEnt); err != nil {
		f.t.Fatalf("bind payload blob at %s: %v", key, err)
	}
	return bh
}

// signRelease mints the R13 detached signature over the release's own hash and
// binds it at the kernel's invariant pointer.
func (f *appFixture) signRelease() {
	f.t.Helper()
	sigEnt, sigPath, err := entitysdk.MintEntrySignature(&f.kp, f.ap.RawPeer().Identity(), f.release)
	if err != nil {
		f.t.Fatalf("mint release signature: %v", err)
	}
	if _, err := f.ap.PutEntity(sigPath, sigEnt); err != nil {
		f.t.Fatalf("bind release signature at %s: %v", sigPath, err)
	}
}

// signWrongTarget binds a signature at the release's R13 path that signs
// DIFFERENT bytes.
//
// ⚠ This is the `AttributionFailed` arm and it has to be built carefully: a
// signature over other bytes is caught by `signature_target_mismatch`, which
// is a different code from `signature_invalid` but the same STATE — a
// signature is there and it does not stand for this release. Both must render
// as failed rather than as unattributed, and the verb maps everything that is
// not `unattributed_release` into the failed arm for exactly that reason.
func (f *appFixture) signWrongTarget() {
	f.t.Helper()
	// The "other" target is the payload blob's hash — a real hash of real
	// bytes already in the store.
	//
	// ⚠ Not a synthesized one. `hash.ComputeFormat(alg, type, data)` takes
	// VALID CBOR, not arbitrary bytes, and handing it a raw string fails with
	// `MarshalCBOR … extraneous data`, which does not sound like the cause and
	// cost a cycle here. Reaching for a hash that already exists avoids the
	// whole question.
	other := f.payload
	sigEnt, _, err := entitysdk.MintEntrySignature(&f.kp, f.ap.RawPeer().Identity(), other)
	if err != nil {
		f.t.Fatal(err)
	}
	// Bound at THIS release's path while signing something else.
	if _, err := f.ap.PutEntity(types.LocalSignaturePath(f.release), sigEnt); err != nil {
		f.t.Fatal(err)
	}
}

func (f *appFixture) show() AppShowOutcome {
	f.t.Helper()
	out, err := AppShow(context.Background(), f.ap, f.publisher, "probe-app")
	if err != nil {
		f.t.Fatalf("AppShow: %v", err)
	}
	return out
}

// -----------------------------------------------------------------------
// R13 — the three states, which is the whole reason this surface is typed.
// -----------------------------------------------------------------------

// TestApp_ThreeAttributionStatesRenderDistinctly is the headline gate.
//
// Three fixtures, three renderings, and the assertion is that each carries its
// OWN marker and neither of the others. A renderer that collapsed *no
// signature reachable* into *not attributed* would still satisfy every test in
// `entitysdk/application_test.go`, because the SDK returns the right error and
// the loss happens one layer out.
func TestApp_ThreeAttributionStatesRenderDistinctly(t *testing.T) {
	t.Run("attributed", func(t *testing.T) {
		f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)
		f.signRelease()
		out := f.show()
		if out.Attribution != AttributionAttributed {
			t.Fatalf("state is %v, want AttributionAttributed (detail: %s)", out.Attribution, out.AttributionDetail)
		}
		if out.Attributed == nil {
			t.Fatal("⛔ state is Attributed and the verified value is nil — the pointer is the thing " +
				"that stops a renderer printing a signature path it never verified, so a nil here " +
				"with an attributed state is the invariant broken")
		}
		if out.Attributed.SignaturePath == "" {
			t.Error("attributed with no signature path; a host presenting attribution should be able " +
				"to say where the evidence was")
		}
		assertMarkers(t, renderAppShow(out, ""), markerAttributed)
	})

	t.Run("unattributed — no signature reachable", func(t *testing.T) {
		f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)
		// Deliberately no signRelease().
		out := f.show()
		if out.Attribution != AttributionUnattributed {
			t.Fatalf("state is %v, want AttributionUnattributed (detail: %s)", out.Attribution, out.AttributionDetail)
		}
		if out.Attributed != nil {
			t.Fatal("⛔ unattributed and yet the verified value is non-nil — a renderer could print " +
				"a signature path for a release nothing verified")
		}
		lines := renderAppShow(out, "")
		assertMarkers(t, lines, markerUnattributed)
		// The normative half: it must say this is not the same as unsigned.
		if !strings.Contains(strings.Join(lines, "\n"), "NOT the same claim as unsigned") {
			t.Errorf("the unattributed rendering does not say it is NOT a claim that the publisher " +
				"wrote no signature. That sentence is R13's substance at this surface: without it " +
				"the operator reads our failure to reach the evidence as the publisher's omission.")
		}
	})

	t.Run("failed — a signature that does not stand for this release", func(t *testing.T) {
		f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)
		f.signWrongTarget()
		out := f.show()
		if out.Attribution != AttributionFailed {
			t.Fatalf("state is %v, want AttributionFailed. ⛔ If this came back Unattributed, the "+
				"verb is mapping a PRESENT-and-invalid signature into the absent arm, which tells "+
				"an operator the evidence is missing when in fact it contradicts the bytes. "+
				"(detail: %s)", out.Attribution, out.AttributionDetail)
		}
		if out.Attributed != nil {
			t.Fatal("⛔ attribution failed and the verified value is non-nil")
		}
		assertMarkers(t, renderAppShow(out, ""), markerFailed)
	})
}

// assertMarkers requires `want` to be present in the rendering and the other
// two markers to be absent.
func assertMarkers(t *testing.T, lines []string, want string) {
	t.Helper()
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, want) {
		t.Errorf("rendering does not carry %q:\n%s", want, joined)
	}
	for _, other := range []string{markerAttributed, markerUnattributed, markerFailed} {
		if other == want {
			continue
		}
		if strings.Contains(joined, other) {
			t.Errorf("rendering carries BOTH %q and %q — the states are being conflated at the "+
				"surface:\n%s", want, other, joined)
		}
	}
}

// TestApp_AttributionMarkersAreMutuallyExclusive is the ANTI-VACUITY ARM for
// the test above, and it guards a specific, easy, invisible mistake.
//
// `assertMarkers` proves a rendering carries one marker and not the others.
// That is only meaningful if the markers are mutually exclusive AS STRINGS. If
// a future reword made the attributed marker a substring of the unattributed
// one — which is the natural accident, since "UNATTRIBUTED" already contains
// "ATTRIBUTED" — then every `assertMarkers` call would start reporting a
// conflation that is not there, or worse, stop reporting one that is.
func TestApp_AttributionMarkersAreMutuallyExclusive(t *testing.T) {
	markers := []string{markerAttributed, markerUnattributed, markerFailed}
	for i, a := range markers {
		for j, b := range markers {
			if i == j {
				continue
			}
			if strings.Contains(a, b) {
				t.Errorf("marker %q CONTAINS %q, so a Contains-based gate over them cannot tell the "+
					"two states apart. Reword one of them. Note that \"UNATTRIBUTED\" contains "+
					"\"ATTRIBUTED\", which is why the attributed marker carries its trailing words.",
					a, b)
			}
		}
	}
}

// -----------------------------------------------------------------------
// R4 / APP-4 — held, shown, served, not run; and not an error.
// -----------------------------------------------------------------------

// TestAPP4_TheVerbHoldsAndShowsAReleaseItCannotRun drives `APP-4` through the
// operator surface.
//
// The SDK's own `TestAPP4_UnknownPayloadKindIsHeldNotRejected` proves
// `RunRefusal` and `Validate` stay apart. This proves the *verb* does not undo
// that: `app show` on a release this host cannot run must return the full
// detail, no error, and a refusal worded as a posture.
//
// ⛔ The failure this catches is a renderer that treats `RunRefusal != nil` as
// a reason to return an error from the command. That reads to a shell user as
// "this release is broken", which is the exact inversion R4 forbids — and it
// would be a one-line mistake in `cmdAppShow`.
func TestAPP4_TheVerbHoldsAndShowsAReleaseItCannotRun(t *testing.T) {
	f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)
	f.signRelease()

	// Through the command, not the op: the point is what the operator gets.
	res, err := cmdApp(f.sh, []string{"show", f.publisher, "probe-app"})
	if err != nil {
		t.Fatalf("⛔ `app show` returned an ERROR for a release this host cannot run: %v\n"+
			"R4 forbids rejecting a release for being unrunnable, and an error here is that "+
			"rejection arriving at the surface instead of in the decoder.", err)
	}
	joined := strings.Join(res.Lines, "\n")

	if !strings.Contains(joined, "HELD, NOT RUN") {
		t.Errorf("the rendering does not say the release is held and not run:\n%s", joined)
	}
	if !strings.Contains(joined, "not a rejection") {
		t.Errorf("the held-not-run line does not say it is not a rejection. That phrasing is R4 at " +
			"this surface — without it the operator reads a refusal.")
	}
	// And it is still SHOWN in full: a host that holds a release it cannot run
	// still reports what it is, which is the exchange half of R4.
	for _, want := range []string{"probe-app", "Probe App", entitysdk.PayloadKindWebDocument, "1.0.0"} {
		if !strings.Contains(joined, want) {
			t.Errorf("a held-not-run release is still SHOWN, and the rendering is missing %q:\n%s",
				want, joined)
		}
	}
}

// TestAPP4_RunPostureIsDeclaredInOnePlace pins the seam that a payload runtime
// would be added at.
//
// Not a style check: `HostRunnableKinds` being empty is what makes `APP-4`
// performable at this seat, and a stray hardcoded kind somewhere in the verb
// would silently retire a conformance case the cohort relies on us for.
func TestAPP4_RunPostureIsDeclaredInOnePlace(t *testing.T) {
	if got := HostRunnableKinds(); len(got) != 0 {
		t.Fatalf("⛔ this build declares it runs %v. That is not wrong in itself — but it means this "+
			"binary can NO LONGER PERFORM APP-4, which needs a host that refuses, and APP-4 is a "+
			"case only a host like ours can perform for the cohort. If a payload runtime has "+
			"landed, the default build must still return empty and the engine build must be a "+
			"separate target; see shellcmd/host_runtime.go.", got)
	}
	if got := HostProvidedCapabilities(); len(got) != 0 {
		t.Errorf("this build provides %v while running no payload kinds. R5 forbids a host providing "+
			"an entry the release did not list, and a host that runs nothing provides nothing.", got)
	}
}

// -----------------------------------------------------------------------
// R15 / R16 — the two sentences a listing must carry.
// -----------------------------------------------------------------------

// TestApp_ListPresentsThePublisherNameAsAClaim gates R15's [MUST NOT].
//
// `publisher_name` is the publisher's claim about itself, exactly as
// trustworthy as the rest of its catalog. A listing that renders it as a bare
// name has presented it as verified — which R15 forbids in as many words, and
// which is the single most natural thing for a UI to do.
func TestApp_ListPresentsThePublisherNameAsAClaim(t *testing.T) {
	f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)

	res, err := cmdApp(f.sh, []string{"list", f.publisher})
	if err != nil {
		t.Fatalf("app list: %v", err)
	}
	joined := strings.Join(res.Lines, "\n")

	if !strings.Contains(joined, "Probe Publisher") {
		t.Fatalf("the catalog's publisher_name is not rendered at all:\n%s", joined)
	}
	if !strings.Contains(joined, "unverified") {
		t.Errorf("⛔ the publisher's self-declared name is rendered WITHOUT marking it unverified. "+
			"R15 [MUST NOT] a host presents it as verified:\n%s", joined)
	}
	// R16, the other sentence: a declared content namespace is not a
	// confidentiality claim, and the word "namespace" invites the opposite
	// reading.
	if !strings.Contains(joined, "not a confidentiality claim") {
		t.Errorf("the listing declares a content namespace without R16's qualifier. A reader MUST "+
			"NOT infer confidentiality from a namespace being declared, and this is where they "+
			"would:\n%s", joined)
	}
	if !strings.Contains(joined, "probe-app") {
		t.Errorf("the listing does not include the app it lists:\n%s", joined)
	}
}

// -----------------------------------------------------------------------
// R3 — the release wins over the catalog's display copies.
// -----------------------------------------------------------------------

// TestApp_CatalogAndReleaseDisagreementIsReportedNotResolved covers APP-2's
// substance at the surface.
//
// A catalog could show one app and ship another. R3 makes the release
// authoritative — so the verb must render the RELEASE's values and must TELL
// the operator the catalog disagreed, rather than silently preferring one.
// Silence here is the failure: the operator cannot see a catalog that lies
// about its own app.
func TestApp_CatalogAndReleaseDisagreementIsReportedNotResolved(t *testing.T) {
	f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)
	f.signRelease()

	// Rebind the catalog with a row that disagrees with the release's name.
	cat := entitysdk.CatalogData{
		ContentNamespace: fixtureNamespace,
		Entries: []entitysdk.CatalogEntry{{
			ID:      "probe-app",
			Release: f.release,
			Name:    "A Different Name Entirely",
		}},
	}
	catEnt, err := cat.ToEntity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ap.PutEntity(entitysdk.ApplicationCatalogPath, catEnt); err != nil {
		t.Fatal(err)
	}

	out := f.show()
	if len(out.Disagreements) == 0 {
		t.Fatalf("⛔ the catalog row says %q and the release says %q, and the verb reported no "+
			"disagreement. R3 resolves which one WINS; it does not make the conflict unreportable, "+
			"and a catalog that shows one app while shipping another is APP-2's whole concern.",
			"A Different Name Entirely", "Probe App")
	}
	joined := strings.Join(renderAppShow(out, ""), "\n")
	if !strings.Contains(joined, "Probe App") {
		t.Errorf("the rendering does not show the RELEASE's name, which R3 makes authoritative:\n%s", joined)
	}
	if !strings.Contains(joined, "DISAGREE") {
		t.Errorf("the disagreement is in the outcome and not in the rendering:\n%s", joined)
	}
}

// TestApp_AnOmittedCatalogFieldIsNotADisagreement is the false-positive arm.
//
// A catalog row that omits `name` is the publisher declining to duplicate the
// release's, not a conflict. Reporting it would make every minimal catalog
// look inconsistent, and a report that cries wolf on the common case is a
// report people learn to skip — which costs the real one above.
func TestApp_AnOmittedCatalogFieldIsNotADisagreement(t *testing.T) {
	f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)
	cat := entitysdk.CatalogData{
		ContentNamespace: fixtureNamespace,
		Entries:          []entitysdk.CatalogEntry{{ID: "probe-app", Release: f.release}},
	}
	catEnt, err := cat.ToEntity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ap.PutEntity(entitysdk.ApplicationCatalogPath, catEnt); err != nil {
		t.Fatal(err)
	}
	if d := f.show().Disagreements; len(d) != 0 {
		t.Errorf("a catalog row that omits its display copies reported %v as disagreements; an "+
			"omitted field is the publisher declining to duplicate, not a conflict", d)
	}
}

// -----------------------------------------------------------------------
// The payload road, and R7.
// -----------------------------------------------------------------------

// TestApp_PayloadResolvesThroughTheDeclaredNamespaceAndSaysItDidNotRun.
//
// Two things at once, because they fail independently: the §6.4.2 namespace
// binding is checked before the fetch (so a catalog that is false about its
// own road is caught), and the moment the bytes are in hand is the moment a
// person is most likely to assume something executed.
func TestApp_PayloadResolvesThroughTheDeclaredNamespaceAndSaysItDidNotRun(t *testing.T) {
	f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)

	outPath := filepath.Join(t.TempDir(), "payload.bin")
	res, err := cmdApp(f.sh, []string{"payload", f.publisher, "probe-app", "-out", outPath})
	if err != nil {
		t.Fatalf("app payload: %v", err)
	}
	joined := strings.Join(res.Lines, "\n")

	if !strings.Contains(joined, "bound at") {
		t.Errorf("the rendering does not report the namespace binding it checked. That binding is "+
			"the only namespace evidence in the chain and a reader must be able to see it:\n%s", joined)
	}
	if !strings.Contains(joined, "NOT run") {
		t.Errorf("⛔ the payload was handed over without saying it was not run. This is where an "+
			"operator assumes execution happened:\n%s", joined)
	}

	body, rerr := os.ReadFile(outPath)
	if rerr != nil {
		t.Fatalf("-out did not write the payload: %v", rerr)
	}
	if !strings.Contains(string(body), "<title>probe</title>") {
		t.Errorf("-out wrote %q, not the payload bytes", string(body))
	}
	// A payload is someone else's code that this host will not run. Mode is
	// asserted because a default-permissive write is a quiet decision about a
	// file the operator did not choose the mode of.
	info, serr := os.Stat(outPath)
	if serr != nil {
		t.Fatal(serr)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("-out wrote mode %#o; want 0600 — a resolved payload is unrun third-party code", perm)
	}
}

// TestApp_PayloadRefusesWhenTheCatalogIsFalseAboutItsOwnRoad is the arm that
// makes the check above worth having.
//
// A release whose payload is not bound in the namespace the catalog declares
// must refuse. Without this, "bound at" in the output above is a label over a
// check that could have been skipped.
func TestApp_PayloadRefusesWhenTheCatalogIsFalseAboutItsOwnRoad(t *testing.T) {
	f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)

	// Rebind the catalog declaring a namespace the payload is NOT bound in.
	cat := entitysdk.CatalogData{
		ContentNamespace: "app/probe/elsewhere",
		Entries:          []entitysdk.CatalogEntry{{ID: "probe-app", Release: f.release}},
	}
	catEnt, err := cat.ToEntity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ap.PutEntity(entitysdk.ApplicationCatalogPath, catEnt); err != nil {
		t.Fatal(err)
	}

	_, err = AppPayload(context.Background(), f.ap, f.publisher, "probe-app")
	if err == nil {
		t.Fatal("⛔ a payload resolved through a namespace it is not bound in. §3 REQUIRES the " +
			"binding on the live road, so this catalog is false about its own road and the " +
			"resolve must refuse — otherwise the namespace check is decorative.")
	}
	if code := entitysdk.CodeOf(err); code != "payload_not_in_declared_namespace" {
		t.Errorf("refused with code %q, want payload_not_in_declared_namespace; the specific code is "+
			"what tells a publisher what to fix: %v", code, err)
	}
}

// TestApp_AuditIsCleanOnAPeerThatHasFetchedNothing gates R7's local arm, and
// gates the honesty of its own scope.
//
// R7 is a refusal implemented by not writing code, which is indistinguishable
// from one nobody considered. This verb is what makes it checkable. ⚠ The
// scope note is asserted too: a clean audit that quoted itself as full R7
// coverage would be the overclaim, since the other arm cannot be demonstrated
// on a content store that answers by hash regardless of namespace.
func TestApp_AuditIsCleanOnAPeerThatHasFetchedNothing(t *testing.T) {
	kp, err := crypto.Generate()
	if err != nil {
		t.Fatal(err)
	}
	ap, err := entitysdk.CreatePeer(entitysdk.PeerConfig{Keypair: &kp})
	if err != nil {
		t.Fatal(err)
	}
	defer ap.Close()
	sh := &Shell{ShellWorkspace: NewShellWorkspace(ap, "self", "")}

	res, err := cmdApp(sh, []string{"audit"})
	if err != nil {
		t.Fatalf("app audit: %v", err)
	}
	joined := strings.Join(res.Lines, "\n")
	if !strings.Contains(joined, "CLEAN") {
		t.Errorf("a peer that has published and fetched nothing does not audit clean:\n%s", joined)
	}
	if !strings.Contains(joined, "R7's local arm only") {
		t.Errorf("⛔ the audit does not state its own scope. The other R7 arm cannot be demonstrated " +
			"here, and a clean result that does not say so is an overclaim about a refusal.")
	}
}

// TestApp_AuditNamesOurOwnPublicationWithoutCallingItAViolation.
//
// The fixture peer publishes its own app, so its own `app/application/`
// namespace is correctly non-empty. An audit that called that an R7 violation
// would fire on every publisher — and a gate that fires on the expected case
// is a gate people switch off.
func TestApp_AuditNamesOurOwnPublicationWithoutCallingItAViolation(t *testing.T) {
	f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)

	res, err := cmdApp(f.sh, []string{"audit"})
	if err != nil {
		t.Fatalf("app audit: %v", err)
	}
	joined := strings.Join(res.Lines, "\n")
	if strings.Contains(joined, "CLEAN") {
		t.Fatalf("this peer publishes probe-app under its own namespace and the audit says CLEAN — "+
			"the audit is not reading the namespace it claims to:\n%s", joined)
	}
	if !strings.Contains(joined, "If this peer PUBLISHES these apps, that is correct") {
		t.Errorf("the audit reports this peer's own publication without allowing that publishing is "+
			"the expected case. A report that calls every publisher a violator gets ignored:\n%s", joined)
	}
}

// -----------------------------------------------------------------------
// Surface hygiene.
// -----------------------------------------------------------------------

// TestApp_UnknownSubOpAndMissingArgsRefuseWithUsage.
//
// Cheap, and it pins the public surface: the verb's sub-op set is now
// something other software can depend on, so an unknown one must refuse rather
// than fall through to a default behaviour that would later become a
// compatibility obligation.
func TestApp_UnknownSubOpAndMissingArgsRefuseWithUsage(t *testing.T) {
	f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)

	if _, err := cmdApp(f.sh, []string{"frobnicate"}); err == nil {
		t.Error("an unknown sub-op was accepted; the verb surface is public and an accidental " +
			"default becomes a compatibility obligation")
	}
	if _, err := cmdApp(f.sh, []string{"show", f.publisher}); err == nil {
		t.Error("`app show` with no id was accepted")
	}
	if _, err := cmdApp(f.sh, []string{"payload", f.publisher, "probe-app", "-nonesuch", "x"}); err == nil {
		t.Error("an unknown flag was accepted; splitFlags refuses by design and the verb must not " +
			"swallow that")
	}
	// `app` with no args is help, not an error — a bare verb printing usage is
	// the shell's own convention.
	if res, err := cmdApp(f.sh, nil); err != nil || !strings.Contains(res.Message, "usage") {
		t.Errorf("bare `app` should print usage, got (%+v, %v)", res, err)
	}
}

// TestApp_ShowRefusesAnIDTheCatalogDoesNotList.
//
// And the refusal says the thing a person needs: absence from a catalog is not
// erasure (R2/R11), so the release may still be fetchable by hash. A bare "not
// found" would teach the wrong model of the system.
func TestApp_ShowRefusesAnIDTheCatalogDoesNotList(t *testing.T) {
	f := newAppFixture(t, entitysdk.PayloadKindWebDocument, nil)
	_, err := AppShow(context.Background(), f.ap, f.publisher, "no-such-app")
	if err == nil {
		t.Fatal("expected a refusal for an id the catalog does not list")
	}
	if !strings.Contains(err.Error(), "unlisting") && !strings.Contains(err.Error(), "not erasure") {
		t.Errorf("the refusal does not mention that unlisting is not erasure, so a reader learns "+
			"the wrong model of what a catalog absence means: %v", err)
	}
}
