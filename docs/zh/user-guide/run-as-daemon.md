# 作为守护进程运行

[English](../../en/user-guide/run-as-daemon.md) | [简体中文](./run-as-daemon.md)

## systemd 部署

将二进制安装至 `/usr/bin/kaguya`，复制 [`install/kaguya.service`](../../../install/kaguya.service) 到 `/etc/systemd/system/kaguya.service`，准备好 `/etc/kaguya/config.kaguya`（权限 `0600`）后启动服务：

```sh
sudo install -Dm755 kaguya /usr/bin/kaguya
sudo install -Dm644 install/kaguya.service /etc/systemd/system/kaguya.service
sudo systemctl daemon-reload
sudo systemctl enable --now kaguya
```

`kaguya.service` 关键行为说明：

- `Type=notify`：仅当配置解析、eBPF 加载与初始连通性检查完成后才向 systemd 报告就绪。
- `Delegate=memory` + `DelegateSubgroup=daemon`：为 Surge `jq` 与 Node.js 工作进程池委托独立的 cgroup v2 内存控制子树。
- `ExecReload=/usr/bin/kaguya reload`：执行在线配置热重载；若检测到磁盘上的 `/usr/bin/kaguya` 二进制已更新，会自动触发同 PID 零断流 `execve` 热替换。

## NixOS（`services.kaguya`）

引入仓库 Flake（`git+https://github.com/LostAttractor/kaguya?submodules=1`，完整自定义与树外插件编译见 [NixOS 与 Flake 部署指南](./nixos.md)）并导入 `nixosModules.kaguya`：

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
            # 若不含密钥也可直接内联（注意 /nix/store 全局可读）：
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

`services.kaguya` 常用选项：

| 选项 | 默认值 | 说明 |
| --- | --- | --- |
| `enable` | `false` | 启用 `kaguya` systemd 服务 |
| `package` | `kaguya.packages.${system}.kaguya` | 使用的软件包（Nix 下 `surgeRuntime` 默认使用 `"nodejs"`） |
| `configFile` | `null` | 位于 `/nix/store` 之外的配置文件绝对路径（与 `config` 二选一，适合存放订阅与私钥凭据） |
| `config` | `null` | 内联配置文本，生成 `/etc/kaguya/config.kaguya`（在 Nix store 中全局可读，请勿内联敏感凭据） |
| `assets` | `[ v2ray-geoip v2ray-domain-list-community ]` | 自动聚合至 `KAGUYA_LOCATION_ASSET` 的 Geo 数据包列表 |
| `assetsPath` | `assets` 聚合路径 | 显式覆盖 `KAGUYA_LOCATION_ASSET` 目录 |
| `cachePath` | `null`（即 `/var/lib/kaguya`） | 可写状态目录，导出为 `KAGUYA_LOCATION_CACHE` |
| `openFirewall` | `{ enable = true; port = 12345; }` | 在 NixOS 防火墙中放行 `tproxy_port` |
| `disableTxChecksumIpGeneric` | `false` | 启动前自动关闭默认路由网卡的 `tx-checksum-ip-generic` |

## Docker 与 Docker Compose

官方多架构静态镜像发布在 `ghcr.io/lostattractor/kaguya`（支持 `linux/amd64`、`linux/arm64`、`linux/arm/v7`、`linux/386`）。由于需要挂载 eBPF、`bpffs`、cgroup 与 `kaguyans` 命名空间，容器需共享宿主机网络、PID 命名空间及 `/sys`：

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

1. 在 `/etc/rc.conf` 中设置 `rc_cgroup_mode="unified"` 启用统一层级 cgroup v2，并确认 `/etc/fstab` 已挂载 `/sys/fs/bpf`。
2. 创建 `/etc/init.d/kaguya`：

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
