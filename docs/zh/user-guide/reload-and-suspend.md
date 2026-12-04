# 热重载与挂起

[English](../../en/user-guide/reload-and-suspend.md) | [简体中文](./reload-and-suspend.md)

## 在线配置热重载

在不中断活跃连接的前提下重新加载 `/etc/kaguya/config.kaguya`、分片文件、远程订阅、Geo 数据与 Surge 模块：

```sh
sudo kaguya reload
# 或通过 systemd：
sudo systemctl reload kaguya
```

- **候选代预备校验**：新配置、远程资源、插件实例与 eBPF 程序会在后台完整构建并校验通过后才原子切换；若任何一步失败，当前在线配置与流量不受影响。
- **无变化状态复用**：配置未发生变化的出站会话、`dns-cache` 缓存项、`DomainRegistry` 历史证据以及未改动的插件实例在热重载后直接复用。
- **主动断开存量连接**：需要切流时立即断开已有连接（而非平滑保持）时，可附加 `-a` / `--abort`（`sudo kaguya reload --abort`）。等待期间按 `Ctrl-C` 仅退出客户端轮询，后台重载任务仍会继续，可通过 `kaguya operation get <id>` 查看进度。

## 挂起流量拦截（Suspend）

在不退出守护进程和 API 的情况下临时卸载数据平面拦截（方便对比排查网络问题）：

```sh
sudo kaguya suspend
```

排障完成后运行 `sudo kaguya reload` 即可恢复接管。若希望切换时主动断开已有连接，可附加 `-a` / `--abort` 参数。

## 同 PID 进程热替换 {#process-replacement}

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/process-replacement-dark.svg">
  <img alt="同 PID 零断流进程热替换" src="../../assets/process-replacement.svg" width="100%">
</picture>

当磁盘上的 `kaguya` 可执行文件已升级，或通过本地 Unix Socket 显式传入 `--replace` / `--binary <path>` 时，`kaguya reload` 会执行**原地同 PID `execve` 进程替换**：

```sh
# 若 /usr/bin/kaguya 已更新，直接 reload 会自动触发进程替换：
sudo kaguya reload

# 强制原地替换，或切换至指定路径的新版本二进制：
sudo kaguya reload --replace
sudo kaguya reload --binary /usr/local/bin/kaguya-next
```

零断流热替换执行流程：

1. **预检与输入录制**：切流前先以子进程运行目标二进制完成配置校验、内核兼容性检查与远程资源拉取，并将全部原始输入封装至只读密封 `memfd`。
2. **BPF Guard 持久化固定**：将活跃的 TCX、`SK_LOOKUP`、cgroup 与 Netkit 链路及 `kaguyans` 句柄固定在 `/sys/fs/bpf/kaguya/guards/` 下跨越 `execve` 传递，交接期间内核直连流量持续无感转发。
3. **确定性回放与原子接管**：新镜像在同一 PID 上完成 `execve`（完整保留 systemd 监管关系、实例锁与 cgroup 归属），回放密封输入重建状态，原子更新 BPF 链路指向后清理旧代保护桩。

底层状态机与异常回滚细节详见 [同 PID 进程热替换设计](../design/process-replacement.md)。
