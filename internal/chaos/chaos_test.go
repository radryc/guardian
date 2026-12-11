package chaos

import (
	"testing"
)

func testExperiment() Experiment {
	return Experiment{
		ID: "api-pod-kill", Name: "Kill one API pod", Partition: "api-staging",
		Target:      Target{Kind: "intent", Name: "api", MaxAffected: 1},
		Fault:       Fault{Type: FaultPodKill, Duration: "5m"},
		SteadyState: []SteadyState{{Kind: "probe", Probe: "api-health", Expect: map[string]string{"pass": "true"}}},
		Guards:      Guards{Environment: "staging", MaxDuration: "15m"},
	}
}

func TestValidate(t *testing.T) {
	e := testExperiment()
	if err := e.Validate(); err != nil {
		t.Fatalf("valid experiment rejected: %v", err)
	}
	cases := []Experiment{
		{Name: "x", Partition: "p", Target: Target{MaxAffected: 1}, Fault: Fault{Type: FaultPodKill, Duration: "5m"}},
		{ID: "x", Partition: "p", Target: Target{MaxAffected: 1}, Fault: Fault{Type: FaultPodKill, Duration: "5m"}},
		{ID: "x", Name: "x", Target: Target{MaxAffected: 1}, Fault: Fault{Type: FaultPodKill, Duration: "5m"}},
		{ID: "x", Name: "x", Partition: "p", Target: Target{MaxAffected: 1}, Fault: Fault{Type: "bogus", Duration: "5m"}},
		{ID: "x", Name: "x", Partition: "p", Target: Target{MaxAffected: 1}, Fault: Fault{Type: FaultPodKill, Duration: "0"}},
		{ID: "x", Name: "x", Partition: "p", Target: Target{}, Fault: Fault{Type: FaultPodKill, Duration: "5m"}},
		{ID: "x", Name: "x", Partition: "p", Target: Target{Name: "guardian-system", MaxAffected: 1}, Fault: Fault{Type: FaultPodKill, Duration: "5m"}},
		{ID: "x", Name: "x", Partition: "p", Target: Target{MaxAffected: 1}, Fault: Fault{Type: FaultPodKill, Duration: "5m"}, Guards: Guards{Environment: "bogus"}},
		{ID: "x", Name: "x", Partition: "p", Target: Target{MaxAffected: 1}, Fault: Fault{Type: FaultPodKill, Duration: "5m"}, Guards: Guards{Environment: "production"}},
		{ID: "x", Name: "x", Partition: "p", Target: Target{MaxAffected: 1}, Fault: Fault{Type: FaultPodKill, Duration: "5m"}, Guards: Guards{MaxDuration: "1m"}},
		{ID: "x", Name: "x", Partition: "p", Target: Target{MaxAffected: 1}, Fault: Fault{Type: FaultPodKill, Duration: "5m"}, SteadyState: []SteadyState{{Kind: "bogus"}}},
	}
	for i, c := range cases {
		if err := c.Validate(); err == nil {
			t.Fatalf("case %d: expected an error", i)
		}
	}
}

func TestSteadyStateValidate(t *testing.T) {
	for _, kind := range []SteadyState{{Kind: "probe"}, {Kind: "slo"}, {Kind: "query"}} {
		if err := kind.Validate(); err == nil {
			t.Fatalf("%q should be rejected when its field is empty", kind.Kind)
		}
	}
	if err := (SteadyState{Kind: "probe", Probe: "p"}).Validate(); err != nil {
		t.Fatalf("valid probe rejected: %v", err)
	}
}

func TestShouldAbort(t *testing.T) {
	g := Guards{}
	if ShouldAbort(g, Observations{}) {
		t.Fatal("healthy observations must not abort")
	}
	if !ShouldAbort(g, Observations{SLOFastBurn: true}) {
		t.Fatal("fast burn must abort")
	}
	if !ShouldAbort(g, Observations{ProbeFailures: 3}) {
		t.Fatal("three probe failures must abort")
	}
	if !ShouldAbort(g, Observations{ErrorRate: 0.6}) {
		t.Fatal("high error rate must abort")
	}
	if !ShouldAbort(g, Observations{AbortedByUser: true}) {
		t.Fatal("user abort must abort")
	}
}

func BenchmarkValidate(b *testing.B) {
	e := testExperiment()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := e.Validate(); err != nil {
			b.Fatal(err)
		}
	}
}
