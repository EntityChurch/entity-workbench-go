// Go unit tier (`TESTING-STRATEGY.md` §1) — the `APP-CONVENTION-APPLICATION`
// exchange plane's vocabulary, with no peer and no network.
//
// **Each test names the conformance case it drives**, from DRAFT 3 §9. Four of
// them (`APP-4`, `APP-10`, `APP-12`, `APP-14`) are reachable from a data
// model alone; `APP-11` is reachable because the release path carries the hash;
// `APP-21` is **half** of a two-host check and the vector below is this seat's
// contribution to it. `APP-8` and `APP-17` need two hosts and are not here —
// claiming them at this tier is the overclaim the strategy doc exists to stop.
//
// **Every refusal test has its anti-vacuity arm**, because the cheapest way to
// satisfy a `[MUST] refuse` is to refuse everything.
package entitysdk

import (
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"

	"go.entitychurch.org/entity-core-go/core/hash"
)

// mustHash is a distinct content hash per label. The label is CBOR-encoded
// first because `hash.Compute` hashes an entity's `{type, data}` and `data`
// must be valid CBOR — a raw string is not.
func mustHash(t *testing.T, s string) hash.Hash {
	t.Helper()
	data, err := cbor.Marshal(s)
	if err != nil {
		t.Fatalf("encode %q: %v", s, err)
	}
	h, err := hash.Compute("test/blob", data)
	if err != nil {
		t.Fatalf("compute hash: %v", err)
	}
	return h
}

// goodRelease is the control: a well-formed release carrying nothing
// optional. Every refusal arm below mutates exactly one thing from it, so a
// failure names the field rather than the fixture.
func goodRelease(t *testing.T) ReleaseData {
	t.Helper()
	return ReleaseData{
		Publisher:   "2K42FX8pASWDrXaAVsGXMNJbAkCVBuVwXf4RuwFNnmyYis",
		ID:          "calculator",
		Version:     "1.0.0",
		Name:        "Calculator",
		PayloadKind: PayloadKindWebDocument,
		Payload:     mustHash(t, "payload bytes"),
	}
}

// APP-4 — a release with an unknown `payload_kind`: **held and shown**,
// distinguished from rejected-as-malformed and from run.
//
// ⭐ **This is the case the draft says only a host that cannot run
// `web-document` can perform** (§11), and it is the reason this seat is worth
// having in the fold. The discrimination is three-way and the test asserts all
// three legs, because a host that collapses *unknown kind* into *malformed*
// passes any two-way version of this check.
func TestAPP4_UnknownPayloadKindIsHeldNotRejected(t *testing.T) {
	rel := goodRelease(t)
	rel.PayloadKind = "quantum-hologram"

	// Leg 1 — NOT malformed. R4: a host [MUST NOT] reject a release because
	// its payload_kind is unknown.
	if err := rel.Validate(); err != nil {
		t.Fatalf("an unknown payload_kind made the release MALFORMED, which R4 forbids in as many "+
			"words — the release is held and shown: %v", err)
	}

	// Leg 2 — and it round-trips, which is what *held* means: a holder keeps
	// the bytes and can serve them onward.
	ent, err := rel.ToEntity()
	if err != nil {
		t.Fatalf("encode a release of an unknown kind: %v", err)
	}
	back, err := ReleaseFromEntity(ent)
	if err != nil {
		t.Fatalf("a held release of an unknown kind must decode again: %v", err)
	}
	if back.PayloadKind != "quantum-hologram" {
		t.Errorf("held release reports kind %q, want the publisher's %q — a holder that normalises an "+
			"unknown kind has edited what it serves onward", back.PayloadKind, "quantum-hologram")
	}

	// Leg 3 — NOT run. This host runs no kinds at all, so the refusal names
	// the kind rather than a requirement.
	err = rel.RunRefusal(nil, nil)
	if err == nil {
		t.Fatal("a release of an unknown payload_kind was runnable; R4 says a host [MUST NOT] run it")
	}
	if code := CodeOf(err); code != "payload_kind_not_runnable" {
		t.Errorf("refusal code %q, want payload_kind_not_runnable — the code is what tells a person "+
			"`held, not run` from `malformed`", code)
	}

	// Anti-vacuity: the SAME host refuses a kind it does run for a different
	// reason, so leg 3 is not just "refuses everything".
	if err := goodRelease(t).RunRefusal([]string{PayloadKindWebDocument}, nil); err != nil {
		t.Errorf("a host that runs web-document refused a plain web-document release: %v", err)
	}
}

