// Package supplychain verifies image attestations at Guardian CHECK time.
//
// The supply-chain policy and attestation model live in monofs/pkg/supplychain
// so the CI evaluation and the Guardian gate share one decision function. This
// package adds the Guardian-side reader: it loads attestations from the
// versioned store under /<root>/<tenant>/<repo>/<key>/attestation.json and
// applies the configured mode (report, warn, enforce).
package supplychain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/radryc/guardian/pkg/guardianapi"
	sc "github.com/radryc/monofs/pkg/supplychain"
)

const (
	defaultRoot      = "/.supplychain"
	defaultPolicyTTL = 30 * time.Second
	maxAttestation   = 4 << 20
)

// Input identifies the image being checked.
type Input struct {
	Partition  string
	Repository string
	ImageRef   string
	Digest     string
}

// Result is the outcome of one CHECK verification.
type Result struct {
	Key         string
	Found       bool
	Decision    sc.Decision
	SignatureOK bool
	SBOMMatch   bool
	Message     string
}

// Blocking reports whether the policy result must stop the task.
func (r Result) Blocking() bool { return r.Decision.Result == sc.ResultBlock }

// Checker verifies attestations against a policy.
type Checker struct {
	Mode   sc.Mode
	Root   string
	Tenant string
	Trust  sc.TrustRoot
	Now    func() time.Time
	// PolicyTTL bounds how often the policy document is re-read. Zero uses
	// defaultPolicyTTL.
	PolicyTTL time.Duration

	mu     sync.Mutex
	cached map[string]policyCacheEntry
}

type policyCacheEntry struct {
	policy   sc.Policy
	loadedAt time.Time
	err      error
}

func (c *Checker) now() time.Time {
	if c != nil && c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func (c *Checker) root() string {
	root := strings.TrimSpace(c.Root)
	if root == "" {
		root = defaultRoot
	}
	if !strings.HasPrefix(root, "/") {
		root = "/" + root
	}
	return strings.TrimRight(root, "/")
}

func (c *Checker) ttl() time.Duration {
	if c.PolicyTTL > 0 {
		return c.PolicyTTL
	}
	return defaultPolicyTTL
}

// Policy returns the root policy document. It is a convenience wrapper around
// PolicyForPartition with an empty partition.
func (c *Checker) Policy(ctx context.Context, store guardianapi.ReadStore) (sc.Policy, error) {
	return c.PolicyForPartition(ctx, store, "")
}

// PolicyForPartition loads <root>/<partition>/policy.yaml when present, then
// falls back to <root>/policy.yaml. A per-partition document can therefore set
// mode=warn|enforce and its own waivers while the root document carries the
// default.
func (c *Checker) PolicyForPartition(ctx context.Context, store guardianapi.ReadStore, partition string) (sc.Policy, error) {
	c.mu.Lock()
	if c.cached == nil {
		c.cached = map[string]policyCacheEntry{}
	}
	c.mu.Unlock()

	paths := make([]string, 0, 2)
	if strings.TrimSpace(partition) != "" {
		paths = append(paths, c.root()+"/"+safeSegment(partition, "default")+"/policy.yaml")
	}
	paths = append(paths, c.root()+"/policy.yaml")

	var lastErr error
	for _, path := range paths {
		c.mu.Lock()
		entry, ok := c.cached[path]
		c.mu.Unlock()
		if ok && time.Since(entry.loadedAt) < c.ttl() {
			if entry.err == nil {
				return c.applyMode(entry.policy), nil
			}
			if !errors.Is(entry.err, os.ErrNotExist) {
				lastErr = entry.err
			}
			continue
		}
		policy, err := c.readPolicy(ctx, store, path)
		c.mu.Lock()
		c.cached[path] = policyCacheEntry{policy: policy, loadedAt: time.Now(), err: err}
		c.mu.Unlock()
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				lastErr = err
			}
			continue
		}
		return c.applyMode(policy), nil
	}
	if lastErr != nil {
		defaultPolicy := sc.DefaultPolicy()
		return c.applyMode(defaultPolicy), lastErr
	}
	return c.applyMode(sc.DefaultPolicy()), nil
}

func (c *Checker) applyMode(policy sc.Policy) sc.Policy {
	if c.Mode.Valid() {
		policy.Mode = c.Mode
	}
	if !policy.Mode.Valid() {
		policy.Mode = sc.ModeReport
	}
	return policy
}

