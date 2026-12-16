package hcldsl

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/tryfunc"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
	"github.com/zclconf/go-cty/cty/function"
	"github.com/zclconf/go-cty/cty/function/stdlib"
	"gopkg.in/yaml.v3"
)

// Functions returns the offline HCL function table available to Guardian
// bundles. Filesystem functions resolve relative to root and reject absolute
// paths and directory escapes. No environment, network, or subprocess
// functions are exposed.
func Functions(root string) map[string]function.Function {
	fns := map[string]function.Function{
		"abs":              stdlib.AbsoluteFunc,
		"ceil":             stdlib.CeilFunc,
		"chomp":            stdlib.ChompFunc,
		"chunklist":        stdlib.ChunklistFunc,
		"coalesce":         stdlib.CoalesceFunc,
		"coalescelist":     stdlib.CoalesceListFunc,
		"compact":          stdlib.CompactFunc,
		"concat":           stdlib.ConcatFunc,
		"contains":         stdlib.ContainsFunc,
		"csvdecode":        stdlib.CSVDecodeFunc,
		"distinct":         stdlib.DistinctFunc,
		"element":          stdlib.ElementFunc,
		"flatten":          stdlib.FlattenFunc,
		"floor":            stdlib.FloorFunc,
		"format":           stdlib.FormatFunc,
		"formatdate":       stdlib.FormatDateFunc,
		"formatlist":       stdlib.FormatListFunc,
		"indent":           stdlib.IndentFunc,
		"join":             stdlib.JoinFunc,
		"jsondecode":       stdlib.JSONDecodeFunc,
		"jsonencode":       stdlib.JSONEncodeFunc,
		"keys":             stdlib.KeysFunc,
		"length":           stdlib.LengthFunc,
		"lookup":           stdlib.LookupFunc,
		"lower":            stdlib.LowerFunc,
		"max":              stdlib.MaxFunc,
		"merge":            stdlib.MergeFunc,
		"min":              stdlib.MinFunc,
		"parseint":         stdlib.ParseIntFunc,
		"regex":            stdlib.RegexFunc,
		"regexall":         stdlib.RegexAllFunc,
		"regexreplace":     stdlib.RegexReplaceFunc,
		"replace":          stdlib.ReplaceFunc,
		"reverse":          stdlib.ReverseListFunc,
		"setintersection":  stdlib.SetIntersectionFunc,
		"setproduct":       stdlib.SetProductFunc,
		"setsubtract":      stdlib.SetSubtractFunc,
		"setsymmetricdiff": stdlib.SetSymmetricDifferenceFunc,
		"setunion":         stdlib.SetUnionFunc,
		"signum":           stdlib.SignumFunc,
		"slice":            stdlib.SliceFunc,
		"sort":             stdlib.SortFunc,
		"split":            stdlib.SplitFunc,
		"strlen":           stdlib.StrlenFunc,
		"substr":           stdlib.SubstrFunc,
		"title":            stdlib.TitleFunc,
		"trim":             stdlib.TrimFunc,
		"trimprefix":       stdlib.TrimPrefixFunc,
		"trimspace":        stdlib.TrimSpaceFunc,
		"trimsuffix":       stdlib.TrimSuffixFunc,
		"upper":            stdlib.UpperFunc,
		"values":           stdlib.ValuesFunc,
		"zipmap":           stdlib.ZipmapFunc,
		"tobool":           conversionFunc(cty.Bool),
		"tonumber":         conversionFunc(cty.Number),
		"tostring":         conversionFunc(cty.String),
		"base64encode":     base64EncodeFunc,
		"base64decode":     base64DecodeFunc,
		"try":              tryfunc.TryFunc,
		"can":              tryfunc.CanFunc,
		"file":             fileFunc(root),
		"fileexists":       fileExistsFunc(root),
		"fileset":          fileSetFunc(root),
		"templatefile":     templateFileFunc(root),
		"yamlencode":       yamlEncodeFunc,
		"yamldecode":       yamlDecodeFunc,
	}
	return fns
}

