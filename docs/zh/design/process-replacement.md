# 同 PID 零断流进程热替换设计

[English](../../en/design/process-replacement.md) | [简体中文](./process-replacement.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="../../assets/process-replacement-dark.svg">
  <img alt="同 PID 零断流进程热替换" src="../../assets/process-replacement.svg" width="100%">
</picture>

## 设计背景

传统的“先停旧进程、再起新进程”升级方式会短暂卸载 TCX/cgroup eBPF 链路（导致流量瞬断或未受控直连泄漏），并重置 systemd 进程监管状态。Kaguya 采用**同 PID 原地 `execve` 热替换**完成跨版本二进制升级。

## 四阶段交接协议

1. **目标镜像预检与输入密封录制**：
   - 当前守护进程先拉起目标新二进制执行隔离预检（通过 `KAGUYA_PREFLIGHT_FD` 通信）。
   - 子进程校验配置文件、探测内核特性、拉取插件远程资源，并将所有读取到的原始字节写入只读密封的内存文件 `memfd:kaguya-prepared-inputs`。此阶段任何错误都会直接中止升级，线上流量零扰动。
2. **BPF Guard 固定与句柄交接准备**：
   - 将当前活跃的 TCX、`SK_LOOKUP`、cgroup 链路及 `kaguyans` 句柄固定到 `/sys/fs/bpf/kaguya/guards/<link-id>/`，并写入 `replacement_pending` 标记。
   - 仅对需要跨 `execve` 继承的文件描述符（实例锁 `/var/run/kaguya.lock`、Unix API 监听套接字、`kaguyans` 句柄、密封输入 `memfd` 与状态句柄 `KAGUYA_EXEC_FD`）精确清除 `FD_CLOEXEC`。
3. **原地 `execve()` 切换进程镜像**：
   - 直接在原进程 PID 上执行 `execve` 载入新二进制，完整保留 systemd `Type=notify` 监管、文件锁与 cgroup 子树归属。
4. **确定性回放与 BPF 链路原子换绑**：
   - 新镜像严格回放密封 `memfd` 中的输入（严禁重新发起不确定网络请求），加载新代 eBPF 程序后对已有 BPF Link 执行原子换绑，最后清理 `/sys/fs/bpf/kaguya/guards/`。

## 异常崩溃保护（`unexpected_exit_behavior`）

若守护进程在持有内核挂载时遭 `SIGKILL` 等意外终止，eBPF 退出跟踪点会立即感知进程消亡，并按 `global.unexpected_exit_behavior` 自动切换至全放行绕行（`bypass`，默认）或受管出站阻断（`block`）。
