package db

import (
	"regexp"
	"strings"
	"testing"
)

func TestPreviewNames(t *testing.T) {
	label := regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	seen := map[string]string{}
	for _, repo := range []string{"acme/web", "other/web", "acme/a.b", "acme/a-b", "acme/_", "acme/" + strings.Repeat("long-", 30)} {
		name, host := PreviewWorkloadName(repo, 5), PreviewHostname(repo, 5)
		if !strings.HasPrefix(name, "pr-5-") || seen[name] != "" || seen[host] != "" {
			t.Errorf("%s: name %q, host %q, also used by %q%q", repo, name, host, seen[name], seen[host])
		}
		seen[name], seen[host] = repo, repo
		for _, part := range append(strings.Split(host, "."), name) {
			if !label.MatchString(part) {
				t.Errorf("%s: %q is not valid in a name", repo, part)
			}
		}
	}
	if PreviewWorkloadName("Acme/Web", 5) != PreviewWorkloadName("acme/web", 5) {
		t.Error("GitHub does not tell upper case from lower case")
	}
}
