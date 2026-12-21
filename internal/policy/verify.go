package policy

import (
	"context"
	"errors"
	"fmt"

	"github.com/ugurkorkmaz/tranche/internal/database"
)

// ErrSnapshotVerificationFailed means at least one stored policy snapshot did
// not verify against its stored version content and signing key.
var ErrSnapshotVerificationFailed = errors.New("policy: stored snapshot verification failed")

// SnapshotVerification is the verification result for one stored snapshot.
type SnapshotVerification struct {
	PolicyKey        string `json:"policy_key"`
	Version          int32  `json:"version"`
	VersionStatus    string `json:"version_status"`
	SnapshotID       string `json:"snapshot_id"`
	SigningKeyID     string `json:"signing_key_id"`
	SigningKeyStatus string `json:"signing_key_status"`
	Valid            bool   `json:"valid"`
	Error            string `json:"error,omitempty"`
}

// SnapshotVerificationReport summarizes all stored signed snapshots.
type SnapshotVerificationReport struct {
	Checked   int                    `json:"checked"`
	Failed    int                    `json:"failed"`
	Snapshots []SnapshotVerification `json:"snapshots"`
}

// VerifySnapshots verifies every stored policy snapshot against the canonical
// version payload, checksum, signing key algorithm/public key, and Ed25519
// signature. Retired signing keys are accepted for old snapshots because key
// retirement is expected; key material and payloads are never modified.
func VerifySnapshots(ctx context.Context, tx *database.Tx) (SnapshotVerificationReport, error) {
	if tx == nil {
		return SnapshotVerificationReport{}, fmt.Errorf("%w: transaction is nil", ErrInvalidInput)
	}
	policyTx, err := tx.Scoped(database.Policy)
	if err != nil {
		return SnapshotVerificationReport{}, err
	}
	rows, err := policyTx.Query(ctx, `
		SELECT p.policy_key, pv.version, pv.expression, pv.input_schema_version,
		       pv.checksum, pv.status,
		       sk.id, sk.algorithm, sk.public_key, sk.status,
		       ps.id::text, ps.payload, ps.payload_checksum,
		       ps.signature_algorithm, ps.signing_key_id, ps.signature, ps.signed_at
		FROM policy_versions pv
		JOIN policies p ON p.id = pv.policy_id
		JOIN policy_snapshots ps ON ps.policy_version_id = pv.id
		JOIN signing_keys sk ON sk.id = ps.signing_key_id
		ORDER BY p.policy_key, pv.version, ps.id`)
	if err != nil {
		return SnapshotVerificationReport{}, fmt.Errorf("policy: query snapshots: %w", err)
	}
	defer rows.Close()
	report := SnapshotVerificationReport{
		Snapshots: make([]SnapshotVerification, 0),
	}
	for rows.Next() {
		var (
			policyKey       string
			version         int32
			expression      string
			inputSchema     string
			versionChecksum []byte
			versionStatus   string
			key             SigningKey
			snapshot        SignedSnapshot
			signingKeyID    string
		)
		if err := rows.Scan(
			&policyKey, &version, &expression, &inputSchema,
			&versionChecksum, &versionStatus,
			&key.ID, &key.Algorithm, &key.PublicKey, &key.Status,
			&snapshot.ID, &snapshot.Payload, &snapshot.PayloadChecksum,
			&snapshot.SignatureAlgorithm, &signingKeyID, &snapshot.Signature, &snapshot.SignedAt,
		); err != nil {
			return SnapshotVerificationReport{}, fmt.Errorf("policy: scan snapshot: %w", err)
		}
		snapshot.SigningKeyID = signingKeyID
		entry := SnapshotVerification{
			PolicyKey:        policyKey,
			Version:          version,
			VersionStatus:    versionStatus,
			SnapshotID:       snapshot.ID,
			SigningKeyID:     key.ID,
			SigningKeyStatus: key.Status,
		}
		verifyErr := verifySnapshot(
			policyKey, version, expression, inputSchema, versionChecksum,
			key, snapshot, false,
		)
		if verifyErr != nil {
			entry.Valid = false
			entry.Error = verifyErr.Error()
			report.Failed++
		} else {
			entry.Valid = true
		}
		report.Checked++
		report.Snapshots = append(report.Snapshots, entry)
	}
	if err := rows.Err(); err != nil {
		return SnapshotVerificationReport{}, fmt.Errorf("policy: iterate snapshots: %w", err)
	}
	if report.Failed > 0 {
		return report, fmt.Errorf(
			"%w: %d of %d snapshots failed", ErrSnapshotVerificationFailed,
			report.Failed, report.Checked,
		)
	}
	return report, nil
}
