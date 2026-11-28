# ipstatus

一条命令查看当前出口 IP 的归属地、网络、住宅/机房、原生/广播、欺诈风险分和延迟。
单个静态二进制，不依赖 curl / jq，Linux、macOS、Windows 都能直接用。

有两种样式：

**样式 1（默认）**：两行紧凑布局，和 singbox-multiport-gui 节点列表里的「出口测试」单元格一样——
第一行是国旗、出口 IP 和延迟，第二行是住宅/机房、原生/广播和风险分标签。

```
  🇺🇸 203.0.113.7  85ms
  住宅IP  原生  纯净7
```

**样式 2（`-2`）**：带边框的详细卡片，多了地区、ASN 和运营商。

```
╭─ 出口 IP ──────────────────────────────────────────╮
│ IP     203.0.113.7                                 │
│ 位置   US United States · California · Los Angeles │
│ 网络   AS64500 · Example Networks                  │
│ 类型   住宅 · 原生                                 │
│ 风险   7   █░░░░░░░░░░░░░░░░░░░  纯净              │
│ 延迟   130ms  真连接 · generate_204                │
╰─────────────────────────────────────────── IPPure ─╯
```

终端里是彩色的：风险分 ≤20 绿色「纯净」、≤50 黄色「一般」、>50 红色「较差」；住宅、原生为绿色，机房、广播为黄色。
样式 1 的配色和延迟分级（<180ms 绿、<400ms 黄）与 singbox-multiport-gui 相同，样式 2 的延迟分级是 <150ms 绿、<300ms 黄。

### 国旗

样式 1 的国旗是**图片**，不是 emoji（Windows 上没有国旗 emoji 字体，emoji 国旗只会显示成两个字母）。
图片用的是 singbox-multiport-gui 同一套 Flagpedia 40×30 国旗图集，内置在程序里，通过 **Sixel** 终端图片协议画出来：

- 程序启动时向终端询问是否支持 Sixel（DA1 回应里带 4）以及字符格像素大小（`CSI 16 t`），支持就画图片；
- 支持 Sixel 的终端：Windows Terminal 1.22+、xterm、WezTerm、foot、iTerm2、Konsole、mlterm 等，经过 ssh、`docker exec -t` 也能显示；
- 不支持时显示蓝色国家代码徽标（和 singbox-multiport-gui 找不到国旗图时一样）；
- 用 `--flag emoji` 可改用 emoji 国旗（macOS、Linux 桌面终端一般能显示），`--flag code` 只显示国家代码，`--flag none` 不显示。

### 颜色

真彩色效果最好。Linux 上按 `COLORTERM` / `TERM` 判断：`COLORTERM=truecolor` 用真彩色；`TERM=xterm-256color` 用 256 色（标签底色换成中性灰）；
只有 16 色时标签没有底色。经 ssh 登录时 `COLORTERM` 通常不会传过去，终端支持真彩色的话可以在远端设 `export COLORTERM=truecolor`。

## 安装

从 [Releases](https://github.com/qsirwyk/ipstatus/releases/latest) 下载对应平台的文件即可。

Linux（amd64 / arm64 自动选择）：

```bash
sudo curl -fsSL -o /usr/local/bin/ipstatus \
  "https://github.com/qsirwyk/ipstatus/releases/latest/download/ipstatus-linux-$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')"
sudo chmod +x /usr/local/bin/ipstatus
```

macOS：把上面的 `linux` 换成 `darwin`（Apple 芯片是 `arm64`）。

Windows（PowerShell）：

```powershell
Invoke-WebRequest -OutFile "$env:USERPROFILE\ipstatus.exe" `
  https://github.com/qsirwyk/ipstatus/releases/latest/download/ipstatus-windows-amd64.exe
```

每个版本都附带 `SHA256SUMS`，可用 `sha256sum -c --ignore-missing SHA256SUMS` 校验。

## 用法

```
ipstatus                               样式 1：两行紧凑布局（带国旗）
ipstatus -2                            样式 2：带边框的详细卡片
ipstatus --flag emoji                  样式 1 的国旗用 emoji（auto / image / emoji / code / none）
ipstatus -s                            单行：出口 203.0.113.7  US Los Angeles  住宅  原生  风险7  130ms
ipstatus --json                        JSON，给脚本用
ipstatus -x socks5://127.0.0.1:1080    经指定代理查询（http / https / socks5 / socks5h，可带 user:pass@）
ipstatus -t 5s                         每个请求的超时（默认 8s）
ipstatus --no-color                    不上色
ipstatus -v                            版本
```

- 不加 `-x` 时遵循 `HTTPS_PROXY` / `HTTP_PROXY` / `ALL_PROXY` 环境变量；用了代理时卡片里会多一行「代理」（密码不显示）。
- 设置了 `NO_COLOR` 或输出被重定向时自动不上色。
- 查到出口 IP 时退出码为 0，查不到为 1，参数错误为 2。

## 数据从哪来

- **IP 信息**：先请求 [IPPure](https://my.ippure.com/v1/info)（HTTPS），一次拿到 IP、地区、ASN、住宅/机房、原生/广播和欺诈分。
  IPPure 不可用时回退 [ip-api.com](http://ip-api.com)（HTTP），此时只有 IP、地区、ASN 和机房判断，没有原生/广播和风险分，
  卡片右下角会标出 `ip-api（IPPure 不可用）`。
- **延迟**：与 IP 查询同时进行，经同一条代理请求 `http://cp.cloudflare.com/generate_204` 三次（每次新建连接），
  计从发起请求到收到响应首字节的时间，取中位数；失败时改用 `http://www.gstatic.com/generate_204`。
  这是包含经代理建连的「真连接延迟」，和平时实际访问的体验一致。

## 开发

```bash
go vet ./... && go test ./...
go build -o ipstatus .
```

推送 `v*` tag 后，GitHub Actions 会交叉编译 linux / darwin / windows 的 amd64、arm64 版本并发布到 Release。
