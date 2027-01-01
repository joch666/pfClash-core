# pfClash Core

**English** · [简体中文](README.zh-CN.md) · [Download the alpha](https://github.com/joch666/pfClash-core/releases/tag/pf-1.19.36-alpha.1) · [VM test results](freebsd-pf/results.txt)

This experimental fork of [Mihomo v1.19.36](https://github.com/MetaCubeX/mihomo/tree/v1.19.36) accepts IPv4 TCP and UDP traffic redirected by FreeBSD PF. The core sees each LAN client's address and can apply `SRC-IP-CIDR` rules directly. Traffic goes from PF to the core without a Rust relay or a local SOCKS5 connection.

**For isolated testing only.** The release targets FreeBSD 14.4 amd64. [pfClash](https://github.com/joch666/pfClash) still uses its existing forwarding path. Its installer and service manager do not supply the descriptor this prototype needs. Keep the installed core in place.

## What was tested

An offline QEMU guest ran two VNET clients and one server. The core ran as `nobody` and listened on `127.0.0.1:17893`. The server address existed only in the guest.

| Client | TCP to 8.0.0.2 port 8888 | UDP to 8.0.0.2 port 8889 |
| --- | --- | --- |
| `192.168.7.2` | DIRECT, request and reply verified | DIRECT, request and reply verified |
| `192.168.8.2` | REJECT, no payload received | REJECT, no payload received |

The [serial log excerpt](freebsd-pf/results.txt) shows both client addresses, original destinations and rule matches. The test does not cover a remote proxy, multiple destinations sharing one UDP source port, sustained load, Fake-IP, IPv6, ARM or pfSense. No performance comparison has been made.

## How it works

1. The test launcher opens `/dev/pf` read-only and passes it as file descriptor 3 with `PFCLASH_PF_FD=3`. The test uses the top-level `redir-port` on a fixed IPv4 loopback address.
2. The [FreeBSD listener](listener/redir/tcp_freebsd.go) limits ioctl access to `DIOCNATLOOK` and checks the PF interface. Each lookup recovers the original destination while the incoming socket or datagram supplies the client address.
3. TCP uses the accepted socket. UDP replies leave through the same listening socket so PF can reverse the redirect.

Before deployment, a launcher should restrict descriptor rights **before** starting the core and handle PF rule installation, health checks, rollback and exit cleanup. The guest script replaces the guest's PF ruleset. **Never run `check.sh` on a live router.**

## Build and reproduce

The test build used Go 1.26.5 on Windows x64. From this repository's root, run these PowerShell commands. The PF changes are already present.

```powershell
$env:GOOS='freebsd'
$env:GOARCH='amd64'
$env:CGO_ENABLED='0'
New-Item -ItemType Directory -Force freebsd-pf/scratch | Out-Null
go build -buildvcs=false -p 3 -mod=readonly -trimpath -ldflags '-s -w' -o freebsd-pf/scratch/mihomo-pf .
if ($LASTEXITCODE -ne 0) { throw 'Build failed' }
Get-FileHash freebsd-pf/scratch/mihomo-pf
```

The SHA-256 of the **uncompressed** executable used in the VM is `1c238cc11956e003fee327539ea8785bd4be710d41e374885526909e708ed91d`. Use the release's `SHA256SUMS` to verify downloaded archives. To test the published build instead, extract the file named `pfclash-core` to `freebsd-pf/scratch/mihomo-pf`.

To reproduce the guest test, use Python 3.10, an ISO-capable bsdtar named `tar`, QEMU and the official FreeBSD 14.4 amd64 bootonly ISO. Place QEMU's `qemu-system-x86_64.exe`, DLLs and `share` directory under `freebsd-pf/scratch/qemu/`. Put the ISO under `freebsd-pf/`. Use a fresh scratch directory for a new run. The runner verifies the original ISO before preparing a private copy and boots it with no external network interface.

```powershell
Set-Location freebsd-pf
python run.py FreeBSD-14.4-RELEASE-amd64-bootonly.iso
```

Check `native.log` for `TCP_OK`, `UDP_OK`, `SOURCE_REJECT_OK` and `GUEST_STATUS=0`.

## Source and license

The `freebsd-pf` branch imports a source snapshot from [upstream commit d3dadab](https://github.com/MetaCubeX/mihomo/commit/d3dadabf36a8bc9b957f3b023e2b41d47cc17cd0). The snapshot omits the upstream GitHub Actions workflows. The release includes a standalone patch for that exact revision. Apply it only to an unmodified upstream tree. For upstream features and credits, see the [original README](README.upstream.md).

This is an independent community fork. New PF code and test scripts are licensed under [GPL-3.0-only](LICENSE). Upstream and third-party notices are retained. See the FreeBSD [PF definitions](https://github.com/freebsd/freebsd-src/blob/releng/14.4/sys/net/pfvar.h) and [ioctl implementation](https://github.com/freebsd/freebsd-src/blob/releng/14.4/sys/netpfil/pf/pf_ioctl.c) for the kernel interface.
