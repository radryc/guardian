package asset

type Hint struct {
	Path        string `yaml:"path" json:"path"`
	Title       string `yaml:"title,omitempty" json:"title,omitempty"`
	Description string `yaml:"description" json:"description"`
}

type Spec struct {
	Type             string            `yaml:"type" json:"type"`
	Name             string            `yaml:"name" json:"name"`
	Version          string            `yaml:"version,omitempty" json:"version,omitempty"`
	DependsOn        []string          `yaml:"dependsOn,omitempty" json:"dependsOn,omitempty"`
	FlowMetricGroups []string          `yaml:"flowMetricGroups,omitempty" json:"flowMetricGroups,omitempty"`
	Hints            []Hint            `yaml:"hints,omitempty" json:"hints,omitempty"`
	Payload          map[string]string `yaml:"payload,omitempty" json:"payload,omitempty"`
	Properties       map[string]any    `yaml:"properties,omitempty" json:"properties,omitempty"`
	// Rollout configures progressive delivery for this asset. The shape is
	// intentionally open until the rollout controller graduates from the
	// design phase; v3 defines canary/blueGreen/rolling blocks and a traffic
	// controller reference.
	Rollout map[string]any `yaml:"rollout,omitempty" json:"rollout,omitempty"`
	Skip    bool           `yaml:"skip,omitempty" json:"skip,omitempty"`
	// Values override partition and intent values for this asset's properties.
	Values map[string]any `yaml:"values,omitempty" json:"values,omitempty"`
}

type State struct {
	Partition string            `yaml:"partition" json:"partition"`
	Intent    string            `yaml:"intent" json:"intent"`
	Asset     string            `yaml:"asset" json:"asset"`
	VersionID string            `yaml:"versionID" json:"versionID"`
	Outputs   map[string]string `yaml:"outputs,omitempty" json:"outputs,omitempty"`
}