// APP-12 — a release with an unknown `requires` entry: **not run**, from run.
//
// And the arm that is not in the case table but is the half that bites: a
// requirement this host UNDERSTANDS and will not provide must also refuse, and
// with a different code. `requires` fails closed on both.
func TestAPP12_RequiresFailsClosedBothWays(t *testing.T) {
	runnable := []string{PayloadKindWebDocument}

	unknown := goodRelease(t)
	unknown.Requires = []string{"telepathy"}
	err := unknown.RunRefusal(runnable, []string{RequiresEval, RequiresWasm, RequiresWorker})
	if err == nil {
		t.Fatal("a release requiring an unknown capability was runnable even with every KNOWN " +
			"requirement provided; R4 fails closed")
	}
	if code := CodeOf(err); code != "requirement_unknown" {
		t.Errorf("refusal code %q, want requirement_unknown", code)
	}
	if got := unknown.UnknownRequirements(); len(got) != 1 || got[0] != "telepathy" {
		t.Errorf("UnknownRequirements() = %v, want [telepathy] — a host SHOULD be able to tell a "+
			"person what it has never heard of without deciding whether it would run it", got)
	}

	known := goodRelease(t)
	known.Requires = []string{RequiresEval}
	err = known.RunRefusal(runnable, nil)
	if err == nil {
		t.Fatal("a release requiring `eval` ran on a host providing nothing; R5 forbids providing an " +
			"entry the release did not list, and R4 forbids running one the host will not meet")
	}
	if code := CodeOf(err); code != "requirement_not_met" {
		t.Errorf("refusal code %q, want requirement_not_met — `understood and refused` is a different "+
			"report to a publisher than `never heard of`", code)
	}
	if got := known.UnknownRequirements(); len(got) != 0 {
		t.Errorf("UnknownRequirements() = %v on a release requiring only known words, want none", got)
	}

	// Anti-vacuity: a provided requirement runs.
	if err := known.RunRefusal(runnable, []string{RequiresEval}); err != nil {
		t.Errorf("a host providing `eval` refused a release requiring exactly it: %v", err)
	}
}

// APP-10 — R9's two arms: a `"publisher"` dataset without an index and a
// `"source"` dataset with one are **both** refused as publisher errors.
//
// ⚠ **The second arm is the one an implementation gets wrong**, because it is
// a refusal of something PRESENT rather than a check for something missing,
// and a validator written from the first arm alone passes it.
func TestAPP10_DatasetSupplierAndIndexAreSymmetric(t *testing.T) {
	idx := mustHash(t, "an index")

	missing := goodRelease(t)
	missing.Datasets = []Dataset{{Name: "stations", Supplier: DatasetSupplierPublisher}}
	if err := missing.Validate(); err == nil {
		t.Error("a `publisher` dataset with no index was accepted; R9 REQUIRES one and without it the " +
			"release names data no reader can fetch")
	}

	for _, supplier := range []string{DatasetSupplierSource, DatasetSupplierPerson} {
		extra := goodRelease(t)
		extra.Datasets = []Dataset{{Name: "stations", Supplier: supplier, Index: &idx}}
		if err := extra.Validate(); err == nil {
			t.Errorf("a %q dataset carrying an index was accepted; R9 forbids it, because an index "+
				"there asserts the publisher supplied data it did not", supplier)
		}
	}

	unknown := goodRelease(t)
	unknown.Datasets = []Dataset{{Name: "stations", Supplier: "the-neighbours", Index: &idx}}
	if err := unknown.Validate(); err == nil {
		t.Error("a dataset with an unrecognised supplier was accepted; the supplier field is what " +
			"keeps `who published this data` answerable")
	}

	// Anti-vacuity, both legal shapes.
	ok := goodRelease(t)
	ok.Datasets = []Dataset{
		{Name: "stations", Supplier: DatasetSupplierPublisher, Index: &idx, Bytes: 10, RawBytes: 40},
		{Name: "my-tracks", Supplier: DatasetSupplierPerson},
	}
	if err := ok.Validate(); err != nil {
		t.Errorf("both legal dataset shapes were refused: %v", err)
	}
}

