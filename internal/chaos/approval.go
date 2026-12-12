package chaos

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// Approval is a signed, expiring authorization for one experiment. Production
// experiments and any experiment with approval: required must present one.
type Approval struct {
	Version      int       `json:"version"`
	ExperimentID string    `json:"experimentId"`
	ApprovedBy   string    `json:"approvedBy"`
	ExpiresAt    time.Time `json:"expiresAt"`
	Signature    string    `json:"signature,omitempty"`
}

func approvalPayload(a Approval) string {
	return fmt.Sprintf("%s|%s|%d", strings.TrimSpace(a.ExperimentID), strings.TrimSpace(a.ApprovedBy), a.ExpiresAt.UTC().Unix())
}

// Sign fills the HMAC-SHA256 signature.
func (a *Approval) Sign(secret string) error {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return fmt.Errorf("chaos: approval secret is required")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(approvalPayload(*a)))
	a.Signature = "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return nil
}

// VerifyApproval checks the signature, experiment binding, approver, and
// expiry.
func VerifyApproval(secret string, exp Experiment, approval *Approval, now time.Time) error {
	if approval == nil {
		return fmt.Errorf("chaos: %s requires an approval", exp.ID)
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return fmt.Errorf("chaos: approval secret is required to verify %s", exp.ID)
	}
	if strings.TrimSpace(approval.ApprovedBy) == "" {
		return fmt.Errorf("chaos: approval for %s has no approver", exp.ID)
	}
	if approval.ExperimentID != exp.ID {
		return fmt.Errorf("chaos: approval is for %q, not %q", approval.ExperimentID, exp.ID)
	}
	if approval.ExpiresAt.IsZero() || !approval.ExpiresAt.After(now.UTC()) {
		return fmt.Errorf("chaos: approval for %s expired", exp.ID)
	}
	expected := *approval
	if err := expected.Sign(secret); err != nil {
		return err
	}
	if !hmac.Equal([]byte(expected.Signature), []byte(approval.Signature)) {
		return fmt.Errorf("chaos: approval signature mismatch for %s", exp.ID)
	}
	return nil
}

// RequiresApproval reports whether the experiment needs signed approval.
func RequiresApproval(exp Experiment) bool {
	return strings.EqualFold(strings.TrimSpace(exp.Approval), "required") ||
		strings.EqualFold(strings.TrimSpace(exp.Guards.Environment), "production")
}
