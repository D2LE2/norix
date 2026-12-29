package localruntime

import (
	"slices"
	"strings"
)

// Any local user can read the arguments of a process (ps, /proc/*/cmdline), so the values of -e and
// --build-arg reach the engine CLI another way (#370). The agent does the same: private_args.rs.

const maxEnvLine = 60_000 // the --env-file parser accepts lines of up to 64 KiB

// runEnvArgs returns the flags for docker run, the content for its stdin and its extra environment.
func runEnvArgs(vars map[string]string) (args []string, stdin string, env []string) {
	var file strings.Builder
	for _, key := range sortedKeys(vars) {
		value := vars[key]
		if fitsEnvFile(key, value) {
			file.WriteString(key + "=" + value + "\n")
			continue
		}
		flag, extra := inheritedArg("-e", key, value)
		args, env = append(args, flag...), append(env, extra...)
	}
	if file.Len() > 0 {
		args = append(args, "--env-file", "/dev/stdin")
	}
	return args, file.String(), env
}

// buildArgFlags returns the flags for docker build and its extra environment.
func buildArgFlags(vars map[string]string) (args, env []string) {
	for _, key := range sortedKeys(vars) {
		flag, extra := inheritedArg("--build-arg", key, vars[key])
		args, env = append(args, flag...), append(env, extra...)
	}
	return args, env
}

// inheritedArg passes only the name: the CLI takes the value from its own environment.
func inheritedArg(flag, key, value string) (args, env []string) {
	if configuresTheCLI(key) {
		return []string{flag, key + "=" + value}, nil
	}
	return []string{flag, key}, []string{key + "=" + value}
}

func fitsEnvFile(key, value string) bool {
	return key != "" && !strings.HasPrefix(key, "#") && len(strings.Fields(key)) == 1 &&
		strings.TrimSpace(key) == key && !strings.Contains(value, "\n") &&
		!strings.HasSuffix(value, "\r") && len(key)+len(value) < maxEnvLine
}

// configuresTheCLI: an app must not change how the engine CLI runs on the host, so these names stay
// in the arguments.
func configuresTheCLI(key string) bool {
	if key == "" || slices.Contains([]string{"PATH", "HOME", "TMPDIR", "GODEBUG"}, key) {
		return true
	}
	return slices.ContainsFunc(
		[]string{"LD_", "DOCKER_", "NERDCTL_", "CONTAINERD_", "BUILDX_", "SSL_CERT_"},
		func(prefix string) bool { return strings.HasPrefix(key, prefix) })
}

func sortedKeys(vars map[string]string) []string {
	keys := make([]string, 0, len(vars))
	for key := range vars {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
