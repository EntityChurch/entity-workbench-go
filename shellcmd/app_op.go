package shellcmd

// Verb-ops for the application exchange plane — the renderer-neutral half of
// the `app` verb.
//
// Per `GUIDE-SHELL-FRAMING.md` §8.1 these take `*entitysdk.AppPeer` plus typed
// inputs and never a `*Shell`, so the GUI's bridge can drive the same code the
// verb does without going through the CLI parser. Nothing in this file formats
// anything; `cmd_app.go` renders these outcomes.
//
// # What this file adds to the SDK, and what it deliberately does not
//
// `entitysdk/application_read.go` is the exchange plane: decode a catalog,
// hold a release, attribute it (R13), resolve a payload through the declared
// namespace, and audit R7. **This file adds no protocol behaviour.** It
// composes those four into the three questions a person actually asks —
// *what does this publisher list*, *what is this one app and may I trust it*,
// *give me the bytes* — and it keeps the distinctions the SDK fought for
// intact on the way out.
//
// # The distinction this file exists to protect
//
// ⛔ **Attribution is three states, not two, and the third is the one a
// renderer will collapse if it is given the chance.**
//
//	attributed    — the publisher's detached signature over THIS release's
//	                own hash verified against the publisher's key (R13)
//	unattributed  — no signature was reachable at the R13 path
//	failed        — a signature WAS there and did not verify
//
// *Unattributed* and *failed* are not the same fact and must never render the
// same way. `AttributeRelease` already says so in its own error text — *"a
// reader that cannot reach the evidence has not learned the publisher did not
// write one"* — and the value of that sentence is lost the moment a verb-op
// hands a renderer an `Attributed bool`. So [AttributionState] is an enum and
// [AppShowOutcome.Attributed] is a POINTER that is non-nil only in the
// attributed arm: a renderer cannot print the publisher's signature path
// without holding the verified value it came from.
//
// This is the same call `entitysdk` made with `HeldRelease` vs
// `AttributedRelease`, carried one layer out. It is also, not coincidentally,
// the same shape as the three-state watcher readout in
// `workbench/localfiles_permission_probe_test.go`: a surface that cannot say
// *I do not know* will say something false instead.

import (
	"context"
	hexenc "encoding/hex"
	"fmt"
	"sort"
	"strings"

	"go.entitychurch.org/entity-core-go/core/hash"

	"entity-workbench-go/entitysdk"
)

// AttributionState is the R13 outcome for one release. See the package note:
// three states, and the enum exists so the third cannot be dropped.
type AttributionState int

const (
	// AttributionUnattributed — no signature was reachable at the R13 path.
	// **This is not "unsigned."** It is the absence of evidence, which is a
	// claim about this reader and not about the publisher.
	AttributionUnattributed AttributionState = iota
	// AttributionAttributed — verified. [AppShowOutcome.Attributed] is non-nil.
	AttributionAttributed
	// AttributionFailed — a signature was present at the R13 path and did
	// NOT verify. The sharpest of the three and the one worth shouting: it
	// means the bytes and the signature disagree.
	AttributionFailed
)

// AppCatalogOutcome is one publisher's catalog, decoded.
type AppCatalogOutcome struct {
	Publisher string
	// PublisherName is the publisher's CLAIM about itself (R15) and is
	// carried with that word in the field comment so a renderer does not
	// present it as verified.
	PublisherName    string
	ContentNamespace string
	Entries          []entitysdk.CatalogEntry
}

// AppCatalog reads and decodes `publisher`'s catalog.
//
// The entries come back in the order the publisher wrote them. **Not sorted**:
// a catalog is an authored list and the order is the publisher's, which a host
// has no business normalising. `app list` renders them as given.
func AppCatalog(ctx context.Context, ap *entitysdk.AppPeer, publisher string) (AppCatalogOutcome, error) {
	if ap == nil {
		return AppCatalogOutcome{}, fmt.Errorf("AppCatalog: nil AppPeer")
	}
	cat, err := ap.ReadApplicationCatalog(ctx, publisher)
	if err != nil {
		return AppCatalogOutcome{}, err
	}
	return AppCatalogOutcome{
		Publisher:        cat.Publisher,
		PublisherName:    cat.Data.PublisherName,
		ContentNamespace: cat.Data.ContentNamespace,
		Entries:          cat.Data.Entries,
	}, nil
}

