//go:build !windows

package secretbox

// protectKeyPayload is the identity off Windows: the key file relies on its
// 0600 permissions. Windows wraps the payload with DPAPI instead.
func protectKeyPayload(payload []byte) ([]byte, error) { return payload, nil }

func unprotectKeyPayload(payload []byte) ([]byte, error) { return payload, nil }
