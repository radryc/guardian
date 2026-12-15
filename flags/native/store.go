// Package native implements the durable, audit-chained feature flag store.
// Definitions live under /.flags/<tenant>/<partition>/<key>.yaml so the layout
// works on a local directory, a mounted MonoFS volume, or a mirror directory.
package native

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/radryc/guardian/flags/provider"
)

var (
	ErrNotFound = errors.New("flag not found")
	ErrConflict = errors.New("flag version conflict")
)

var segmentRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

// AuditEvent is one hash-chained mutation record.
type AuditEvent struct {
	Seq       int       `json:"seq"`
	Type      string    `json:"type"`
	Tenant    string    `json:"tenant"`
	Partition string    `json:"partition"`
	Key       string    `json:"key"`
	Actor     string    `json:"actor,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Version   int       `json:"version,omitempty"`
	At        time.Time `json:"at"`
	PrevHash  string    `json:"prevHash"`
	Hash      string    `json:"hash"`
}

// Store is a file/MonoFS-layout flag store with CAS versions and audit chain.
type Store struct {
	root string
	mu   sync.Mutex
	now  func() time.Time
}

// Open prepares a flag store rooted at root.
func Open(root string) (*Store, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		root = "./flags-data"
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(abs, ".flags"), 0o755); err != nil {
		return nil, err
	}
	return &Store{root: abs, now: time.Now}, nil
}

// Root returns the filesystem root backing the store.
func (s *Store) Root() string { return s.root }

// LogicalPath returns the MonoFS-style logical path for a flag.
func LogicalPath(tenant, partition, key string) (string, error) {
	if err := validateSegment("tenant", tenant); err != nil {
		return "", err
	}
	if err := validateSegment("partition", partition); err != nil {
		return "", err
	}
	if err := validateSegment("key", key); err != nil {
		return "", err
	}
	return path.Join("/.flags", tenant, partition, key+".yaml"), nil
}

func validateSegment(name, value string) error {
	if !segmentRE.MatchString(value) {
		return fmt.Errorf("%s %q is not valid (use letters, digits, ., _, -)", name, value)
	}
	return nil
}

func (s *Store) flagPath(tenant, partition, key string) (string, error) {
	if err := validateSegment("tenant", tenant); err != nil {
		return "", err
	}
	if err := validateSegment("partition", partition); err != nil {
		return "", err
	}
	if err := validateSegment("key", key); err != nil {
		return "", err
	}
	return filepath.Join(s.root, ".flags", tenant, partition, key+".yaml"), nil
}

func (s *Store) auditPath() string { return filepath.Join(s.root, ".flags", "audit.jsonl") }

// List returns all flags for one tenant/partition.
func (s *Store) List(_ context.Context, tenant, partition string) ([]provider.Flag, error) {
	if err := validateSegment("tenant", tenant); err != nil {
		return nil, err
	}
	if err := validateSegment("partition", partition); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.root, ".flags", tenant, partition)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []provider.Flag{}, nil
		}
		return nil, err
	}
	out := make([]provider.Flag, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		flag, err := readFlagFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, flag)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// Get returns one flag.
func (s *Store) Get(_ context.Context, tenant, partition, key string) (provider.Flag, error) {
	file, err := s.flagPath(tenant, partition, key)
	if err != nil {
		return provider.Flag{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	flag, err := readFlagFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return provider.Flag{}, ErrNotFound
	}
	return flag, err
}

// Put creates or updates a flag. When expectedVersion is non-nil, the current
// version must match it (CAS).
func (s *Store) Put(ctx context.Context, tenant, partition string, flag provider.Flag, expectedVersion *int, actor, reason string) (provider.Flag, error) {
	if err := validateSegment("tenant", tenant); err != nil {
		return provider.Flag{}, err
	}
	if err := validateSegment("partition", partition); err != nil {
		return provider.Flag{}, err
	}
	flag.Key = strings.TrimSpace(flag.Key)
	flag.Tenant = tenant
	flag.Partition = partition
	if err := provider.ValidateFlag(&flag); err != nil {
		return provider.Flag{}, err
	}
	file, err := s.flagPath(tenant, partition, flag.Key)
	if err != nil {
		return provider.Flag{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	currentVersion := 0
	if existing, err := readFlagFile(file); err == nil {
		currentVersion = existing.Version
	} else if !errors.Is(err, os.ErrNotExist) {
		return provider.Flag{}, err
	}
	if expectedVersion != nil && currentVersion != *expectedVersion {
		return provider.Flag{}, fmt.Errorf("%w: current version %d, expected %d", ErrConflict, currentVersion, *expectedVersion)
	}
	flag.Version = currentVersion + 1
	if err := writeFlagFile(file, flag); err != nil {
		return provider.Flag{}, err
	}
	eventType := "flag.put"
	if currentVersion == 0 {
		eventType = "flag.create"
	}
	if err := s.appendAuditLocked(AuditEvent{
		Type: eventType, Tenant: tenant, Partition: partition, Key: flag.Key,
		Actor: actor, Reason: reason, Version: flag.Version,
	}); err != nil {
		return provider.Flag{}, err
	}
	return flag, nil
}

// Kill flips the independent kill switch for a flag.
func (s *Store) Kill(_ context.Context, tenant, partition, key string, enabled bool, actor, reason string) (provider.Flag, error) {
	file, err := s.flagPath(tenant, partition, key)
	if err != nil {
		return provider.Flag{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	flag, err := readFlagFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return provider.Flag{}, ErrNotFound
	}
	if err != nil {
		return provider.Flag{}, err
	}
	flag.KillSwitch = enabled
	flag.Version++
	if err := writeFlagFile(file, flag); err != nil {
		return provider.Flag{}, err
	}
	eventType := "flag.kill"
	if !enabled {
		eventType = "flag.kill_clear"
	}
	if err := s.appendAuditLocked(AuditEvent{
		Type: eventType, Tenant: tenant, Partition: partition, Key: key,
		Actor: actor, Reason: reason, Version: flag.Version,
	}); err != nil {
		return provider.Flag{}, err
	}
	return flag, nil
}

// Audit returns the audit chain in order.
func (s *Store) Audit(_ context.Context) ([]AuditEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readAuditLocked()
}

func (s *Store) readAuditLocked() ([]AuditEvent, error) {
	f, err := os.Open(s.auditPath())
	if errors.Is(err, os.ErrNotExist) {
		return []AuditEvent{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []AuditEvent
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev AuditEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("audit line: %w", err)
		}
		out = append(out, ev)
	}
	return out, sc.Err()
}

func (s *Store) appendAuditLocked(ev AuditEvent) error {
	events, err := s.readAuditLocked()
	if err != nil {
		return err
	}
	prev := ""
	if len(events) > 0 {
		prev = events[len(events)-1].Hash
	}
	ev.Seq = len(events) + 1
	ev.PrevHash = prev
	ev.At = s.now().UTC()
	ev.Hash = hashAuditEvent(ev)
	if err := os.MkdirAll(filepath.Dir(s.auditPath()), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.auditPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

func hashAuditEvent(ev AuditEvent) string {
	copyEv := ev
	copyEv.Hash = ""
	raw, _ := json.Marshal(copyEv)
	h := sha256.New()
	_, _ = h.Write([]byte(ev.PrevHash))
	_, _ = h.Write([]byte("\n"))
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

// VerifyAudit verifies the hash chain integrity.
func VerifyAudit(events []AuditEvent) error {
	prev := ""
	for i, ev := range events {
		if ev.Seq != i+1 {
			return fmt.Errorf("audit seq %d at index %d", ev.Seq, i)
		}
		if ev.PrevHash != prev {
			return fmt.Errorf("audit prev hash mismatch at seq %d", ev.Seq)
		}
		if got := hashAuditEvent(ev); got != ev.Hash {
			return fmt.Errorf("audit hash mismatch at seq %d", ev.Seq)
		}
		prev = ev.Hash
	}
	return nil
}

func readFlagFile(file string) (provider.Flag, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return provider.Flag{}, err
	}
	var flag provider.Flag
	if err := yaml.Unmarshal(data, &flag); err != nil {
		return provider.Flag{}, fmt.Errorf("parse flag %s: %w", file, err)
	}
	return flag, nil
}

func writeFlagFile(file string, flag provider.Flag) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	data, err := yaml.Marshal(flag)
	if err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
