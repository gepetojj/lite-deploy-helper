package deploy

import (
	"encoding/json"
	"strings"
)

type composePSItem struct {
	Name   string `json:"Name"`
	State  string `json:"State"`
	Status string `json:"Status"`
}

func allServicesHealthy(raw string) (bool, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false, "no containers returned"
	}

	var services []composePSItem
	if err := json.Unmarshal([]byte(raw), &services); err != nil {
		return false, "invalid compose ps json"
	}
	if len(services) == 0 {
		return false, "empty compose services"
	}

	statuses := make([]string, 0, len(services))
	for _, svc := range services {
		state := strings.ToLower(strings.TrimSpace(svc.State))
		status := strings.ToLower(strings.TrimSpace(svc.Status))
		statuses = append(statuses, svc.Name+":"+state)

		switch {
		case state != "running":
			return false, strings.Join(statuses, ", ")
		case strings.Contains(status, "unhealthy"):
			return false, strings.Join(statuses, ", ")
		case strings.Contains(status, "healthy"):
			// Explicit healthy
		case !strings.Contains(status, "(health:"):
			// No healthcheck defined; running is enough
		default:
			return false, strings.Join(statuses, ", ")
		}
	}

	return true, strings.Join(statuses, ", ")
}
