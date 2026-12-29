package localruntime

import (
	"slices"
	"testing"
)

func TestRunEnvArgsHideValues(t *testing.T) {
	args, stdin, env := runEnvArgs(map[string]string{
		"TOKEN": "s3cret=1", "EMPTY": "", "PEM": "line1\nline2", "LD_PRELOAD": "a\nb",
	})
	if want := []string{"-e", "LD_PRELOAD=a\nb", "-e", "PEM", "--env-file", "/dev/stdin"}; !slices.Equal(args, want) {
		t.Errorf("args = %q, want %q", args, want)
	}
	if want := "EMPTY=\nTOKEN=s3cret=1\n"; stdin != want {
		t.Errorf("stdin = %q, want %q", stdin, want)
	}
	if want := []string{"PEM=line1\nline2"}; !slices.Equal(env, want) {
		t.Errorf("env = %q, want %q", env, want)
	}
	if args, stdin, env := runEnvArgs(nil); len(args)+len(stdin)+len(env) != 0 {
		t.Errorf("no variables: %q %q %q", args, stdin, env)
	}
}

func TestBuildArgFlagsHideValues(t *testing.T) {
	args, env := buildArgFlags(map[string]string{"NPM_TOKEN": "s3cret", "DOCKER_HOST": "tcp://x"})
	if want := []string{"--build-arg", "DOCKER_HOST=tcp://x", "--build-arg", "NPM_TOKEN"}; !slices.Equal(args, want) {
		t.Errorf("args = %q, want %q", args, want)
	}
	if want := []string{"NPM_TOKEN=s3cret"}; !slices.Equal(env, want) {
		t.Errorf("env = %q, want %q", env, want)
	}
}
