// Package provider defines the service-owned feature flag model, the
// OpenFeature-style provider contract, and deterministic local evaluation.
package provider

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"strings"
)

// Reason values mirror OpenFeature resolution reasons where practical.
const (
	ReasonDefault        = "DEFAULT"
	ReasonKillSwitch     = "KILL_SWITCH"
	ReasonDisabled       = "DISABLED"
	ReasonTargetingMatch = "TARGETING_MATCH"
	ReasonPercentage     = "PERCENTAGE"
	ReasonVariant        = "VARIANT"
)

// ErrUnknownFlag marks an evaluation with no matching definition.
var ErrUnknownFlag = errors.New("flag not found")

// Variant is one flag value choice.
type Variant struct {
	Value any `json:"value" yaml:"value"`
}

// TargetingRule matches an evaluation context attribute.
type TargetingRule struct {
	Attribute string   `json:"attribute" yaml:"attribute"`
	Operator  string   `json:"operator" yaml:"operator"`
	Values    []string `json:"values" yaml:"values"`
	Variant   string   `json:"variant,omitempty" yaml:"variant,omitempty"`
}

// Stickiness configures deterministic percentage bucketing.
type Stickiness struct {
	Attribute string `json:"attribute" yaml:"attribute"`
	Salt      string `json:"salt" yaml:"salt"`
}

// Rollout enables deterministic percentage exposure to a variant.
type Rollout struct {
	Percentage float64    `json:"percentage" yaml:"percentage"`
	Variant    string     `json:"variant,omitempty" yaml:"variant,omitempty"`
	Stickiness Stickiness `json:"stickiness" yaml:"stickiness"`
}

// Flag is a service-owned feature flag definition.
type Flag struct {
	Key            string          `json:"key" yaml:"key"`
	Tenant         string          `json:"tenant,omitempty" yaml:"tenant,omitempty"`
	Partition      string          `json:"partition,omitempty" yaml:"partition,omitempty"`
	Description    string          `json:"description,omitempty" yaml:"description,omitempty"`
	Variants       map[string]any  `json:"variants" yaml:"variants"`
	DefaultVariant string          `json:"defaultVariant" yaml:"defaultVariant"`
	Targeting      []TargetingRule `json:"targeting,omitempty" yaml:"targeting,omitempty"`
	Rollout        *Rollout        `json:"rollout,omitempty" yaml:"rollout,omitempty"`
	KillSwitch     bool            `json:"killSwitch" yaml:"killSwitch"`
	OnError        string          `json:"onError,omitempty" yaml:"onError,omitempty"`
	Disabled       bool            `json:"disabled,omitempty" yaml:"disabled,omitempty"`
	Version        int             `json:"version,omitempty" yaml:"version,omitempty"`
}