// APP-14 — a release whose payload is inline bytes instead of a hash:
// refused, from run.
//
// ⛔ **And the honest limit of this check, measured here rather than assumed.**
// `payload` decodes through `hash.Hash`, which refuses a byte string whose
// leading format code and length are not a real hash — so the common inline
// shapes (text, a map, an arbitrary blob) are refused at DECODE. What no
// reader can detect is a payload that happens to be a well-formed hash
// encoding: it is a hash, to every implementation, and the case is
// indistinguishable by construction rather than by anyone's oversight.
// APP-14's discriminator is therefore weaker than it reads, and that is a
// finding for the draft, not a gap in this code.
func TestAPP14_InlinePayloadIsRefused(t *testing.T) {
	zero := goodRelease(t)
	zero.Payload = hash.Hash{}
	if err := zero.Validate(); err == nil {
		t.Error("a release with no payload hash was accepted; R3 makes the payload a content-hash")
	}

	// The decode arm: a release whose `payload` is a text string rather than
	// a hash. Hand-encoded, because this struct cannot express it.
	raw := map[string]any{
		"publisher":    "2K42FX8pASWDrXaAVsGXMNJbAkCVBuVwXf4RuwFNnmyYis",
		"id":           "calculator",
		"version":      "1.0.0",
		"name":         "Calculator",
		"payload_kind": PayloadKindWebDocument,
		"payload":      "<!doctype html><title>inline</title>",
	}
	ent, err := encodeAsEntity(TypeApplicationRelease, raw)
	if err != nil {
		t.Fatalf("hand-encode a release with an inline payload: %v", err)
	}
	if _, err := ReleaseFromEntity(ent); err == nil {
		t.Error("a release whose payload is an inline document was decoded as a release; R3 makes the " +
			"payload a hash, and an inline payload exceeds a frame and defeats dedup")
	}

	// Anti-vacuity: the control decodes.
	good, err := goodRelease(t).ToEntity()
	if err != nil {
		t.Fatalf("encode the control release: %v", err)
	}
	if _, err := ReleaseFromEntity(good); err != nil {
		t.Errorf("the control release did not decode: %v", err)
	}
}

// APP-11 — a publisher rebinding different bytes at an existing release path
// is **detected**, from accepted.
//
// The mechanism is §3's path, not a rule anyone has to remember: the hex
// segment IS the release's own hash, so bytes that do not hash to it are at
// the wrong address. This test pins that the key we author is the key a
// detector checks against.
func TestAPP11_ReleasePathCarriesItsOwnHash(t *testing.T) {
	rel := goodRelease(t)
	ent, err := rel.ToEntity()
	if err != nil {
		t.Fatalf("encode release: %v", err)
	}

	key := ApplicationReleaseKey(rel.ID, ent.ContentHash)
	if !strings.HasPrefix(key, ApplicationReleasePrefix+"calculator/") {
		t.Errorf("release key %q is not under %q", key, ApplicationReleasePrefix+"calculator/")
	}

	// A different release — one byte of version changed — must not land at
	// the same key. That is the whole of R2's detectability.
	other := rel
	other.Version = "1.0.1"
	otherEnt, err := other.ToEntity()
	if err != nil {
		t.Fatalf("encode the second release: %v", err)
	}
	otherKey := ApplicationReleaseKey(other.ID, otherEnt.ContentHash)
	if otherKey == key {
		t.Error("two different releases of one app share a path; R2's detectability depends on the hex " +
			"segment being the release's own hash")
	}

	// And the peer-qualified form is the bare key with a peer in front —
	// pinned because the bare key is the cross-impl comparand and the peer
	// segment is whoever holds the bytes.
	want := "/" + rel.Publisher + "/" + key
	if got := ApplicationReleaseTreePath(rel.Publisher, rel.ID, ent.ContentHash); got != want {
		t.Errorf("tree path %q, want %q", got, want)
	}
}

