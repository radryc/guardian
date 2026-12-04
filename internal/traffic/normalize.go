package traffic

import (
	"strings"
	"time"

	assetdomain "github.com/radryc/guardian/internal/domain/asset"
	assetdefs "github.com/radryc/guardian/internal/domain/assets"
	intentdomain "github.com/radryc/guardian/internal/domain/intent"
	statedomain "github.com/radryc/guardian/internal/domain/state"
	targetdomain "github.com/radryc/guardian/internal/domain/target"
)

const (
	awsELBType            = "AWS::ElasticLoadBalancingV2::LoadBalancer"
	gcpForwardingRuleType = "compute.googleapis.com/ForwardingRule"
	gcpBackendServiceType = "compute.googleapis.com/BackendService"
)

func managedRecords(partition string, intent *intentdomain.Intent, state *statedomain.IntentState, provider Provider) []Record {
	out := make([]Record, 0)
	for _, asset := range intent.Spec.Assets {
		if asset.Type != assetdomain.TypeLoadBalancer {
			continue
		}
		spec := decodeLoadBalancer(asset)
		record := Record{
			Provider:  provider,
			Kind:      kindFor(provider, spec),
			Source:    SourceManaged,
			Scope:     scopeForIntent(intent, provider),
			Location:  locationForIntent(intent, provider),
			Name:      asset.Name,
			Status:    intentStatus(state),
			Detail:    intentDetail(state),
			Partition: partition,
			Intent:    intent.Metadata.Name,
			Asset:     asset.Name,
			Links:     guardianLinks(partition),
			UpdatedAt: intentUpdatedAt(state),
			Evidence:  "partition manifest",
		}
		record.Listeners = listenersFor(spec)
		record.Backends = backendsFor(spec)
		record.Endpoint = endpointFor(state, asset.Name)
		record.Identity = identityFor(state, asset.Name)
		if provider == ProviderGCP || provider == ProviderKubernetes || provider == ProviderDocker {
			record.Identity = localIdentity(partition, intent.Metadata.Name, asset.Name)
		}
		record.ID = recordID(record)
		out = append(out, record)
	}
	return out
}

func observedRecords(partition string, intent *intentdomain.Intent, state *statedomain.IntentState, fallback Provider) []Record {
	if state == nil {
		return nil
	}
	out := make([]Record, 0)
	for _, resource := range state.Resources {
		provider := providerOrFallback(resource.Provider, fallback)
		kind, ok := observedKind(provider, resource)
		if !ok {
			continue
		}
		name := firstNonEmpty(resource.Name, resource.AssetName, lastSegment(resource.PhysicalID))
		if name == "" {
			continue
		}
		record := Record{
			Provider:  provider,
			Kind:      kind,
			Source:    SourceObserved,
			Scope:     scopeForState(state, intent, provider),
			Location:  firstNonEmpty(resource.Location, locationForIntent(intent, provider)),
			Name:      name,
			Status:    "Observed",
			Detail:    observedDetail(resource),
			Partition: partition,
			Intent:    intent.Metadata.Name,
			Asset:     resource.AssetName,
			Links:     guardianLinks(partition),
			Evidence:  "observed " + resource.CfnType,
		}
		if !resource.LiveUpdatedAt.IsZero() {
			updated := resource.LiveUpdatedAt
			record.UpdatedAt = &updated
		}
		if record.Endpoint == "" {
			record.Endpoint = strings.TrimSpace(resource.Endpoint)
		}
		if provider == ProviderAWS && record.Endpoint == "" {
			record.Endpoint = elbDNSFromARN(resource.PhysicalID)
		}
		if len(record.Listeners) == 0 {
			record.Listeners = listenersFromObservation(resource.Listeners)
		}
		if len(record.Backends) == 0 {
			record.Backends = backendsFromObservation(resource.Backends)
		}
		switch provider {
		case ProviderKubernetes:
			if live := strings.TrimSpace(resource.LiveStatus); live != "" && !strings.EqualFold(live, "LoadBalancer") {
				record.Endpoint = live
			}
			record.Identity = observedLocalIdentity(partition, intent.Metadata.Name, resource)
		case ProviderGCP:
			record.Identity = observedLocalIdentity(partition, intent.Metadata.Name, resource)
		default:
			record.Identity = firstNonEmpty(resource.PhysicalID, name)
		}
		record.ID = recordID(record)
		out = append(out, record)
	}
	return out
}

func decodeLoadBalancer(asset assetdomain.Spec) *assetdefs.LoadBalancerSpec {
	typed, _, err := assetdefs.Decode(asset)
	if err != nil {
		return nil
	}
	spec, _ := typed.(*assetdefs.LoadBalancerSpec)
	return spec
}

func kindFor(provider Provider, spec *assetdefs.LoadBalancerSpec) Kind {
	switch provider {
	case ProviderAWS:
		if spec != nil {
			for _, listener := range spec.Listeners {
				if strings.EqualFold(listener.Protocol, "tcp") {
					return KindNLB
				}
			}
		}
		return KindALB
	case ProviderGCP:
		return KindHTTPLB
	case ProviderKubernetes, ProviderDocker:
		return KindK8sService
	case ProviderLBEdge:
		return KindEdgeRoute
	default:
		return KindUnknown
	}
}

