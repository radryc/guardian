package hcldsl

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
)

func formatRange(rng hcl.Range) string {
	if rng.Filename == "" {
		return "HCL"
	}
	return fmt.Sprintf("%s:%d,%d", rng.Filename, rng.Start.Line, rng.Start.Column)
}

func sortedAttrNames(body *hclsyntax.Body) []string {
	names := make([]string, 0, len(body.Attributes))
	for name := range body.Attributes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func checkBody(path string, block *hclsyntax.Block, allowedAttrs []string, allowedBlocks map[string]bool) error {
	attrs := map[string]bool{}
	for _, name := range allowedAttrs {
		attrs[name] = true
	}
	for _, name := range sortedAttrNames(block.Body) {
		if !attrs[name] {
			attr := block.Body.Attributes[name]
			return fmt.Errorf("%s: unsupported attribute %q in %s block", formatRange(attr.SrcRange), name, block.Type)
		}
	}
	for _, child := range block.Body.Blocks {
		if allowedBlocks == nil || !allowedBlocks[child.Type] {
			rng := child.TypeRange
			if path != "" && rng.Filename == "" {
				rng.Filename = path
			}
			return fmt.Errorf("%s: unsupported block %q in %s block", formatRange(rng), child.Type, block.Type)
		}
	}
	return nil
}

func blocksOfType(body *hclsyntax.Body, typ string) []*hclsyntax.Block {
	out := []*hclsyntax.Block{}
	for _, block := range body.Blocks {
		if block.Type == typ {
			out = append(out, block)
		}
	}
	return out
}

func singleBlock(path string, body *hclsyntax.Body, typ string) (*hclsyntax.Block, error) {
	items := blocksOfType(body, typ)
	if len(items) == 0 {
		return nil, nil
	}
	if len(items) > 1 {
		return nil, fmt.Errorf("%s: block %q may appear at most once", formatRange(items[1].TypeRange), typ)
	}
	if len(items[0].Labels) != 0 {
		return nil, fmt.Errorf("%s: block %q does not accept labels", formatRange(items[0].TypeRange), typ)
	}
	return items[0], nil
}

func evalString(expr hclsyntax.Expression, ctx *hcl.EvalContext) (string, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return "", err
	}
	if val.IsNull() {
		return "", fmt.Errorf("expected string, got null")
	}
	out, convErr := convert.Convert(val, cty.String)
	if convErr != nil {
		return "", convErr
	}
	return out.AsString(), nil
}

func evalBool(expr hclsyntax.Expression, ctx *hcl.EvalContext) (bool, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return false, err
	}
	if val.IsNull() {
		return false, fmt.Errorf("expected bool, got null")
	}
	out, convErr := convert.Convert(val, cty.Bool)
	if convErr != nil {
		return false, convErr
	}
	return out.True(), nil
}

func evalInt(expr hclsyntax.Expression, ctx *hcl.EvalContext) (int, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return 0, err
	}
	if val.IsNull() {
		return 0, fmt.Errorf("expected number, got null")
	}
	out, convErr := convert.Convert(val, cty.Number)
	if convErr != nil {
		return 0, convErr
	}
	bf := out.AsBigFloat()
	if !bf.IsInt() {
		return 0, fmt.Errorf("expected an integer, got %s", bf.Text('f', -1))
	}
	i, acc := bf.Int64()
	if acc != 0 || i > math.MaxInt32 || i < math.MinInt32 {
		if i > math.MaxInt64 || i < math.MinInt64 {
			return 0, fmt.Errorf("integer out of range")
		}
	}
	return int(i), nil
}

func evalFloat(expr hclsyntax.Expression, ctx *hcl.EvalContext) (float64, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return 0, err
	}
	if val.IsNull() {
		return 0, fmt.Errorf("expected number, got null")
	}
	out, convErr := convert.Convert(val, cty.Number)
	if convErr != nil {
		return 0, convErr
	}
	f, _ := out.AsBigFloat().Float64()
	return f, nil
}

