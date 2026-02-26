package deploy

import (
	"encoding/json"
	"strings"
)

type composePSItem struct {
	Name   string `json:"Name"`
	State  string `json:"State"`
	Status string `json:"Status"`
	Health string `json:"Health"` // Docker Compose 2.21+ may use separate Health field
}

// parseComposePSOutput parses docker compose ps --format json output.
// Supports both formats: JSON array (Compose < 2.21) and NDJSON (Compose >= 2.21).
func parseComposePSOutput(raw string) ([]composePSItem, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}

	// Try JSON array first (Compose < 2.21)
	var services []composePSItem
	if err := json.Unmarshal([]byte(raw), &services); err == nil {
		return services, nil
	}

	// Fall back to NDJSON (Compose >= 2.21): one JSON object per line
	lines := strings.Split(raw, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var item composePSItem
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, &jsonParseError{err}
		}
		services = append(services, item)
	}
	return services, nil
}

type jsonParseError struct{ err error }

func (e *jsonParseError) Error() string { return "invalid compose ps json" }

func (e *jsonParseError) Unwrap() error { return e.err }

func allServicesHealthy(raw string) (bool, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false, "no containers returned"
	}

	services, err := parseComposePSOutput(raw)
	if err != nil {
		return false, err.Error()
	}
	if len(services) == 0 {
		return false, "empty compose services"
	}

	statuses := make([]string, 0, len(services))
	for _, svc := range services {
		state := strings.ToLower(strings.TrimSpace(svc.State))
		status := strings.ToLower(strings.TrimSpace(svc.Status))
		health := strings.ToLower(strings.TrimSpace(svc.Health))
		statuses = append(statuses, svc.Name+":"+state)

		// Status may contain health (e.g. "Up 2m (healthy)");
		// Health is a separate field in Docker Compose 2.21+
		healthInfo := status
		if health != "" {
			healthInfo = health
		}

		switch {
		case state != "running":
			return false, strings.Join(statuses, ", ")
		case strings.Contains(healthInfo, "unhealthy"):
			return false, strings.Join(statuses, ", ")
		case strings.Contains(healthInfo, "healthy"):
			// Explicit healthy
		case !strings.Contains(status, "(health:") && health == "":
			// No healthcheck defined; running is enough
		default:
			return false, strings.Join(statuses, ", ")
		}
	}

	return true, strings.Join(statuses, ", ")
}
