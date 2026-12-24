package entitysdk

import (
	"errors"
	"fmt"
	"strings"

	"go.entitychurch.org/entity-core-go/core/types"
)

// Error is the SDK's typed error. It carries the HTTP-style status
// code, machine-readable code, and human-readable message from
// SDK-OPERATIONS §12.1 / §12.2.
//
// Status codes MUST be preserved across the SDK boundary per §12.3.
// Use StatusOf, IsNotFound, IsForbidden, etc. to inspect errors
// programmatically; errors.As(err, &sdkErr) also works.
type Error struct {
	Status  uint   // 400, 403, 404, 409, 429, 500, 501, ...
	Code    string // machine-readable ("not_found", "capability_denied", ...)
	Message string // human-readable
	Cause   error  // wrapped underlying error, if any
}

func (e *Error) Error() string {
	base := fmt.Sprintf("sdk error %d (%s)", e.Status, e.Code)
	if e.Message != "" {
		base = base + ": " + e.Message
	}
	if e.Cause != nil && e.Cause.Error() != e.Message {
		base = base + ": " + e.Cause.Error()
	}
	return base
}

func (e *Error) Unwrap() error { return e.Cause }

// NewError constructs an Error with no wrapped cause.
func NewError(status uint, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// WrapError wraps an underlying error with an SDK status and code.
// If message is empty, cause.Error() is used.
func WrapError(status uint, code, message string, cause error) *Error {
	if message == "" && cause != nil {
		message = cause.Error()
	}
	return &Error{Status: status, Code: code, Message: message, Cause: cause}
}

// ErrorFromResponse converts a non-2xx SDK Response into an Error.
// If the response entity is system/protocol/error, its code and
// message are used; otherwise a generic message is synthesized from
// the status. Returns nil if resp is nil or Status < 400.
func ErrorFromResponse(resp *Response) *Error {
	if resp == nil || resp.Status < 400 {
		return nil
	}
	code, message := "", ""
	if resp.Type == types.TypeError && len(resp.Data) > 0 {
		if data, err := types.ErrorDataFromEntity(resp.Entity()); err == nil {
			code = data.Code
			message = data.Message
		}
	}
	if code == "" {
		code = defaultCodeForStatus(resp.Status)
	}
	if message == "" {
		message = fmt.Sprintf("status %d", resp.Status)
	}
	return &Error{Status: resp.Status, Code: code, Message: message}
}

func defaultCodeForStatus(status uint) string {
	switch status {
	case 400:
		return "bad_request"
	case 403:
		return "forbidden"
	case 404:
		return "not_found"
	case 409:
		return "conflict"
	case 429:
		return "rate_limited"
	case 500:
		return "internal_error"
	case 501:
		return "not_supported"
	default:
		return "error"
	}
}

// StatusOf returns the status code carried by err, or 0 if err is not
// an SDK Error (or is nil).
func StatusOf(err error) uint {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// CodeOf returns the machine-readable code carried by err, or "" if
// err is not an SDK Error (or is nil). The status-code sibling of
// StatusOf: status says which class of failure, code says which one.
// Callers distinguishing between two failures that share a status —
// several of the published-root verification refusals are 403 — need
// the code, not the status.
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// IsStatus reports whether err is an SDK Error with the given status.
func IsStatus(err error, status uint) bool {
	return StatusOf(err) == status
}

// IsNotFound reports whether err is a 404.
func IsNotFound(err error) bool { return IsStatus(err, 404) }

// IsForbidden reports whether err is a 403. Per SDK-OPERATIONS §12.3,
// authorization errors are distinct from other client errors.
func IsForbidden(err error) bool { return IsStatus(err, 403) }

// IsNoOpenConnection reports whether err is the refusal described by
// [ErrNoOpenConnection]: a pass restricted to a session already open
// declined a remote read because no such session was open.
//
// ⛔ **Do not count this as a failure.** Nothing was attempted — see
// [ErrNoOpenConnection]. Since 2026-12-10 the restriction is enforced
// under the dispatcher rather than in front of it; `nodial.go` says who
// owns which half and names the one clause where this tree is narrower
// than the kernel.
//
// # Why it tests three roads — and which one MEASURABLY fires
//
// A classifier that knew one road would be correct in testing and wrong
// in a real pass, which is the shape of defect this whole mechanism
// exists to stop being invisible. The roads are:
//
//   - **A `503` with code `no_open_connection`.** ⭐ **This is the road
//     a real pass takes, measured 2026-12-10** by driving
//     `TestFilesA13_MidPassIsRefusedByTheMark` with this tree's own
//     pre-leg guard disabled, so that the kernel's dial-only option was
//     the only thing refusing. The observed error:
//
//     sentinel=false code="no_open_connection" status=503
//     text="sdk error 503 (no_open_connection): no session is open with
//     2K71…TsUDB, and this dispatch may not begin one (dial-only)"
//
//   - **The sentinel**, [ErrNoOpenConnection], which *is*
//     `peer.ErrNoOpenConnection`. ⛔ **`errors.Is` against it was FALSE
//     in that measurement** — the refusal is raised in the dispatcher
//     and crosses this boundary as a response-shaped error, so the
//     sentinel's chain does not survive. It covers an in-process
//     refusal and the pass-level checks in `shellcmd`, which is why it
//     is kept and why it is aliased rather than copied. It is matched
//     with `errors.Is`, never by identity or message: this road has been
//     removed and restored once already (core `-I`, then 0.8.4.15, then
//     go's SDK option).
//
//   - The same code carried in the message of a `503` only.
//
// ⛔ **So do not reduce this to `errors.Is`.** It reads like the clean
// simplification — the sentinel is now literally the kernel's variable —
// and it would silently stop classifying the only case that occurs,
// turning every shut laptop into a reported folder failure. That
// reduction is what `TestIsNoOpenConnection_EveryRoad` exists to fail.
// ⚠ The code is go's own local one; nothing defines it on the wire, so a
// peer that is not a go peer has no reason to send it.
func IsNoOpenConnection(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrNoOpenConnection) {
		return true
	}
	if CodeOf(err) == "no_open_connection" {
		return true
	}
	// Last road: a response carried as a status with the code only in
	// the message. Checked last and on the code string alone, which is
	// the machine-readable half and is not localized.
	return StatusOf(err) == 503 && strings.Contains(err.Error(), "no_open_connection")
}

// IsConflict reports whether err is a 409 (CAS failure, merge conflict).
func IsConflict(err error) bool { return IsStatus(err, 409) }

// IsRateLimited reports whether err is a 429.
func IsRateLimited(err error) bool { return IsStatus(err, 429) }

// IsNotSupported reports whether err is a 501 (handler does not support
// the requested operation).
func IsNotSupported(err error) bool { return IsStatus(err, 501) }

// IsClientError reports whether err is a 4xx other than 403. Per
// SDK-OPERATIONS §12.3, these are errors the caller can fix.
func IsClientError(err error) bool {
	s := StatusOf(err)
	return s >= 400 && s < 500 && s != 403
}

// IsAuthError reports whether err is a 403. Separate from IsClientError
// because capability problems need different handling than bad input.
func IsAuthError(err error) bool { return IsStatus(err, 403) }

// IsSystemError reports whether err is a 5xx.
func IsSystemError(err error) bool {
	s := StatusOf(err)
	return s >= 500 && s < 600
}
