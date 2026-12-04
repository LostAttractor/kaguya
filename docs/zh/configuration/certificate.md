# 根证书（CA）与 TLS 信任管理

[English](../../en/configuration/certificate.md) | [简体中文](./certificate.md)

Kaguya 的 HTTPS 管理接口（`api.listen`）与透明 HTTPS/HTTP/2/HTTP/3 MITM（`mitm.enabled: true`）共享**同一套本地根证书颁发机构（Root CA）**。

## 自动持久化根 CA 与自定义 `certificate {}`

默认情况下，当启用了 `api.listen` 或 `mitm.enabled: true` 且未配置 `certificate {}` 时，Kaguya 会在 `$KAGUYA_LOCATION_CACHE/pki/` 下原子生成一套 ECDSA P-256 根证书（`CN = Kaguya Local CA`、`O = Kaguya`，默认有效期 10 年）：

- 公钥证书：`/var/lib/kaguya/pki/ca.pem`（`0644`）
- 私钥文件：`/var/lib/kaguya/pki/ca.key`（`0600`）

若 `pki/` 目录已存在但文件缺失、损坏或过期，Kaguya 会明确报错拒绝启动，绝不静默覆盖已有身份导致已配对终端突然断网。

如需指定外部根证书，可配置 `certificate {}`：

```text
certificate {
  ca_cert: '/etc/kaguya/pki/custom-ca.pem'
  ca_key: '/etc/kaguya/pki/custom-ca.key'
}
```

## 离线与远程命令行工具

在宿主机直接管理磁盘证书文件（`kaguya ca`）：

```sh
sudo kaguya ca generate --name "Kaguya Local CA" --valid-days 3650
sudo kaguya ca info
sudo kaguya ca export --format pem -o kaguya-ca.pem
sudo kaguya ca export --format mobileconfig -o kaguya.mobileconfig
```

通过远程 API 下载与校验信任链（`kaguya` 或 `kaguya-client`）：

```sh
kaguya-client certificate info --api https://192.168.1.1:9080
kaguya-client certificate download --format pem -o kaguya-ca.pem
kaguya-client certificate verify --api https://192.168.1.1:9080 --api-ca kaguya-ca.pem
kaguya-client certificate verify-mitm --api https://192.168.1.1:9080 --api-ca kaguya-ca.pem
```

## 客户端信任安装与双向验证

1. **HTTP 引导页下载**：尚未安装证书的设备访问 `http://<路由器IP>:<API端口>/` 时，Kaguya 仅提供安全的证书下载与验证引导页（明文 HTTP 绝不接收登录密钥或管理请求），支持下载 PEM、DER（`.cer`）与 Apple `.mobileconfig` 描述文件并核对 SHA-256 指纹。
2. **各平台系统信任导入**：
   - **Linux**：将 `kaguya-ca.pem` 复制至 `/usr/local/share/ca-certificates/kaguya-ca.crt` 并执行 `sudo update-ca-certificates`（或 `trust anchor kaguya-ca.pem`）。
   - **iOS / iPadOS**：安装 `kaguya.mobileconfig` 描述文件后，前往 *设置 → 通用 → 关于本机 → 证书信任设置* 开启针对根证书的完全信任。
   - **macOS / Windows / Android**：导入至系统钥匙串、“受信任的根证书颁发机构”或系统加密凭据。
3. **一次性挑战验证**：Web 面板与 `certificate verify` / `verify-mitm` 会在内存中签发一次性短效挑战叶证书并探测虚拟测试地址（`api.mitm_test_ipv4` / `mitm_test_ipv6`），严格区分“真正信任根 CA”与“浏览器手动点过单次风险豁免”，并同时验证透明 MITM 链路是否已生效。