// EvalContext identifies the caller and attributes used for targeting.
type EvalContext struct {
	Tenant     string         `json:"tenant,omitempty"`
	Partition  string         `json:"partition,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// Result is the resolved value and why it was chosen.
type Result struct {
	FlagKey string `json:"flagKey"`
	Variant string `json:"variant,omitempty"`
	Value   any    `json:"value"`
	Reason  string `json:"reason"`
	Warning string `json:"warning,omitempty"`
}

// Provider is the OpenFeature-compatible provider surface.
type Provider interface {
	Name() string
	Flags(ctx context.Context) ([]Flag, error)
	Evaluate(ctx context.Context, key string, evalCtx EvalContext, defaultValue any) (Result, error)
}

// ValidateFlag checks a flag definition before it is persisted.
func ValidateFlag(flag *Flag) error {
	if flag == nil {
		return errors.New("flag is required")
	}
	flag.Key = strings.TrimSpace(flag.Key)
	if flag.Key == "" {
		return errors.New("flag key is required")
	}
	if len(flag.Key) > 128 {
		return errors.New("flag key is too long")
	}
	if len(flag.Variants) == 0 {
		return errors.New("flag variants are required")
	}
	if flag.DefaultVariant == "" {
		return errors.New("flag defaultVariant is required")
	}
	if _, ok := flag.Variants[flag.DefaultVariant]; !ok {
		return fmt.Errorf("defaultVariant %q is not present in variants", flag.DefaultVariant)
	}
	if flag.Rollout != nil {
		if flag.Rollout.Percentage < 0 || flag.Rollout.Percentage > 100 {
			return errors.New("rollout percentage must be between 0 and 100")
		}
		if target := flag.Rollout.Variant; target != "" {
			if _, ok := flag.Variants[target]; !ok {
				return fmt.Errorf("rollout variant %q is not present in variants", target)
			}
		}
	}
	for i, rule := range flag.Targeting {
		switch rule.Operator {
		case "", "in", "not_in", "equals", "contains":
		default:
			return fmt.Errorf("targeting[%d] has unknown operator %q", i, rule.Operator)
		}
		if rule.Variant != "" {
			if _, ok := flag.Variants[rule.Variant]; !ok {
				return fmt.Errorf("targeting[%d] variant %q is not present in variants", i, rule.Variant)
			}
		}
	}
	switch flag.OnError {
	case "", "default", "off", "fail-closed":
	default:
		return fmt.Errorf("onError %q must be default, off, or fail-closed", flag.OnError)
	}
	return nil
}

// EvaluateFlag applies the resolution order: kill switch, disabled, targeting,
// percentage bucket, default variant. It never panics on malformed variants.
func EvaluateFlag(flag Flag, evalCtx EvalContext, defaultValue any) (Result, error) {
	if flag.KillSwitch {
		if value, ok := flag.Variants["off"]; ok {
			return Result{FlagKey: flag.Key, Variant: "off", Value: value, Reason: ReasonKillSwitch}, nil
		}
		return Result{FlagKey: flag.Key, Value: defaultValue, Reason: ReasonKillSwitch}, nil
	}
	if flag.Disabled {
		return Result{FlagKey: flag.Key, Value: defaultValue, Reason: ReasonDisabled}, nil
	}
	for _, rule := range flag.Targeting {
		if !matchRule(rule, evalCtx) {
			continue
		}
		variant := rule.Variant
		if variant == "" {
			variant = firstMatchingVariant(flag)
		}
		if value, ok := flag.Variants[variant]; ok {
			return Result{FlagKey: flag.Key, Variant: variant, Value: value, Reason: ReasonTargetingMatch}, nil
		}
	}
	if flag.Rollout != nil && flag.Rollout.Percentage > 0 {
		variant := flag.Rollout.Variant
		if variant == "" {
			if _, ok := flag.Variants["on"]; ok {
				variant = "on"
			}
		}
		if variant != "" {
			if bucket(flag.Key, evalCtx, flag.Rollout.Stickiness) < flag.Rollout.Percentage {
				if value, ok := flag.Variants[variant]; ok {
					return Result{FlagKey: flag.Key, Variant: variant, Value: value, Reason: ReasonPercentage}, nil
				}
			} else if value, ok := flag.Variants[flag.DefaultVariant]; ok {
				return Result{FlagKey: flag.Key, Variant: flag.DefaultVariant, Value: value, Reason: ReasonDefault}, nil
			}
		}
	}
	if value, ok := flag.Variants[flag.DefaultVariant]; ok {
		return Result{FlagKey: flag.Key, Variant: flag.DefaultVariant, Value: value, Reason: ReasonDefault}, nil
	}
	return Result{FlagKey: flag.Key, Value: defaultValue, Reason: ReasonDefault}, nil
}

func firstMatchingVariant(flag Flag) string {
	if flag.Rollout != nil && flag.Rollout.Variant != "" {
		return flag.Rollout.Variant
	}
	if _, ok := flag.Variants["on"]; ok {
		return "on"
	}
	return flag.DefaultVariant
}

func matchRule(rule TargetingRule, evalCtx EvalContext) bool {
	actual := contextAttribute(evalCtx, rule.Attribute)
	switch rule.Operator {
	case "not_in":
		for _, v := range rule.Values {
			if actual == v {
				return false
			}
		}
		return true
	case "equals":
		return len(rule.Values) > 0 && actual == rule.Values[0]
	case "contains":
		for _, v := range rule.Values {
			if v != "" && strings.Contains(actual, v) {
				return true
			}
		}
		return false
	default: // "in"
		for _, v := range rule.Values {
			if actual == v {
				return true
			}
		}
		return false
	}
}

func contextAttribute(ctx EvalContext, attribute string) string {
	switch strings.ToLower(strings.TrimSpace(attribute)) {
	case "tenant":
		return ctx.Tenant
	case "partition":
		return ctx.Partition
	}
	if ctx.Attributes == nil {
		return ""
	}
	if value, ok := ctx.Attributes[attribute]; ok {
		return fmt.Sprint(value)
	}
	for key, value := range ctx.Attributes {
		if strings.EqualFold(key, attribute) {
			return fmt.Sprint(value)
		}
	}
	return ""
}

// Bucket returns a deterministic 0..100 value using FNV-1a 32 over
// salt + flag key + stickiness attribute value.
func Bucket(flagKey string, evalCtx EvalContext, stickiness Stickiness) float64 {
	return bucket(flagKey, evalCtx, stickiness)
}

func bucket(flagKey string, evalCtx EvalContext, stickiness Stickiness) float64 {
	attribute := stickiness.Attribute
	if strings.TrimSpace(attribute) == "" {
		attribute = "user_id"
	}
	key := stickiness.Salt + ":" + flagKey + ":" + contextAttribute(evalCtx, attribute)
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return float64(h.Sum32()%10000) / 100.0
}
