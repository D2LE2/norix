package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"testing"

	"github.com/D2LE2/norix/terraform-provider-norix/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestVariableID(t *testing.T) {
	for id, want := range map[string]client.VariableScope{
		"organization/KEY":      {},
		"team/t1/KEY":           {TeamID: "t1"},
		"project/p1/KEY":        {ProjectID: "p1"},
		"environment/p1/e1/KEY": {ProjectID: "p1", EnvironmentID: "e1"},
	} {
		scope, key, ok := parseVariableID(id)
		if !ok || scope != want || key != "KEY" || variableID(scope, key) != id {
			t.Errorf("%s: %+v %q %v", id, scope, key, ok)
		}
	}
	for _, id := range []string{"", "KEY", "project/KEY", "organization/", "team/t1/KEY/more"} {
		if _, _, ok := parseVariableID(id); ok {
			t.Errorf("%q was accepted", id)
		}
	}
}

// The API replaces the role, the zone and the labels together: changing one must not remove the others.
func TestNodeKeepsWhatIsNotWritten(t *testing.T) {
	var calls []string
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(r.URL.Path)
		calls = append(calls, name)
		if name == "ListNodes" {
			_, _ = w.Write([]byte(`{"nodes":[{"id":"n1","role":"edge","zone":"old","labels":{"disk":"ssd"}}]}`))
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		_, _ = w.Write([]byte(`{"node":{"id":"n1","role":"edge","zone":"new","labels":{"disk":"ssd"}}}`))
	}))
	defer server.Close()
	api, err := client.New(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	plan := nodeModel{
		ID: types.StringValue("n1"), Zone: types.StringValue("new"),
		Role: types.StringUnknown(), Labels: types.MapUnknown(types.StringType), Cordoned: types.BoolUnknown(),
	}
	node := &nodeResource{client: api}
	if _, err := node.apply(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	labels, _ := sent["labels"].(map[string]any)
	if sent["role"] != "edge" || sent["zone"] != "new" || labels["disk"] != "ssd" {
		t.Fatalf("sent %v", sent)
	}
	if !slices.Equal(calls, []string{"ListNodes", "UpdateNodeSchedule"}) {
		t.Fatalf("calls = %v", calls)
	}
}
