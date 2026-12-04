# NixOS & Flake Deployment

[English](./nixos.md) | [简体中文](../../zh/user-guide/nixos.md)

Kaguya maintains a first-class Nix Flake ([`flake.nix`](../../../flake.nix)) providing reproducible packages (`x86_64-linux`, `aarch64-linux`), a declarative NixOS module (`nixosModules.default` / `services.kaguya`), shell completions, automatic GeoIP/GeoSite wiring, and declarative compilation of both built-in and out-of-tree Go plugins.

## 1. Add the Flake Input

Because Kaguya pins its eBPF kernel headers and QUIC/QuickJS/Yamux forks as Git submodules, reference the repository with `git+https` and `?submodules=1` (GitHub's `github:` tarball archive API strips submodules):

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    # Keep kaguya's own locked nixpkgs so its Go 1.27 / pnpm dependency hashes match:
    kaguya.url = "git+https://github.com/LostAttractor/kaguya?submodules=1";
  };

  outputs = { self, nixpkgs, kaguya, ... }: {
    nixosConfigurations.gateway = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      modules = [
        kaguya.nixosModules.default
        ./configuration.nix
      ];
    };
  };
}
```

## 2. Enable `services.kaguya`

Always store subscription URLs, node credentials, and API keys outside the world-readable `/nix/store` (for example via `sops-nix` or `agenix`) and point `services.kaguya.configFile` to that runtime path:

```nix
{ pkgs, ... }:
{
  # Kaguya requires Linux 6.13 or newer.
  boot.kernelPackages = pkgs.linuxPackages_latest;

  services.kaguya = {
    enable = true;
    configFile = "/run/secrets/kaguya.kaguya"; # e.g. sops.secrets."kaguya.kaguya".path
    openFirewall = {
      enable = true;
      port = 12345; # Must match global.tproxy_port
    };
  };
}
```

For non-sensitive lab setups, `services.kaguya.config` can inline configuration text directly (installed to `/etc/kaguya/config.kaguya` with mode `0400`, though still readable inside `/nix/store`).

## 3. Module Options Reference

| Option | Default | Description |
| --- | --- | --- |
| `services.kaguya.enable` | `false` | Enable the `kaguya` systemd service (runs `kaguya validate` in `ExecStartPre`) |
| `services.kaguya.package` | `kaguya.packages.${system}.kaguya` | Derivation to run; supports `.override` for Surge runtime and custom plugins |
| `services.kaguya.configFile` | `null` | Secret-safe config path outside `/nix/store` (mutually exclusive with `config`) |
| `services.kaguya.config` | `null` | Inline config text written to `/etc/kaguya/config.kaguya` (world-readable in store) |
| `services.kaguya.assets` | `[ v2ray-geoip v2ray-domain-list-community ]` | Derivations symlink-joined into `KAGUYA_LOCATION_ASSET` (`share/v2ray`) |
| `services.kaguya.assetsPath` | Joined `assets` path | Explicit directory exported as `KAGUYA_LOCATION_ASSET` |
| `services.kaguya.cachePath` | `null` (`/var/lib/kaguya`) | Writable state directory exported as `KAGUYA_LOCATION_CACHE` |
| `services.kaguya.openFirewall` | `{ enable = true; port = 12345; }` | Open `tproxy_port` (TCP & UDP) in `networking.firewall` |
| `services.kaguya.disableTxChecksumIpGeneric` | `false` | Disable `tx-checksum-ip-generic` on default-route NICs before startup |

To add MaxMind / DB-IP `.mmdb` databases for Moon's city/ASN map and topology views, append packages providing `share/v2ray/*.mmdb` to `services.kaguya.assets` or point `assetsPath` at your directory.

## 4. Declarative Plugin & Runtime Customization (`package.override`)

`nix/package.nix` natively supports choosing the Surge JavaScript engine (`"nodejs"` default or `"quickjs"`) and compiling optional first-party or external out-of-tree Go plugins directly into the binary:

```nix
{ inputs, pkgs, lib, ... }:
let
  youtubeSrc = pkgs.fetchFromGitHub {
    owner = "LostAttractor";
    repo = "kaguya-mitm-youtube";
    rev = "main"; # Pin to a commit SHA in production
    hash = "sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=";
  };
  bilijumpSrc = pkgs.fetchFromGitHub {
    owner = "LostAttractor";
    repo = "kaguya-mitm-bilijump";
    rev = "main";
    hash = "sha256-BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=";
  };
in
{
  services.kaguya = {
    enable = true;
    configFile = "/etc/kaguya/config.kaguya";
    package = inputs.kaguya.packages.${pkgs.stdenv.hostPlatform.system}.kaguya.override {
      # "nodejs" (default, bundles Node.js 26 in service PATH) or "quickjs"
      surgeRuntime = "nodejs";

      # Contents of plugins.cfg compiled into this build:
      plugins = ''
        surge:github.com/LostAttractor/kaguya/plugins/surge
        dns-cache:github.com/LostAttractor/kaguya/plugins/dns-cache
        dns-router:github.com/LostAttractor/kaguya/plugins/dns-router
        youtube:github.com/LostAttractor/kaguya-mitm-youtube
        bilijump:github.com/LostAttractor/kaguya-mitm-bilijump
      '';

      # External Go module trees automatically wired into a Go workspace:
      pluginModules = [ youtubeSrc bilijumpSrc ];

      # Extra CLI binaries needed by plugins at runtime (e.g. ffmpeg for bilijump ASR):
      runtimeInputs = [ pkgs.ffmpeg-headless ];

      # Replace with the hash Nix prints on first build when pluginModules is non-empty:
      vendorHash = lib.fakeHash;
    };
  };
}
```

## 5. Ad-Hoc Build, Dev Shell & NixOS VM Checks

```sh
# Build the kaguya package directly from the flake:
nix build "git+https://github.com/LostAttractor/kaguya?submodules=1"

# Enter the full development shell (shell.nix: Go 1.27, Clang/LLVM, Node.js 26, pnpm, QuickJS):
nix-shell

# Run the Firecracker kernel checks and NixOS QEMU/KVM integration tests:
nix flake check -L
```