// APP-21 (half) — R12's key segment for one release, computed by one host.
//
// ⭐ **The draft says outright that the vector is exchanged and pinned by the
// two hosts, not authored in the spec** (§9). So this is OUR half, stated so
// `entity-browser-rust` can compute the same inputs and compare: the key is
// `{id}-{h}` where `h` is the first 8 bytes of SHA-256 over the UTF-8 bytes of
// the release's `publisher` field, as the canonical Base58 text.
//
// The vector is in this test rather than in a fixture file because a vector
// nobody runs is a vector nobody notices moving.
func TestAPP21_PrivateStateKeyVector(t *testing.T) {
	const publisher = "2K42FX8pASWDrXaAVsGXMNJbAkCVBuVwXf4RuwFNnmyYis"

	// Computed here, pinned here, and offered to the other host as the
	// comparand. If this value ever changes, every person's saves move with
	// it, so the change is a migration and not an edit.
	const want = "calculator-572dc09057f75ef0"

	if got := PrivateStateKey("calculator", publisher); got != want {
		t.Errorf("R12 key = %q, want %q.\n"+
			"This is APP-21's exchanged vector — if the derivation moved deliberately, the move is a "+
			"migration of every person's private state and goes out as a packet before it lands.",
			got, want)
	}

	// R1/R12's whole purpose: two publishers of the same `id` must not share
	// private state.
	otherPublisher := "2K42FX8pASWDrXaAVsGXMNJbAkCVBuVwXf4RuwFNnmyYiz"
	if PrivateStateKey("calculator", otherPublisher) == want {
		t.Error("two publishers' `calculator` produced one private-state key; that merges one app's " +
			"saves into another's and is the defect R12 exists to prevent")
	}

	// And the key is derived from the publisher STRING, so a caller that
	// re-encodes the peer-id gets a different key. Pinned as a warning to
	// future callers rather than as an assertion about correctness.
	if PrivateStateKey("calculator", strings.ToLower(publisher)) == want {
		t.Error("a lowercased peer-id produced the same key; the derivation is over the canonical " +
			"Base58 text exactly as it appears in the release, and this test exists so a caller " +
			"cannot quietly normalise it")
	}
}

// APP-21, the OTHER half — `entity-browser-rust`'s published vector, run
// against our derivation.
//
// # Provenance, because it is what the rows are worth
//
// The five rows below are **theirs**, copied from
// `ROUTING-2026-11-03-o-entity-workbench-go-THE-HALF-WE-ASKED-YOU-TO-IMPLEMENT-IS-BUILT-AND-APP-21s-VECTOR-IS-PUBLISHED-SO-YOU-HAVE-SOMETHING-TO-COMPARE-AGAINST`
// §1, at their `dev` @ `2b7befb7` — produced by `apps::identity::state_key_segment`
// and gated their side as `the_published_vector`. They computed them in
// Python first and then asserted them against their Rust, which is why the
// table is evidence rather than a transcript of one implementation's
// output.
//
// ⭐ **This is the comparand the test above could not be.** That one pins a
// value this seat computed, so it can only catch US moving. These rows were
// authored by the other implementation before reading ours, so agreement
// here is two code bases meeting on a derivation neither took from the
// other — the thing `APP-21` is actually for. Per [ADR-0012] it is **not**
// cohort-consistent and not independent convergence on the *rule* (the rule
// is written down in one draft); it is independent agreement on the
// **encoding of it**, which is where two implementations diverge in
// practice.
//
// ⚠ Rows 3 and 4 are the vector's point and are not padding: one `id` under
// two publishers must give two segments (R1). An implementation that hashed
// `{publisher}{id}` together, or hashed the `id`, passes neither.
// ⚠ Row 5's publisher is the empty string — not a valid release, included
// because the function is total and the empty-input hash is the one every
// implementation can get wrong in the same plausible way.
// ⚠ `h` is 8 BYTES rendered as 16 hex characters, never 8.
func TestAPP21_TheirPublishedVectorAgreesWithOurs(t *testing.T) {
	rows := []struct{ publisher, id, want string }{
		{"zPeerPublisher", "weather", "weather-7134ddd70ee835ee"},
		{"zPeerPublisher", "chess", "chess-7134ddd70ee835ee"},
		{"2KOurs", "calc", "calc-03866f60d91aff7c"},
		{"2KTheirs", "calc", "calc-adcededfab5970f2"},
		{"", "x", "x-e3b0c44298fc1c14"},
	}

	for _, r := range rows {
		if got := PrivateStateKey(r.id, r.publisher); got != r.want {
			t.Errorf("PrivateStateKey(%q, %q) = %q, want %q (entity-browser-rust's "+
				"published APP-21 vector).\nIf our derivation is the one that moved, this "+
				"is a migration of every person's private state. If theirs did, it is a "+
				"finding they asked for — route it rather than matching them.",
				r.id, r.publisher, got, r.want)
		}
	}

	// ANTI-VACUITY. Rows 1 and 2 share a publisher, rows 3 and 4 share an
	// `id`: a table that agreed on every row because every row produced the
	// same string would pass the loop above. So assert the two
	// discriminations the vector exists to make.
	if rows[0].want[len("weather-"):] != rows[1].want[len("chess-"):] {
		t.Error("rows 1 and 2 share a publisher and should share the hash half; the " +
			"table has been edited into something that no longer discriminates")
	}
	if PrivateStateKey("calc", "2KOurs") == PrivateStateKey("calc", "2KTheirs") {
		t.Error("one `id` under two publishers produced one key — R1's whole point, and " +
			"the arm that catches a derivation over the `id` alone")
	}
}

