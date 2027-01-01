# pfClash Core

[English](README.md) · **简体中文** · [下载 Alpha 预发布版](https://github.com/joch666/pfClash-core/releases/tag/pf-1.19.36-alpha.1) · [虚拟机测试日志](freebsd-pf/results.txt)

基于 [Mihomo v1.19.36](https://github.com/MetaCubeX/mihomo/tree/v1.19.36) 的独立实验分叉，支持直接接收 FreeBSD PF 重定向的 IPv4 TCP 和 UDP 流量。内核保留 LAN 客户端的真实源 IP，可直接按 `SRC-IP-CIDR` 规则分流。数据路径省去了 Rust 中继和本机 SOCKS5 连接。

**仅供隔离环境测试。** 此版本面向 FreeBSD 14.4 amd64。[pfClash](https://github.com/joch666/pfClash) 现有安装包和服务管理器尚未提供本原型所需的文件描述符。请保留已安装的内核，暂勿直接替换。

## 测试结果

离线 QEMU 虚拟机使用两个 VNET 客户端和一个服务端。内核以 `nobody` 运行，在 `127.0.0.1:17893` 上接收流量。服务端地址只出现在隔离的虚拟网络内。

| 客户端 | 访问 8.0.0.2 TCP 8888 | 访问 8.0.0.2 UDP 8889 |
| --- | --- | --- |
| `192.168.7.2` | DIRECT，请求和应答均正确 | DIRECT，请求和应答均正确 |
| `192.168.8.2` | REJECT，服务端未收到应用数据 | REJECT，服务端未收到应用数据 |

[串口日志节选](freebsd-pf/results.txt) 显示了两个客户端地址、原始目的地址和命中规则。尚未验证远程代理、同一 UDP 源端口并发访问多个目标、持续负载、Fake-IP、IPv6、ARM 和实际 pfSense 环境，也没有做性能对比。

## 实现方式

1. 测试启动器以只读方式打开 `/dev/pf`，用文件描述符 3 传给内核并设置 `PFCLASH_PF_FD=3`。本次试验使用顶层 `redir-port` 和固定的 IPv4 回环地址。
2. [FreeBSD 监听器](listener/redir/tcp_freebsd.go) 将可用的 ioctl 限制为 `DIOCNATLOOK`，检查 PF 接口，查询原始目的地址，并从入站套接字或数据报中读取客户端地址。
3. TCP 沿用接收连接时的套接字。UDP 应答通过同一监听套接字发回，由 PF 完成反向转换。

正式部署前，启动器应在启动内核之前限制文件描述符权限，并负责 PF 规则加载、健康检查、回滚及退出清理。测试脚本会替换虚拟机内的 PF 规则集，**切勿在真实路由器上直接运行 `check.sh`**。

## 构建与复现

测试使用 Windows x64 和 Go 1.26.5。仓库已包含 PF 代码，在仓库根目录用 PowerShell 执行以下命令。

```powershell
$env:GOOS='freebsd'
$env:GOARCH='amd64'
$env:CGO_ENABLED='0'
New-Item -ItemType Directory -Force freebsd-pf/scratch | Out-Null
go build -buildvcs=false -p 3 -mod=readonly -trimpath -ldflags '-s -w' -o freebsd-pf/scratch/mihomo-pf .
if ($LASTEXITCODE -ne 0) { throw 'Build failed' }
Get-FileHash freebsd-pf/scratch/mihomo-pf
```

实测未压缩可执行文件的 SHA-256 为 `1c238cc11956e003fee327539ea8785bd4be710d41e374885526909e708ed91d`。下载归档后先对照发布页的 `SHA256SUMS` 核对归档校验值。也可以直接将发布包内的 `pfclash-core` 可执行文件解压到 `freebsd-pf/scratch/mihomo-pf`。

复现需要 Python 3.10、支持 ISO 的 bsdtar（命令名为 `tar`）、QEMU 和官方 FreeBSD 14.4 amd64 bootonly ISO。将 `qemu-system-x86_64.exe`、配套 DLL 和 `share` 目录放到 `freebsd-pf/scratch/qemu/`，将 ISO 放到 `freebsd-pf/`。请使用新的临时目录。脚本会核对原始 ISO 的 SHA-256，在私有副本中启动无外部网络接口的来宾系统。

```powershell
Set-Location freebsd-pf
python run.py FreeBSD-14.4-RELEASE-amd64-bootonly.iso
```

检查 `native.log` 中的 `TCP_OK`、`UDP_OK`、`SOURCE_REJECT_OK` 和 `GUEST_STATUS=0`。

## 来源和许可

`freebsd-pf` 分支源自[上游提交 d3dadab](https://github.com/MetaCubeX/mihomo/commit/d3dadabf36a8bc9b957f3b023e2b41d47cc17cd0)。导入的源码快照未包含上游 GitHub Actions 工作流。发布页的独立补丁仅用于未修改的对应上游版本。上游功能和致谢见[原始 README](README.upstream.md)。

本项目由社区独立维护，新增的 PF 代码和测试脚本按 [GPL-3.0-only](LICENSE) 发布，保留上游和第三方声明。内核接口参见 FreeBSD 的 [PF 结构定义](https://github.com/freebsd/freebsd-src/blob/releng/14.4/sys/net/pfvar.h) 和 [ioctl 实现](https://github.com/freebsd/freebsd-src/blob/releng/14.4/sys/netpfil/pf/pf_ioctl.c)。
