package trust

import (
	"crypto/ed25519"
	"encoding/json"
)

// VerifyCatalogEpoch verifies an operator assignment, not a user grant.
// Experimental compact JWS payload: [type, cluster, node, epoch].
func VerifyCatalogEpoch(token, cluster string, operator ed25519.PublicKey) (string, int64, error) {
	const typ = "avari-catalog-epoch-v1"
	if len(operator) != ed25519.PublicKeySize || cluster == "" || len(token) > 16384 {
		return "", 0, ErrUnauthorized
	}
	raw, err := verifyJWS(token, typ, operator)
	if err != nil {
		return "", 0, ErrUnauthorized
	}
	values, ok := array(raw, 4)
	var domain, id, node string
	var epoch int64
	if !ok || !decode(values[0], &domain) || domain != typ || !decode(values[1], &id) || id != cluster || !decode(values[2], &node) || node == "" || json.Unmarshal(values[3], &epoch) != nil || epoch < 1 {
		return "", 0, ErrUnauthorized
	}
	return node, epoch, nil
}