// §2.5 — the adoption record's two reference tags are not interchangeable.
//
// `app` is a PIN and `source` is LIVE. A live `app` would let the publisher
// move an adoption to different bytes underneath the person; a pinned `source`
// would freeze the catalog at adoption time.
func TestAdoption_ReferenceTagsAreNotInterchangeable(t *testing.T) {
	const publisher = "2K42FX8pASWDrXaAVsGXMNJbAkCVBuVwXf4RuwFNnmyYis"
	rel := mustHash(t, "the release taken")

	good := AdoptionData{
		App:    PinnedRef(publisher, rel),
		ID:     "calculator",
		Source: LiveRef(publisher, ApplicationCatalogPath, hash.Hash{}),
	}
	if err := good.Validate(); err != nil {
		t.Fatalf("the legal adoption shape was refused: %v", err)
	}
	if _, err := good.ToEntity(); err != nil {
		t.Fatalf("encode adoption: %v", err)
	}

	swappedApp := good
	swappedApp.App = LiveRef(publisher, ApplicationCatalogPath, hash.Hash{})
	if err := swappedApp.Validate(); err == nil {
		t.Error("an adoption with a LIVE `app` was accepted; §2.5 pins the release taken, and a live " +
			"one lets a publisher move an adoption to different bytes under the person")
	}

	swappedSource := good
	swappedSource.Source = PinnedRef(publisher, rel)
	if err := swappedSource.Validate(); err == nil {
		t.Error("an adoption with a PINNED `source` was accepted; §2.5 makes it the catalog's address, " +
			"and pinning it means the person never sees another release")
	}
}

// §2.3 — dataset index keys, and the segments a host must never be handed.
func TestDatasetIndex_KeyRules(t *testing.T) {
	blob := mustHash(t, "a blob")

	for _, bad := range []string{"", "/leading", "a//b", "a/./b", "a/../b", "..", "."} {
		d := DatasetIndexData{Entries: map[string]DatasetIndexEntry{bad: {Bytes: 1, Blob: blob}}}
		if err := d.Validate(); err == nil {
			t.Errorf("dataset index key %q was accepted; §2.3 forbids an empty, `.` or `..` segment "+
				"and a leading `/`, because a host resolving a key against a disk must never be "+
				"handed one that climbs out", bad)
		}
	}

	// Anti-vacuity: ordinary keys pass, including ones with dots inside a
	// segment — `..` is a SEGMENT rule, and a validator written with
	// `strings.Contains` refuses `my..file` and reads as stricter when it is
	// merely wrong.
	ok := DatasetIndexData{
		Keys: 2,
		Entries: map[string]DatasetIndexEntry{
			"stations/bbc-r4": {Bytes: 12, Blob: blob},
			"tracks/my..file": {Bytes: 34, RawBytes: 90, Blob: blob},
		},
	}
	if err := ok.Validate(); err != nil {
		t.Errorf("ordinary dataset keys were refused: %v", err)
	}
	if _, err := ok.ToEntity(); err != nil {
		t.Fatalf("encode dataset index: %v", err)
	}
}

