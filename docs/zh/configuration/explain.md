# Explain 静态策略诊断

[English](../../en/configuration/explain.md) | [简体中文](./explain.md)

`kaguya explain`（同时集成于 `kaguya-client` 与 Web 面板 **Explain** 页面）可在**不向目标发送真实流量、不污染缓存/LRU 计数且不触发脚本副作用**的前提下，静态推演连接路由、DNS 策略、域名证据、出站组评分及 HTTP 插件匹配结果。

![CLI 路由诊断与高可用状态运行演示](https://kaguya-assets.lostattractor.net/demos/v1/demo-cli-explain.webp)

## 子命令与常用示例

```sh
# 1. 推演连接路由（明确区分内核态直连与经用户态直连）：
sudo kaguya explain route https://api.github.com --resolve
sudo kaguya explain route 1.1.1.1:443 --protocol udp --mac 02:00:00:00:00:10 --interface br-lan

# 2. 变更前对比设备加入/退出动态客户端集合后的路由变化（What-If）：
sudo kaguya explain route https://store.steampowered.com --resolve --mac 02:00:00:00:00:10 --join gaming

# 3. 推演 DNS 插件链、缓存命中条件与 dns-router 规则：
sudo kaguya explain dns www.example.com --qtype AAAA

# 4. 查看指定域名在 DomainRegistry 中保留的 IP 证据与命中规则位图：
sudo kaguya explain domain www.example.com

# 5. 查看出站组在指定协议族下的节点延迟评分与候选排序：
sudo kaguya explain outbound proxy --network tcp4

# 6. 推演 MITM / Surge / Go HTTP 插件的作用域准入与声明式改写：
sudo kaguya explain plugins https://example.com/api/v1 --resolve --mac 02:00:00:00:00:50
```

## 上下文模拟与对比参数

- 身份与入站上下文：`--self`（直连 HTTPS 访问时自动代入本机身份）、`--mac <MAC>`、`--source-ip <IP>`、`--source-port <端口>`、`--interface <网卡>`、`--policy <策略名>`、`--origin lan|local|daemon`、`--dscp <值>`。
- `--join <集合名>` / `--leave <集合名>`：并行输出当前配置与假设变更 `client {}` 成员身份后的对比结果。
- `--resolve`：当输入仅含域名时执行一次隔离解析代入目标 IP，不会向内核映射表写入真实记录。
- 对已捕获的历史连接，也可直接运行 `kaguya observe explain <FLOW-ID>` 用当前规则回放诊断。