func evalStringList(expr hclsyntax.Expression, ctx *hcl.EvalContext) ([]string, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return nil, err
	}
	if val.IsNull() {
		return nil, nil
	}
	ty := val.Type()
	if !ty.IsListType() && !ty.IsTupleType() && !ty.IsSetType() {
		return nil, fmt.Errorf("expected a list of strings, got %s", ty.FriendlyName())
	}
	items := val.AsValueSlice()
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item.IsNull() {
			return nil, fmt.Errorf("list of strings must not contain null")
		}
		s, convErr := convert.Convert(item, cty.String)
		if convErr != nil {
			return nil, fmt.Errorf("list element: %v", convErr)
		}
		out = append(out, s.AsString())
	}
	return out, nil
}

func evalIntList(expr hclsyntax.Expression, ctx *hcl.EvalContext) ([]int, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return nil, err
	}
	if val.IsNull() {
		return nil, nil
	}
	ty := val.Type()
	if !ty.IsListType() && !ty.IsTupleType() && !ty.IsSetType() {
		return nil, fmt.Errorf("expected a list of numbers, got %s", ty.FriendlyName())
	}
	items := val.AsValueSlice()
	out := make([]int, 0, len(items))
	for _, item := range items {
		if item.IsNull() {
			return nil, fmt.Errorf("list of numbers must not contain null")
		}
		n, convErr := convert.Convert(item, cty.Number)
		if convErr != nil {
			return nil, fmt.Errorf("list element: %v", convErr)
		}
		bf := n.AsBigFloat()
		if !bf.IsInt() {
			return nil, fmt.Errorf("list element must be an integer")
		}
		i, _ := bf.Int64()
		out = append(out, int(i))
	}
	return out, nil
}

func evalStringMap(expr hclsyntax.Expression, ctx *hcl.EvalContext) (map[string]string, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return nil, err
	}
	if val.IsNull() {
		return nil, nil
	}
	ty := val.Type()
	if !ty.IsMapType() && !ty.IsObjectType() {
		return nil, fmt.Errorf("expected a map of strings, got %s", ty.FriendlyName())
	}
	out := map[string]string{}
	for key, item := range val.AsValueMap() {
		if item.IsNull() {
			return nil, fmt.Errorf("map value %q must not be null", key)
		}
		s, convErr := convert.Convert(item, cty.String)
		if convErr != nil {
			return nil, fmt.Errorf("map value %q: %v", key, convErr)
		}
		out[key] = s.AsString()
	}
	return out, nil
}

func evalAnyList(expr hclsyntax.Expression, ctx *hcl.EvalContext) ([]any, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return nil, err
	}
	if val.IsNull() {
		return nil, nil
	}
	ty := val.Type()
	if !ty.IsListType() && !ty.IsTupleType() && !ty.IsSetType() {
		return nil, fmt.Errorf("expected a list, got %s", ty.FriendlyName())
	}
	goVal, err := ctyToGo(val)
	if err != nil {
		return nil, err
	}
	out, ok := goVal.([]any)
	if !ok {
		return nil, fmt.Errorf("expected a list")
	}
	return out, nil
}

func evalObjectMap(expr hclsyntax.Expression, ctx *hcl.EvalContext) (map[string]any, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return nil, err
	}
	if val.IsNull() {
		return nil, nil
	}
	ty := val.Type()
	if !ty.IsObjectType() && !ty.IsMapType() {
		return nil, fmt.Errorf("expected an object, got %s", ty.FriendlyName())
	}
	goVal, err := ctyToGo(val)
	if err != nil {
		return nil, err
	}
	out, ok := goVal.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected an object")
	}
	return out, nil
}

func evalAny(expr hclsyntax.Expression, ctx *hcl.EvalContext) (any, error) {
	val, err := evalExpr(expr, ctx)
	if err != nil {
		return nil, err
	}
	return ctyToGo(val)
}

// attr helper wrappers keep decoding blocks compact and explicit.

func stringAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) (string, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return "", false, nil
	}
	val, err := evalString(attr.Expr, ctx)
	if err != nil {
		return "", true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func boolAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) (bool, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return false, false, nil
	}
	val, err := evalBool(attr.Expr, ctx)
	if err != nil {
		return false, true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func intAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) (int, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return 0, false, nil
	}
	val, err := evalInt(attr.Expr, ctx)
	if err != nil {
		return 0, true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func floatAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) (float64, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return 0, false, nil
	}
	val, err := evalFloat(attr.Expr, ctx)
	if err != nil {
		return 0, true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func stringsAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) ([]string, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return nil, false, nil
	}
	val, err := evalStringList(attr.Expr, ctx)
	if err != nil {
		return nil, true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func intsAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) ([]int, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return nil, false, nil
	}
	val, err := evalIntList(attr.Expr, ctx)
	if err != nil {
		return nil, true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func stringMapAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) (map[string]string, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return nil, false, nil
	}
	val, err := evalStringMap(attr.Expr, ctx)
	if err != nil {
		return nil, true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func anyListAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) ([]any, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return nil, false, nil
	}
	val, err := evalAnyList(attr.Expr, ctx)
	if err != nil {
		return nil, true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func objectAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) (map[string]any, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return nil, false, nil
	}
	val, err := evalObjectMap(attr.Expr, ctx)
	if err != nil {
		return nil, true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func anyAttr(block *hclsyntax.Block, name string, ctx *hcl.EvalContext) (any, bool, error) {
	attr, ok := block.Body.Attributes[name]
	if !ok {
		return nil, false, nil
	}
	val, err := evalAny(attr.Expr, ctx)
	if err != nil {
		return nil, true, fmt.Errorf("%s: attribute %q: %w", formatRange(attr.SrcRange), name, err)
	}
	return val, true, nil
}

func decodeMetadata(block *hclsyntax.Block, ctx *hcl.EvalContext) (map[string]any, error) {
	if err := checkBody(block.TypeRange.Filename, block, []string{"labels"}, nil); err != nil {
		return nil, err
	}
	out := map[string]any{}
	if labels, ok, err := stringMapAttr(block, "labels", ctx); err != nil {
		return nil, err
	} else if ok {
		out["labels"] = labels
	}
	return out, nil
}

func decodeTarget(block *hclsyntax.Block, ctx *hcl.EvalContext) (map[string]any, error) {
	if err := checkBody(block.TypeRange.Filename, block, []string{"cluster", "namespace", "region", "account"}, nil); err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, field := range []struct {
		attr string
		key  string
	}{
		{"cluster", "cluster"},
		{"namespace", "namespace"},
		{"region", "region"},
		{"account", "account"},
	} {
		val, ok, err := stringAttr(block, field.attr, ctx)
		if err != nil {
			return nil, err
		}
		if ok {
			out[field.key] = val
		}
	}
	return out, nil
}

func decodeReconciliation(block *hclsyntax.Block, ctx *hcl.EvalContext) (map[string]any, error) {
	if err := checkBody(block.TypeRange.Filename, block, []string{"mode", "interval", "jitter_percent"}, nil); err != nil {
		return nil, err
	}
	out := map[string]any{}
	if val, ok, err := stringAttr(block, "mode", ctx); err != nil {
		return nil, err
	} else if ok {
		out["mode"] = val
	}
	if val, ok, err := stringAttr(block, "interval", ctx); err != nil {
		return nil, err
	} else if ok {
		out["interval"] = val
	}
	if val, ok, err := intAttr(block, "jitter_percent", ctx); err != nil {
		return nil, err
	} else if ok {
		out["jitterPercent"] = val
	}
	return out, nil
}

func decodeObservability(block *hclsyntax.Block, ctx *hcl.EvalContext) (map[string]any, error) {
	attrs := []struct {
		hcl string
		key string
	}{
		{"auto_instrument", "autoInstrument"},
		{"service_name", "serviceName"},
		{"otlp_endpoint", "otlpEndpoint"},
		{"cloudwatch", "cloudwatch"},
		{"instrumentation", "instrumentation"},
	}
	if err := checkBody(block.TypeRange.Filename, block, []string{
		"enabled", "auto_instrument", "service_name", "otlp_endpoint", "cloudwatch", "instrumentation",
	}, nil); err != nil {
		return nil, err
	}
	out := map[string]any{}
	if val, ok, err := boolAttr(block, "enabled", ctx); err != nil {
		return nil, err
	} else if ok {
		out["enabled"] = val
	}
	for _, field := range attrs {
		val, ok, err := stringAttr(block, field.hcl, ctx)
		if err != nil {
			return nil, err
		}
		if ok {
			out[field.key] = val
		}
	}
	return out, nil
}

func decodeProbes(block *hclsyntax.Block, ctx *hcl.EvalContext) (map[string]any, error) {
	if err := checkBody(block.TypeRange.Filename, block, []string{
		"enabled", "interval", "timeout", "retries", "http_paths", "tcp_ports", "max_targets", "allow_external",
	}, nil); err != nil {
		return nil, err
	}
	out := map[string]any{}
	if val, ok, err := boolAttr(block, "enabled", ctx); err != nil {
		return nil, err
	} else if ok {
		out["enabled"] = val
	}
	for _, name := range []string{"interval", "timeout"} {
		val, ok, err := stringAttr(block, name, ctx)
		if err != nil {
			return nil, err
		}
		if ok {
			out[name] = val
		}
	}
	if val, ok, err := intAttr(block, "retries", ctx); err != nil {
		return nil, err
	} else if ok {
		out["retries"] = val
	}
	if val, ok, err := stringsAttr(block, "http_paths", ctx); err != nil {
		return nil, err
	} else if ok {
		out["httpPaths"] = val
	}
	if val, ok, err := intsAttr(block, "tcp_ports", ctx); err != nil {
		return nil, err
	} else if ok {
		out["tcpPorts"] = val
	}
	if val, ok, err := intAttr(block, "max_targets", ctx); err != nil {
		return nil, err
	} else if ok {
		out["maxTargets"] = val
	}
	if val, ok, err := boolAttr(block, "allow_external", ctx); err != nil {
		return nil, err
	} else if ok {
		out["allowExternal"] = val
	}
	return out, nil
}

func decodeCapacity(block *hclsyntax.Block, ctx *hcl.EvalContext) (map[string]any, error) {
	if err := checkBody(block.TypeRange.Filename, block, []string{
		"pool_set", "home_pool", "strategy", "min_warm_per_spill_pool", "max_hourly_spend_usd", "version_skew_policy",
	}, nil); err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, field := range []struct{ hcl, key string }{
		{"pool_set", "poolSet"},
		{"home_pool", "homePool"},
		{"strategy", "strategy"},
		{"version_skew_policy", "versionSkewPolicy"},
	} {
		val, ok, err := stringAttr(block, field.hcl, ctx)
		if err != nil {
			return nil, err
		}
		if ok {
			out[field.key] = val
		}
	}
	if val, ok, err := intAttr(block, "min_warm_per_spill_pool", ctx); err != nil {
		return nil, err
	} else if ok {
		out["minWarmPerSpillPool"] = val
	}
	if val, ok, err := floatAttr(block, "max_hourly_spend_usd", ctx); err != nil {
		return nil, err
	} else if ok {
		out["maxHourlySpendUsd"] = val
	}
	return out, nil
}

func decodeDefaults(block *hclsyntax.Block, ctx *hcl.EvalContext) (map[string]any, error) {
	if err := checkBody(block.TypeRange.Filename, block, []string{"target_pusher"}, map[string]bool{
		"target": true, "capacity": true, "observability": true, "probes": true,
	}); err != nil {
		return nil, err
	}
	out := map[string]any{}
	if val, ok, err := stringAttr(block, "target_pusher", ctx); err != nil {
		return nil, err
	} else if ok {
		out["targetPusher"] = val
	}
	if target, err := singleBlock("", block.Body, "target"); err != nil {
		return nil, err
	} else if target != nil {
		decoded, decodeErr := decodeTarget(target, ctx)
		if decodeErr != nil {
			return nil, decodeErr
		}
		out["target"] = decoded
	}
	if capacity, err := singleBlock("", block.Body, "capacity"); err != nil {
		return nil, err
	} else if capacity != nil {
		decoded, decodeErr := decodeCapacity(capacity, ctx)
		if decodeErr != nil {
			return nil, decodeErr
		}
		out["capacity"] = decoded
	}
	if obs, err := singleBlock("", block.Body, "observability"); err != nil {
		return nil, err
	} else if obs != nil {
		decoded, decodeErr := decodeObservability(obs, ctx)
		if decodeErr != nil {
			return nil, decodeErr
		}
		out["observability"] = decoded
	}
	if probes, err := singleBlock("", block.Body, "probes"); err != nil {
		return nil, err
	} else if probes != nil {
		decoded, decodeErr := decodeProbes(probes, ctx)
		if decodeErr != nil {
			return nil, decodeErr
		}
		out["probes"] = decoded
	}
	return out, nil
}

func decodePartition(block *hclsyntax.Block, ctx *hcl.EvalContext) (string, map[string]any, error) {
	if len(block.Labels) != 1 || strings.TrimSpace(block.Labels[0]) == "" {
		return "", nil, fmt.Errorf("%s: partition block requires exactly one name label", formatRange(block.TypeRange))
	}
	name := block.Labels[0]
	if err := checkBody(block.TypeRange.Filename, block,
		[]string{"enabled", "deletion_policy", "labels", "sets", "primary_set", "values", "quota"},
		map[string]bool{"metadata": true, "reconciliation": true, "defaults": true},
	); err != nil {
		return "", nil, err
	}
	metadata := map[string]any{"name": name}
	if meta, err := singleBlock("", block.Body, "metadata"); err != nil {
		return "", nil, err
	} else if meta != nil {
		decoded, decodeErr := decodeMetadata(meta, ctx)
		if decodeErr != nil {
			return "", nil, decodeErr
		}
		for k, v := range decoded {
			metadata[k] = v
		}
	}
	spec := map[string]any{}
	if val, ok, err := boolAttr(block, "enabled", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["enabled"] = val
	}
	deletionPolicy := "orphan"
	if val, ok, err := stringAttr(block, "deletion_policy", ctx); err != nil {
		return "", nil, err
	} else if ok {
		deletionPolicy = val
	}
	spec["deletionPolicy"] = deletionPolicy
	if labels, ok, err := stringMapAttr(block, "labels", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["labels"] = labels
	}
	if sets, ok, err := stringsAttr(block, "sets", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["sets"] = sets
	}
	if primarySet, ok, err := stringAttr(block, "primary_set", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["primarySet"] = primarySet
	}
	if values, ok, err := objectAttr(block, "values", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["values"] = values
	}
	if quota, ok, err := objectAttr(block, "quota", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["quota"] = quota
	}
	if rec, err := singleBlock("", block.Body, "reconciliation"); err != nil {
		return "", nil, err
	} else if rec != nil {
		decoded, decodeErr := decodeReconciliation(rec, ctx)
		if decodeErr != nil {
			return "", nil, decodeErr
		}
		spec["reconciliation"] = decoded
	}
	if defaults, err := singleBlock("", block.Body, "defaults"); err != nil {
		return "", nil, err
	} else if defaults != nil {
		decoded, decodeErr := decodeDefaults(defaults, ctx)
		if decodeErr != nil {
			return "", nil, decodeErr
		}
		spec["defaults"] = decoded
	}
	doc := map[string]any{
		"apiVersion": "guardian/v1alpha1",
		"kind":       "Partition",
		"metadata":   metadata,
		"spec":       spec,
	}
	return name, doc, nil
}

func decodeIntent(block *hclsyntax.Block, ctx *hcl.EvalContext) (string, map[string]any, error) {
	if len(block.Labels) != 1 || strings.TrimSpace(block.Labels[0]) == "" {
		return "", nil, fmt.Errorf("%s: intent block requires exactly one name label", formatRange(block.TypeRange))
	}
	name := block.Labels[0]
	if err := checkBody(block.TypeRange.Filename, block,
		[]string{"intent_type", "implementation", "joins", "target_pusher", "locked", "values", "hints"},
		map[string]bool{"metadata": true, "target": true, "asset": true},
	); err != nil {
		return "", nil, err
	}
	metadata := map[string]any{"name": name}
	if meta, err := singleBlock("", block.Body, "metadata"); err != nil {
		return "", nil, err
	} else if meta != nil {
		decoded, decodeErr := decodeMetadata(meta, ctx)
		if decodeErr != nil {
			return "", nil, decodeErr
		}
		for k, v := range decoded {
			metadata[k] = v
		}
	}
	spec := map[string]any{}
	if val, ok, err := stringAttr(block, "intent_type", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["intentType"] = val
	}
	if val, ok, err := stringAttr(block, "implementation", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["implementation"] = val
	}
	if vals, ok, err := stringsAttr(block, "joins", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["joins"] = vals
	}
	if val, ok, err := stringAttr(block, "target_pusher", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["targetPusher"] = val
	}
	if val, ok, err := boolAttr(block, "locked", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["locked"] = val
	}
	if vals, ok, err := objectAttr(block, "values", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["values"] = vals
	}
	if hints, ok, err := anyListAttr(block, "hints", ctx); err != nil {
		return "", nil, err
	} else if ok {
		spec["hints"] = hints
	}
	if target, err := singleBlock("", block.Body, "target"); err != nil {
		return "", nil, err
	} else if target != nil {
		decoded, decodeErr := decodeTarget(target, ctx)
		if decodeErr != nil {
			return "", nil, decodeErr
		}
		spec["target"] = decoded
	}
	assets := []any{}
	for _, assetBlock := range blocksOfType(block.Body, "asset") {
		decoded, decodeErr := decodeAsset(assetBlock, ctx)
		if decodeErr != nil {
			return "", nil, decodeErr
		}
		assets = append(assets, decoded)
	}
	spec["assets"] = assets
	doc := map[string]any{
		"apiVersion": "guardian/v1alpha1",
		"kind":       "Intent",
		"metadata":   metadata,
		"spec":       spec,
	}
	return name, doc, nil
}

func decodeAsset(block *hclsyntax.Block, ctx *hcl.EvalContext) (map[string]any, error) {
	if len(block.Labels) != 1 || strings.TrimSpace(block.Labels[0]) == "" {
		return nil, fmt.Errorf("%s: asset block requires exactly one name label", formatRange(block.TypeRange))
	}
	if err := checkBody(block.TypeRange.Filename, block, []string{
		"type", "version", "depends_on", "flow_metric_groups", "payload", "properties", "rollout", "skip", "values", "hints",
	}, nil); err != nil {
		return nil, err
	}
	out := map[string]any{"name": block.Labels[0]}
	if val, ok, err := stringAttr(block, "type", ctx); err != nil {
		return nil, err
	} else if ok {
		out["type"] = val
	}
	if val, ok, err := stringAttr(block, "version", ctx); err != nil {
		return nil, err
	} else if ok {
		out["version"] = val
	}
	if vals, ok, err := stringsAttr(block, "depends_on", ctx); err != nil {
		return nil, err
	} else if ok {
		out["dependsOn"] = vals
	}
	if vals, ok, err := stringsAttr(block, "flow_metric_groups", ctx); err != nil {
		return nil, err
	} else if ok {
		out["flowMetricGroups"] = vals
	}
	if payload, ok, err := stringMapAttr(block, "payload", ctx); err != nil {
		return nil, err
	} else if ok {
		out["payload"] = payload
	}
	if props, ok, err := objectAttr(block, "properties", ctx); err != nil {
		return nil, err
	} else if ok {
		out["properties"] = props
	}
	if rollout, ok, err := objectAttr(block, "rollout", ctx); err != nil {
		return nil, err
	} else if ok {
		out["rollout"] = rollout
	}
	if skip, ok, err := boolAttr(block, "skip", ctx); err != nil {
		return nil, err
	} else if ok {
		out["skip"] = skip
	}
	if vals, ok, err := objectAttr(block, "values", ctx); err != nil {
		return nil, err
	} else if ok {
		out["values"] = vals
	}
	if hints, ok, err := anyListAttr(block, "hints", ctx); err != nil {
		return nil, err
	} else if ok {
		out["hints"] = hints
	}
	return out, nil
}
