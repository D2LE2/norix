package api

import (
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// Clients send "replicas" with a number. It was never a field, so it must stay ignored (#574).
func TestUnknownReplicasFieldStaysIgnored(t *testing.T) {
	var request paasv1.CreateWorkloadRequest
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(`{"workload":{"name":"web","replicas":1}}`), &request); err != nil {
		t.Fatal(err)
	}
}
