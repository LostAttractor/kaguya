# Reload & Suspend

[English](./reload-and-suspend.md) | [简体中文](../../zh/user-guide/reload-and-suspend.md)

## Live Reload

Reload applies changes to `/etc/kaguya/config.kaguya`, included fragments, subscriptions, Geo data, and Surge modules without dropping active connections:

```sh
sudo kaguya reload
# Or via systemd:
sudo systemctl reload kaguya
```

- **Candidate preparation**: The new configuration, remote resources, plugin instances, and eBPF programs are validated and prepared before switching the live control plane. If preparation fails, the running configuration remains untouched.
- **Unchanged reuse**: Unchanged outbound sessions, `dns-cache` entries, `DomainRegistry` history, and unchanged plugin instances survive across reloads.
- **Aborting established connections**: Pass `-a` / `--abort` (`sudo kaguya reload --abort`) when you want existing connections terminated immediately on cutover instead of drained gracefully. Pressing `Ctrl-C` while waiting only stops CLI polling; the operation continues on the daemon and can be inspected with `kaguya operation get <id>`.

## Suspending Interception

Temporarily detach eBPF traffic interception while keeping the `kaguya` process and management API running:

```sh
sudo kaguya suspend
```

Resume normal operation at any time with `sudo kaguya reload`. Pass `--abort` to `reload` or `suspend` if establishes connections should be terminated immediately.

## Process Replacement {#process-replacement}

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/process-replacement-dark.svg">
  <img alt="Zero-Downtime Process Replacement" src="../../assets/process-replacement.svg" width="100%">
</picture>

When the `kaguya` binary on disk has been upgraded (or when `--replace` / `--binary <path>` is passed explicitly over the local Unix socket), `kaguya reload` performs an **in-place same-PID `execve` replacement**:

```sh
# Automatic if /usr/bin/kaguya changed on disk:
sudo kaguya reload

# Force same-PID exec replacement or switch to a specific binary:
sudo kaguya reload --replace
sudo kaguya reload --binary /usr/local/bin/kaguya-next
```

How replacement preserves continuity:

1. **Preflight & input recording**: Before touching the live data plane, the current daemon invokes the target binary in a preflight child to validate the configuration, check kernel compatibility, and record a sealed `memfd` snapshot of all external configuration/resource inputs.
2. **Pinned BPF link guards**: Active TCX, `SK_LOOKUP`, cgroup, and Netkit links plus `kaguyans` handles are pinned under `/sys/fs/bpf/kaguya/guards/` and retained across `execve`, keeping native direct flows alive throughout handoff.
3. **Deterministic replay**: After `execve` in the same PID (preserving systemd service supervision, lock files, and cgroup ownership), the new image replays the recorded inputs, atomically swaps BPF link targets, and removes the old generation's guards.

For internal state invariants and failure recovery details, see [Process Replacement Design](../design/process-replacement.md).
