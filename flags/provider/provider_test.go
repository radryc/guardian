package provider

import "testing"

func TestValidateFlag(t *testing.T) {
	valid := Flag{Key: "checkout.new", Variants: map[string]any{"off": false, "on": true}, DefaultVariant: "off"}
	if err := ValidateFlag(&valid); err != nil {
		t.Fatalf("valid flag: %v", err)
	}
	if err := ValidateFlag(nil); err == nil {
		t.Fatal("nil flag should fail")
	}
	cases := []Flag{
		{Variants: map[string]any{"on": true}, DefaultVariant: "on"},
		{Key: "k", DefaultVariant: "off"},
		{Key: "k", Variants: map[string]any{"on": true}, DefaultVariant: "off"},
		{Key: "k", Variants: map[string]any{"off": false}, DefaultVariant: "off", Rollout: &Rollout{Percentage: 120}},
		{Key: "k", Variants: map[string]any{"off": false}, DefaultVariant: "off", Rollout: &Rollout{Percentage: 10, Variant: "on"}},
		{Key: "k", Variants: map[string]any{"off": false}, DefaultVariant: "off", Targeting: []TargetingRule{{Attribute: "x", Operator: "weird"}}},
		{Key: "k", Variants: map[string]any{"off": false}, DefaultVariant: "off", Targeting: []TargetingRule{{Attribute: "x", Variant: "on"}}},
		{Key: "k", Variants: map[string]any{"off": false}, DefaultVariant: "off", OnError: "explode"},
		{Key: string(make([]byte, 129)), Variants: map[string]any{"off": false}, DefaultVariant: "off"},
	}
	for i, flag := range cases {
		if err := ValidateFlag(&flag); err == nil {
			t.Errorf("case %d should fail: %+v", i, flag)
		}
	}
}

func TestEvaluateFlagResolutionOrder(t *testing.T) {
	ctx := EvalContext{Tenant: "default", Partition: "payments", Attributes: map[string]any{"user_id": "alice", "plan": "pro"}}
	flag := Flag{
		Key: "checkout.new", Variants: map[string]any{"off": false, "on": true, "treatment": "blue"},
		DefaultVariant: "off",
	}
	res, err := EvaluateFlag(flag, ctx, "default")
	if err != nil || res.Value != false || res.Reason != ReasonDefault || res.Variant != "off" {
		t.Fatalf("default = %+v, %v", res, err)
	}
	// Kill switch wins over targeting/rollout.
	flag.KillSwitch = true
	flag.Targeting = []TargetingRule{{Attribute: "partition", Operator: "in", Values: []string{"payments"}, Variant: "on"}}
	res, _ = EvaluateFlag(flag, ctx, "default")
	if res.Value != false || res.Reason != ReasonKillSwitch || res.Variant != "off" {
		t.Fatalf("kill switch = %+v", res)
	}
	flag.KillSwitch = false
	flag.Disabled = true
	res, _ = EvaluateFlag(flag, ctx, "default")
	if res.Value != "default" || res.Reason != ReasonDisabled {
		t.Fatalf("disabled = %+v", res)
	}
	flag.Disabled = false
	flag.Targeting = []TargetingRule{
		{Attribute: "plan", Operator: "not_in", Values: []string{"free"}, Variant: "treatment"},
		{Attribute: "tenant", Operator: "equals", Values: []string{"default"}, Variant: "on"},
	}
	res, _ = EvaluateFlag(flag, ctx, "default")
	if res.Value != "blue" || res.Reason != ReasonTargetingMatch || res.Variant != "treatment" {
		t.Fatalf("targeting not_in = %+v", res)
	}
	flag.Targeting = []TargetingRule{{Attribute: "user_id", Operator: "contains", Values: []string{"ali"}, Variant: "treatment"}}
	res, _ = EvaluateFlag(flag, ctx, "default")
	if res.Value != "blue" {
		t.Fatalf("targeting contains = %+v", res)
	}
	flag.Targeting = []TargetingRule{{Attribute: "plan", Operator: "in", Values: []string{"pro"}}}
	res, _ = EvaluateFlag(flag, ctx, "default")
	if res.Variant != "on" || res.Value != true {
		t.Fatalf("targeting default variant = %+v", res)
	}
	// Percentage rollout.
	flag.Targeting = nil
	flag.Rollout = &Rollout{Percentage: 100, Stickiness: Stickiness{Attribute: "user_id", Salt: "2026-12"}}
	res, _ = EvaluateFlag(flag, ctx, "default")
	if res.Reason != ReasonPercentage || res.Variant != "on" || res.Value != true {
		t.Fatalf("rollout 100 = %+v", res)
	}
	b1 := Bucket(flag.Key, ctx, flag.Rollout.Stickiness)
	b2 := Bucket(flag.Key, ctx, flag.Rollout.Stickiness)
	if b1 != b2 || b1 < 0 || b1 >= 100 {
		t.Fatalf("bucket not deterministic: %v %v", b1, b2)
	}
	if b1 != 3.19 {
		t.Fatalf("conformance bucket = %v, want 3.19", b1)
	}
	// Force a deterministic bucket to verify both sides of the threshold.
	flag.Rollout.Percentage = b1 + 0.01
	res, _ = EvaluateFlag(flag, ctx, "default")
	if res.Value != true {
		t.Fatalf("bucket at threshold should hit: pct=%v res=%+v", b1, res)
	}
	flag.Rollout.Percentage = 0
	flag.Rollout.Variant = "treatment"
	flag.DefaultVariant = "treatment"
	res, _ = EvaluateFlag(flag, ctx, "default")
	if res.Variant != "treatment" || res.Value != "blue" {
		t.Fatalf("fallback default variant = %+v", res)
	}
	// Missing default variant falls back to caller default.
	flag.DefaultVariant = "missing"
	flag.Rollout = nil
	res, _ = EvaluateFlag(flag, ctx, "caller-default")
	if res.Value != "caller-default" {
		t.Fatalf("missing variant = %+v", res)
	}
}