// §2.4 / R3 — a catalog's own shape, and the duplicate-id refusal this
// implementation added beyond DRAFT 3.
//
// ⚠ **The duplicate refusal is OURS, not the draft's.** DRAFT 3 does not
// forbid two rows for one `id`; we refuse it because `{publisher, id}` is the
// app identity (R1), so two rows name one app and neither is *the current
// release*. Recorded as a measurement, and routed as an ask rather than
// presented as a rule.
func TestCatalog_ShapeAndTheDuplicateIDIsDroppedPerID(t *testing.T) {
	relA := mustHash(t, "release A")
	relB := mustHash(t, "release B")

	good := CatalogData{
		ContentNamespace: "system/content/apps",
		PublisherName:    "Acme",
		Entries: []CatalogEntry{
			{ID: "calculator", Release: relA, Name: "Calculator"},
			{ID: "notes", Release: relB},
		},
	}
	if err := good.Validate(); err != nil {
		t.Fatalf("the legal catalog shape was refused: %v", err)
	}
	ent, err := good.ToEntity()
	if err != nil {
		t.Fatalf("encode catalog: %v", err)
	}
	back, err := CatalogFromEntity(ent)
	if err != nil {
		t.Fatalf("decode catalog: %v", err)
	}
	if back.PublisherName != "Acme" {
		t.Errorf("publisher_name round-tripped as %q — R15 keeps it as the publisher's CLAIM, which "+
			"means carrying it verbatim and never presenting it as verified", back.PublisherName)
	}

	noNamespace := good
	noNamespace.ContentNamespace = ""
	if err := noNamespace.Validate(); err == nil {
		t.Error("a catalog with no content_namespace was accepted; §3 makes it where every blob a " +
			"listed release names is bound on the live road")
	}

	zeroRelease := CatalogData{
		ContentNamespace: "system/content/apps",
		Entries:          []CatalogEntry{{ID: "calculator"}},
	}
	if err := zeroRelease.Validate(); err == nil {
		t.Error("a catalog entry naming no release was accepted; R3 makes the entry's release " +
			"authoritative and a zero hash names nothing")
	}

	dup := CatalogData{
		ContentNamespace: "system/content/apps",
		Entries: []CatalogEntry{
			{ID: "calculator", Release: relA},
			{ID: "calculator", Release: relB},
		},
	}
	// ⭐ **DRAFT 4 §2.4 ruled our ask, and the ruling moved the UNIT.** A
	// catalog [MUST NOT] list an `id` twice, and a reader treats a duplicate as
	// a publisher error *for that `id` only*. Our refusal predated the rule and
	// was per-CATALOG: `Validate` returned `400 invalid_catalog`, so one
	// duplicated row took down every other app the publisher listed.
	dup.Entries = append(dup.Entries, CatalogEntry{ID: "notepad", Release: relB})
	if err := dup.Validate(); err != nil {
		t.Errorf("a catalog with one duplicated id was REFUSED WHOLE; §2.4 drops the id, not the "+
			"catalog: %v", err)
	}
	if got := dup.DuplicateIDs(); len(got) != 1 || got[0] != "calculator" {
		t.Errorf("DuplicateIDs = %v, want [calculator]", got)
	}
	usable := dup.UsableEntries()
	if len(usable) != 1 || usable[0].ID != "notepad" {
		t.Errorf("UsableEntries = %+v, want the one unambiguous row (notepad)", usable)
	}
	// Both rows for the duplicated id go. Picking one would be this reader
	// inventing a tie-break §2.4 does not give, and two hosts would invent
	// different ones on the same bytes — which is what the ask was about.
	for _, e := range usable {
		if e.ID == "calculator" {
			t.Error("a duplicated id survived in UsableEntries; neither row is `the current release`")
		}
	}
}

