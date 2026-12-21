package policy

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// SnapshotPayload is the canonical signed payload for one policy version.
type SnapshotPayload struct {
	PolicyKey          string `json:"policy_key"`
	Version            int32  `json:"version"`
	Expression         string `json:"expression"`
	InputSchemaVersion string `json:"input_schema_version"`
	Checksum           string `json:"checksum"`
}

// SignedSnapshot is the signature envelope stored with a policy version.
type SignedSnapshot struct {
	ID                 string    `json:"id,omitempty"`
	Payload            []byte    `json:"payload"`
	PayloadChecksum    []byte    `json:"payload_checksum"`
	SignatureAlgorithm string    `json:"signature_algorithm"`
	SigningKeyID       string    `json:"signing_key_id"`
	Signature          []byte    `json:"signature"`
	SignedAt           time.Time `json:"signed_at"`
}

// CanonicalSnapshotPayload builds the deterministic JSON payload that a policy
// signer must sign for a version.
func CanonicalSnapshotPayload(policyKey string, version int32, expression, inputSchemaVersion string, checksum []byte) ([]byte, error) {
	if policyKey == "" || version <= 0 || expression == "" || inputSchemaVersion == "" || len(checksum) == 0 {
		return nil, fmt.Errorf("%w: snapshot payload fields are incomplete", ErrInvalidInput)
	}
	payload := SnapshotPayload{
		PolicyKey:          policyKey,
		Version:            version,
		Expression:         expression,
		InputSchemaVersion: inputSchemaVersion,
		Checksum:           hex.EncodeToString(checksum),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("policy: encode snapshot payload: %w", err)
	}
	return raw, nil
}

func verifySignedSnapshot(
	policyKey string,
	version int32,
	expression string,
	inputSchemaVersion string,
	checksum []byte,
	key SigningKey,
	snapshot SignedSnapshot,
) error {
	return verifySnapshot(
		policyKey, version, expression, inputSchemaVersion, checksum, key, snapshot, true,
	)
}

func verifySnapshot(
	policyKey string,
	version int32,
	expression string,
	inputSchemaVersion string,
	checksum []byte,
	key SigningKey,
	snapshot SignedSnapshot,
	requireActiveKey bool,
) error {
	if requireActiveKey && key.Status != "ACTIVE" {
		return fmt.Errorf("%w: %s", ErrSigningKeyNotActive, key.ID)
	}
	if key.Algorithm != SupportedAlgorithmEd25519 || snapshot.SignatureAlgorithm != SupportedAlgorithmEd25519 {
		return fmt.Errorf(
			"%w: key=%s signature=%s",
			ErrUnsupportedAlgorithm, key.Algorithm, snapshot.SignatureAlgorithm,
		)
	}
	if snapshot.SignedAt.IsZero() {
		return fmt.Errorf("%w: signed_at is required", ErrInvalidSnapshot)
	}
	if len(key.PublicKey) != ed25519.PublicKeySize || len(snapshot.Signature) != ed25519.SignatureSize {
		return fmt.Errorf("%w: invalid Ed25519 key or signature length", ErrInvalidSignature)
	}

	expectedPayload, err := CanonicalSnapshotPayload(policyKey, version, expression, inputSchemaVersion, checksum)
	if err != nil {
		return err
	}
	if !bytes.Equal(snapshot.Payload, expectedPayload) {
		return fmt.Errorf("%w: payload does not match policy version content", ErrInvalidSnapshot)
	}
	digest := sha256.Sum256(snapshot.Payload)
	if !bytes.Equal(snapshot.PayloadChecksum, digest[:]) {
		return fmt.Errorf("%w: payload checksum does not match", ErrInvalidSnapshot)
	}
	if !ed25519.Verify(ed25519.PublicKey(key.PublicKey), snapshot.Payload, snapshot.Signature) {
		return ErrInvalidSignature
	}
	return nil
}
