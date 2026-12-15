package k8sobserve

import (
	"context"
	"time"
)

// ClusterNode is the read-only inventory view of one Kubernetes node.
type ClusterNode struct {
	Name                string   `json:"name"`
	KubeletVersion      string   `json:"kubeletVersion,omitempty"`
	OSImage             string   `json:"osImage,omitempty"`
	ContainerRuntime    string   `json:"containerRuntime,omitempty"`
	Ready               bool     `json:"ready"`
	ReadyStatus         string   `json:"readyStatus,omitempty"`
	Roles               []string `json:"roles,omitempty"`
	MinorVersionSkewed  bool     `json:"minorVersionSkewed,omitempty"`
	KubeletMinorVersion string   `json:"kubeletMinorVersion,omitempty"`
	ServerMinorVersion  string   `json:"serverMinorVersion,omitempty"`
}

// ClusterInfo reports Kubernetes version, node inventory, and kubelet/server
// minor-version skew. It is intentionally read-only; Guardian never provisions
// or upgrades control planes.
type ClusterInfo struct {
	Cluster       string        `json:"cluster,omitempty"`
	Provider      string        `json:"provider,omitempty"`
	ServerVersion string        `json:"serverVersion,omitempty"`
	NodeCount     int           `json:"nodeCount"`
	ReadyNodes    int           `json:"readyNodes"`
	Nodes         []ClusterNode `json:"nodes,omitempty"`
	VersionSkew   bool          `json:"versionSkew"`
	SkewedNodes   []string      `json:"skewedNodes,omitempty"`
	ObservedAt    time.Time     `json:"observedAt"`
}

// ClusterInfoLister is implemented by Kubernetes backends that can report
// cluster version and node inventory.
type ClusterInfoLister interface {
	ClusterInfo(ctx context.Context) (*ClusterInfo, error)
}