func observedKind(provider Provider, resource statedomain.ResourceObservation) (Kind, bool) {
	switch provider {
	case ProviderAWS:
		if resource.CfnType != awsELBType {
			return "", false
		}
		switch {
		case strings.Contains(resource.PhysicalID, ":loadbalancer/net/"):
			return KindNLB, true
		case strings.Contains(resource.PhysicalID, ":loadbalancer/app/"):
			return KindALB, true
		default:
			return KindUnknown, true
		}
	case ProviderGCP:
		switch resource.CfnType {
		case gcpForwardingRuleType, gcpBackendServiceType:
			return KindHTTPLB, true
		}
		return "", false
	case ProviderKubernetes:
		if resource.CfnType != "Service" {
			return "", false
		}
		if strings.EqualFold(strings.TrimSpace(resource.ServiceType), "LoadBalancer") {
			return KindK8sService, true
		}
		// Older inventories did not carry serviceType; fall back to liveStatus.
		if strings.EqualFold(strings.TrimSpace(resource.LiveStatus), "LoadBalancer") {
			return KindK8sService, true
		}
		return "", false
	default:
		return "", false
	}
}

func listenersFor(spec *assetdefs.LoadBalancerSpec) []Listener {
	if spec == nil {
		return nil
	}
	out := make([]Listener, 0, len(spec.Listeners))
	for _, listener := range spec.Listeners {
		port := int32(0)
		if listener.ExternalPort != nil {
			port = int32(*listener.ExternalPort)
		} else if listener.Port != nil {
			port = int32(*listener.Port)
		}
		protocol := strings.ToLower(strings.TrimSpace(listener.Protocol))
		out = append(out, Listener{
			Name:     strings.TrimSpace(listener.Name),
			Protocol: protocol,
			Port:     port,
			TLS:      isTLSProtocol(protocol),
		})
	}
	return out
}

func backendsFor(spec *assetdefs.LoadBalancerSpec) []Backend {
	if spec == nil {
		return nil
	}
	out := make([]Backend, 0, len(spec.Targets))
	for _, target := range spec.Targets {
		if target = strings.TrimSpace(target); target == "" {
			continue
		}
		out = append(out, Backend{Target: target, State: "unknown"})
	}
	return out
}

func isTLSProtocol(protocol string) bool {
	switch protocol {
	case "https", "tls", "grpcs", "wss":
		return true
	default:
		return false
	}
}

func endpointFor(state *statedomain.IntentState, asset string) string {
	if state == nil {
		return ""
	}
	for _, key := range []string{"dns_name", "lb_ip", "url", "address", "endpoint"} {
		if value := strings.TrimSpace(state.Outputs[asset+"."+key]); value != "" {
			return value
		}
	}
	return ""
}

func identityFor(state *statedomain.IntentState, asset string) string {
	if state == nil {
		return asset
	}
	for _, key := range []string{"lb_arn", "arn", "self_link", "selfLink", "id", "address"} {
		if value := strings.TrimSpace(state.Outputs[asset+"."+key]); value != "" {
			return value
		}
	}
	return asset
}

// localIdentity ties a managed or observed provider resource to the Guardian
// asset that owns it. It is stable across managed/observed collection because
// both sides know the partition, intent, and asset name.
func localIdentity(partition, intent, asset string) string {
	return strings.Join([]string{
		strings.TrimSpace(partition),
		strings.TrimSpace(intent),
		strings.TrimSpace(asset),
	}, "/")
}

func observedLocalIdentity(partition, intent string, resource statedomain.ResourceObservation) string {
	if asset := strings.TrimSpace(resource.ManagedAsset); asset != "" {
		return localIdentity(partition, intent, asset)
	}
	return firstNonEmpty(resource.PhysicalID, resource.Name)
}

func listenersFromObservation(items []statedomain.ListenerObservation) []Listener {
	out := make([]Listener, 0, len(items))
	for _, item := range items {
		if item.Port <= 0 {
			continue
		}
		out = append(out, Listener{
			Name:     strings.TrimSpace(item.Name),
			Protocol: strings.ToLower(strings.TrimSpace(item.Protocol)),
			Port:     item.Port,
			TLS:      isTLSProtocol(strings.ToLower(strings.TrimSpace(item.Protocol))),
		})
	}
	return out
}

func backendsFromObservation(items []string) []Backend {
	out := make([]Backend, 0, len(items))
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, Backend{Target: item, State: "unknown"})
		}
	}
	return out
}

func intentStatus(state *statedomain.IntentState) string {
	if state == nil {
		return "Pending"
	}
	if state.Drift != nil && strings.EqualFold(strings.TrimSpace(state.Drift.Status), "Changed") {
		return "Drifted"
	}
	if status := strings.TrimSpace(string(state.Status)); status != "" {
		return status
	}
	return "Unknown"
}

