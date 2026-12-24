package shellcmd

import (
	"context"
	"fmt"
	"strings"

	"go.entitychurch.org/entity-core-go/core/hash"

	"entity-workbench-go/entitysdk"
	"entity-workbench-go/entitysdk/publishedroot"
	"entity-workbench-go/publish"
	"entity-workbench-go/workbench"
)

// feed_op.go — posting and reading this peer's own feed, extracted from the
// verb so a panel shares it (AP57).
//
// # WHAT THIS ADDS TO THE SDK, and it is one sentence
//
// `entitysdk.FeedAuthor` writes the convention. What it cannot know is
// **whether anybody can read what it wrote**, because that is three facts it
// has no business holding: is a root published, does its prefix cover the feed,
// and does it still commit to what the tree holds now. All three are invisible
// from inside the act of posting, and all three are the operator's to fix —
// which is AP84's shape exactly, so they are carried in the outcome and
// rendered beside the success line rather than instead of it.
//
// # POSTING IS NOT PUBLISHING, and the gap is silent in both directions
//
// A published root commits to a trie root taken when it was minted. A post
// binds an entry, a signature, a page and a head — **and moves none of them
// into the commitment.** So after a post:
//
//   - a live reader verifying against the published root cannot see the new
//     entry, because the root does not commit to it;
//   - a static reader gets whatever was in the directory at emit time;
//   - and both of those are indistinguishable, from the reader's side, from an
//     author who simply has not posted.
//
// Nothing in the substrate will mention it. `publish.RootNow` is the check, and
// **the binding count is not** — one post rewrites the index head in place,
// which changes no count at all, so a surface comparing counts would report a
// feed as published while serving a stale page set.
//
// **Re-publishing is not done implicitly.** Publishing is signing, and a verb
// that signs as a side effect of another verb is a publisher claiming a release
// it was not asked for — the same argument that keeps `PublishStatus` from
// minting. `post` says the root is behind; the operator runs `publish`.

// FeedPostRequest is one authored post as an operator asked for it.
type FeedPostRequest struct {
	// Text is the body. Carried inline as an embed (EMBED §3.1).
	Text string

	// ReplyTo, when non-zero, is the entry being replied to. The
	// conversation's root is INHERITED from it and never assumed to be it
	// — see entitysdk.FeedAuthor.ReplyTo.
	ReplyTo hash.Hash

	// MediaType is the body's embed media type. Empty means
	// [entitysdk.DefaultPostMediaType].
	//
	// **It is a field rather than a bool because the media type IS the
	// dispatch key** (EMBED §3 — `app/embed/{media_type}`), and a
	// `markdown bool` here would have to be widened the first time a
	// second type is authorable, changing every caller. The verb's flag is
	// the bool; the model's field is the type.
	MediaType string
}

// FeedPostOutcome is what one post did and what it did not.
type FeedPostOutcome struct {
	Entry entitysdk.PostedEntry
	Text  string

	// ReplyTo echoes the entry this one replies to, zero when it is not a
	// reply.
	//
	// Carried so the surface can say what a reply does NOT do. `FEED-R9`
	// is a **MUST NOT** on describing replies as notifying the author
	// absent a delivery grant, and a verb that says nothing at all is one
	// reasonable reading away from the thing the rule exists to prevent:
	// "reply" means notification everywhere else a person has used the
	// word. Inbound delivery is granted, not ambient (§3).
	ReplyTo hash.Hash

	// Reach is the same reading `feed` renders, taken after the post, so
	// the operator sees the consequence in the same breath as the act.
	Reach FeedReach
}

// FeedOutcome is `feed`: this peer's own feed plus who can read it.
type FeedOutcome struct {
	PeerID   string
	Readout  entitysdk.FeedReadout
	Reach    FeedReach
	Problems []string
}

