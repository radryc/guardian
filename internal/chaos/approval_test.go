package chaos

import (
	"context"
	"testing"
	"time"
)

func TestApprovalSignVerify(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	exp := workerExperiment()
	exp.Guards.Environment = "production"
	exp.Approval = "required"
	approval := &Approval{Version: 1, ExperimentID: exp.ID, ApprovedBy: "alice", ExpiresAt: now.Add(time.Hour)}
	if err := approval.Sign("secret"); err != nil {
		t.Fatal(err)
	}
	if err := VerifyApproval("secret", exp, approval, now); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := VerifyApproval("other", exp, approval, now); err == nil {
		t.Fatal("wrong secret should fail")
	}
	if err := VerifyApproval("secret", exp, approval, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expired approval should fail")
	}
	other := exp
	other.ID = "other"
	if err := VerifyApproval("secret", other, approval, now); err == nil {
		t.Fatal("wrong experiment should fail")
	}
	tampered := *approval
	tampered.ApprovedBy = "mallory"
	if err := VerifyApproval("secret", exp, &tampered, now); err == nil {
		t.Fatal("tampered approval should fail")
	}
	if err := VerifyApproval("secret", exp, nil, now); err == nil {
		t.Fatal("missing approval should fail")
	}
	if !RequiresApproval(exp) {
		t.Fatal("production should require approval")
	}
}

func TestRunnerRequiresApproval(t *testing.T) {
	exp := workerExperiment()
	exp.Guards.Environment = "production"
	exp.Approval = "required"
	clock := &fakeClock{at: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}
	runner := &Runner{
		Apply:  func(context.Context, []byte) error { return nil },
		Remove: func(context.Context, []byte) error { return nil },
		Probe:  func(context.Context, SteadyState) CheckResult { return CheckResult{OK: true} },
		Now:    clock.now,
		Sleep:  clock.sleep,
	}
	if _, err := runner.Run(context.Background(), exp); err == nil {
		t.Fatal("missing approval should fail")
	}
	approval := &Approval{Version: 1, ExperimentID: exp.ID, ApprovedBy: "alice", ExpiresAt: clock.at.Add(time.Hour)}
	if err := approval.Sign("secret"); err != nil {
		t.Fatal(err)
	}
	runner.Approval = approval
	runner.ApprovalSecret = "secret"
	if record, err := runner.Run(context.Background(), exp); err != nil || record.Status != RunSucceeded {
		t.Fatalf("record=%+v err=%v", record, err)
	}
}
