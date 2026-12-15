package k8sread

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/radryc/guardian/internal/k8sobserve"
)

type clusterFakeLister struct {
	fakeLister
	info *k8sobserve.ClusterInfo
}

func (f clusterFakeLister) ClusterInfo(context.Context) (*k8sobserve.ClusterInfo, error) {
	return f.info, nil
}

func TestHandlerServesClusterInventory(t *testing.T) {
	t.Parallel()
	lister := clusterFakeLister{
		fakeLister: fakeLister{resources: []k8sobserve.Resource{{Partition: "doctor", Intent: "controller", Namespace: "doctor", Kind: "Deployment", Name: "controller"}}},
		info: &k8sobserve.ClusterInfo{
			Provider:      "kubernetes",
			ServerVersion: "v1.30.2",
			NodeCount:     2,
			ReadyNodes:    2,
			Nodes: []k8sobserve.ClusterNode{
				{Name: "node-a", KubeletVersion: "v1.30.2", Ready: true},
				{Name: "node-b", KubeletVersion: "v1.30.1", Ready: true},
			},
		},
	}
	service := k8sobserve.NewService(lister, "k8s-main")
	if _, err := service.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	handler := NewHandler(service, "k8s-main", "k8s-main", "")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/k8s/cluster", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var got k8sobserve.ClusterInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Cluster != "k8s-main" || got.ServerVersion != "v1.30.2" || got.NodeCount != 2 || len(got.Nodes) != 2 {
		t.Fatalf("cluster info = %+v", got)
	}

	empty := k8sobserve.NewService(fakeLister{}, "k8s-main")
	rec = httptest.NewRecorder()
	NewHandler(empty, "k8s-main", "k8s-main", "").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/k8s/cluster", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("empty cluster status = %d", rec.Code)
	}
}