// §2.4 / R15 — a catalog with NO `publisher_name`, which is the shape the only
// other host that can publish is about to serve us.
//
// ⛔ **This arm exists because our population had no instance of it.** Every
// other catalog in these tests sets `publisher_name`, so "we carry it verbatim"
// was measured only in the present case — and `entity-browser-rust` told us
// (their `ROUTING-2026-11-04-h` §2) that **theirs will be absent**: R15 makes
// the field a publisher's claim about itself, their publish command has no flag
// carrying one, and they will not invent a value.
//
// That is the R2 shape again, one field over: *a test population that contains
// no instance of the case cannot find the defect*. A reader that treated absence
// as malformed, or that substituted the peer-id as a display name, would have
// passed everything above and failed on first contact with the only counterpart
// there is.
//
// So: absent is **legal**, it decodes to the zero value, and the reader reports
// *no claim* rather than inventing one. A host MUST NOT present the field as
// verified when present (R15); the honest surface for absent is the same
// surface, empty — never the peer-id wearing a publisher's name.
func TestCatalog_NoPublisherNameIsLegalAndNotSubstituted(t *testing.T) {
	rel := mustHash(t, "release A")

	anonymous := CatalogData{
		ContentNamespace: "system/content/apps",
		// publisher_name deliberately unset — `cbor:"...,omitempty"` means the
		// key is absent on the wire, not present-and-empty.
		Entries: []CatalogEntry{{ID: "calculator", Release: rel, Name: "Calculator"}},
	}
	if err := anonymous.Validate(); err != nil {
		t.Fatalf("a catalog with no publisher_name was refused: %v — R15 makes the field the "+
			"publisher's own claim, so declining to make one is legal and is what the only other "+
			"publishing host in the cohort does", err)
	}

	ent, err := anonymous.ToEntity()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	back, err := CatalogFromEntity(ent)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if back.PublisherName != "" {
		t.Errorf("publisher_name decoded as %q from a catalog that carried none — a reader that "+
			"fills this in has manufactured a publisher's claim about itself, which is exactly what "+
			"R15's MUST NOT covers", back.PublisherName)
	}
	// The entries still work: an absent self-description says nothing about
	// whether the catalog is usable.
	if got := anonymous.UsableEntries(); len(got) != 1 || got[0].ID != "calculator" {
		t.Errorf("UsableEntries = %+v, want the one row; a missing publisher_name must not cost "+
			"the publisher its listing", got)
	}
}

// §6 — the DRAFT 4 request keys, and the asymmetry between an unreadable
// REQUEST and an unknown REQUIREMENT.
//
// ⭐ **This is the pair that is easy to implement backwards.** §6 says a
// request a host cannot read is *not provided*, entry by entry, and never a
// reason to refuse the release. §5.1 says an unknown requirement means *do not
// run* — fails closed. A validator that treats them alike breaks one of them,
// and which one it breaks decides whether an app loses a feature or loses the
// run.
//
// ⛔ **We had it backwards for the request half until DRAFT 4 landed**, and the
// shape of the error is worth naming because it is the attractive one: the
// checks were real §6 shape rules, they were enforced the only way a decoder
// usually can, and enforcing them there made a well-formed release
// `400 invalid_release`. R4's *hold and show* is this seat's whole
// demonstration, so refusing a release over one mount's spelling was the
// failure in the place we are supposed to be the proof against it.
func TestRequests_AnUnreadableRequestDropsOneEntryWhileAnUnknownRequirementRefusesTheRun(t *testing.T) {
	rel := goodRelease(t)
	rel.Requests = &Requests{
		Files:      true,
		Workspace:  true,
		FolderPick: AccessModeRead,
		Mounts:     []Mount{{Name: "music", Mode: AccessModeRead, Suggest: "Music", Why: "to play your library"}},
		Opens:      []Opens{{Media: "audio/flac", Ext: []string{"flac"}, Mode: AccessModeRead}},
	}
	if err := rel.Validate(); err != nil {
		t.Fatalf("a well-formed DRAFT 4 request set made the release invalid: %v", err)
	}
	if drops := rel.Requests.Drops(); len(drops) != 0 {
		t.Errorf("a well-formed request set reported drops: %+v", drops)
	}

	// The requirement side of the same release refuses. Same bytes otherwise.
	withReq := rel
	withReq.Requires = []string{"a-requirement-from-the-future"}
	if err := withReq.RunRefusal([]string{PayloadKindWebDocument}, nil); err == nil {
		t.Error("an unknown REQUIREMENT did not refuse the run; §5.1 fails closed, and this is the " +
			"exact asymmetry with requests that an implementation gets backwards")
	}

	// Every one of these used to be a 400 on the whole release.
	for _, tc := range []struct {
		what  string
		req   Requests
		key   string
		which string
	}{
		{"a mode this host cannot read", Requests{
			Mounts: []Mount{{Name: "music", Mode: "readwrite"}}}, "mounts", "music"},
		{"a slot name that is not a slot name", Requests{
			Mounts: []Mount{{Name: "My Music", Mode: AccessModeRead}}}, "mounts", `#0 "My Music"`},
		{"a suggest that is a PATH", Requests{
			Mounts: []Mount{{Name: "music", Mode: AccessModeRead, Suggest: "/home/me/Music"}}}, "mounts", "music"},
		{"an opens entry with neither media nor ext", Requests{
			Opens: []Opens{{Mode: AccessModeRead}}}, "opens", "#0"},
		{"a folder_pick mode out of vocabulary", Requests{
			FolderPick: "readwrite"}, "folder_pick", "readwrite"},
	} {
		held := goodRelease(t)
		held.Requests = &tc.req
		if err := held.Validate(); err != nil {
			t.Errorf("%s REFUSED THE RELEASE: %v", tc.what, err)
			continue
		}
		drops := tc.req.Drops()
		if len(drops) != 1 || drops[0].Key != tc.key || drops[0].Which != tc.which {
			t.Errorf("%s: drops = %+v, want one on %s/%s", tc.what, drops, tc.key, tc.which)
			continue
		}
		if drops[0].Why == "" {
			t.Errorf("%s: the drop carries no reason, and §6 requires the host to say why", tc.what)
		}
	}

	// Never narrowed: an unreadable mode loses the mount, it does not become
	// `read`. This is the repair an implementer reaches for, and it grants
	// what the person was never asked for.
	unreadable := Requests{Mounts: []Mount{
		{Name: "music", Mode: "readwrite"},
		{Name: "photos", Mode: AccessModeRead},
	}}
	provided := unreadable.Provided()
	if len(provided.Mounts) != 1 || provided.Mounts[0].Name != "photos" {
		t.Fatalf("Provided().Mounts = %+v, want only the readable one", provided.Mounts)
	}
	for _, m := range provided.Mounts {
		if m.Name == "music" {
			t.Errorf("the unreadable mount was provided as mode %q — §6 forbids narrowing it", m.Mode)
		}
	}
}

