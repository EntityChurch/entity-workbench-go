package entitysdk

import (
	"encoding/hex"
	"fmt"
	"sort"

	corecap "go.entitychurch.org/entity-core-go/core/capability"
	"go.entitychurch.org/entity-core-go/core/ecf"
	"go.entitychurch.org/entity-core-go/core/hash"
	"go.entitychurch.org/entity-core-go/core/types"
)

// capability_withdrawal.go — naming and ending the tokens this peer has
// issued. The two surfaces here are what makes a withdrawal complete
// rather than prospective, and **nothing in this repo called either of
// them until 2026-11-23**.
//
// # Why a policy write alone is not a withdrawal
//
// `system/capability/policy/{peer}` is read at authenticate-response.
// Removing an entry means the NEXT handshake carries no grant from it and
// every later `system/capability:request` fails subset-validation 403
// `scope_exceeds_authority`. It does nothing to a token already in the
// member's hands: that token answers to its own signature, its chain and
// its `expires_at`, none of which the policy write touches. A token with
// no `expires_at` is never forced to end.
//
// So *"stop sharing"* with only step 1 means **the member keeps reading
// until it reconnects**, and `APP-CONVENTION-SHARE` §3.1 (as rewritten by
// `PROPOSAL-APP-CONVENTION-SHARE-STOPPING-A-SHARE-…`) makes the second
// operation a **MUST**: `revoke` every root this peer issued to that
// member carrying any grant the write removed.
//
// # What made step 2 possible, and when
//
// Before core post-0.8.3.33 **-K** a `request`-minted token was returned
// inline with no tree write, so the granter never held its hash and
// `revoke` — which is keyed by hash — could not name it. That is why this
// SDK's `ShareWithdrawalNotice` carried a `RequestMintedOutstanding` flag
// and the MUST NOT sentence that went with it.
//
// **-K changed the ground, not our code.** §5.1 makes every root the peer
// signs recorded at `system/capability/issued/{hex(h)}` *before it leaves
// the peer*, and `recordRootIssuance` (`capability_mint.go`) has written
// ours since. ⇒ **every root we issued can be named**, so every root we
// issued can be revoked, and the flag's premise is gone. The notice is
// corrected where it is defined; this file is the mechanism it now
// describes.
//
// ⚠ **A record is not authority and dropping one is not revocation**
// (-K §3.2, §5.1): the root is then refused for want of evidence, and
// nothing records that anybody meant it to end. The marker is the
// revocation. Revoke.

// IssuedRoot is one root capability this peer has issued, as its own
// issuance record names it.
//
// `Grants` is what the token actually carries, read from the token — not
// what policy would assemble for this grantee now. That distinction is
// Amendment 1's third rule and it is load-bearing: a host that recomputed
// the handshake's grant assembly to decide what a token holds would be a
// second authority beside the kernel's, and would disagree with it the
// day either changes.
type IssuedRoot struct {
	// Hash is the root's content hash — the handle `revoke` takes.
	Hash hash.Hash
	// Grantee is the identity hash the root was issued to.
	Grantee hash.Hash
	// Grants is the authority the token carries.
	Grants []types.GrantEntry
	// ExpiresAt is the token's own bound, when it has one. A nil here is
	// the case the revoke exists for: nothing ends this token but us.
	ExpiresAt *uint64
	// Revoked reports that a revocation marker for this root is already
	// bound. Consulted beside the record, never instead of it.
	Revoked bool
}