// FeedReach is whether anything this peer posted can be read by anyone else.
//
// Three separate facts, deliberately not collapsed into one boolean: a feed
// that is unpublished, one published under a prefix that does not cover it, and
// one published-and-behind are three different operator actions, and the middle
// one is the quietest — everything looks published and the feed keys are not in
// the root.
type FeedReach struct {
	// Published reports that this peer has a signed root at all.
	Published bool

	// Prefix is what that root commits to.
	Prefix string

	// CoversFeed reports whether Prefix contains `app/feed/`.
	CoversFeed bool

	// Current reports whether the published root still commits to the tree
	// as it stands. False means posted-since-published.
	Current bool

	// RootHash is what is published; RootNow is what a root minted this
	// instant would commit to. Both printed when they differ, because
	// "your root is behind" is a claim an operator should be able to check
	// rather than believe.
	RootHash string
	RootNow  string

	// Public is the `default` policy row, reused from the publish surface
	// so the two verbs cannot describe one row differently.
	Public PublicGrantState

	// SignatureNote is the FEED-R2 attribution caveat — see
	// [ShellWorkspace.attributionNote]. Non-empty means a STATIC reader of
	// this feed cannot attribute a single entry, or can only because the
	// root commits to far more than the feed.
	//
	// EMPTY IS A REAL ANSWER HERE and not an unset field: it means the
	// published root commits to the entries' signatures and to little
	// else, which is `A-38` ruling (D) having been applied.
	SignatureNote string

	// ContentSet is how the live root chose its bindings —
	// [workbench.PublishContentScan] or [workbench.PublishContentFeed].
	//
	// Carried rather than re-read by each surface because it is the fact
	// that decides two others on this struct (Current, SignatureNote), and
	// a surface re-deriving it would be free to derive it differently.
	ContentSet string
}

// FeedPrefix is the tree prefix a feed publish commits to.
//
// Both of this convention's pinned keys and this implementation's entry keys
// live under it: `app/feed/index`, `app/feed/index/{n}` and
// `app/feed/entries/{hex}`. It is NOT the whole story — see SignatureNote.
const FeedPrefix = "app/feed/"

// Post authors one entry into this peer's own feed.
func (ws *ShellWorkspace) Post(ctx context.Context, req FeedPostRequest) (FeedPostOutcome, error) {
	if ws == nil || ws.Local == nil || ws.Local.Peer == nil {
		return FeedPostOutcome{}, fmt.Errorf("post: no local peer")
	}
	author := ws.Local.Peer.Feed()

	post := entitysdk.PostRequest{Text: req.Text, MediaType: req.MediaType}
	if !req.ReplyTo.IsZero() {
		reply, err := author.ReplyTo(req.ReplyTo)
		if err != nil {
			return FeedPostOutcome{}, err
		}
		post.Reply = reply
	}

	entry, err := author.Post(post)
	if err != nil {
		return FeedPostOutcome{}, err
	}
	return FeedPostOutcome{
		Entry:   entry,
		Text:    req.Text,
		ReplyTo: req.ReplyTo,
		Reach:   ws.feedReach(ctx, author),
	}, nil
}

// Feed reads this peer's own feed back. limit 0 means everything.
func (ws *ShellWorkspace) Feed(ctx context.Context, limit int) (FeedOutcome, error) {
	if ws == nil || ws.Local == nil || ws.Local.Peer == nil {
		return FeedOutcome{}, fmt.Errorf("feed: no local peer")
	}
	author := ws.Local.Peer.Feed()
	readout, err := author.Read(limit)
	if err != nil {
		return FeedOutcome{}, err
	}
	out := FeedOutcome{
		PeerID:  ws.Local.Peer.PeerID(),
		Readout: readout,
		Reach:   ws.feedReach(ctx, author),
	}
	out.Problems = feedProblems(out.Readout, out.Reach)
	return out, nil
}

