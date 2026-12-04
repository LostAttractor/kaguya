# NixOS 与 Flake 部署指南

[English](../../en/user-guide/nixos.md) | [简体中文](./nixos.md)

Kaguya 官方维护了一等公民级别的 Nix Flake（[`flake.nix`](../../../flake.nix)），开箱提供可复现构建产物（`x86_64-linux`、`aarch64-linux`）、声明式 NixOS 模块（`nixosModules.default` / `services.kaguya`）、Shell 自动补全、GeoIP/GeoSite 自动挂载，以及声明式编译内置与树外 Go 插件的能力。

## 1. 引入 Flake 输入

由于 Kaguya 将内核 eBPF 头文件及 `quic-go`/`quickjs-go`/`go-yamux` 固定为 Git 子模块，请在 `flake.nix` 中使用 `git+https` 并附带 `?submodules=1`（GitHub 的 `github:` 归档接口会丢弃子模块）：

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    # 建议保留 kaguya 自身锁定的 nixpkgs，以确保 Go 1.27 与 pnpm 依赖哈希一致：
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

## 2. 启用 `services.kaguya`

强烈建议通过 `sops-nix` 或 `agenix` 管理包含订阅链接、节点密码与管理 API 密钥的配置文件，并将其运行时路径传给 `services.kaguya.configFile`，避免敏感凭据进入全局可读的 `/nix/store`：

```nix
{ pkgs, ... }:
{
  # Kaguya 需要 Linux 6.13 或更新版本内核
  boot.kernelPackages = pkgs.linuxPackages_latest;

  services.kaguya = {
    enable = true;
    configFile = "/run/secrets/kaguya.kaguya"; # 例如 sops.secrets."kaguya.kaguya".path
    openFirewall = {
      enable = true;
      port = 12345; # 需与配置中的 global.tproxy_port 保持一致
    };
  };
}
```

若仅在本地测试环境且不含任何敏感密钥，也可使用 `services.kaguya.config` 直接内联配置文本（模块会自动生成权限为 `0400` 的 `/etc/kaguya/config.kaguya`，但其在 `/nix/store` 中依然全局可读）。

## 3. 模块选项速查

| 选项 | 默认值 | 说明 |
| --- | --- | --- |
| `services.kaguya.enable` | `false` | 启用 `kaguya` systemd 服务（启动前自动通过 `ExecStartPre` 执行 `kaguya validate`） |
| `services.kaguya.package` | `kaguya.packages.${system}.kaguya` | 运行的软件包推导；支持通过 `.override` 切换 Surge 引擎或编译自定义插件 |
| `services.kaguya.configFile` | `null` | `/nix/store` 之外的配置文件绝对路径（与 `config` 互斥，推荐用于生产环境） |
| `services.kaguya.config` | `null` | 内联配置文本，安装至 `/etc/kaguya/config.kaguya`（在 Nix store 中全局可读） |
| `services.kaguya.assets` | `[ v2ray-geoip v2ray-domain-list-community ]` | 自动聚合软链至 `KAGUYA_LOCATION_ASSET`（`share/v2ray`）的地理数据包 |
| `services.kaguya.assetsPath` | `assets` 聚合目录 | 显式指定 `KAGUYA_LOCATION_ASSET` 目录（覆盖 `assets`） |
| `services.kaguya.cachePath` | `null`（默认 `/var/lib/kaguya`） | 可写状态目录，导出为 `KAGUYA_LOCATION_CACHE` |
| `services.kaguya.openFirewall` | `{ enable = true; port = 12345; }` | 在 `networking.firewall` 中自动放行 `tproxy_port`（TCP 与 UDP） |
| `services.kaguya.disableTxChecksumIpGeneric` | `false` | 启动前自动关闭默认路由网卡的 `tx-checksum-ip-generic` 卸载 |

如需为 Moon 可观测性地图提供城市与 ASN 归属数据，可将包含 `share/v2ray/*.mmdb` 的软件包追加至 `services.kaguya.assets`，或直接通过 `assetsPath` 指向对应目录。

## 4. 声明式定制 Surge 运行时与树外插件（`package.override`）

`nix/package.nix` 原生支持切换 Surge JavaScript 后端（默认 `"nodejs"` 或嵌入式 `"quickjs"`），并支持把可选内置插件（`dns-cache`、`dns-router`）及树外 Go 插件直接声明式编译进最终二进制：

```nix
{ inputs, pkgs, lib, ... }:
let
  youtubeSrc = pkgs.fetchFromGitHub {
    owner = "LostAttractor";
    repo = "kaguya-mitm-youtube";
    rev = "main"; # 生产环境建议锁定具体 commit SHA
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
      # 可选 "nodejs"（默认，自动将 Node.js 26 注入服务 PATH）或 "quickjs"
      surgeRuntime = "nodejs";

      # 编译进二进制的 plugins.cfg 内容：
      plugins = ''
        surge:github.com/LostAttractor/kaguya/plugins/surge
        dns-cache:github.com/LostAttractor/kaguya/plugins/dns-cache
        dns-router:github.com/LostAttractor/kaguya/plugins/dns-router
        youtube:github.com/LostAttractor/kaguya-mitm-youtube
        bilijump:github.com/LostAttractor/kaguya-mitm-bilijump
      '';

      # 树外 Go 插件源码列表，构建时自动组装 Go workspace：
      pluginModules = [ youtubeSrc bilijumpSrc ];

      # 插件运行期所需的外部二进制（如 bilijump 语音转写所需的 ffmpeg）：
      runtimeInputs = [ pkgs.ffmpeg-headless ];

      # 首次添加树外插件时填 lib.fakeHash，再替换为 Nix 提示的真实哈希：
      vendorHash = lib.fakeHash;
    };
  };
}
```

## 5. 单次构建、开发 Shell 与 NixOS 虚拟机测试

```sh
# 直接通过 Flake 构建 kaguya 二进制：
nix build "git+https://github.com/LostAttractor/kaguya?submodules=1"

# 进入完整开发环境（基于 shell.nix，含 Go 1.27、Clang/LLVM、Node.js 26、pnpm、QuickJS）：
nix-shell

# 运行 Firecracker 内核检查与 NixOS QEMU/KVM 集成测试：
nix flake check -L
```
