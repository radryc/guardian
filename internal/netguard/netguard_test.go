package netguard

import (
	"net"
	"strings"
	"testing"
)

func TestValidateURLRejectsUnsafeEndpoints(t *testing.T) {
	cases := []string{
		"",
		"ftp://pusher.internal:19090",
		"http://",
		"http://localhost:19090",
		"http://foo.localhost:19090",
		"http://127.0.0.1:19090",
		"http://127.1.2.3:19090",
		"http://[::1]:19090",
		"http://[::ffff:127.0.0.1]:19090",
		"http://0.0.0.0:19090",
		"http://169.254.169.254/latest/meta-data",
		"http://metadata.google.internal/computeMetadata/v1",
		"http://metadata:8080",
		"http://user:pass@pusher.internal:19090",
		"http://user@pusher.internal:19090",
		"http://pusher.internal:19090/?",
		"http://pusher.internal:19090/#frag",
	}
	for _, raw := range cases {
		if err := ValidateURL(raw); err == nil {
			t.Errorf("ValidateURL(%q) = nil, want rejection", raw)
		}
	}
}

func TestValidateURLAllowsClusterAndPrivateEndpoints(t *testing.T) {
	cases := []string{
		"http://pusher.internal:19090",
		"https://guardian-awsread:19090/base",
		"http://monofs-router.strata.svc.cluster.local:8080",
		"http://10.244.0.21:8090",
		"http://172.18.0.1:19290",
		"http://[fd00::10]:8080",
	}
	for _, raw := range cases {
		if err := ValidateURL(raw); err != nil {
			t.Errorf("ValidateURL(%q) error = %v", raw, err)
		}
	}
}

func TestIsForbiddenIP(t *testing.T) {
	for _, raw := range []string{
		"127.0.0.1", "::1", "169.254.169.254", "169.254.170.2", "fe80::1",
		"0.0.0.0", "::", "100.100.100.200", "192.0.0.192", "fd00:ec2::254",
		"::ffff:169.254.169.254",
	} {
		if ip := net.ParseIP(raw); !IsForbiddenIP(ip) {
			t.Errorf("IsForbiddenIP(%s) = false, want true", raw)
		}
	}
	for _, raw := range []string{"10.244.0.21", "172.18.0.1", "192.168.1.20", "fd00::10"} {
		if ip := net.ParseIP(raw); IsForbiddenIP(ip) {
			t.Errorf("IsForbiddenIP(%s) = true, want false", raw)
		}
	}
}

func TestDialContextRejectsLoopbackResolution(t *testing.T) {
	dial := DialContext(nil)
	_, err := dial(t.Context(), "tcp", "localhost:1")
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("DialContext(localhost) error = %v, want not allowed", err)
	}
}
