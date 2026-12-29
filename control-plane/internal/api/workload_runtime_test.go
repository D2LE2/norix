package api

import (
	"testing"

	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// The CLI, the MCP server, Terraform and the SDKs do not send a runtime.
func TestWorkloadWithoutRuntimeIsAContainer(t *testing.T) {
	workload, err := workloadFromProto(&paasv1.Workload{Name: "web", ImageOrSource: "nginx:alpine"})
	if err != nil || workload.Runtime != "container" {
		t.Fatalf("runtime = %q, err = %v", workload.Runtime, err)
	}
	if _, err := workloadFromProto(&paasv1.Workload{Runtime: 99}); err == nil {
		t.Fatal("an unknown runtime was accepted")
	}
}
