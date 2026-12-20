package profiles

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

const DecisionRejected DecisionStatus = "Rejected"

var ErrGrantRevoked = errors.New("verified command grant revoked")

// RejectionDigest binds the decision to the exact two signed tokens and
// command, independently of whitespace in the outer JSON envelope.
func RejectionDigest(cmd Command, envelope []byte) (string, error) {
	var tokens []string
	if cmd.Validate() != nil || len(envelope) > 65536 || json.Unmarshal(envelope, &tokens) != nil || len(tokens) != 2 || tokens[0] == "" || tokens[1] == "" {
		return "", ErrInvalid
	}
	data, err := json.Marshal([]any{"avari-rejection-v1", cmd.OperationID, cmd.ProfileID, cmd.OwnerID, cmd.Protocol, cmd.ExpectedVersion, cmd.Kind, tokens[0], tokens[1]})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
