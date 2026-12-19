package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// decodeInto is the one place an engine request is parsed. An absent request
// (nil, empty or blank) leaves dst at its zero value; anything else must be
// valid JSON for dst, and a malformed one is an error naming the request as
// malformed, never as a missing field.
//
// Unknown keys are tolerated, deliberately: vbx-cli and the app are separate
// senders of the same vocabulary, and an engine one version ahead or behind a
// sender must keep working, so a key it does not know is ignored rather than
// refused. The cost is that a misspelt option runs with its default; the
// senders' own request types are what keep their spelling right.
func decodeInto(req []byte, dst any) error {
	if len(bytes.TrimSpace(req)) == 0 {
		return nil
	}
	if err := json.Unmarshal(req, dst); err != nil {
		return fmt.Errorf("malformed request: %w", err)
	}
	return nil
}

// decode returns the request as a T, the zero T when the request is absent.
func decode[T any](req []byte) (T, error) {
	var r T
	err := decodeInto(req, &r)
	return r, err
}

// decodeRequired is decode for a method that cannot run without a request:
// an absent one is the error missing, a malformed one is still malformed.
func decodeRequired[T any](req []byte, missing error) (T, error) {
	if len(bytes.TrimSpace(req)) == 0 {
		var zero T
		return zero, missing
	}
	return decode[T](req)
}
