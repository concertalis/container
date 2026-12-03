package gen

import (
	"fmt"
	"strings"
)

const fingerprintMarker = "// container: fingerprint "

// Check regenerates the request and compares its fingerprint with the one
// recorded in existing. A generated file whose inputs moved is stale, and a
// build that runs Check fails instead of compiling against an old signature.
func Check(req Request, existing []byte) error {
	result, err := Generate(req)
	if err != nil {
		return err
	}
	recorded := parseFingerprint(existing)
	if recorded == "" {
		return fmt.Errorf("%w: no fingerprint header", ErrStale)
	}
	if recorded != result.Fingerprint {
		return fmt.Errorf("%w: file records %s, graph is %s", ErrStale, recorded, result.Fingerprint)
	}
	return nil
}

func parseFingerprint(source []byte) string {
	for line := range strings.SplitSeq(string(source), "\n") {
		if recorded, ok := strings.CutPrefix(line, fingerprintMarker); ok {
			return strings.TrimSpace(recorded)
		}
	}
	return ""
}
