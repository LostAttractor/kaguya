# Run as a Daemon

[English](./run-as-daemon.md) | [简体中文](../../zh/user-guide/run-as-daemon.md)

## systemd

Install the binary to `/usr/bin/kaguya`, place [`install/kaguya.service`](../../../install/kaguya.service) in `/etc/systemd/system/kaguya.service`, create `/etc/kaguya/config.kaguya` (`0600`), and enable the service:

```sh
sudo install -Dm755 kaguya /usr/bin/kaguya
sudo install -Dm644 install/kaguya.service /etc/systemd/system/kaguya.service
sudo systemctl daemon-reload
sudo systemctl enable --now kaguya
```

Key properties of `kaguya.service`:

- `Type=notify`: Readiness is signaled only after configuration, kernel eBPF programs, and initial probes succeed.
- `Delegate=memory` + `DelegateSubgroup=daemon`: Supplies cgroup v2 memory delegation for isolated Surge `jq` and Node.js worker pools.
- `ExecReload=/usr/bin/kaguya reload`: Performs a live reload (or automatic zero-downtime same-PID `execve` replacement if `/usr/bin/kaguya` was upgraded on disk).

## NixOS (`services.kaguya`)

Add the flake input (`git+https://github.com/LostAttractor/kaguya?submodules=1` — see the full [NixOS & Flake Guide](./nixos.md)) and import `nixosModules.kaguya`:

```nix
{
  inputs.kaguya.url = "git+https://github.com/LostAttractor/kaguya?submodules=1";

  outputs = { self, nixpkgs, kaguya }: {
    nixosConfigurations.router = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      modules = [
        kaguya.nixosModules.kaguya
        {
          services.kaguya = {
            enable = true;
            configFile = "/etc/kaguya/config.kaguya";
            # Or inline non-secret config (world-readable in /nix/store):
            # config = builtins.readFile ./config.kaguya;
            openFirewall = {
              enable = true;
              port = 12345;
            };
          };
        }
      ];
    };
  };
}
```

Available `services.kaguya` options:

| Option | Default | Description |
| --- | --- | --- |
| `enable` | `false` | Enable the `kaguya` systemd service |
| `package` | `kaguya.packages.${system}.kaguya` | Package derivation (`surgeRuntime` defaults to `"nodejs"` in Nix) |
| `configFile` | `null` | Path to a secret-safe config file outside `/nix/store` (mutually exclusive with `config`) |
| `config` | `null` | Inline config text installed as `/etc/kaguya/config.kaguya` (`0400`, world-readable in store) |
| `assets` | `[ v2ray-geoip v2ray-domain-list-community ]` | Geo data derivations joined into `KAGUYA_LOCATION_ASSET` |
| `assetsPath` | Symlink join of `assets` | Explicit asset directory overriding `assets` |
| `cachePath` | `null` (`/var/lib/kaguya`) | Writable state directory exported as `KAGUYA_LOCATION_CACHE` |
| `openFirewall` | `{ enable = true; port = 12345; }` | Open `tproxy_port` in `networking.firewall` |
| `disableTxChecksumIpGeneric` | `false` | Disable `tx-checksum-ip-generic` on default-route interfaces before start |

## Docker & Docker Compose

Kaguya publishes static multi-arch images to `ghcr.io/lostattractor/kaguya` (`linux/amd64`, `linux/arm64`, `linux/arm/v7`, `linux/386`). Because Kaguya manages host eBPF hooks, `bpffs`, cgroups, and `kaguyans`, run with host networking, host PID namespace, and `/sys` mounted:

```yaml
services:
  kaguya:
    image: ghcr.io/lostattractor/kaguya:main
    container_name: kaguya
    privileged: true
    network_mode: host
    pid: host
    restart: unless-stopped
    volumes:
      - /sys:/sys
      - /etc/kaguya:/etc/kaguya:ro
      - /var/lib/kaguya:/var/lib/kaguya
      # - /usr/local/share/kaguya:/usr/local/share/kaguya:ro
```

## OpenRC (Alpine Linux)

1. Enable unified cgroup v2 in `/etc/rc.conf` (`rc_cgroup_mode="unified"`) and ensure `/sys/fs/bpf` (`bpf`) is mounted in `/etc/fstab`.
2. Create `/etc/init.d/kaguya`:

```sh
#!/sbin/openrc-run
command="/usr/local/bin/kaguya"
command_args="run --disable-timestamp -c /etc/kaguya/config.kaguya"
command_background=true
pidfile="/run/${RC_SVCNAME}.pid"

depend() {
    need net localmount
    after firewall
}

start_pre() {
    "$command" validate -c /etc/kaguya/config.kaguya
}
```