func conversionFunc(want cty.Type) function.Function {
	return function.New(&function.Spec{
		Params: []function.Parameter{{
			Name:             "value",
			Type:             cty.DynamicPseudoType,
			AllowNull:        true,
			AllowDynamicType: true,
		}},
		Type: function.StaticReturnType(want),
		Impl: func(args []cty.Value, retType cty.Type) (cty.Value, error) {
			if args[0].IsNull() {
				return cty.NullVal(want), nil
			}
			out, err := convert.Convert(args[0], want)
			if err != nil {
				return cty.UnknownVal(want), err
			}
			return out, nil
		},
	})
}

var base64EncodeFunc = function.New(&function.Spec{
	Params: []function.Parameter{{Name: "str", Type: cty.String}},
	Type:   function.StaticReturnType(cty.String),
	Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
		return cty.StringVal(base64.StdEncoding.EncodeToString([]byte(args[0].AsString()))), nil
	},
})

var base64DecodeFunc = function.New(&function.Spec{
	Params: []function.Parameter{{Name: "str", Type: cty.String}},
	Type:   function.StaticReturnType(cty.String),
	Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
		raw, err := base64.StdEncoding.DecodeString(args[0].AsString())
		if err != nil {
			return cty.UnknownVal(cty.String), err
		}
		return cty.StringVal(string(raw)), nil
	},
})

func fileFunc(root string) function.Function {
	return function.New(&function.Spec{
		Params: []function.Parameter{{Name: "path", Type: cty.String}},
		Type:   function.StaticReturnType(cty.String),
		Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
			p, err := safePath(root, args[0].AsString())
			if err != nil {
				return cty.UnknownVal(cty.String), err
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return cty.UnknownVal(cty.String), err
			}
			return cty.StringVal(string(raw)), nil
		},
	})
}

func fileExistsFunc(root string) function.Function {
	return function.New(&function.Spec{
		Params: []function.Parameter{{Name: "path", Type: cty.String}},
		Type:   function.StaticReturnType(cty.Bool),
		Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
			p, err := safePath(root, args[0].AsString())
			if err != nil {
				return cty.UnknownVal(cty.Bool), err
			}
			_, statErr := os.Stat(p)
			return cty.BoolVal(statErr == nil), nil
		},
	})
}

func fileSetFunc(root string) function.Function {
	return function.New(&function.Spec{
		Params: []function.Parameter{
			{Name: "path", Type: cty.String},
			{Name: "pattern", Type: cty.String},
		},
		Type: function.StaticReturnType(cty.Set(cty.String)),
		Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
			dir, err := safePath(root, args[0].AsString())
			if err != nil {
				return cty.UnknownVal(cty.Set(cty.String)), err
			}
			stat, err := os.Stat(dir)
			if err != nil {
				return cty.UnknownVal(cty.Set(cty.String)), err
			}
			if !stat.IsDir() {
				return cty.UnknownVal(cty.Set(cty.String)), fmt.Errorf("%s is not a directory", args[0].AsString())
			}
			pattern := filepath.ToSlash(args[1].AsString())
			out := []cty.Value{}
			err = filepath.WalkDir(dir, func(p string, d os.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.IsDir() {
					return nil
				}
				rel, relErr := filepath.Rel(dir, p)
				if relErr != nil {
					return relErr
				}
				rel = filepath.ToSlash(rel)
				ok, matchErr := matchGlob(pattern, rel)
				if matchErr != nil {
					return matchErr
				}
				if ok {
					out = append(out, cty.StringVal(path.Join(args[0].AsString(), rel)))
				}
				return nil
			})
			if err != nil {
				return cty.UnknownVal(cty.Set(cty.String)), err
			}
			if len(out) == 0 {
				return cty.SetValEmpty(cty.String), nil
			}
			return cty.SetVal(out), nil
		},
	})
}

