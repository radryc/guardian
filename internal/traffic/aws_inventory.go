package traffic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/radryc/guardian/internal/awsscan"
	"github.com/radryc/guardian/internal/paths"
	"github.com/radryc/guardian/pkg/guardianapi"
)

// awsLBInfo is the enrichment view of one ELBv2 load balancer from an account
// scan. Guardian observes CloudFormation stacks but not listener details, so
// the latest successful scan fills endpoint, listeners, and target groups.
type awsLBInfo struct {
	ARN       string
	Name      string
	Type      string
	Scheme    string
	DNSName   string
	Listeners []Listener
	Backends  []Backend
}

func (info awsLBInfo) kind() Kind {
	switch strings.ToLower(strings.TrimSpace(info.Type)) {
	case "network":
		return KindNLB
	case "application", "gateway":
		return KindALB
	default:
		return KindUnknown
	}
}

// loadAWSLoadBalancers indexes the newest successful scan result per AWS
// pusher. It is best-effort: missing or malformed scans simply leave observed
// rows without enrichment.
func loadAWSLoadBalancers(ctx context.Context, store guardianapi.ReadStore) map[string]awsLBInfo {
	out := map[string]awsLBInfo{}
	entries, err := store.ListDir(ctx, paths.ScansRoot())
	if err != nil {
		return out
	}
	pushers := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir && !strings.HasPrefix(entry.Name, ".") {
			pushers = append(pushers, entry.Name)
		}
	}
	sort.Strings(pushers)
	for _, pusher := range pushers {
		result, ok := latestSuccessfulScan(ctx, store, pusher)
		if !ok {
			continue
		}
		for _, lb := range result.LoadBalancers {
			info := awsLBInfo{
				ARN:       strings.TrimSpace(lb.ARN),
				Name:      strings.TrimSpace(lb.Name),
				Type:      strings.TrimSpace(lb.Type),
				Scheme:    strings.TrimSpace(lb.Scheme),
				DNSName:   strings.TrimSpace(lb.DNSName),
				Listeners: listenersFromScan(lb.Listeners),
				Backends:  backendsFromScan(lb.TargetGroups),
			}
			if info.ARN != "" {
				out[info.ARN] = info
			}
			if info.Name != "" {
				out["name:"+info.Name] = info
			}
		}
	}
	return out
}

func latestSuccessfulScan(ctx context.Context, store guardianapi.ReadStore, pusher string) (*awsscan.ScanResult, bool) {
	entries, err := store.ListDir(ctx, paths.ScanResultsDir(pusher))
	if err != nil {
		return nil, false
	}
	type candidate struct {
		name string
		path string
		mod  int64
	}
	candidates := make([]candidate, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir || !strings.HasSuffix(entry.Name, ".json") {
			continue
		}
		scanID := strings.TrimSuffix(entry.Name, ".json")
		logicalPath := paths.ScanResult(pusher, scanID)
		info, err := store.Stat(ctx, logicalPath)
		if err != nil {
			continue
		}
		candidates = append(candidates, candidate{
			name: entry.Name,
			path: logicalPath,
			mod:  info.ModTime.UnixNano(),
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].mod != candidates[j].mod {
			return candidates[i].mod > candidates[j].mod
		}
		return candidates[i].name > candidates[j].name
	})
	for _, candidate := range candidates {
		content, err := store.ReadFile(ctx, candidate.path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			continue
		}
		var result awsscan.ScanResult
		if err := json.Unmarshal(content, &result); err != nil {
			continue
		}
		if result.Status != awsscan.ScanStatusSucceeded {
			continue
		}
		return &result, true
	}
	return nil, false
}

func listenersFromScan(resources []awsscan.ListenerResource) []Listener {
	out := make([]Listener, 0, len(resources))
	for _, listener := range resources {
		if listener.Port <= 0 {
			continue
		}
		out = append(out, Listener{
			Protocol: strings.ToLower(strings.TrimSpace(listener.Protocol)),
			Port:     int32(listener.Port),
		})
	}
	return out
}

func backendsFromScan(targetGroups []awsscan.TargetGroupResource) []Backend {
	out := make([]Backend, 0, len(targetGroups))
	for _, targetGroup := range targetGroups {
		target := strings.TrimSpace(targetGroup.Name)
		if target == "" {
			target = strings.TrimSpace(targetGroup.Protocol)
			if targetGroup.Port > 0 {
				target = fmt.Sprintf("%s:%d", target, targetGroup.Port)
			}
		}
		if target == "" {
			continue
		}
		out = append(out, Backend{Target: target, State: "unknown"})
	}
	return out
}

// enrichAWSRecords fills missing AWS fields from the newest account scan.
func enrichAWSRecords(records []Record, inventory map[string]awsLBInfo) {
	if len(inventory) == 0 {
		return
	}
	for i := range records {
		record := &records[i]
		if record.Provider != ProviderAWS {
			continue
		}
		key := strings.TrimSpace(record.Identity)
		if key == "" {
			key = "name:" + record.Name
		}
		info, ok := inventory[key]
		if !ok && !strings.HasPrefix(key, "name:") {
			info, ok = inventory["name:"+record.Name]
		}
		if !ok {
			continue
		}
		if record.Endpoint == "" {
			record.Endpoint = info.DNSName
		}
		if len(record.Listeners) == 0 {
			record.Listeners = info.Listeners
		}
		if len(record.Backends) == 0 {
			record.Backends = info.Backends
		}
		if record.Kind == KindUnknown {
			record.Kind = info.kind()
		}
		if info.Scheme != "" && !strings.Contains(record.Detail, "scheme=") {
			if record.Detail == "" {
				record.Detail = "scheme=" + info.Scheme
			} else {
				record.Detail += "; scheme=" + info.Scheme
			}
		}
	}
}

// elbDNSFromARN derives the public DNS name from an ELBv2 ARN. It is a fallback
// for observed load balancers when no scan result is available.
func elbDNSFromARN(arn string) string {
	parts := strings.Split(strings.TrimSpace(arn), ":")
	if len(parts) < 6 || parts[5] == "" {
		return ""
	}
	region := strings.TrimSpace(parts[3])
	segments := strings.Split(parts[5], "/")
	if len(segments) < 4 || segments[0] != "loadbalancer" {
		return ""
	}
	lbType, name, id := segments[1], segments[2], segments[3]
	if region == "" || name == "" || id == "" {
		return ""
	}
	switch lbType {
	case "app":
		return fmt.Sprintf("%s-%s.%s.elb.amazonaws.com", name, id, region)
	case "net":
		return fmt.Sprintf("%s-%s.elb.%s.amazonaws.com", name, id, region)
	case "gwy":
		return fmt.Sprintf("%s-%s.%s.elb.amazonaws.com", name, id, region)
	default:
		return ""
	}
}
