// Package workloadguard enforces Guardian's default-deny workload hardening
// policy. Untrusted partition bundles and workloads must not request privileged
// containers, added capabilities, host namespaces, host filesystem mounts or
// raw secret mounts unless the operator explicitly opts in.
package workloadguard

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// EnvAllowUnsafeWorkloads explicitly opts a Guardian component into the
// historical privileged workload features. Default (unset/false) is deny.
const EnvAllowUnsafeWorkloads = "GUARDIAN_ALLOW_UNSAFE_WORKLOADS"

// UnsafeWorkloadsAllowed reports whether the explicit unsafe-workload opt-in
// environment variable is enabled.
func UnsafeWorkloadsAllowed() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvAllowUnsafeWorkloads))) {
	case "1", "true", "yes", "on", "enabled":
		return true
	default:
		return false
	}
}

// ValidateManifest rejects privileged/host-level workload features in raw
// Kubernetes YAML/JSON manifests unless unsafe workloads are explicitly allowed.
func ValidateManifest(manifest []byte) error {
	if UnsafeWorkloadsAllowed() {
		return nil
	}
	decoder := yaml.NewDecoder(bytes.NewReader(manifest))
	for {
		var document any
		err := decoder.Decode(&document)
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("parse kubernetes manifest: %w", err)
		}
		if document == nil {
			continue
		}
		if err := validateDocument(document); err != nil {
			return err
		}
	}
	return nil
}

func validateDocument(document any) error {
	object := asMap(document)
	if object == nil {
		return nil
	}
	kind := stringValue(object["kind"])
	name := objectName(object)
	switch kind {
	case "List":
		items := asSlice(object["items"])
		for _, item := range items {
			if err := validateDocument(item); err != nil {
				return err
			}
		}
		return nil
	case "Pod":
		return validatePodSpec(kind, name, asMap(object["spec"]))
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "ReplicationController", "Job":
		spec := asMap(object["spec"])
		template := asMap(spec["template"])
		return validatePodSpec(kind, name, asMap(template["spec"]))
	case "CronJob":
		spec := asMap(object["spec"])
		jobTemplate := asMap(spec["jobTemplate"])
		jobSpec := asMap(jobTemplate["spec"])
		template := asMap(jobSpec["template"])
		return validatePodSpec(kind, name, asMap(template["spec"]))
	case "PodTemplate":
		template := asMap(object["template"])
		return validatePodSpec(kind, name, asMap(template["spec"]))
	default:
		return nil
	}
}

func validatePodSpec(kind, name string, spec map[string]any) error {
	if spec == nil {
		return nil
	}
	subject := strings.TrimSpace(kind)
	if name != "" {
		subject += " " + name
	}
	subject = strings.TrimSpace(subject)
	for _, field := range []string{"hostNetwork", "hostPID", "hostIPC", "hostUsers"} {
		if boolValue(spec[field]) {
			return fmt.Errorf("%s requests %s, which is disabled by workload hardening policy (set %s=true to allow)", subject, field, EnvAllowUnsafeWorkloads)
		}
	}
	for _, field := range []string{"containers", "initContainers", "ephemeralContainers"} {
		for _, raw := range asSlice(spec[field]) {
			container := asMap(raw)
			if container == nil {
				continue
			}
			containerName := stringValue(container["name"])
			containerSubject := subject
			if containerName != "" {
				containerSubject += " container " + containerName
			}
			securityContext := asMap(container["securityContext"])
			if boolValue(securityContext["privileged"]) {
				return fmt.Errorf("%s requests privileged mode, which is disabled by workload hardening policy (set %s=true to allow)", containerSubject, EnvAllowUnsafeWorkloads)
			}
			if capabilities := asMap(securityContext["capabilities"]); capabilities != nil {
				if adds := asSlice(capabilities["add"]); len(adds) > 0 {
					return fmt.Errorf("%s requests added capabilities, which is disabled by workload hardening policy (set %s=true to allow)", containerSubject, EnvAllowUnsafeWorkloads)
				}
			}
		}
	}
	for _, raw := range asSlice(spec["volumes"]) {
		volume := asMap(raw)
		if volume == nil {
			continue
		}
		volumeName := stringValue(volume["name"])
		volumeSubject := subject
		if volumeName != "" {
			volumeSubject += " volume " + volumeName
		}
		if volume["hostPath"] != nil {
			return fmt.Errorf("%s requests a hostPath mount, which is disabled by workload hardening policy (set %s=true to allow)", volumeSubject, EnvAllowUnsafeWorkloads)
		}
		if volume["secret"] != nil {
			return fmt.Errorf("%s requests a raw secret volume, which is disabled by workload hardening policy (set %s=true to allow)", volumeSubject, EnvAllowUnsafeWorkloads)
		}
		if projected := asMap(volume["projected"]); projected != nil {
			for _, rawSource := range asSlice(projected["sources"]) {
				source := asMap(rawSource)
				if source != nil && source["secret"] != nil {
					return fmt.Errorf("%s requests a projected secret volume, which is disabled by workload hardening policy (set %s=true to allow)", volumeSubject, EnvAllowUnsafeWorkloads)
				}
			}
		}
	}
	return nil
}

func objectName(object map[string]any) string {
	metadata := asMap(object["metadata"])
	if metadata == nil {
		return ""
	}
	return stringValue(metadata["name"])
}

func asMap(value any) map[string]any {
	switch typed := value.(type) {
	case map[string]any:
		return typed
	case map[any]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[fmt.Sprint(key)] = item
		}
		return out
	default:
		return nil
	}
}

func asSlice(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	default:
		return nil
	}
}

func stringValue(value any) string {
	if typed, ok := value.(string); ok {
		return strings.TrimSpace(typed)
	}
	return ""
}

func boolValue(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "1", "yes", "on":
			return true
		}
	}
	return false
}