// AppShowOutcome is everything knowable about one listed app without running
// it or fetching its payload.
type AppShowOutcome struct {
	Publisher string
	ID        string

	// Entry is the catalog row. Its display fields are the publisher's
	// convenience copies and the RELEASE wins over them (R3) — see
	// [AppShowOutcome.Disagreements].
	Entry entitysdk.CatalogEntry
	// Release is the held release: bytes at the right address, hash-checked
	// against the hex segment of its own path (R2/APP-11).
	Release entitysdk.HeldRelease

	// Attribution is the R13 state. Three values; see [AttributionState].
	Attribution AttributionState
	// Attributed is non-nil IF AND ONLY IF Attribution == AttributionAttributed.
	Attributed *entitysdk.AttributedRelease
	// AttributionDetail is the reason, for the two non-attributed states. It
	// is the SDK's own error text, which already distinguishes unreachable
	// from invalid — not re-worded here, because re-wording a normative
	// distinction is how it gets lost.
	AttributionDetail string

	// RunRefusal is nil if this build would run the release, and otherwise
	// the reason it will not. On the default build it is always non-nil —
	// see [HostRunnableKinds]. **A refusal here is not a rejection of the
	// release** (R4); the release is held and served regardless.
	RunRefusal error
	// UnknownRequirements are the §5.1 `requires` entries this host does not
	// understand AS WORDS, which R4 keeps separate from entries it
	// understands and will not meet.
	UnknownRequirements []string

	// Disagreements are the fields where the catalog row and the release
	// differ. R3 makes the release authoritative, so these are the
	// publisher's catalog being stale or wrong about its own app — APP-2's
	// substance, and a thing a person should be told rather than silently
	// resolved in their favour.
	Disagreements []string
}

// AppShow resolves one app from a publisher's catalog all the way to its
// attribution state and this host's run posture.
//
// Order matters and is the draft's: list, hold, attribute, decide about
// running. Attribution is attempted for every shown release because `app show`
// is a presentation surface and R13 requires verification before presenting
// one as attributed — the alternative, attributing lazily, is how a listing
// ends up rendering an unverified release with a checkmark.
func AppShow(ctx context.Context, ap *entitysdk.AppPeer, publisher, id string) (AppShowOutcome, error) {
	if ap == nil {
		return AppShowOutcome{}, fmt.Errorf("AppShow: nil AppPeer")
	}
	cat, err := ap.ReadApplicationCatalog(ctx, publisher)
	if err != nil {
		return AppShowOutcome{}, err
	}

	entry, found := findCatalogEntry(cat.Data.Entries, id)
	if !found {
		return AppShowOutcome{}, fmt.Errorf(
			"%s lists no app with id %q — `app list %s` shows what it does list. "+
				"Note that an app absent from the catalog may still be fetchable by release hash: "+
				"R2/R11 make unlisting not erasure",
			publisher, id, publisher)
	}

	held, err := ap.ReadApplicationRelease(ctx, publisher, id, entry.Release)
	if err != nil {
		return AppShowOutcome{}, err
	}

	out := AppShowOutcome{
		Publisher:           publisher,
		ID:                  id,
		Entry:               entry,
		Release:             held,
		RunRefusal:          held.Data.RunRefusal(HostRunnableKinds(), HostProvidedCapabilities()),
		UnknownRequirements: held.Data.UnknownRequirements(),
		Disagreements:       catalogReleaseDisagreements(entry, held.Data),
	}

	attributed, aerr := ap.AttributeRelease(ctx, held)
	switch {
	case aerr == nil:
		out.Attribution = AttributionAttributed
		out.Attributed = &attributed
	case entitysdk.CodeOf(aerr) == "unattributed_release":
		// No signature reachable. Distinct from a signature that failed, and
		// the SDK is the thing that knows the difference — matched on the
		// code rather than on the message, because a message is prose.
		out.Attribution = AttributionUnattributed
		out.AttributionDetail = aerr.Error()
	default:
		out.Attribution = AttributionFailed
		out.AttributionDetail = aerr.Error()
	}
	return out, nil
}

// findCatalogEntry returns the row for id.
//
// ⚠ **First match wins, and that is only safe because we refuse duplicate ids
// at decode.** `CatalogData.Validate` rejects a catalog listing one `id`
// twice — a refusal that is OURS and not the draft's (filed with arch as
// `A-48`, since §2.4 carries no uniqueness constraint). If that refusal is
// ever relaxed because arch rules duplicates legal, this function becomes a
// silent coin-flip between two rows and must be revisited at the same time.
func findCatalogEntry(entries []entitysdk.CatalogEntry, id string) (entitysdk.CatalogEntry, bool) {
	for _, e := range entries {
		if e.ID == id {
			return e, true
		}
	}
	return entitysdk.CatalogEntry{}, false
}

// catalogReleaseDisagreements reports where the catalog's display copies
// differ from the release they point at (R3).
//
// Only fields the catalog actually SET are compared: an omitted `name` in the
// row is the publisher declining to duplicate, not a disagreement with the
// release. Comparing against an empty string would report every minimal
// catalog as inconsistent, which is the sort of false positive that teaches
// people to ignore the whole report.
func catalogReleaseDisagreements(entry entitysdk.CatalogEntry, rel entitysdk.ReleaseData) []string {
	var out []string
	if entry.Name != "" && entry.Name != rel.Name {
		out = append(out, fmt.Sprintf("name: catalog says %q, release says %q", entry.Name, rel.Name))
	}
	if entry.Glyph != "" && entry.Glyph != rel.Glyph {
		out = append(out, fmt.Sprintf("glyph: catalog says %q, release says %q", entry.Glyph, rel.Glyph))
	}
	if entry.Description != "" && entry.Description != rel.Description {
		out = append(out, fmt.Sprintf("description: catalog and release differ (%d vs %d bytes)",
			len(entry.Description), len(rel.Description)))
	}
	return out
}

