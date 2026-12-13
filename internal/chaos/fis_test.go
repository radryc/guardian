package chaos

import (
	"encoding/json"
	"testing"
)

func TestAWSFISExperimentTemplate(t *testing.T) {
	exp := manifestExperiment(FaultPodKill)
	exp.Fault.Parameters = map[string]string{"cluster": "prod-1", "roleArn": "arn:aws:iam::1:role/fis"}
	data, err := AWSFISExperimentTemplate(exp)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	actions := doc["actions"].(map[string]any)
	action := actions["fault"].(map[string]any)
	if action["actionId"] != "aws:eks:pod-delete" {
		t.Fatalf("action=%v", action["actionId"])
	}
	targets := doc["targets"].(map[string]any)["strata-targets"].(map[string]any)
	if targets["selectionMode"] != "COUNT(2)" {
		t.Fatalf("targets=%v", targets)
	}
	if doc["roleArn"] != "arn:aws:iam::1:role/fis" {
		t.Fatalf("roleArn=%v", doc["roleArn"])
	}
}

func TestAWSFISRejectsUnsupportedFault(t *testing.T) {
	exp := manifestExperiment(FaultHTTPAbort)
	if _, err := AWSFISExperimentTemplate(exp); err == nil {
		t.Fatal("http-abort should not map to AWS FIS")
	}
}

func TestFISDuration(t *testing.T) {
	if got := durationISO("5m"); got != "PT5M" {
		t.Fatalf("5m -> %s", got)
	}
	if got := durationISO("30s"); got != "PT30S" {
		t.Fatalf("30s -> %s", got)
	}
}