// matchGlob supports the common fileset pattern forms: `*`, `?`, and `**`
// segments. Standard filepath.Match does not understand `**`.
func matchGlob(pattern, name string) (bool, error) {
	patParts := strings.Split(pattern, "/")
	nameParts := strings.Split(name, "/")
	return matchGlobParts(patParts, nameParts)
}

func matchGlobParts(pattern, name []string) (bool, error) {
	if len(pattern) == 0 {
		return len(name) == 0, nil
	}
	if pattern[0] == "**" {
		if ok, err := matchGlobParts(pattern[1:], name); err != nil || ok {
			return ok, err
		}
		if len(name) == 0 {
			return false, nil
		}
		return matchGlobParts(pattern, name[1:])
	}
	if len(name) == 0 {
		return false, nil
	}
	ok, err := path.Match(pattern[0], name[0])
	if err != nil || !ok {
		return false, err
	}
	return matchGlobParts(pattern[1:], name[1:])
}

func templateFileFunc(root string) function.Function {
	return function.New(&function.Spec{
		Params: []function.Parameter{
			{Name: "path", Type: cty.String},
			{Name: "vars", Type: cty.DynamicPseudoType, AllowNull: true, AllowDynamicType: true},
		},
		Type: function.StaticReturnType(cty.String),
		Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
			p, err := safePath(root, args[0].AsString())
			if err != nil {
				return cty.UnknownVal(cty.String), err
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return cty.UnknownVal(cty.String), err
			}
			expr, diags := hclsyntax.ParseTemplate(raw, args[0].AsString(), hcl.Pos{Line: 1, Column: 1})
			if diags.HasErrors() {
				return cty.UnknownVal(cty.String), fmt.Errorf("%s", diags.Error())
			}
			ctx := &hcl.EvalContext{Variables: map[string]cty.Value{}, Functions: Functions(root)}
			if !args[1].IsNull() {
				vars := args[1]
				if !vars.Type().IsObjectType() && !vars.Type().IsMapType() {
					return cty.UnknownVal(cty.String), fmt.Errorf("templatefile vars must be a map or object")
				}
				if !vars.IsWhollyKnown() {
					return cty.UnknownVal(cty.String), fmt.Errorf("templatefile vars must be known")
				}
				for name, val := range vars.AsValueMap() {
					ctx.Variables[name] = val
				}
			}
			out, evalDiags := expr.Value(ctx)
			if evalDiags.HasErrors() {
				return cty.UnknownVal(cty.String), fmt.Errorf("%s", evalDiags.Error())
			}
			if out.IsNull() || !out.Type().Equals(cty.String) {
				return cty.UnknownVal(cty.String), fmt.Errorf("templatefile did not produce a string")
			}
			return out, nil
		},
	})
}

var yamlEncodeFunc = function.New(&function.Spec{
	Params: []function.Parameter{{
		Name:             "value",
		Type:             cty.DynamicPseudoType,
		AllowNull:        true,
		AllowDynamicType: true,
	}},
	Type: function.StaticReturnType(cty.String),
	Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
		goVal, err := ctyToGo(args[0])
		if err != nil {
			return cty.UnknownVal(cty.String), err
		}
		raw, err := yaml.Marshal(goVal)
		if err != nil {
			return cty.UnknownVal(cty.String), err
		}
		return cty.StringVal(string(raw)), nil
	},
})

var yamlDecodeFunc = function.New(&function.Spec{
	Params: []function.Parameter{{Name: "str", Type: cty.String}},
	Type:   function.StaticReturnType(cty.DynamicPseudoType),
	Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
		var v any
		if err := yaml.Unmarshal([]byte(args[0].AsString()), &v); err != nil {
			return cty.UnknownVal(cty.DynamicPseudoType), err
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return cty.UnknownVal(cty.DynamicPseudoType), err
		}
		return jsonToCty(raw)
	},
})

func jsonToCty(raw []byte) (cty.Value, error) {
	var v any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return cty.UnknownVal(cty.DynamicPseudoType), err
	}
	return anyToCty(v)
}