// ListIssuedRoots reads this peer's issuance records and returns one row
// per root it still holds a record of having issued.
//
// Returns rows, then `problems` — one line per record that listed and did
// not resolve or did not decode. **Problems are returned, never dropped**:
// a withdrawal that could not read a record has not established that the
// root it names carries nothing withdrawn, and silently skipping it is
// how a withdrawal reports complete while a token keeps reading (AP33).
func (a *AppPeer) ListIssuedRoots() (roots []IssuedRoot, problems []string, err error) {
	if a == nil {
		return nil, nil, NewError(500, "no_peer", "ListIssuedRoots: no app peer")
	}
	rows, err := a.List(corecap.IssuedRoot)
	if err != nil {
		if IsNotFound(err) {
			// No records at all is a legitimate state: this peer has
			// issued nothing, or has dropped what it issued.
			return nil, nil, nil
		}
		return nil, nil, err
	}
	for _, row := range rows {
		path := corecap.IssuedRoot + "/" + row.Name
		ent, ok, gerr := a.Get(path)
		if gerr != nil {
			problems = append(problems, row.Name+": issuance record did not resolve: "+gerr.Error())
			continue
		}
		if !ok {
			problems = append(problems, row.Name+": listed but not bound")
			continue
		}
		data, derr := types.CapabilityTokenDataFromEntity(ent)
		if derr != nil {
			problems = append(problems, row.Name+": not a capability token: "+derr.Error())
			continue
		}
		if data.Parent != nil {
			// A child is never recorded; its chain's root is. If one is
			// here, the record is not what -K §5.1 describes and we do
			// not quietly treat it as a root.
			problems = append(problems, row.Name+": record names a token with a parent, which is not a root")
			continue
		}
		revoked, rerr := a.IsCapabilityRevoked(ent.ContentHash)
		if rerr != nil {
			problems = append(problems, row.Name+": revocation marker unreadable: "+rerr.Error())
			continue
		}
		roots = append(roots, IssuedRoot{
			Hash:      ent.ContentHash,
			Grantee:   data.Grantee,
			Grants:    data.Grants,
			ExpiresAt: data.ExpiresAt,
			Revoked:   revoked,
		})
	}
	sort.Slice(roots, func(i, j int) bool {
		return hex.EncodeToString(roots[i].Hash.Bytes()) < hex.EncodeToString(roots[j].Hash.Bytes())
	})
	sort.Strings(problems)
	return roots, problems, nil
}

// IsCapabilityRevoked reports whether a revocation marker is bound for
// target at this peer.
//
// A probe of `system/capability/revocations/{hex}`, which is where the
// kernel's own `IsRevoked` looks. Used to skip a root already revoked
// rather than to decide anything about authority: this answers *have we
// already done it*, never *may this token be used*.
func (a *AppPeer) IsCapabilityRevoked(target hash.Hash) (bool, error) {
	if a == nil {
		return false, NewError(500, "no_peer", "IsCapabilityRevoked: no app peer")
	}
	if target.IsZero() {
		return false, NewError(400, "invalid_params", "IsCapabilityRevoked: zero hash")
	}
	_, ok, err := a.Get(corecap.RevocationPathFor(target))
	if err != nil {
		if IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return ok, nil
}

// RevokeCapability writes the revocation marker for target —
// `system/capability:revoke`, V7 §6.2.
//
// The marker is the revocation. The handler also drops the token's
// storage-path binding if it has one, and says in its own comment that
// this revokes nothing on its own: a path is an index, not evidence.
//
// # The two things a caller has to know
//
//   - **A root is revoked whole.** If it also carried a grant the member
//     keeps, the member gets that back through `renew` or `request`,
//     which mint from policy as it now stands. That is the intended cost:
//     policy is the authority and a token is one instance of it.
//   - **The caller's own grant must cover the marker's path.** The
//     handler re-checks `revoke` against
//     `system/capability/revocations/{hex(target)}` because the target
//     travels in params where dispatch's resource dimension cannot see
//     it, so a grant scoped to `app/only/*` revokes nothing and is
//     refused 403 `capability_denied`.
//
// Returns the marker as stored, whose `revoked_at` is the handler's
// wall-clock and not ours. A second revoke of the same token returns the
// first marker, which makes this idempotent and makes a resumed
// withdrawal safe to re-run.
func (a *AppPeer) RevokeCapability(target hash.Hash, reason string) (types.CapabilityRevocationData, error) {
	if a == nil {
		return types.CapabilityRevocationData{}, NewError(500, "no_peer", "RevokeCapability: no app peer")
	}
	if target.IsZero() {
		return types.CapabilityRevocationData{}, NewError(400, "invalid_params",
			"RevokeCapability: revoke-request.token MUST be a non-zero hash")
	}
	req := types.CapabilityRevokeRequestData{Token: target, Reason: reason}
	params, err := req.ToEntity()
	if err != nil {
		return types.CapabilityRevocationData{}, WrapError(500, "encode_request",
			"encode CapabilityRevokeRequest", err)
	}
	// The resource is the marker's path — the same target the handler
	// checks for itself. Naming it here means the dispatch's resource
	// dimension sees the real object too, rather than passing the check
	// on a resourceless execute.
	resultEnt, err := extDispatch(a, "system/capability", "revoke",
		corecap.RevocationPathFor(target), params)
	if err != nil {
		return types.CapabilityRevocationData{}, err
	}
	var marker types.CapabilityRevocationData
	if len(resultEnt.Data) > 0 {
		if derr := ecf.Decode(resultEnt.Data, &marker); derr != nil {
			return types.CapabilityRevocationData{}, WrapError(500, "decode_result",
				fmt.Sprintf("decode revocation marker for %s", target), derr)
		}
	}
	return marker, nil
}
