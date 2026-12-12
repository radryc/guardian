package runbook

import "testing"

func TestMatchRunbooks(t *testing.T) {
	books := []Runbook{
		{ID: "all", Name: "All"},
		{ID: "payments", Name: "Payments", Match: Match{Partitions: []string{"payments"}}},
		{ID: "api", Name: "API", Match: Match{Alerts: []string{"CheckoutDown", "LatencyHigh"}}},
		{ID: "bound", Name: "Bound", Partition: "payments", Match: Match{Alerts: []string{"CheckoutDown"}}},
	}
	got := MatchRunbooks(books, "payments", []string{"CheckoutDown"})
	if len(got) != 4 {
		t.Fatalf("payments matches = %v", got)
	}
	got = MatchRunbooks(books, "doctor", []string{"LatencyHigh"})
	ids := make([]string, 0, len(got))
	for _, book := range got {
		ids = append(ids, book.ID)
	}
	if len(ids) != 2 || ids[0] != "all" || ids[1] != "api" {
		t.Fatalf("doctor matches = %v", ids)
	}
	if got := MatchRunbooks(books, "doctor", nil); len(got) != 1 || got[0].ID != "all" {
		t.Fatalf("no alerts = %v", got)
	}
}