// AppPayloadOutcome is a resolved payload.
type AppPayloadOutcome struct {
	Publisher string
	ID        string
	Release   hash.Hash
	// PayloadKind is carried so a caller writing bytes to a file knows what
	// it has. A host that resolves a payload it cannot run still knows what
	// kind it is — that is the whole of R4's exchange half.
	PayloadKind string
	Payload     entitysdk.PayloadBlob
	// RunRefusal is why this build will not execute what it just resolved,
	// or nil. Reported alongside the bytes on purpose: resolving and running
	// are different acts and a surface that resolves silently invites the
	// reading that it ran.
	RunRefusal error
}

// AppPayload resolves a listed app's payload blob through the content
// namespace the catalog declares (§3's live road).
//
// ⚠ **This does not run anything and cannot be made to.** It fetches bytes and
// reports what kind they are. The `RunRefusal` travelling with the result is
// the honest half of that.
func AppPayload(ctx context.Context, ap *entitysdk.AppPeer, publisher, id string) (AppPayloadOutcome, error) {
	if ap == nil {
		return AppPayloadOutcome{}, fmt.Errorf("AppPayload: nil AppPeer")
	}
	cat, err := ap.ReadApplicationCatalog(ctx, publisher)
	if err != nil {
		return AppPayloadOutcome{}, err
	}
	entry, found := findCatalogEntry(cat.Data.Entries, id)
	if !found {
		return AppPayloadOutcome{}, fmt.Errorf("%s lists no app with id %q", publisher, id)
	}
	held, err := ap.ReadApplicationRelease(ctx, publisher, id, entry.Release)
	if err != nil {
		return AppPayloadOutcome{}, err
	}
	blob, err := ap.ResolveApplicationPayload(ctx, cat, held)
	if err != nil {
		return AppPayloadOutcome{}, err
	}
	return AppPayloadOutcome{
		Publisher:   publisher,
		ID:          id,
		Release:     held.Entity.ContentHash,
		PayloadKind: held.Data.PayloadKind,
		Payload:     blob,
		RunRefusal:  held.Data.RunRefusal(HostRunnableKinds(), HostProvidedCapabilities()),
	}, nil
}

// AppAuditOutcome is the R7 self-audit.
type AppAuditOutcome struct {
	PeerID string
	// SelfListed are the paths this peer has bound under its OWN
	// `app/application/` namespace. R7 makes a non-empty list after fetching
	// someone else's app a VIOLATION, not a cache.
	SelfListed []string
	// Note carries the half of R7 this audit cannot check, so a caller
	// cannot quote the empty list as covering more than it does.
	Note string
}

// AppAudit runs the R7 self-audit: has this host become a silent distributor
// of someone else's app?
//
// ⛔ **R7 is a refusal implemented by NOT writing code, and that is exactly
// why it needs a surface.** A prohibition satisfied by absence is
// indistinguishable from one nobody thought about, right up until the commit
// that adds a convenience write. This verb is how that commit gets caught.
//
// ⚠ It covers one of R7's two arms. The other — that this host's own
// published content namespace does not carry the publisher's blobs — cannot be
// demonstrated on a content store that answers by hash regardless of namespace
// (§11: *until it can refuse, holding and serving look the same*). The Note
// field says so, and a caller must not report this as full R7 coverage.
func AppAudit(ap *entitysdk.AppPeer) (AppAuditOutcome, error) {
	if ap == nil {
		return AppAuditOutcome{}, fmt.Errorf("AppAudit: nil AppPeer")
	}
	entries, err := ap.SelfListedApplications()
	if err != nil {
		return AppAuditOutcome{}, err
	}
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.Path)
	}
	sort.Strings(paths)
	return AppAuditOutcome{
		PeerID:     ap.PeerID(),
		SelfListed: paths,
		Note: "this covers R7's local arm only — that this peer lists nothing of another " +
			"publisher's under its own app/application/ namespace. The other arm, that this " +
			"peer's published content namespace does not carry the publisher's blobs, cannot be " +
			"demonstrated on a content store that answers by hash regardless of namespace (§11)",
	}, nil
}

// releaseHex is the FULL hex of a release hash — the exact segment §3 puts in
// the release path, so what this prints is an address an operator can use.
//
// `hash.Hash.String()` is deliberately not used for this: the path segment is
// `hex(release.Bytes())` with the format byte included (core §3.5), and a
// display form that differs from the path form by even a prefix sends the
// reader looking for a path that does not exist.
//
// ⚠ A truncated hash is never accepted as INPUT anywhere in this verb — `app`
// takes an `id`. Accepting a prefix would mean resolving it, and a prefix that
// happens to resolve names different bytes than the one the operator read.
// `shortHash` (cmd_role.go) is for listings only.
func releaseHex(h hash.Hash) string {
	return hexenc.EncodeToString(h.Bytes())
}

// joinNonEmpty is a small display helper kept here rather than in the renderer
// so both the shell and a future bridge format a requires-list identically.
func joinNonEmpty(in []string, sep string) string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, sep)
}