// feedReach answers the three questions the SDK cannot.
//
// It is a READ throughout: it reads the published root, rebuilds the trie over
// the prefix in memory, and reads the policy table. It mints nothing, dials
// nobody and writes nothing, which is what makes it safe on a panel refresh.
func (ws *ShellWorkspace) feedReach(ctx context.Context, author *entitysdk.FeedAuthor) FeedReach {
	ap := ws.Local.Peer
	var out FeedReach

	// How the live root chose its bindings. Read once and used twice — for
	// the staleness re-derivation and for the attribution note — because
	// those two are the same question asked about the same root, and
	// reading it twice is how they come to disagree.
	contentSet := workbench.ReadPublishContentSet(ap.Store())

	pr, err := ap.ReadPublishedRoot(ctx, ap.PeerID())
	if err == nil {
		out.Published = true
		out.Prefix = pr.Data.Prefix
		out.RootHash = pr.Data.RootHash.String()
		out.CoversFeed = prefixCoversFeed(pr.Data.Prefix, ap.PeerID())
		out.ContentSet = contentSet

		// Rebuilt over the PUBLISHED prefix rather than over the feed's —
		// the question is whether the root describes the tree, and the root
		// is the one that chose the prefix.
		//
		// Re-derived with the set the live root was MINTED with, which the
		// root itself does not record (`workbench.ReadPublishContentSet`).
		// Using the wrong one reports "your root is behind" on a root that
		// is exactly current, permanently — a standing false line in a
		// problems list is how an operator learns to skip the list.
		if now, err := publish.RootNow(ap, trimPublishedPrefix(pr.Data.Prefix, ap.PeerID()),
			publishContentSetNamed(contentSet)); err == nil {
			out.RootNow = now.String()
			out.Current = now == pr.Data.RootHash
		}
	}
	out.Public = ws.publicGrantState(out.Prefix)
	out.SignatureNote = ws.attributionNote(out, contentSet, author)
	return out
}

// attributionNote is the `A-36` caveat, or the sentence that says it has been
// fixed, or nothing.
//
// # Why this moved out of the SDK call
//
// It used to be `author.SignatureCoverage(FeedPrefix)` — a constant — so the
// caveat was STANDING: *"a reader that fetches this feed from a STATIC
// directory cannot attribute any entry"*, printed on every reading of every
// feed forever. That was true and unfixable when it was written, and `A-38`'s
// ruling is exactly the thing that makes it fixable. **A caveat that goes on
// being printed after the defect it describes has been repaired is a false
// line, and it is worse than the original omission** — it tells an operator
// who did the right thing that it did not work.
//
// Two facts decide the sentence and only one of them is the prefix, which is
// why the SDK cannot answer it alone: whether the published prefix CONTAINS
// `system/signature/…`, and — when it does — whether the binding set actually
// committed to them. A scan over the peer root satisfies both and discloses
// everything; the curated set satisfies both and discloses nine keys; and a
// root over `app/feed/` satisfies neither.
func (ws *ShellWorkspace) attributionNote(reach FeedReach, contentSet string, author *entitysdk.FeedAuthor) string {
	if !reach.Published {
		// Nothing is published, so there is no root to be wrong about.
		// `feedProblems` says the feed is unpublished, which is the fact
		// that matters and is one an operator can act on.
		return ""
	}
	prefix := trimPublishedPrefix(reach.Prefix, ws.Local.Peer.PeerID())
	covered, note := author.SignatureCoverage(prefix)
	if !covered {
		return note
	}
	if contentSet == workbench.PublishContentFeed {
		return ""
	}
	return note
}

// prefixCoversFeed reports whether a published prefix contains the feed's keys.
//
// Segment-exact, never substring: `app/feedback/` starts with `app/feed` and
// contains nothing of this convention. Same discriminator the ref classifier
// and the layout rebaser use, and the reason both are written this way is that
// the substring version is right on every example anybody thinks of.
func prefixCoversFeed(publishedPrefix, peerID string) bool {
	p := strings.Trim(strings.TrimSpace(trimPublishedPrefix(publishedPrefix, peerID)), "/")
	if p == "" {
		return true // the whole tree
	}
	want := strings.Trim(FeedPrefix, "/")
	return p == want || strings.HasPrefix(want+"/", p+"/")
}

