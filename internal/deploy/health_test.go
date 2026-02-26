package deploy

import (
	"testing"
)

func TestAllServicesHealthy(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		wantOk   bool
		wantInfo string
	}{
		{
			"empty string",
			"",
			false,
			"no containers returned",
		},
		{
			"whitespace only",
			"   \n\t  ",
			false,
			"no containers returned",
		},
		{
			"invalid JSON",
			`not json`,
			false,
			"invalid compose ps json",
		},
		{
			"empty array",
			`[]`,
			false,
			"empty compose services",
		},
		{
			"single container running healthy",
			`[{"Name":"app","State":"running","Status":"Up 2 minutes (healthy)"}]`,
			true,
			"app:running",
		},
		{
			"single container running without healthcheck",
			`[{"Name":"app","State":"running","Status":"Up 2 minutes"}]`,
			true,
			"app:running",
		},
		{
			"single container starting (unhealthy)",
			`[{"Name":"app","State":"running","Status":"Up 10s (health: starting)"}]`,
			false,
			"app:running",
		},
		{
			"single container unhealthy",
			`[{"Name":"app","State":"running","Status":"Up 1m (unhealthy)"}]`,
			false,
			"app:running",
		},
		{
			"single container exited",
			`[{"Name":"app","State":"exited","Status":"Exited (1) 2 minutes ago"}]`,
			false,
			"app:exited",
		},
		{
			"multiple containers all healthy",
			`[
				{"Name":"app-1","State":"running","Status":"Up 2m (healthy)"},
				{"Name":"app-2","State":"running","Status":"Up 2m"}
			]`,
			true,
			"app-1:running, app-2:running",
		},
		{
			"multiple containers one unhealthy",
			`[
				{"Name":"app-1","State":"running","Status":"Up 2m (healthy)"},
				{"Name":"app-2","State":"running","Status":"Up 10s (health: starting)"}
			]`,
			false,
			"app-1:running, app-2:running",
		},
		{
			"state and status case insensitive",
			`[{"Name":"App","State":"RUNNING","Status":"UP 2M (HEALTHY)"}]`,
			true,
			"App:running",
		},
		{
			"docker compose v2 format (lines)",
			`[{"Name":"proj-app-1","State":"running","Status":"Up 5 minutes"}]`,
			true,
			"proj-app-1:running",
		},
		{
			"docker compose 2.21+ NDJSON format",
			`{"Name":"spark-backend-1","State":"running","Status":"Up 5 minutes (healthy)"}
{"Name":"spark-db-1","State":"running","Status":"Up 5 minutes"}`,
			true,
			"spark-backend-1:running, spark-db-1:running",
		},
		{
			"NDJSON with Health field",
			`{"Name":"app-1","State":"running","Status":"Up 2m","Health":"healthy"}`,
			true,
			"app-1:running",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, info := allServicesHealthy(tt.raw)
			if ok != tt.wantOk {
				t.Errorf("allServicesHealthy() ok = %v, want %v", ok, tt.wantOk)
			}
			if info != tt.wantInfo {
				t.Errorf("allServicesHealthy() info = %q, want %q", info, tt.wantInfo)
			}
		})
	}
}