// §6.3 — a file matches an opens entry by EXTENSION or by media type, and
// `media` is optional.
//
// This is the review item of ours arch adopted: an app that opens `.m3u`
// playlists can declare that by extension alone rather than inventing a media
// type, because an extension is what a file carries and what a person sees
// while a media type is usually the host's guess from the extension — so a
// guessed declaration differs between two hosts on identical bytes.
func TestOpens_MatchesByExtensionOrMediaAndMediaIsOptional(t *testing.T) {
	extOnly := Opens{Ext: []string{"m3u", ".M3U8"}, Mode: AccessModeRead}
	if drops := (Requests{Opens: []Opens{extOnly}}).Drops(); len(drops) != 0 {
		t.Fatalf("an ext-only entry was dropped; DRAFT 4 makes `media` optional: %+v", drops)
	}
	for _, ext := range []string{"m3u", ".m3u", "M3U", "m3u8"} {
		if !extOnly.Matches(ext, "") {
			t.Errorf("%q did not match; extensions compare without the leading dot and without "+
				"regard to case", ext)
		}
	}
	if extOnly.Matches("mp3", "audio/mpeg") {
		t.Error("an unrelated file matched an ext-only entry")
	}

	wildcard := Opens{Media: "audio/*", Mode: AccessModeRead}
	if !wildcard.Matches("", "audio/flac") {
		t.Error("`audio/*` did not match `audio/flac`; a type/* media type matches every subtype")
	}
	if wildcard.Matches("", "video/mp4") {
		t.Error("`audio/*` matched a video media type")
	}
	if wildcard.Matches("flac", "") {
		t.Error("a media-only entry matched on extension alone — it carries no `ext` to match")
	}
}

// The type tag is checked on every decode, and the four types do not accept
// each other's bytes.
//
// §2 makes the tag the contract: an entity at a release's path whose tag says
// otherwise is not a release that moved, it is a different thing at that
// address.
func TestApplication_TypeTagsAreCheckedOnDecode(t *testing.T) {
	rel, err := goodRelease(t).ToEntity()
	if err != nil {
		t.Fatalf("encode release: %v", err)
	}
	if _, err := CatalogFromEntity(rel); err == nil {
		t.Error("a release decoded as a catalog")
	}
	if _, err := AdoptionFromEntity(rel); err == nil {
		t.Error("a release decoded as an adoption record")
	}
	if _, err := DatasetIndexFromEntity(rel); err == nil {
		t.Error("a release decoded as a dataset index")
	}
	if rel.Type != TypeApplicationRelease {
		t.Errorf("release entity carries type %q, want %q", rel.Type, TypeApplicationRelease)
	}
}
