// Package hcldsl embeds a deterministic HCL (Terraform-syntax) interpreter for
// Guardian partitions. It compiles *.hcl bundles into canonical Guardian
// manifest YAML and uses no state files, providers, plugins, or external tofu
// binary.
package hcldsl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/typeexpr"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
	"gopkg.in/yaml.v3"
)

// Options controls HCL bundle compilation.
type Options struct {
	// VarFiles are extra .tfvars files applied after auto-loaded files.
	// Relative paths resolve against the partition directory.
	VarFiles []string
	// Vars are explicit variable overrides applied last.
	Vars map[string]any
}

// Result is the compiled canonical manifest set for one HCL bundle.
type Result struct {
	PartitionName string
	PartitionYAML []byte
	IntentYAML    map[string][]byte
	// IntentSources maps an intent name to its bundle-relative source file.
	IntentSources map[string]string
	// SourceFiles lists bundle-relative HCL/tfvars files consumed while
	// compiling. They are source artifacts and are not written to the store.
	SourceFiles []string
	Variables   map[string]any
}

// HasBundle reports whether dir contains an HCL partition bundle.
func HasBundle(dir string) (bool, error) {
	_, err := os.Stat(filepath.Join(dir, "partition.hcl"))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

type sourceFile struct {
	path     string // bundle-relative slash path
	abs      string
	body     *hclsyntax.Body
	raw      []byte
	isIntent bool
}

type varDecl struct {
	name        string
	typ         cty.Type
	hasType     bool
	hasDefault  bool
	defaultVal  cty.Value
	description string
	sensitive   bool
	block       *hclsyntax.Block
	file        string
}

type localDef struct {
	name string
	expr hclsyntax.Expression
	rng  hcl.Range
}

type varValue struct {
	val    cty.Value
	source string
}

type blockRef struct {
	file  *sourceFile
	block *hclsyntax.Block
}

type parsedBundle struct {
	dir        string
	files      []*sourceFile
	vars       map[string]*varDecl
	locals     map[string]*localDef
	partitions []blockRef
	intents    []blockRef
	sources    []string
}

// CompileDir parses an HCL partition directory and returns canonical manifest
// YAML. Validation against the Guardian schema is performed by the caller via
// the existing bundle normalization path.
func CompileDir(dir string, opts Options) (*Result, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	pb, err := parseBundle(absDir)
	if err != nil {
		return nil, err
	}
	decls := pb.vars
	resolvedVars, err := resolveVars(absDir, pb, decls, opts)
	if err != nil {
		return nil, err
	}
	resolvedLocals, err := resolveLocals(pb, resolvedVars)
	if err != nil {
		return nil, err
	}
	ctx := &hcl.EvalContext{
		Variables: map[string]cty.Value{
			"var":   objectOrEmpty(resolvedVars),
			"local": objectOrEmpty(resolvedLocals),
		},
		Functions: Functions(absDir),
	}

	if len(pb.partitions) == 0 {
		return nil, fmt.Errorf("HCL bundle %s: missing partition block", dir)
	}
	if len(pb.partitions) > 1 {
		return nil, fmt.Errorf("HCL bundle %s: %s: expected exactly one partition block, found %d", dir, pb.partitions[1].file.path, len(pb.partitions))
	}
	partRef := pb.partitions[0]
	partName, partDoc, err := decodePartition(partRef.block, ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", partRef.file.path, err)
	}

	res := &Result{
		PartitionName: partName,
		IntentYAML:    map[string][]byte{},
		IntentSources: map[string]string{},
		Variables:     map[string]any{},
	}
	res.PartitionYAML, err = marshalYAML(partDoc)
	if err != nil {
		return nil, fmt.Errorf("encode partition %s: %w", partName, err)
	}
	for _, ref := range pb.intents {
		intentName, doc, decodeErr := decodeIntent(ref.block, ctx)
		if decodeErr != nil {
			return nil, fmt.Errorf("%s: %w", ref.file.path, decodeErr)
		}
		if _, exists := res.IntentYAML[intentName]; exists {
			return nil, fmt.Errorf("%s: duplicate intent %q", ref.file.path, intentName)
		}
		raw, marshalErr := marshalYAML(doc)
		if marshalErr != nil {
			return nil, fmt.Errorf("encode intent %s: %w", intentName, marshalErr)
		}
		res.IntentYAML[intentName] = raw
		res.IntentSources[intentName] = ref.file.path
	}
	res.SourceFiles = append([]string(nil), pb.sources...)
	for name, val := range resolvedVars {
		goVal, convErr := ctyToGo(val)
		if convErr == nil {
			res.Variables[name] = goVal
		}
	}
	return res, nil
}

func parseBundle(dir string) (*parsedBundle, error) {
	pb := &parsedBundle{
		dir:    dir,
		vars:   map[string]*varDecl{},
		locals: map[string]*localDef{},
	}
	rootFiles, err := hclFilesIn(dir, false)
	if err != nil {
		return nil, err
	}
	for _, sf := range rootFiles {
		pb.files = append(pb.files, sf)
	}
	intentDir := filepath.Join(dir, "intents")
	intentFiles, err := hclFilesIn(intentDir, true)
	if err != nil {
		return nil, err
	}
	pb.files = append(pb.files, intentFiles...)
	if len(rootFiles) == 0 {
		return nil, fmt.Errorf("HCL bundle %s: no .hcl files found at partition root", dir)
	}
	for _, sf := range pb.files {
		pb.sources = append(pb.sources, sf.path)
		if len(sf.body.Attributes) > 0 {
			names := sortedAttrNames(sf.body)
			return nil, fmt.Errorf("%s: top-level attributes are not supported (found %q); use blocks", sf.path, names[0])
		}
		for _, block := range sf.body.Blocks {
			switch block.Type {
			case "variable":
				if err := pb.addVariable(sf, block); err != nil {
					return nil, err
				}
			case "locals":
				if err := pb.addLocals(sf, block); err != nil {
					return nil, err
				}
			case "partition":
				if sf.isIntent {
					return nil, fmt.Errorf("%s: partition block must be at the partition root, not under intents/", sf.path)
				}
				if len(block.Labels) != 1 {
					return nil, fmt.Errorf("%s: partition block requires exactly one name label", sf.path)
				}
				pb.partitions = append(pb.partitions, blockRef{file: sf, block: block})
			case "intent":
				if !sf.isIntent {
					return nil, fmt.Errorf("%s: intent blocks must be placed under intents/*.hcl", sf.path)
				}
				if len(block.Labels) != 1 {
					return nil, fmt.Errorf("%s: intent block requires exactly one name label", sf.path)
				}
				pb.intents = append(pb.intents, blockRef{file: sf, block: block})
			default:
				return nil, fmt.Errorf("%s: unsupported top-level block %q", sf.path, block.Type)
			}
		}
	}
	sort.Slice(pb.intents, func(i, j int) bool {
		return pb.intents[i].block.Labels[0] < pb.intents[j].block.Labels[0]
	})
	return pb, nil
}

func hclFilesIn(dir string, isIntent bool) ([]*sourceFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && isIntent {
			return nil, nil
		}
		return nil, fmt.Errorf("read HCL directory %s: %w", dir, err)
	}
	out := make([]*sourceFile, 0)
	prefix := ""
	if isIntent {
		prefix = "intents/"
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".hcl") {
			continue
		}
		abs := filepath.Join(dir, entry.Name())
		raw, readErr := os.ReadFile(abs)
		if readErr != nil {
			return nil, fmt.Errorf("read %s: %w", abs, readErr)
		}
		rel := prefix + entry.Name()
		file, diags := hclsyntax.ParseConfig(raw, rel, hcl.Pos{Line: 1, Column: 1})
		if diags.HasErrors() {
			return nil, fmt.Errorf("parse %s: %s", rel, diags.Error())
		}
		body, ok := file.Body.(*hclsyntax.Body)
		if !ok {
			return nil, fmt.Errorf("parse %s: unexpected HCL body type", rel)
		}
		out = append(out, &sourceFile{
			path:     rel,
			abs:      abs,
			body:     body,
			raw:      raw,
			isIntent: isIntent,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out, nil
}

func (pb *parsedBundle) addVariable(sf *sourceFile, block *hclsyntax.Block) error {
	if len(block.Labels) != 1 {
		return fmt.Errorf("%s: variable block requires exactly one name label", sf.path)
	}
	name := block.Labels[0]
	if name == "" {
		return fmt.Errorf("%s: variable name must not be empty", sf.path)
	}
	if _, exists := pb.vars[name]; exists {
		return fmt.Errorf("%s: duplicate variable %q", sf.path, name)
	}
	if err := checkBody(sf.path, block, []string{"type", "default", "description", "sensitive"}, nil); err != nil {
		return err
	}
	decl := &varDecl{name: name, block: block, file: sf.path}
	if attr, ok := block.Body.Attributes["type"]; ok {
		ty, diags := typeexpr.TypeConstraint(attr.Expr)
		if diags.HasErrors() {
			return fmt.Errorf("%s: variable %q type: %s", sf.path, name, diags.Error())
		}
		decl.typ = ty
		decl.hasType = true
	}
	if attr, ok := block.Body.Attributes["default"]; ok {
		val, diags := attr.Expr.Value(&hcl.EvalContext{})
		if diags.HasErrors() {
			return fmt.Errorf("%s: variable %q default: %s", sf.path, name, diags.Error())
		}
		if decl.hasType {
			converted, err := convert.Convert(val, decl.typ)
			if err != nil {
				return fmt.Errorf("%s: variable %q default: %v", sf.path, name, err)
			}
			val = converted
		}
		decl.defaultVal = val
		decl.hasDefault = true
	}
	if attr, ok := block.Body.Attributes["description"]; ok {
		val, err := evalString(attr.Expr, &hcl.EvalContext{})
		if err != nil {
			return fmt.Errorf("%s: variable %q description: %w", sf.path, name, err)
		}
		decl.description = val
	}
	if attr, ok := block.Body.Attributes["sensitive"]; ok {
		val, err := evalBool(attr.Expr, &hcl.EvalContext{})
		if err != nil {
			return fmt.Errorf("%s: variable %q sensitive: %w", sf.path, name, err)
		}
		decl.sensitive = val
	}
	pb.vars[name] = decl
	return nil
}

func (pb *parsedBundle) addLocals(sf *sourceFile, block *hclsyntax.Block) error {
	if len(block.Labels) != 0 {
		return fmt.Errorf("%s: locals block does not accept labels", sf.path)
	}
	if len(block.Body.Blocks) > 0 {
		return fmt.Errorf("%s: locals block does not accept nested blocks", sf.path)
	}
	for _, name := range sortedAttrNames(block.Body) {
		attr := block.Body.Attributes[name]
		if _, exists := pb.locals[name]; exists {
			return fmt.Errorf("%s: duplicate local %q", sf.path, name)
		}
		pb.locals[name] = &localDef{name: name, expr: attr.Expr, rng: attr.SrcRange}
	}
	return nil
}

func resolveVars(dir string, pb *parsedBundle, decls map[string]*varDecl, opts Options) (map[string]cty.Value, error) {
	overrides := map[string]varValue{}
	files := []string{}
	if _, err := os.Stat(filepath.Join(dir, "terraform.tfvars")); err == nil {
		files = append(files, "terraform.tfvars")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".auto.tfvars") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)
	for _, vf := range files {
		p := filepath.Join(dir, vf)
		rel := filepath.ToSlash(vf)
		if err := applyVarFile(p, rel, decls, overrides); err != nil {
			return nil, err
		}
		pb.sources = append(pb.sources, rel)
	}
	for _, vf := range opts.VarFiles {
		p := vf
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		rel, relErr := filepath.Rel(dir, p)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			rel = p
		} else {
			rel = filepath.ToSlash(rel)
		}
		if _, statErr := os.Stat(p); statErr != nil {
			return nil, fmt.Errorf("var file %s: %w", rel, statErr)
		}
		if err := applyVarFile(p, rel, decls, overrides); err != nil {
			return nil, err
		}
		pb.sources = append(pb.sources, rel)
	}
	for name, raw := range opts.Vars {
		if _, ok := decls[name]; !ok {
			return nil, fmt.Errorf("variable %q is not declared", name)
		}
		val, err := anyToCty(raw)
		if err != nil {
			return nil, fmt.Errorf("variable %q: %w", name, err)
		}
		overrides[name] = varValue{val: val, source: "CLI var"}
	}

	resolved := make(map[string]cty.Value, len(decls))
	for _, name := range sortedVarNames(decls) {
		decl := decls[name]
		var val cty.Value
		switch {
		case overrides[name].source != "":
			val = overrides[name].val
		case decl.hasDefault:
			val = decl.defaultVal
		default:
			return nil, fmt.Errorf("%s: required variable %q has no value (set a default, terraform.tfvars, or *.auto.tfvars)", decl.file, name)
		}
		if decl.hasType {
			if val.IsNull() {
				val = cty.NullVal(decl.typ)
			} else {
				converted, convErr := convert.Convert(val, decl.typ)
				if convErr != nil {
					src := overrides[name].source
					if src == "" {
						src = decl.file
					}
					return nil, fmt.Errorf("%s: variable %q: %v", src, name, convErr)
				}
				val = converted
			}
		}
		resolved[name] = val
	}
	return resolved, nil
}

