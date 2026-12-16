package registry

import "testing"

func TestPusherValidateRejectsUnsafeObservedAPIURLs(t *testing.T) {
	cases := []string{
		"http://127.0.0.1:19090",
		"http://localhost:19090",
		"http://[::1]:19090",
		"http://169.254.169.254/latest/meta-data",
		"http://metadata.google.internal",
		"http://0.0.0.0:19090",
		"http://user:pass@guardian-awsread:19090",
		"ftp://guardian-awsread:19090",
	}
	for _, raw := range cases {
		pusher := &Pusher{Name: "aws-1", ObservedAPIURL: raw}
		if err := pusher.Validate(); err == nil {
			t.Errorf("Validate() accepted unsafe observedApiUrl %q", raw)
		}
	}
}

func TestPusherValidateAllowsClusterServiceURL(t *testing.T) {
	for _, raw := range []string{
		"http://guardian-awsread:19090",
		"http://monofs-router.strata.svc.cluster.local:8080",
		"http://10.244.0.21:8090",
	} {
		pusher := &Pusher{Name: "aws-1", ObservedAPIURL: raw}
		if err := pusher.Validate(); err != nil {
			t.Errorf("Validate() rejected cluster observedApiUrl %q: %v", raw, err)
		}
	}
}
