package traffic

import (
	"context"
	"testing"

	"github.com/radryc/guardian/internal/store/memory"
	"github.com/radryc/guardian/pkg/guardianapi"
)

func TestListManagedAndObserved(t *testing.T) {
	store := seedStore(t, fixtureFiles())
	inventory, err := List(context.Background(), store, Options{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got, want := len(inventory.Records), 4; got != want {
		t.Fatalf("records = %d, want %d: %+v", got, want, inventory.Records)
	}

	aws := findRecord(t, inventory.Records, "aws", "nginx-edge")
	if aws.Source != SourceManaged {
		t.Errorf("aws source = %q, want managed (managed must win dedupe)", aws.Source)
	}
	if aws.Kind != KindALB {
		t.Errorf("aws kind = %q, want alb", aws.Kind)
	}
	if aws.Status != "Healthy" {
		t.Errorf("aws status = %q, want Healthy", aws.Status)
	}
	if aws.Endpoint != "nginx-edge-1234567890.us-east-1.elb.amazonaws.com" {
		t.Errorf("aws endpoint = %q", aws.Endpoint)
	}
	if len(aws.Listeners) != 1 || aws.Listeners[0].Port != 80 || aws.Listeners[0].Protocol != "http" {
		t.Errorf("aws listeners = %+v", aws.Listeners)
	}
	if len(aws.Backends) != 1 || aws.Backends[0].Target != "nginx" {
		t.Errorf("aws backends = %+v", aws.Backends)
	}
	if aws.Scope != "123456789012" || aws.Location != "us-east-1" {
		t.Errorf("aws scope/location = %q/%q", aws.Scope, aws.Location)
	}
	if aws.Links["guardian"] == "" {
		t.Errorf("aws guardian link is empty")
	}

	gcp := findRecord(t, inventory.Records, "gcp", "web-fwd")
	if gcp.Source != SourceObserved || gcp.Kind != KindHTTPLB {
		t.Errorf("gcp record = %+v", gcp)
	}
	if gcp.Scope != "my-project" {
		t.Errorf("gcp scope = %q, want my-project", gcp.Scope)
	}

	k8s := findRecord(t, inventory.Records, "kubernetes", "web")
	if k8s.Source != SourceManaged || k8s.Kind != KindK8sService {
		t.Errorf("k8s record = %+v (managed must win dedupe)", k8s)
	}
	if k8s.Endpoint != "web.lb-edge.svc.cluster.local:80" {
		t.Errorf("k8s endpoint = %q", k8s.Endpoint)
	}
	if k8s.Location != "lb-edge" {
		t.Errorf("k8s location = %q, want lb-edge", k8s.Location)
	}
	if findRecordOptional(inventory.Records, "kubernetes", "internal") != nil {
		t.Errorf("ClusterIP service must not be listed")
	}

	external := findRecord(t, inventory.Records, "kubernetes", "external")
	if external.Source != SourceObserved {
		t.Errorf("external source = %q, want observed", external.Source)
	}
	if external.Endpoint != "lb.example.com" {
		t.Errorf("external endpoint = %q", external.Endpoint)
	}
	if len(external.Listeners) != 1 || external.Listeners[0].Port != 443 {
		t.Errorf("external listeners = %+v", external.Listeners)
	}
}

func TestListFilters(t *testing.T) {
	store := seedStore(t, fixtureFiles())

	tests := []struct {
		name string
		opts Options
		want int
	}{
		{name: "provider", opts: Options{Providers: ParseProviders([]string{"gcp"})}, want: 1},
		{name: "observed", opts: Options{Sources: ParseSources([]string{"observed"})}, want: 2},
		{name: "managed", opts: Options{Sources: ParseSources([]string{"managed"})}, want: 2},
		{name: "partition", opts: Options{Partitions: []string{"k8s"}}, want: 2},
		{name: "query", opts: Options{Query: "web-fwd"}, want: 1},
		{name: "query case insensitive", opts: Options{Query: "NGINX-EDGE"}, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inventory, err := List(context.Background(), store, tt.opts)
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if got := len(inventory.Records); got != tt.want {
				t.Fatalf("records = %d, want %d: %+v", got, tt.want, inventory.Records)
			}
		})
	}
}

func TestObservedNLBKind(t *testing.T) {
	store := seedStore(t, map[string]string{
		"/partitions/net/config.yaml": partitionConfig("net"),
		"/partitions/net/intents/app.yaml": intentManifest("app", "aws-1", `
  target:
    region: us-east-1
    account: "111111111111"
  assets: []`),
		"/partitions/net/.state/intents/app.json": `{
  "status": "Observed",
  "target": {"region": "us-east-1", "account": "111111111111"},
  "resources": [{
    "logicalId": "nlb",
    "cfnType": "AWS::ElasticLoadBalancingV2::LoadBalancer",
    "name": "nlb",
    "provider": "aws",
    "location": "us-east-1",
    "physicalId": "arn:aws:elasticloadbalancing:us-east-1:111111111111:loadbalancer/net/nlb/abc",
    "liveStatus": "CREATE_COMPLETE"
  }]
}`,
	})
	inventory, err := List(context.Background(), store, Options{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	record := findRecord(t, inventory.Records, "aws", "nlb")
	if record.Kind != KindNLB {
		t.Fatalf("kind = %q, want nlb", record.Kind)
	}
}

func TestListAllowFiltersPartitionsBeforeRead(t *testing.T) {
	store := seedStore(t, fixtureFiles())
	inventory, err := List(context.Background(), store, Options{
		Allow: func(partition string) bool { return partition == "k8s" },
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(inventory.Records) != 2 {
		t.Fatalf("records = %d, want 2: %+v", len(inventory.Records), inventory.Records)
	}
	for _, record := range inventory.Records {
		if record.Provider != ProviderKubernetes {
			t.Fatalf("record = %+v, want kubernetes", record)
		}
	}
	if len(inventory.Errors) != 0 {
		t.Fatalf("errors = %v, want none", inventory.Errors)
	}
}

func TestListEmptyStore(t *testing.T) {
	inventory, err := List(context.Background(), memory.New(), Options{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(inventory.Records) != 0 {
		t.Fatalf("records = %d, want 0", len(inventory.Records))
	}
	if len(inventory.Sources) == 0 {
		t.Fatalf("sources must report every known source, got %+v", inventory.Sources)
	}
	if inventory.GeneratedAt.IsZero() {
		t.Errorf("generatedAt is zero")
	}
}

func TestListMalformedIntentReportsError(t *testing.T) {
	store := seedStore(t, map[string]string{
		"/partitions/bad/config.yaml":      partitionConfig("bad"),
		"/partitions/bad/intents/app.yaml": "apiVersion: guardian/v1alpha1\nkind: Intent\nmetadata: {}\n",
		"/partitions/bad/intents/ok.yaml":  intentManifest("ok", "aws-1", "\n  assets: []"),
	})
	inventory, err := List(context.Background(), store, Options{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(inventory.Errors) != 1 {
		t.Fatalf("errors = %v, want one partition error", inventory.Errors)
	}
}

func TestAWSInventoryEnrichment(t *testing.T) {
	store := seedStore(t, map[string]string{
		"/partitions/aws-obs/config.yaml": partitionConfig("aws-obs"),
		"/partitions/aws-obs/intents/app.yaml": intentManifest("app", "aws-1", `
  target:
    region: us-west-2
    account: "222"
  assets: []`),
		"/partitions/aws-obs/.state/intents/app.json": `{
  "status": "Observed",
  "target": {"region": "us-west-2", "account": "222"},
  "resources": [{
    "logicalId": "edge",
    "cfnType": "AWS::ElasticLoadBalancingV2::LoadBalancer",
    "name": "edge",
    "provider": "aws",
    "location": "us-west-2",
    "physicalId": "arn:aws:elasticloadbalancing:us-west-2:222:loadbalancer/net/edge/abc",
    "liveStatus": "CREATE_COMPLETE"
  }]
}`,
		"/.scans/aws-1/.results/scan-1.json": `{
  "apiVersion": "guardian/v1alpha1",
  "kind": "AWSScanResult",
  "scanID": "scan-1",
  "pusher": "aws-1",
  "account": "222",
  "status": "Succeeded",
  "loadBalancers": [{
    "region": "us-west-2",
    "arn": "arn:aws:elasticloadbalancing:us-west-2:222:loadbalancer/net/edge/abc",
    "name": "edge",
    "type": "network",
    "scheme": "internet-facing",
    "dnsName": "edge-abc.elb.us-west-2.amazonaws.com",
    "listeners": [{"port": 443, "protocol": "TLS"}],
    "targetGroups": [{"name": "tg-edge", "port": 443, "protocol": "TLS"}]
  }]
}`,
	})
	inventory, err := List(context.Background(), store, Options{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	record := findRecord(t, inventory.Records, "aws", "edge")
	if record.Kind != KindNLB {
		t.Errorf("kind = %q, want nlb", record.Kind)
	}
	if record.Endpoint != "edge-abc.elb.us-west-2.amazonaws.com" {
		t.Errorf("endpoint = %q", record.Endpoint)
	}
	if len(record.Listeners) != 1 || record.Listeners[0].Port != 443 || record.Listeners[0].Protocol != "tls" {
		t.Errorf("listeners = %+v", record.Listeners)
	}
	if len(record.Backends) != 1 || record.Backends[0].Target != "tg-edge" {
		t.Errorf("backends = %+v", record.Backends)
	}
	if record.Detail != "live=CREATE_COMPLETE; scheme=internet-facing" {
		t.Errorf("detail = %q", record.Detail)
	}
}

func TestAWSFallbackDNSWithoutScan(t *testing.T) {
	store := seedStore(t, map[string]string{
		"/partitions/aws-obs/config.yaml": partitionConfig("aws-obs"),
		"/partitions/aws-obs/intents/app.yaml": intentManifest("app", "aws-1", `
  target:
    region: us-west-2
    account: "222"
  assets: []`),
		"/partitions/aws-obs/.state/intents/app.json": `{
  "status": "Observed",
  "target": {"region": "us-west-2", "account": "222"},
  "resources": [{
    "logicalId": "edge",
    "cfnType": "AWS::ElasticLoadBalancingV2::LoadBalancer",
    "name": "edge",
    "provider": "aws",
    "location": "us-west-2",
    "physicalId": "arn:aws:elasticloadbalancing:us-west-2:222:loadbalancer/app/edge/abc",
    "liveStatus": "CREATE_COMPLETE"
  }]
}`,
	})
	inventory, err := List(context.Background(), store, Options{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	record := findRecord(t, inventory.Records, "aws", "edge")
	if record.Endpoint != "edge-abc.us-west-2.elb.amazonaws.com" {
		t.Errorf("endpoint = %q", record.Endpoint)
	}
}

func TestGCPObservedDedupesIntoManaged(t *testing.T) {
	store := seedStore(t, map[string]string{
		"/partitions/gcp/config.yaml": partitionConfig("gcp"),
		"/partitions/gcp/intents/app.yaml": intentManifest("app", "gcp-1", `
  target:
    region: europe-west1
    account: proj
  assets:
    - type: LoadBalancer
      name: web
      properties:
        listeners:
          - name: http
            port: 80
            protocol: http
        targets: [svc]`),
		"/partitions/gcp/.state/intents/app.json": `{
  "status": "Healthy",
  "target": {"region": "europe-west1", "account": "proj"},
  "outputs": {"web.lb_ip": "203.0.113.10"},
  "resources": [{
    "logicalId": "//compute.googleapis.com/projects/proj/global/forwardingRules/web",
    "cfnType": "compute.googleapis.com/ForwardingRule",
    "name": "web-fwd",
    "provider": "gcp",
    "location": "global",
    "managedAsset": "web",
    "physicalId": "//compute.googleapis.com/projects/proj/global/forwardingRules/web",
    "liveStatus": "ACTIVE"
  }]
}`,
	})
	inventory, err := List(context.Background(), store, Options{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(inventory.Records) != 1 {
		t.Fatalf("records = %d, want 1: %+v", len(inventory.Records), inventory.Records)
	}
	record := inventory.Records[0]
	if record.Name != "web" || record.Source != SourceManaged {
		t.Fatalf("record = %+v, want managed web", record)
	}
	if record.Endpoint != "203.0.113.10" {
		t.Errorf("endpoint = %q", record.Endpoint)
	}
	if len(record.Listeners) != 1 || record.Listeners[0].Port != 80 {
		t.Errorf("listeners = %+v", record.Listeners)
	}
	if findRecordOptional(inventory.Records, "gcp", "web-fwd") != nil {
		t.Errorf("observed forwarding rule must dedupe into the managed asset")
	}
}

func TestELBDNSFromARN(t *testing.T) {
	tests := []struct {
		arn  string
		want string
	}{
		{"arn:aws:elasticloadbalancing:us-east-1:123:loadbalancer/app/nginx/50dc6c495c0c9188", "nginx-50dc6c495c0c9188.us-east-1.elb.amazonaws.com"},
		{"arn:aws:elasticloadbalancing:eu-west-1:123:loadbalancer/net/edge/abc", "edge-abc.elb.eu-west-1.amazonaws.com"},
		{"arn:aws:elasticloadbalancing:eu-west-1:123:loadbalancer/gwy/gw/abc", "gw-abc.eu-west-1.elb.amazonaws.com"},
		{"not-an-arn", ""},
	}
	for _, tt := range tests {
		if got := elbDNSFromARN(tt.arn); got != tt.want {
			t.Errorf("elbDNSFromARN(%q) = %q, want %q", tt.arn, got, tt.want)
		}
	}
}

func fixtureFiles() map[string]string {
	return map[string]string{
		"/partitions/aws-demo/config.yaml": partitionConfig("aws-demo"),
		"/partitions/aws-demo/intents/app.yaml": intentManifest("app", "aws-123456789012", `
  target:
    region: us-east-1
    account: "123456789012"
  assets:
    - type: Compute
      name: nginx
      properties:
        image: nginx
    - type: LoadBalancer
      name: nginx-edge
      dependsOn: [nginx]
      properties:
        serviceType: LoadBalancer
        listeners:
          - name: http
            port: 80
            protocol: http
        targets: [nginx]`),
		"/partitions/aws-demo/.state/intents/app.json": `{
  "status": "Healthy",
  "targetPusher": "aws-123456789012",
  "target": {"region": "us-east-1", "account": "123456789012"},
  "outputs": {
    "nginx-edge.lb_arn": "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/nginx-edge/50dc6c495c0c9188",
    "nginx-edge.dns_name": "nginx-edge-1234567890.us-east-1.elb.amazonaws.com"
  },
  "resources": [{
    "logicalId": "nginxEdge",
    "cfnType": "AWS::ElasticLoadBalancingV2::LoadBalancer",
    "name": "nginxEdge",
    "provider": "aws",
    "location": "us-east-1",
    "physicalId": "arn:aws:elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/nginx-edge/50dc6c495c0c9188",
    "liveStatus": "CREATE_COMPLETE"
  }]
}`,

		"/.registry/pushers/cloud-one.json": `{"name":"cloud-one","provider":"gcp"}`,
		"/partitions/gcp-demo/config.yaml":  partitionConfig("gcp-demo"),
		"/partitions/gcp-demo/intents/app.yaml": intentManifest("app", "cloud-one", `
  target:
    region: europe-west1
    account: my-project
  assets: []`),
		"/partitions/gcp-demo/.state/intents/app.json": `{
  "status": "Observed",
  "target": {"region": "europe-west1", "account": "my-project"},
  "resources": [
    {
      "logicalId": "//compute.googleapis.com/projects/my-project/global/forwardingRules/web",
      "cfnType": "compute.googleapis.com/ForwardingRule",
      "name": "web-fwd",
      "provider": "gcp",
      "location": "global",
      "physicalId": "//compute.googleapis.com/projects/my-project/global/forwardingRules/web",
      "liveStatus": "ACTIVE"
    },
    {
      "logicalId": "run-service",
      "cfnType": "run.googleapis.com/Service",
      "name": "web",
      "provider": "gcp"
    }
  ]
}`,

		"/partitions/k8s/config.yaml": partitionConfig("k8s"),
		"/partitions/k8s/intents/app.yaml": intentManifest("app", "k8s-main", `
  target:
    cluster: kind-strata
    namespace: lb-edge
  assets:
    - type: LoadBalancer
      name: web
      properties:
        listeners:
          - name: http
            port: 80
            protocol: http
        targets: [web]`),
		"/partitions/k8s/.state/intents/app.json": `{
  "status": "Healthy",
  "target": {"cluster": "kind-strata", "namespace": "lb-edge"},
  "outputs": {"web.address": "web.lb-edge.svc.cluster.local:80"},
  "resources": [
    {
      "logicalId": "lb-edge/Service/web",
      "cfnType": "Service",
      "name": "web",
      "provider": "kubernetes",
      "location": "lb-edge",
      "serviceType": "LoadBalancer",
      "managedAsset": "web",
      "physicalId": "lb-edge/Service/web",
      "liveStatus": "10.96.1.5"
    },
    {
      "logicalId": "lb-edge/Service/internal",
      "cfnType": "Service",
      "name": "internal",
      "provider": "kubernetes",
      "location": "lb-edge",
      "serviceType": "ClusterIP",
      "physicalId": "lb-edge/Service/internal",
      "liveStatus": "10.96.1.6"
    },
    {
      "logicalId": "lb-edge/Service/external",
      "cfnType": "Service",
      "name": "external",
      "provider": "kubernetes",
      "location": "lb-edge",
      "serviceType": "LoadBalancer",
      "physicalId": "lb-edge/Service/external",
      "endpoint": "lb.example.com",
      "liveStatus": "lb.example.com",
      "listeners": [{"name": "https", "protocol": "tcp", "port": 443}]
    },
    {
      "logicalId": "lb-edge/Deployment/web",
      "cfnType": "Deployment",
      "name": "web",
      "provider": "kubernetes",
      "location": "lb-edge",
      "physicalId": "lb-edge/Deployment/web",
      "liveStatus": "1/1"
    }
  ]
}`,
	}
}

func partitionConfig(name string) string {
	return `apiVersion: guardian/v1alpha1
kind: Partition
metadata:
  name: ` + name + `
spec:
  deletionPolicy: orphan
  reconciliation:
    mode: auto
`
}

func intentManifest(name, pusher, specTail string) string {
	return `apiVersion: guardian/v1alpha1
kind: Intent
metadata:
  name: ` + name + `
spec:
  intentType: standard
  targetPusher: ` + pusher + specTail + `
`
}

func seedStore(t *testing.T, files map[string]string) *memory.Store {
	t.Helper()
	store := memory.New()
	writes := make([]guardianapi.PathWrite, 0, len(files))
	for logicalPath, content := range files {
		writes = append(writes, guardianapi.PathWrite{
			LogicalPath: logicalPath,
			Content:     []byte(content),
		})
	}
	_, err := store.UpsertFiles(context.Background(), guardianapi.MutationBatch{
		Writes: writes,
		Context: guardianapi.MutationContext{
			PrincipalID:   "test",
			Reason:        "seed fixture",
			CorrelationID: "test",
		},
	})
	if err != nil {
		t.Fatalf("seed store: %v", err)
	}
	return store
}

func findRecord(t *testing.T, records []Record, provider Provider, name string) Record {
	t.Helper()
	record := findRecordOptional(records, provider, name)
	if record == nil {
		t.Fatalf("record %s/%s not found in %+v", provider, name, records)
	}
	return *record
}

func findRecordOptional(records []Record, provider Provider, name string) *Record {
	for i := range records {
		if records[i].Provider == provider && records[i].Name == name {
			return &records[i]
		}
	}
	return nil
}
