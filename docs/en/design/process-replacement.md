# Zero-Downtime Same-PID Process Replacement

[English](./process-replacement.md) | [简体中文](../../zh/design/process-replacement.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/process-replacement-dark.svg">
  <img alt="Zero-Downtime Process Replacement" src="../../assets/process-replacement.svg" width="100%">
</picture>

## Why Same-PID `execve`

Upgrading an eBPF gateway by stopping the old service and starting a new process briefly detaches TCX/cgroup links (or leaves a window where packets either leak direct or drop) and resets systemd supervision state. Kaguya upgrades in place within the **same PID**.

## Four-Phase Handoff Protocol

1. **Candidate preflight & input recording**:
   - The active daemon spawns the target binary as a short-lived preflight child (`KAGUYA_PREFLIGHT_FD`).
   - The child validates `config.kaguya`, runs `check-kernel`, executes `Configured.Preflight` and `LoadResources`, and records every raw config/subscription/module byte read into a sealed read-only `memfd` (`kaguya-prepared-inputs`). If anything fails here, replacement aborts before touching live traffic.
2. **Guard publication & quiescent block**:
   - Active BPF links (TCX, `SK_LOOKUP`, cgroup socket hooks) and `kaguyans` netns/link descriptors are pinned under `/sys/fs/bpf/kaguya/guards/<link-id>/` alongside a `replacement_pending` marker.
   - Inherited file descriptors (`/var/run/kaguya.lock`, Unix API listener, `kaguyans` FD, sealed input `memfd`, handoff state FD `KAGUYA_EXEC_FD`) have `FD_CLOEXEC` cleared selectively.
3. **`execve` into target image**:
   - The daemon calls `execve` on the verified binary descriptor, keeping the exact PID, systemd `NOTIFY_socket` supervision, and cgroup placement.
4. **Deterministic input replay & link swap**:
   - The new image replays the sealed `memfd` inputs (`ErrInputReplay` is fatal—never silently falling back to network I/O), compiles new BPF programs, atomically updates the pinned BPF links to the new programs, and unpins `/sys/fs/bpf/kaguya/guards/`.

## Crash Safety (`unexpected_exit_behavior`)

If the process is killed (`SIGKILL`) while BPF programs remain attached, an eBPF exit tracepoint observes daemon termination and switches kernel programs immediately to `global.unexpected_exit_behavior` (`bypass` fail-open or `block` fail-closed for managed outbound traffic).
