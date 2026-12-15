package kubernetesdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"

	"github.com/radryc/guardian/internal/k8sobserve"
)

var kubernetesVersionPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)`)

// ClusterInfo reports Kubernetes server version, node inventory, and kubelet
// minor-version skew through the read-only cluster inventory.
func (c *ClientBackend) ClusterInfo(ctx context.Context) (*k8sobserve.ClusterInfo, error) {
	if c == nil || c.client == nil || c.restConfig == nil {
		return nil, fmt.Errorf("cluster info client is unavailable")
	}
	dc, err := discovery.NewDiscoveryClientForConfig(c.restConfig)
	if err != nil {
		return nil, fmt.Errorf("cluster discovery: %w", err)
	}
	serverVersion, err := dc.ServerVersion()
	if err != nil {
		return nil, fmt.Errorf("cluster server version: %w", err)
	}
	nodesGVR := schema.GroupVersionResource{Version: "v1", Resource: "nodes"}
	list, err := c.client.Resource(nodesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("list cluster nodes: %w", err)
	}
	items := make([]map[string]any, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, list.Items[i].Object)
	}
	return buildClusterInfo(serverVersion.GitVersion, serverVersion.Major, serverVersion.Minor, items), nil
}

// ClusterInfo implements the read-only cluster inventory using kubectl.
func (b *CLIBackend) ClusterInfo(ctx context.Context) (*k8sobserve.ClusterInfo, error) {
	versionRaw, err := b.run(ctx, append(b.baseArgs(), "version", "-o", "json")...)
	if err != nil {
		return nil, err
	}
	var versionPayload struct {
		ServerVersion struct {
			GitVersion string `json:"gitVersion"`
			Major      string `json:"major"`
			Minor      string `json:"minor"`
		} `json:"serverVersion"`
	}
	if err := json.Unmarshal(versionRaw, &versionPayload); err != nil {
		return nil, fmt.Errorf("decode kubectl version: %w", err)
	}
	nodesRaw, err := b.run(ctx, append(b.baseArgs(), "get", "nodes", "-o", "json")...)
	if err != nil {
		return nil, err
	}
	var nodePayload struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(nodesRaw, &nodePayload); err != nil {
		return nil, fmt.Errorf("decode kubectl nodes: %w", err)
	}
	return buildClusterInfo(versionPayload.ServerVersion.GitVersion, versionPayload.ServerVersion.Major, versionPayload.ServerVersion.Minor, nodePayload.Items), nil
}

func buildClusterInfo(serverGitVersion, serverMajor, serverMinor string, nodeItems []map[string]any) *k8sobserve.ClusterInfo {
	serverMajorNum, serverMinorNum := parseKubernetesMajorMinor(serverGitVersion)
	if serverMajorNum == 0 && serverMinorNum == 0 {
		serverMajorNum = parseDigits(serverMajor)
		serverMinorNum = parseDigits(serverMinor)
	}
	serverMinorLabel := ""
	if serverMajorNum > 0 || serverMinorNum > 0 {
		serverMinorLabel = fmt.Sprintf("%d.%d", serverMajorNum, serverMinorNum)
	}
	info := &k8sobserve.ClusterInfo{
		Provider:      "kubernetes",
		ServerVersion: strings.TrimSpace(serverGitVersion),
		NodeCount:     len(nodeItems),
		ObservedAt:    time.Now().UTC(),
	}
	for _, item := range nodeItems {
		node := clusterNodeFromObject(item)
		node.ServerMinorVersion = serverMinorLabel
		if major, minor := parseKubernetesMajorMinor(node.KubeletVersion); major > 0 || minor > 0 {
			node.KubeletMinorVersion = fmt.Sprintf("%d.%d", major, minor)
			node.MinorVersionSkewed = serverMinorLabel != "" && node.KubeletMinorVersion != serverMinorLabel
		}
		if node.Ready {
			info.ReadyNodes++
		}
		if node.MinorVersionSkewed {
			info.VersionSkew = true
			info.SkewedNodes = append(info.SkewedNodes, node.Name)
		}
		info.Nodes = append(info.Nodes, node)
	}
	sort.Slice(info.Nodes, func(i, j int) bool { return info.Nodes[i].Name < info.Nodes[j].Name })
	sort.Strings(info.SkewedNodes)
	return info
}

func clusterNodeFromObject(item map[string]any) k8sobserve.ClusterNode {
	metadata, _ := item["metadata"].(map[string]any)
	status, _ := item["status"].(map[string]any)
	nodeInfo, _ := status["nodeInfo"].(map[string]any)
	node := k8sobserve.ClusterNode{
		Name:             strings.TrimSpace(stringValue(metadata["name"])),
		KubeletVersion:   strings.TrimSpace(stringValue(nodeInfo["kubeletVersion"])),
		OSImage:          strings.TrimSpace(stringValue(nodeInfo["osImage"])),
		ContainerRuntime: strings.TrimSpace(stringValue(nodeInfo["containerRuntimeVersion"])),
		ReadyStatus:      "Unknown",
	}
	labels := stringMap(metadata["labels"])
	roleSet := map[string]struct{}{}
	for key := range labels {
		const prefix = "node-role.kubernetes.io/"
		if strings.HasPrefix(key, prefix) {
			role := strings.TrimSpace(strings.TrimPrefix(key, prefix))
			if role != "" {
				roleSet[role] = struct{}{}
			}
		}
	}
	if role, ok := labels["kubernetes.io/role"]; ok && strings.TrimSpace(role) != "" {
		roleSet[strings.TrimSpace(role)] = struct{}{}
	}
	for role := range roleSet {
		node.Roles = append(node.Roles, role)
	}
	sort.Strings(node.Roles)
	if conditions, ok := status["conditions"].([]any); ok {
		for _, rawCondition := range conditions {
			condition, ok := rawCondition.(map[string]any)
			if !ok {
				continue
			}
			if strings.EqualFold(stringValue(condition["type"]), "Ready") {
				statusValue := strings.TrimSpace(stringValue(condition["status"]))
				node.ReadyStatus = statusValue
				node.Ready = strings.EqualFold(statusValue, "True")
				break
			}
		}
	}
	return node
}

func parseKubernetesMajorMinor(raw string) (int, int) {
	match := kubernetesVersionPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if len(match) != 3 {
		return 0, 0
	}
	return parseDigits(match[1]), parseDigits(match[2])
}

func parseDigits(raw string) int {
	value := 0
	for _, r := range strings.TrimSpace(raw) {
		if r < '0' || r > '9' {
			break
		}
		value = value*10 + int(r-'0')
	}
	return value
}