// trimPublishedPrefix converts §3.3a's stored form to the peer-relative form
// the trie builder takes — which is the SAME STRING THE MINT USED, trailing
// slash and all.
//
// ⚠ **The trailing slash is load-bearing and dropping it was a real defect,
// found by running the flow rather than by reading it.** A trie's keys are
// relative to its prefix, so `app/feed` and `app/feed/` produce different
// relative keys (`/index` versus `index`) and therefore different roots over
// identical bytes. The first version trimmed both ends, so `feed` reported
// *"the published root is BEHIND this tree"* on a peer that had published
// three seconds earlier and posted nothing — a permanent problem line, which
// is how an operator learns to skip the problem list.
//
// ⛔ **It is now one line delegating to `publishedroot.ConfiguredPrefix`, and
// that is the fix rather than tidiness.** This function and
// `currentPublishPrefix` were two copies of one conversion, kept identical
// by hand because *"two spellings of 'what prefix is published' that
// disagree by one character is exactly what produced the false alarm."* Both
// copies encoded `"/"` as the only whole-peer spelling — complete only while
// the publisher declared `"/"` for an empty configured prefix. When that was
// corrected to `/{peerID}/` (`BR-08i-1`), both copies started reporting that
// a root covering everything did not cover the feed. **Kept identical by
// hand is still two copies**; there is now one.
func trimPublishedPrefix(prefix, peerID string) string {
	return publishedroot.ConfiguredPrefix(prefix, peerID)
}

// feedProblems is the "what is not done" list, in the order an operator would
// act on it. Each line names the command that fixes it, on the machine they are
// already looking at.
func feedProblems(readout entitysdk.FeedReadout, reach FeedReach) []string {
	var out []string
	if !readout.Published {
		// Nothing posted. Every line below would be about a feed that does
		// not exist, and a list of four problems is how an operator learns
		// to skip the list.
		return nil
	}
	switch {
	// ⚠ Both of these named `publish -prefix app/feed/` until 2026-09-16,
	// and `A-38` ruling (D) made that the WEAKER instruction: a root over
	// `app/feed/` cannot commit to the `system/signature/…` keys that
	// attribute an entry, so following it leaves every entry unattributable
	// to a static reader — and the next line the operator reads is the
	// caveat saying exactly that. `publish -feed` is strictly better on the
	// same folder: same entries, plus the signatures, and a curated set
	// rather than a scan (9 keys against the 399 the peer root bounds).
	// **Guidance that survives the ruling that superseded it is the AP80
	// shape** — the sentence a reader checks the product against, still
	// true-sounding, quietly costing them the thing they came for.
	case !reach.Published:
		out = append(out, "this peer has published no signed root, so nothing can read this feed and verify "+
			"it — `publish -feed` signs one over your entries, the index and the signature attributing "+
			"each entry")
	case !reach.CoversFeed:
		out = append(out, fmt.Sprintf(
			"the published root commits to %q, which does not contain %q — a reader following this peer "+
				"gets a verified answer that the feed is not there. A peer has exactly ONE published root, "+
				"so `publish -feed` REPLACES what is published now",
			reach.Prefix, FeedPrefix))
	case !reach.Current:
		out = append(out, "the published root does not commit to what is in the tree now — posts made since "+
			"the last `publish` are invisible to every reader, on both roads, and look exactly like not "+
			"having posted. Run `publish` again")
	}
	if reach.Published && reach.CoversFeed && !reach.Public.Present {
		out = append(out, "no peer is authorized to read this feed: it is signed and in the tree and "+
			"`publish -public` is what opens it to any peer that can dial this one")
	}
	if reach.SignatureNote != "" && reach.Published && reach.CoversFeed {
		out = append(out, reach.SignatureNote)
	}
	return out
}