func safePath(root, rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", fmt.Errorf("path must not be empty")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %q must be relative to the partition directory", rel)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes the partition directory", rel)
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(rootAbs, clean)
	if resolved, err := filepath.EvalSymlinks(joined); err == nil {
		rootResolved, rootErr := filepath.EvalSymlinks(rootAbs)
		if rootErr == nil {
			relResolved, relErr := filepath.Rel(rootResolved, resolved)
			if relErr != nil || relResolved == ".." || strings.HasPrefix(relResolved, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("path %q resolves outside the partition directory", rel)
			}
		}
	}
	return joined, nil
}

func ctyToGo(v cty.Value) (any, error) {
	if !v.IsWhollyKnown() {
		return nil, fmt.Errorf("value is not known at compile time")
	}
	if v.IsNull() {
		return nil, nil
	}
	ty := v.Type()
	switch {
	case ty == cty.String:
		return v.AsString(), nil
	case ty == cty.Bool:
		return v.True(), nil
	case ty == cty.Number:
		bf := v.AsBigFloat()
		if bf.IsInt() {
			if i, acc := bf.Int64(); acc == big.Exact {
				return i, nil
			}
		}
		f, _ := bf.Float64()
		return f, nil
	case ty.IsListType(), ty.IsTupleType(), ty.IsSetType():
		vals := v.AsValueSlice()
		out := make([]any, 0, len(vals))
		for _, item := range vals {
			goItem, err := ctyToGo(item)
			if err != nil {
				return nil, err
			}
			out = append(out, goItem)
		}
		return out, nil
	case ty.IsMapType(), ty.IsObjectType():
		out := map[string]any{}
		for key, item := range v.AsValueMap() {
			goItem, err := ctyToGo(item)
			if err != nil {
				return nil, err
			}
			out[key] = goItem
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported value type %s", ty.FriendlyName())
	}
}

func anyToCty(v any) (cty.Value, error) {
	if v == nil {
		return cty.NullVal(cty.DynamicPseudoType), nil
	}
	switch val := v.(type) {
	case cty.Value:
		return val, nil
	case bool:
		return cty.BoolVal(val), nil
	case string:
		return cty.StringVal(val), nil
	case int:
		return cty.NumberIntVal(int64(val)), nil
	case int64:
		return cty.NumberIntVal(val), nil
	case float64:
		return cty.NumberFloatVal(val), nil
	case json.Number:
		if i, err := val.Int64(); err == nil {
			return cty.NumberIntVal(i), nil
		}
		f, err := val.Float64()
		if err != nil {
			return cty.UnknownVal(cty.DynamicPseudoType), err
		}
		return cty.NumberFloatVal(f), nil
	case []any:
		out := make([]cty.Value, 0, len(val))
		for _, item := range val {
			converted, err := anyToCty(item)
			if err != nil {
				return cty.UnknownVal(cty.DynamicPseudoType), err
			}
			out = append(out, converted)
		}
		if len(out) == 0 {
			return cty.EmptyTupleVal, nil
		}
		return cty.TupleVal(out), nil
	case []string:
		out := make([]cty.Value, 0, len(val))
		for _, item := range val {
			out = append(out, cty.StringVal(item))
		}
		if len(out) == 0 {
			return cty.EmptyTupleVal, nil
		}
		return cty.TupleVal(out), nil
	case map[string]any:
		out := map[string]cty.Value{}
		for key, item := range val {
			converted, err := anyToCty(item)
			if err != nil {
				return cty.UnknownVal(cty.DynamicPseudoType), err
			}
			out[key] = converted
		}
		if len(out) == 0 {
			return cty.EmptyObjectVal, nil
		}
		return cty.ObjectVal(out), nil
	case map[string]string:
		out := map[string]cty.Value{}
		for key, item := range val {
			out[key] = cty.StringVal(item)
		}
		if len(out) == 0 {
			return cty.EmptyObjectVal, nil
		}
		return cty.ObjectVal(out), nil
	default:
		return cty.UnknownVal(cty.DynamicPseudoType), fmt.Errorf("unsupported variable value type %T", v)
	}
}
