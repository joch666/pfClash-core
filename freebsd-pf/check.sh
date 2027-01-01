#!/bin/sh
# Isolated boot-only guest. Do not run on a router.
set -eu
test "$PWD" = /tmp
test -f /tmp/native-lab-only
test -c /dev/vtbd0
test "$(sysctl -n kern.vm_guest)" != none
uname -sr
kldload if_epair
kldload pf
ifconfig lo0 inet 127.0.0.1 up
for i in 0 1 2; do ifconfig epair create; done
endpoint() {
  ifconfig "epair$1a" "$3.1/24" up
  jail -c name="$2" persist vnet vnet.interface="epair$1b"
  jexec "$2" ifconfig "epair$1b" "$3.2/24" up
  jexec "$2" route add default "$3.1"
}
endpoint 0 good 192.168.7
endpoint 1 server 8.0.0
endpoint 2 denied 192.168.8
cat >/tmp/pf.conf <<'PF'
rdr on epair0a inet proto { tcp udp } from 192.168.7.0/24 to 8.0.0.2 -> 127.0.0.1 port 17893
rdr on epair2a inet proto { tcp udp } from 192.168.8.0/24 to 8.0.0.2 -> 127.0.0.1 port 17893
PF
pfctl -nf /tmp/pf.conf
pfctl -f /tmp/pf.conf
pfctl -e
pfctl -sn
mkdir /tmp/home
chown nobody /tmp/home
cat > /tmp/home/config.yaml <<'YAML'
mode: rule
allow-lan: false
redir-port: 17893
log-level: info
ipv6: false
find-process-mode: off
rules:
  - SRC-IP-CIDR,192.168.8.2/32,REJECT
  - SRC-IP-CIDR,192.168.7.2/32,DIRECT
  - MATCH,REJECT
YAML
export PFCLASH_PF_FD=3
export HOME=/tmp/home
chroot -u nobody -g nobody / /tmp/mihomo-pf -d /tmp/home 3</dev/pf >/tmp/core.log 2>&1 &
pid=$!
trap 'cat /tmp/core.log; pfctl -ss; kill "$pid" 2>/dev/null || :' EXIT
i=0
until grep -q 'Redirect proxy listening at' /tmp/core.log; do
  i=$((i+1))
  kill -0 "$pid"
  test "$i" -lt 25
  sleep 1
done
ps -o user,pid,command -p "$pid"
sockstat -4 -l | grep 17893
echo 'TEST_BEGIN'
jexec server sh -c 'echo TCP_RESPONSE | nc -w 6 -l 8888' > /tmp/tcp.rcv &
jexec server sh -c 'echo UDP_RESPONSE | nc -w 6 -u -l 8889' > /tmp/udp.rcv &
sleep 1
echo TCP_DATA | jexec good nc -w 3 8.0.0.2 8888 >/tmp/tcp.out || :
echo UDP_DATA | jexec good nc -uw 3 8.0.0.2 8889 >/tmp/udp.out || :
cat /tmp/tcp.out /tmp/udp.out /tmp/tcp.rcv /tmp/udp.rcv
grep -qx TCP_DATA /tmp/tcp.rcv
grep -qx TCP_RESPONSE /tmp/tcp.out
grep -F '192.168.7.2:' /tmp/core.log | grep -F '8.0.0.2:8888' | grep DIRECT
echo TCP_OK
grep -qx UDP_DATA /tmp/udp.rcv
grep -qx UDP_RESPONSE /tmp/udp.out
grep -F '192.168.7.2:' /tmp/core.log | grep -F '8.0.0.2:8889' | grep DIRECT
echo UDP_OK
jexec server sh -c 'echo BAD_TCP | nc -w 6 -l 8888' > /tmp/bad.tcp &
jexec server sh -c 'echo BAD_UDP | nc -w 6 -u -l 8889' > /tmp/bad.udp &
sleep 1
echo BLOCK | jexec denied nc -w 2 8.0.0.2 8888 > /tmp/bad.tcp.out || :
echo BLOCK | jexec denied nc -uw 2 8.0.0.2 8889 > /tmp/bad.udp.out || :
sleep 1
for file in /tmp/bad.*; do test ! -s "$file"; done
grep -F '192.168.8.2:' /tmp/core.log | grep -F '8.0.0.2:8888' | grep -F '192.168.8.2/32' | grep REJECT
grep -F '192.168.8.2:' /tmp/core.log | grep -F '8.0.0.2:8889' | grep -F '192.168.8.2/32' | grep REJECT
echo SOURCE_REJECT_OK
