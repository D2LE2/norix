# The CI that starts virtual machines

[Español](./CI_KVM_RUNNER.es.md)

Tests of micro-VMs start real ones. The runners of GitHub for Linux (`ubuntu-latest`) have `/dev/kvm`, so there is no server of our own to pay, update or protect ([#471](https://github.com/D2LE2/norix/issues/471)). Checked on 2026-12-31: Ubuntu 26.04, 4 processors, 16 GB, Intel with nested KVM, `/dev/vhost-vsock` and Landlock.

## In a job

```yaml
- uses: actions/checkout@v4
- uses: ./.github/actions/require-kvm
```

It lets the user of the runner open `/dev/kvm`, or **fails** with `KVM not available`. A test of a micro-VM never passes, and never says "skipped", without one. `microvm-smoke` also hides `/dev/kvm` at its end, and checks that the test fails.

## If GitHub takes KVM away

GitHub does not promise it for this use. The jobs turn red, and nothing merges. Then:

1. Run the job again: one machine can be broken.
2. Look for a change in [the images of the runners](https://github.com/actions/runner-images/releases).
3. If it is for good, the owner decides: a larger runner of GitHub, or one of ours. One of ours must be **ephemeral** (`--ephemeral`, a new machine for each job), run only for `main` and for branches of this repository, never for forks, and have no secret of a release. [Why](https://docs.github.com/en/actions/security-for-github-actions/security-guides/security-hardening-for-github-actions#hardening-for-self-hosted-runners).

Do not remove the check to have a green CI: it would say that something works when nobody tried it.

## Times

A micro-VM inside the virtual machine of GitHub is slower than on a server. The numbers of CI compare one version with another; they do not say how fast your server is.
