# 独立客户端 `kaguya-client`、Web 面板与反向代理

[English](../../en/configuration/api-client.md) | [简体中文](./api-client.md)

## 独立无依赖客户端（`kaguya-client`）

`kaguya-client` 使用纯 Go 编译（`make client`，`CGO_ENABLED=0`），不含任何 eBPF 或内核依赖，可直接交叉编译运行在 Linux、macOS 或 Windows 终端上远程管理路由器上的 Kaguya：

```sh
export KAGUYA_API_ENDPOINT="https://192.168.1.1:9080"
export KAGUYA_API_CA="$HOME/.config/kaguya/kaguya-ca.pem"
export KAGUYA_API_KEY_FILE="$HOME/.config/kaguya/admin.key"

kaguya-client status -v
kaguya-client status --watch                  # 实时动态刷新（配合 --json 输出 NDJSON）
kaguya-client selector -i                     # TTY 下交互式筛选切换出站组与节点
kaguya-client selector set proxy "HK 01"      # 适合自动化的非交互切换
kaguya-client ui                              # 统一终端控制台（默认 Control；--view flows|l7|dns|stats|topology）
kaguya-client explain route https://example.com --resolve
```

命令行参数（`--api`、`--api-ca`、`--api-key-file`、`--timeout`）可随时覆盖同名 `KAGUYA_API_*` 环境变量。脚本与自动化场景可传入 `--non-interactive`（或设置 `KAGUYA_NON_INTERACTIVE=1` / `CI=1`）禁用交互提示、TUI 与终端动画。

## 内嵌与外部静态托管 Web 界面

默认构建（`WEBUI=y` 且 `api.web: true`）下，访问 `https://<路由器IP>:<端口>/` 即可打开内嵌的 **Network Panel**。

如需在不重新编译守护进程的情况下独立更新前端产物或使用独立静态站点托管：

1. 执行 `make -C web DIST=/srv/kaguya-web` 生成前端包。
2. 在服务环境变量中设置 `KAGUYA_WEB_ROOT=/srv/kaguya-web`（若部署在分离的 HTTPS 站点，编辑产物中的 `kaguya-web.json` 填入 `"api_origin": "https://192.168.1.1:9080"`，并将该前端精确源加入 `api.web_origins`）。

## 同源 HTTPS 反向代理部署 {#same-origin-https-reverse-proxy}

原生 `api.listen` 面向字面量 `IP:port` 提供服务。若希望通过自定义域名与公网 ACME 证书暴露面板与 API，请在 `api.web_origins` 中登记公网 HTTPS Origin，并在反向代理中开启上游 Kaguya CA 校验、将 `Host` 改写为上游字面量 `IP:port`、关闭 SSE 缓冲，且**无条件覆盖注入 `X-Kaguya-Proxy: 1`**：

```nginx
server {
    listen 443 ssl;
    http2 on;
    server_name kaguya-ui.example.com;

    ssl_certificate     /etc/ssl/kaguya-ui/fullchain.pem;
    ssl_certificate_key /etc/ssl/kaguya-ui/privkey.pem;

    location / {
        proxy_pass https://192.168.1.1:9080;
        proxy_http_version 1.1;
        proxy_ssl_trusted_certificate /etc/kaguya/kaguya-ca.pem;
        proxy_ssl_verify on;
        proxy_ssl_name 192.168.1.1;

        proxy_set_header Host 192.168.1.1:9080;
        proxy_set_header Origin $http_origin;
        proxy_set_header X-Kaguya-Proxy 1;
        proxy_buffering off; # Moon 实时事件流 (/api/moon/stream) 必须关闭代理缓冲
    }
}
```

> [!IMPORTANT]
> 切勿反代到本地 Unix Socket 或明文 HTTP，切勿在代理层硬编码注入 `Authorization` 长期密钥，且必须强制覆盖 `X-Kaguya-Proxy: 1`。经代理转发的请求会自动收紧局域网匿名身份和浏览器根证书挑战验证（因为反代握手无法证明终端浏览器信任了本地根 CA），但完整保留密钥/Cookie 登录、按 MAC 管理设备、Moon 实时流与证书下载功能。
