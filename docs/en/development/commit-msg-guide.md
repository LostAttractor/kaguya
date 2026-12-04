# Commit Message Conventions

[English](./commit-msg-guide.md) | [简体中文](../../zh/development/commit-msg-guide.md)

Kaguya uses concise **Conventional Commits**:

```text
<type>(<optional-scope>): <imperative summary>

<optional body explaining why and resulting behavior>
```

## Types & Common Scopes

- **Types**:
  - `feat`: New user-facing or plugin capability
  - `fix`: Bug, race, leak, or protocol regression fix
  - `perf`: Measurable CPU, allocation, latency, or BPF instruction improvement
  - `refactor`: Internal restructuring without behavioral change
  - `docs`: Documentation or example updates
  - `test`: Unit, kernel BPF, browser, or VM test coverage
  - `build` / `ci` / `chore`: Build system, Nix, GitHub Actions, or dependency maintenance
- **Common scopes**: `ebpf`, `control`, `routing`, `dns`, `outbound`, `mitm`, `ca`, `plugin`, `surge`, `api`, `cli`, `tui`, `web`, `daemon`, `nix`.

## Guidelines

1. Use the imperative mood in the subject line (lowercase after the colon, no trailing period, ideally under 72 characters).
2. Explain **what changed and why** in the body—especially kernel verifier constraints, concurrency invariants, or RFC edge cases—rather than repeating the diff.
3. Keep unrelated refactors and bug fixes in separate atomic commits.
