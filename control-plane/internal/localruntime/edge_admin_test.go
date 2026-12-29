package localruntime

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestAdminAPIIsNeverOpenedByNorix(t *testing.T) {
	const previous = `{"admin":{"listen":"10.0.0.5:2019","enforce_origin":true},"apps":{}}`
	for _, test := range []struct {
		current, listen string
		want            map[string]any
	}{
		{"", "", nil},
		{"null", "", nil},
		{`{"apps":{}}`, " ", nil},
		{previous, "", map[string]any{"listen": "10.0.0.5:2019", "enforce_origin": true}},
		{previous, "127.0.0.1:2019", map[string]any{"listen": "127.0.0.1:2019", "enforce_origin": true}},
		{"null", "127.0.0.1:2019", map[string]any{"listen": "127.0.0.1:2019"}},
	} {
		raw, _, _, err := buildCaddyConfig(db.DesiredEdgePlan{}, adminConfig(test.current, test.listen))
		if err != nil {
			t.Fatal(err)
		}
		var config map[string]any
		if err := json.Unmarshal([]byte(raw), &config); err != nil {
			t.Fatal(err)
		}
		got, _ := config["admin"].(map[string]any)
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("current=%q listen=%q: admin = %v, want %v", test.current, test.listen, got, test.want)
		}
	}
}
