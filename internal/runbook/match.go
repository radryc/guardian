package runbook

import "strings"

// Matches reports whether the runbook applies to an incident. Empty match
// lists match everything; alerts match on any overlap.
func (r Runbook) Matches(partition string, alerts []string) bool {
	partition = strings.TrimSpace(partition)
	if r.Partition != "" && partition != "" && r.Partition != partition {
		return false
	}
	if len(r.Match.Partitions) > 0 && !containsString(r.Match.Partitions, partition) {
		return false
	}
	if len(r.Match.Alerts) == 0 {
		return true
	}
	for _, alert := range alerts {
		if containsString(r.Match.Alerts, alert) {
			return true
		}
	}
	return false
}

// MatchRunbooks filters runbooks for an incident, preserving input order.
func MatchRunbooks(books []Runbook, partition string, alerts []string) []Runbook {
	out := make([]Runbook, 0)
	for _, book := range books {
		if book.Matches(partition, alerts) {
			out = append(out, book)
		}
	}
	return out
}

func containsString(values []string, needle string) bool {
	needle = strings.TrimSpace(needle)
	for _, value := range values {
		if strings.TrimSpace(value) == needle {
			return true
		}
	}
	return false
}
