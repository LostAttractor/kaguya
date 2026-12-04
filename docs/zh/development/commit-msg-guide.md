# 提交信息规范

[English](../../en/development/commit-msg-guide.md) | [简体中文](./commit-msg-guide.md)

Kaguya 采用简洁的 **Conventional Commits（约定式提交）** 格式：

```text
<type>(<可选模块名>): <祈使句摘要>

<可选正文：说明触发背景、设计取舍与最终行为>
```

## 常用类型（Type）与作用域（Scope）

- **提交类型**：
  - `feat`：新增功能或插件能力
  - `fix`：修复缺陷、竞态、泄漏或协议兼容性问题
  - `perf`：可度量的吞吐、内存分配、延迟或 BPF 指令数优化
  - `refactor`：不改变外部语义的内部重构
  - `docs`：文档或配置示例更新
  - `test`：新增或改进单元、eBPF、浏览器或虚拟机测试
  - `build` / `ci` / `chore`：构建脚本、Nix、CI 工作流或依赖维护
- **常见作用域**：`ebpf`、`control`、`routing`、`dns`、`outbound`、`mitm`、`ca`、`plugin`、`surge`、`api`、`cli`、`tui`、`web`、`daemon`、`nix`。

## 编写建议

1. 标题行使用英文祈使语气（冒号加空格后小写开头，末尾不加句号，建议控制在 72 字符以内）。
2. 正文聚焦**为什么这样改以及边界约束**（例如内核验证器限制、锁顺序不变式、协议边缘情况），避免流水账式复述代码行变动。
3. 将相互独立的修复与重构拆分为独立的原子提交。
