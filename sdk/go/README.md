# norix (Go SDK)

Run code apart from the rest, in a [sandbox](../../docs/user/sandboxes.md) of your Norix. It needs Go 1.24 and nothing else.

> Experimental: its functions may change without notice.

```go
client := norix.New("https://panel.example.com", "norix_pat_…")

box, err := client.NewSandbox(ctx, norix.SandboxOptions{ProjectID: "<project-id>", Template: "python", EgressAllow: []string{"@python"}})
if err != nil {
	var refused *norix.Error
	if errors.As(err, &refused) && refused.Reason == "ISOLATION" { /* … */ }
	return err
}
defer box.Destroy(ctx)

err = box.WriteFile(ctx, "/root/main.py", strings.NewReader("print(6 * 7)"))
result, err := box.Run(ctx, norix.RunOptions{Timeout: time.Minute}, "python", "/root/main.py")
fmt.Println(string(result.Stdout), result.ExitCode)

copy, err := box.Snapshot(ctx, "ready", false) // SandboxOptions{SnapshotID: copy}
tries, err := box.Fork(ctx, 3, false)          // In a micro-VM, with their programs where they are.
```

There is no shell: for one, `box.Run(ctx, options, "sh", "-c", script)`. A command that ends badly is not an error: look at `ExitCode`. To see the output while it comes, give `RunOptions.Stdout` and `Stderr`.

Also `Stop`, `Start`, `Pause`, `Resume`, `Extend`, `SetEgress`, `SetCredentials`, `ReadFile`, `Expose` and `client.GetSandbox`. For the rest, `client.SandboxAPI(ctx, "ListSandboxUsage", in, &out)` calls any method of the [reference](../../docs/reference/sandbox-api.md).

Tests: `go test ./...`.