func applyVarFile(path, displayName string, decls map[string]*varDecl, out map[string]varValue) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read var file %s: %w", displayName, err)
	}
	file, diags := hclsyntax.ParseConfig(raw, displayName, hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		return fmt.Errorf("parse var file %s: %s", displayName, diags.Error())
	}
	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return fmt.Errorf("parse var file %s: unexpected HCL body", displayName)
	}
	if len(body.Blocks) > 0 {
		return fmt.Errorf("%s: var files may only contain variable assignments", displayName)
	}
	for _, name := range sortedAttrNames(body) {
		attr := body.Attributes[name]
		if _, ok := decls[name]; !ok {
			return fmt.Errorf("%s: variable %q is not declared", displayName, name)
		}
		val, diags := attr.Expr.Value(&hcl.EvalContext{})
		if diags.HasErrors() {
			return fmt.Errorf("%s: variable %q: %s", displayName, name, diags.Error())
		}
		out[name] = varValue{val: val, source: displayName}
	}
	return nil
}

func resolveLocals(pb *parsedBundle, vars map[string]cty.Value) (map[string]cty.Value, error) {
	resolved := map[string]cty.Value{}
	state := map[string]int{} // 0 unvisited, 1 visiting, 2 done
	var stack []string
	var visit func(name string) error
	visit = func(name string) error {
		def, ok := pb.locals[name]
		if !ok {
			return fmt.Errorf("unknown local %q", name)
		}
		switch state[name] {
		case 2:
			return nil
		case 1:
			return fmt.Errorf("%s: local dependency cycle: %s", formatRange(def.rng), strings.Join(append(stack, name), " -> "))
		}
		state[name] = 1
		stack = append(stack, name)
		for _, dep := range localDeps(def.expr) {
			if _, exists := pb.locals[dep]; !exists {
				return fmt.Errorf("%s: local %q references unknown local %q", formatRange(def.rng), name, dep)
			}
			if err := visit(dep); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		ctx := &hcl.EvalContext{
			Variables: map[string]cty.Value{
				"var":   objectOrEmpty(vars),
				"local": objectOrEmpty(resolved),
			},
			Functions: Functions(pb.dir),
		}
		val, err := evalExpr(def.expr, ctx)
		if err != nil {
			return fmt.Errorf("%s: local %q: %w", formatRange(def.rng), name, err)
		}
		resolved[name] = val
		state[name] = 2
		return nil
	}
	names := make([]string, 0, len(pb.locals))
	for name := range pb.locals {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := visit(name); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

func localDeps(expr hclsyntax.Expression) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, traversal := range expr.Variables() {
		if traversal.RootName() != "local" || len(traversal) < 2 {
			continue
		}
		step, ok := traversal[1].(hcl.TraverseAttr)
		if !ok {
			continue
		}
		if !seen[step.Name] {
			seen[step.Name] = true
			out = append(out, step.Name)
		}
	}
	sort.Strings(out)
	return out
}

func evalExpr(expr hclsyntax.Expression, ctx *hcl.EvalContext) (cty.Value, error) {
	for _, traversal := range hclsyntax.Variables(expr) {
		switch traversal.RootName() {
		case "intent", "value":
			return cty.UnknownVal(cty.DynamicPseudoType), fmt.Errorf(
				"compile-time HCL cannot reference %s.*; escape Guardian runtime placeholders as $${%s...}",
				traversal.RootName(), traversal.RootName())
		}
	}
	val, diags := expr.Value(ctx)
	if diags.HasErrors() {
		return cty.UnknownVal(cty.DynamicPseudoType), fmt.Errorf("%s", diags.Error())
	}
	return val, nil
}

func objectOrEmpty(values map[string]cty.Value) cty.Value {
	if len(values) == 0 {
		return cty.EmptyObjectVal
	}
	return cty.ObjectVal(values)
}

func sortedVarNames(decls map[string]*varDecl) []string {
	names := make([]string, 0, len(decls))
	for name := range decls {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func marshalYAML(doc any) ([]byte, error) {
	raw, err := yaml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return raw, nil
}