func (c *Checker) readPolicy(ctx context.Context, store guardianapi.ReadStore, path string) (sc.Policy, error) {
	if store == nil {
		return sc.DefaultPolicy(), nil
	}
	data, err := store.ReadFile(ctx, path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return sc.Policy{}, os.ErrNotExist
		}
		return sc.Policy{}, fmt.Errorf("supplychain: read policy: %w", err)
	}
	if len(data) > maxAttestation {
		return sc.Policy{}, fmt.Errorf("supplychain: policy document is too large")
	}
	return sc.ParsePolicy(data)
}

// Check loads the attestation for the image and verifies it. A missing
// attestation is not an error; the policy mode decides whether it blocks.
func (c *Checker) Check(ctx context.Context, store guardianapi.ReadStore, in Input) (Result, error) {
	if c == nil {
		return Result{}, nil
	}
	policy, policyErr := c.PolicyForPartition(ctx, store, in.Partition)
	if policyErr != nil {
		// A broken policy fails closed in enforce mode and is reported
		// otherwise. Do not silently treat a typo as a pass.
		if policy.Mode == sc.ModeEnforce {
			return Result{Decision: sc.Decision{Mode: policy.Mode, Result: sc.ResultBlock, Reasons: []string{policyErr.Error()}}, Message: policyErr.Error()}, nil
		}
		log.Printf("[SupplyChain] policy load failed: %v", policyErr)
	}
	keys := attestationKeys(c.Tenant, in)
	var att *sc.Attestation
	key := ""
	for _, candidate := range keys {
		path := AttestationPath(c.root(), c.Tenant, in.Repository, candidate)
		data, err := store.ReadFile(ctx, path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return Result{}, fmt.Errorf("supplychain: read attestation %s: %w", path, err)
		}
		if len(data) > maxAttestation {
			return Result{}, fmt.Errorf("supplychain: attestation %s is too large", path)
		}
		var decoded sc.Attestation
		if err := json.Unmarshal(data, &decoded); err != nil {
			return Result{}, fmt.Errorf("supplychain: decode attestation %s: %w", path, err)
		}
		att = &decoded
		key = candidate
		break
	}
	verified := sc.Verify(att, policy, c.Trust, c.now())
	message := "supply-chain policy passed"
	if len(verified.Decision.Reasons) > 0 {
		message = strings.Join(verified.Decision.Reasons, "; ")
	}
	return Result{
		Key: key, Found: verified.Found, Decision: verified.Decision,
		SignatureOK: verified.SignatureOK, SBOMMatch: verified.SBOMMatch,
		Message: message,
	}, nil
}

// AttestationPath returns the logical path for an attestation key. Digest
// values (sha256:...) and 64-hex values are used verbatim; image references and
// other keys are hashed so they are safe path segments.
func AttestationPath(root, tenant, repo, key string) string {
	root = strings.Trim(strings.TrimSpace(root), "/")
	if root == "" {
		root = strings.TrimPrefix(defaultRoot, "/")
	}
	tenant = safeSegment(tenant, "default")
	repoPath := safeRepo(repo)
	keySegment := safeKey(key)
	return "/" + root + "/" + tenant + "/" + repoPath + "/" + keySegment + "/attestation.json"
}

func attestationKeys(tenant string, in Input) []string {
	var keys []string
	if value := strings.TrimSpace(in.Digest); value != "" {
		keys = append(keys, value)
	}
	if value := strings.TrimSpace(in.ImageRef); value != "" {
		// A ref can embed the digest (repo@sha256:...). Prefer that form.
		if idx := strings.Index(value, "@sha256:"); idx >= 0 {
			keys = append(keys, value[idx+1:])
		}
		keys = append(keys, value)
	}
	if len(keys) == 0 {
		keys = append(keys, "")
	}
	// De-duplicate while preserving order.
	seen := map[string]bool{}
	out := keys[:0]
	for _, key := range keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

func safeSegment(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	value = strings.ReplaceAll(value, "\\", "_")
	value = strings.ReplaceAll(value, "/", "_")
	if value == "." || value == ".." {
		return fallback
	}
	return value
}

func safeRepo(repo string) string {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if repo == "" {
		return "unknown"
	}
	parts := strings.Split(repo, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		out = append(out, safeSegment(part, "unknown"))
	}
	return strings.Join(out, "/")
}

func safeKey(key string) string {
	key = strings.TrimSpace(key)
	lower := strings.ToLower(key)
	if strings.HasPrefix(lower, "sha256:") || (len(key) == 64 && isHex(key)) {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "sha256-" + hex.EncodeToString(sum[:])
}

func isHex(value string) bool {
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}