func intentDetail(state *statedomain.IntentState) string {
	if state == nil {
		return "no runtime state yet"
	}
	var parts []string
	if state.Drift != nil {
		if summary := strings.TrimSpace(state.Drift.Summary); summary != "" {
			parts = append(parts, summary)
		}
	}
	if state.Health != nil {
		if summary := strings.TrimSpace(state.Health.Summary); summary != "" {
			parts = append(parts, summary)
		}
	}
	if state.LastError != nil {
		if lastErr := strings.TrimSpace(*state.LastError); lastErr != "" {
			parts = append(parts, lastErr)
		}
	}
	return strings.Join(parts, "; ")
}

func intentUpdatedAt(state *statedomain.IntentState) *time.Time {
	if state == nil {
		return nil
	}
	for _, candidate := range []time.Time{
		state.Timestamps.LastObservedAt,
		state.Timestamps.LastApplyAt,
		state.Timestamps.LastDiffAt,
	} {
		if !candidate.IsZero() {
			value := candidate
			return &value
		}
	}
	return nil
}

func observedDetail(resource statedomain.ResourceObservation) string {
	parts := make([]string, 0, 4)
	if live := strings.TrimSpace(resource.LiveStatus); live != "" {
		parts = append(parts, "live="+live)
	}
	if serviceType := strings.TrimSpace(resource.ServiceType); serviceType != "" {
		parts = append(parts, "service="+serviceType)
	}
	if drift := strings.TrimSpace(resource.DriftStatus); drift != "" {
		parts = append(parts, "drift="+drift)
	}
	if status := strings.TrimSpace(resource.Status); status != "" {
		parts = append(parts, "status="+status)
	}
	return strings.Join(parts, " ")
}

func scopeForIntent(intent *intentdomain.Intent, provider Provider) string {
	target := intent.Spec.Target
	switch provider {
	case ProviderAWS, ProviderGCP:
		return firstNonEmpty(target.Account, intent.Spec.TargetPusher)
	case ProviderKubernetes, ProviderDocker:
		return firstNonEmpty(target.Cluster, intent.Spec.TargetPusher)
	default:
		return firstNonEmpty(target.Account, target.Cluster, intent.Spec.TargetPusher)
	}
}

func scopeForState(state *statedomain.IntentState, intent *intentdomain.Intent, provider Provider) string {
	if state != nil {
		if scope := scopeForTarget(state.Target, intent.Spec.TargetPusher, provider); scope != "" {
			return scope
		}
	}
	return scopeForIntent(intent, provider)
}

func scopeForTarget(target targetdomain.Placement, pusher string, provider Provider) string {
	switch provider {
	case ProviderAWS, ProviderGCP:
		return firstNonEmpty(target.Account, pusher)
	case ProviderKubernetes, ProviderDocker:
		return firstNonEmpty(target.Cluster, pusher)
	default:
		return firstNonEmpty(target.Account, target.Cluster, pusher)
	}
}

func locationForIntent(intent *intentdomain.Intent, provider Provider) string {
	target := intent.Spec.Target
	switch provider {
	case ProviderKubernetes, ProviderDocker:
		return strings.TrimSpace(target.Namespace)
	default:
		return strings.TrimSpace(target.Region)
	}
}

func providerForIntent(intent *intentdomain.Intent, pusherProviders map[string]string) Provider {
	if provider := providerOrFallback(pusherProviders[intent.Spec.TargetPusher], ProviderUnknown); provider != ProviderUnknown {
		return provider
	}
	name := strings.ToLower(strings.TrimSpace(intent.Spec.TargetPusher))
	switch {
	case strings.HasPrefix(name, "aws"):
		return ProviderAWS
	case strings.HasPrefix(name, "gcp"):
		return ProviderGCP
	case strings.HasPrefix(name, "k8s"), strings.HasPrefix(name, "kind"), strings.HasPrefix(name, "kubernetes"):
		return ProviderKubernetes
	case strings.HasPrefix(name, "docker"), strings.HasPrefix(name, "local"):
		return ProviderDocker
	}
	target := intent.Spec.Target
	switch {
	case strings.TrimSpace(target.Cluster) != "":
		return ProviderKubernetes
	case strings.TrimSpace(target.Account) != "":
		return ProviderAWS
	case strings.TrimSpace(target.Region) != "":
		return ProviderGCP
	default:
		return ProviderUnknown
	}
}

func providerOrFallback(raw string, fallback Provider) Provider {
	value := strings.TrimSpace(raw)
	if value == "" {
		return fallback
	}
	switch strings.ToLower(value) {
	case "aws":
		return ProviderAWS
	case "gcp", "google", "google-cloud":
		return ProviderGCP
	case "kubernetes", "k8s":
		return ProviderKubernetes
	case "docker":
		return ProviderDocker
	case "lb-edge", "lbedges":
		return ProviderLBEdge
	default:
		return fallback
	}
}
