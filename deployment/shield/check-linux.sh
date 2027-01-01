#!/bin/sh
# Usage as root on an isolated Linux test runner
# sh deployment/shield/check-linux.sh /absolute/path/to/gateway /absolute/path/to/AdGuardHome
set -eu
if [ "${1:-}" != "--child" ]; then
  export ORIGINAL_NET="$(readlink /proc/self/ns/net)" ORIGINAL_MNT="$(readlink /proc/self/ns/mnt)"
  export repo="$(cd "$(dirname "$0")/../.." && pwd -P)"
  export gateway="$(realpath "$1")" agh="$(realpath "$2")"
  test -x "$gateway" && test -x "$agh"
  exec unshare --net --mount --fork --kill-child sh "$0" --child
fi
test -n "$ORIGINAL_NET" && test -n "$ORIGINAL_MNT"
set -eu
# All link, route, mount and nft operations below run in disposable namespaces.
[ "$(readlink /proc/self/ns/net)" != "$ORIGINAL_NET" ]
[ "$(readlink /proc/self/ns/mnt)" != "$ORIGINAL_MNT" ]
mount --make-rprivate /
mount -t tmpfs tmpfs /run
mount -t tmpfs tmpfs /var/lib
mkdir -p /run/shield/control /run/shield/report /run/secrets /var/lib/shield
ip link set lo up
unshare --net sleep 300 & peer=$!
unshare --net sleep 300 & second=$!
unshare --net sleep 300 & sink=$!
trap 'kill "$peer" "$second" "$sink" ${workers:-} 2>/dev/null || true' EXIT
sleep .3
for p in "$peer" "$second" "$sink"; do [ "$(readlink /proc/$p/ns/net)" != "$(readlink /proc/self/ns/net)" ]; done
remote(){ nsenter --no-fork -t "$peer" -n "$@"; }
target(){ nsenter --no-fork -t "$sink" -n "$@"; }
ip link add eth0 type bridge
ip link add wired type veth peer name dest
ip link set wired master eth0
ip link set wired up
ip link set dest netns "$sink"
ip link add link0 type veth peer name source
ip link set source netns "$peer"
ip addr add 192.0.2.1/24 dev eth0
ip link set link0 master eth0
ip addr add 198.51.100.1/24 dev eth0
ip link set eth0 up
ip link set link0 up
remote ip addr add 198.51.100.2/24 dev source
remote ip link set source up
target ip link set dest up
target ip addr add 192.0.2.2/24 dev dest
target ip addr add 203.0.113.7/32 dev dest
target ip addr add 169.254.169.254/32 dev dest
target ip addr add 10.24.8.42/32 dev dest
target ip addr add 2001:db9::7/64 dev dest nodad
ip addr add 2001:db9::1/64 dev eth0 nodad
ip route add default via 192.0.2.2
ip -6 route add default via 2001:db9::7
echo 1 >/proc/sys/net/ipv4/ip_forward
echo 1 >/proc/sys/net/ipv6/conf/all/forwarding
umask 077
wg genkey >/run/secrets/gateway_private
wg genkey >/run/secrets/client
wg pubkey </run/secrets/gateway_private >/run/gw
wg pubkey </run/secrets/client >/run/pub
nft -f "$repo/deployment/shield/gateway.nft"
ip link add wg0 type wireguard
wg set wg0 listen-port 51820 private-key /run/secrets/gateway_private
ip addr add 10.73.0.1/24 dev wg0
ip -6 addr add fd73:4c69:6665::1/64 dev wg0 nodad
ip link set wg0 mtu 1380 up
remote ip link add tun type wireguard
remote wg set tun private-key /run/secrets/client peer "$(cat /run/gw)" endpoint 198.51.100.1:51820 allowed-ips 0.0.0.0/0,::/0
remote ip addr add 10.73.0.2/32 dev tun
remote ip -6 addr add fd73:4c69:6665::2/128 dev tun nodad
remote ip link set tun up
remote ip route add default dev tun
remote ip -6 route add default dev tun
other(){ nsenter --no-fork -t "$second" -n "$@"; }
wg genkey >/run/secrets/second
wg pubkey </run/secrets/second >/run/pub2
ip link add link2 type veth peer name source2
ip link set source2 netns "$second"
ip link set link2 master eth0
ip link set link2 up
other ip addr add 198.51.100.3/24 dev source2
other ip link set source2 up
other ip link add tun type wireguard
other wg set tun private-key /run/secrets/second peer "$(cat /run/gw)" endpoint 198.51.100.1:51820 allowed-ips 0.0.0.0/0,::/0 persistent-keepalive 3
other ip addr add 10.73.0.3/32 dev tun
other ip -6 addr add fd73:4c69:6665::3/128 dev tun nodad
other ip link set tun up
other ip route add default dev tun
other ip -6 route add default dev tun
python3 - <<'PY'
import json,datetime,hashlib,time
from pathlib import Path
def key(path):return Path(path).read_text().strip()
peers={'Gateway':key('/run/gw'),'Stamp':datetime.datetime.now(datetime.timezone.utc).isoformat(),'Peers':[{'ID':'mobile','Slot':2,'Key':key('/run/pub'),'Profile':'Balanced'}]}
peers['Peers'].append({'ID':'desktop','Slot':3,'Key':key('/run/pub2'),'Profile':'Balanced'})
Path('/run/shield/control/peers.json').write_text(json.dumps(peers))
feeds=[]
for name in ['light','tif.medium','pro.mini','gambling']:
 raw='\n'.join(f'ads{x}.example.org' for x in range(800))+'\n'
 Path('/var/lib/shield/'+name+'.domains').write_text(raw)
 feeds.append({'Name':name,'Hash':hashlib.sha256(raw.encode()).hexdigest(),'Next':int(time.time())+300,'Checked':int(time.time()),'Count':800})
Path('/var/lib/shield/scheduler.json').write_text(json.dumps(feeds))
PY
cat >/run/udp.py <<'PY'
import socket,sys
a=sys.argv[1];port=int(sys.argv[2])
s=socket.socket(10 if ':' in a else 2,2);s.bind((a,port))
while True:
 b,remote=s.recvfrom(8192)
 if port==5454:
  end=b.index(b"\x00",12)+5
  b=b[:2]+bytes.fromhex('81800001000100000000')+b[12:end]+bytes.fromhex('c00c000100010000003c0004cb007107')
 s.sendto(b,remote)
PY
python3 /run/udp.py 127.0.0.1 5454 & workers="$!"
# The real AdGuard Home binary uses a loopback fixture upstream, with no external route.
mkdir /run/agh
sed -e 's|https://cloudflare-dns.com/dns-query|127.0.0.1:5454|g' -e 's|https://unfiltered.adguard-dns.com/dns-query|127.0.0.1:5454|' "$repo/deployment/shield/AdGuardHome.yaml" >/run/agh/AdGuardHome.yaml
"$agh" -c /run/agh/AdGuardHome.yaml -w /run/agh --check-config
"$agh" -c /run/agh/AdGuardHome.yaml -w /run/agh --no-check-update & dns=$!; workers="$workers $dns"
sleep 1
for a in 203.0.113.7 10.24.8.42 169.254.169.254; do nsenter --no-fork -t "$sink" -n python3 /run/udp.py "$a" 9901 & workers="$workers $!"; done
nsenter --no-fork -t "$sink" -n python3 /run/udp.py 2001:db9::7 9901 & workers="$workers $!"
export SHIELD_ISOLATED=yes
"$gateway" & gw=$!;workers="$workers $gw"
sleep 5
wg show wg0 peers|wc -l
python3 - <<'PY'
import json
r=json.load(open('/run/shield/report/status.json'))
assert r['Rules']==800 and len(r['Sources'])==4, 'duplicate source counts'
assert r['Resolver'] and r['Filter'] and r['IPv4'] and r['IPv6'], 'Gateway readiness check failed'
PY
cat >/run/verify.py <<'PY'
import socket,sys,struct
def send(host,port,data,expect=True):
 s=socket.socket(10 if ':' in host else 2,2);s.settimeout(2)
 print("Testing",host,port,flush=True)
 try:s.sendto(data,(host,port));r=s.recv(1024)
 except OSError:
  if expect:raise
  return
 assert expect,host+' unexpected response'
 return r
def dns(domain):
 q=bytes.fromhex('998801000001000000000000')+b''.join(bytes([len(x)])+x.encode() for x in domain.split('.'))+bytes.fromhex('0000010001')
 return send('10.73.0.1',53,q)[3]&15
if len(sys.argv)>1 and sys.argv[1]=='outage':
 assert dns('ads0.example.org')==3
 assert dns('never-cached.example.org')==2
 assert send('203.0.113.7',9901,b'still-up')==b'still-up'
 print('Filter and VPN preserved during resolver outage')
elif len(sys.argv)<2:
 assert dns('example.com')==0
 assert dns('ads0.example.org')==3
 print('DNS allow and block verified')
 for flag in (1,0):
  packet=bytes([1,flag,37])
  assert send('10.73.0.1',52820,packet)==packet
 print('Peer-scoped Wi-Fi policy verified')
 for addr in ['203.0.113.7','2001:db9::7']:assert send(addr,9901,b'hello')==b'hello'
 print('Tunnel IPv4 + IPv6 verified')
 for addr in ['10.24.8.42','169.254.169.254']:send(addr,9901,b'hello',False)
 print('Private and metadata ranges unreachable')
else:send('203.0.113.7',9901,b'revoked',False)
PY
remote python3 /run/verify.py
for addr in 10.73.0.3 fd73:4c69:6665::3; do
 for port in 9901 9902; do nsenter --no-fork -t "$second" -n python3 /run/udp.py "$addr" "$port" & workers="$workers $!"; done
done
other python3 -c 'import socket;s=socket.socket(2,2);s.sendto(b"warm",("203.0.113.7",9901))'
cat >/run/mesh.py <<'PY'
import socket,sys
for addr in ['10.73.0.3','fd73:4c69:6665::3']:
 for port in [9901,9902]:
  s=socket.socket(10 if ':' in addr else 2,2)
  s.settimeout(.5)
  s.sendto(b'mesh',(addr,port))
  try: ok=s.recv(1024)==b'mesh'
  except OSError: ok=False
  assert ok==(sys.argv[1]=='lan' or (sys.argv[1]=='allow' and port==9901)),(addr,port,ok,sys.argv[1])
PY
remote python3 /run/mesh.py deny
for mode in allow revoke solo lan leave revoke; do
 python3 - "$mode" <<'PY'
import json,sys,time
p='/run/shield/control/peers.json'
state=json.load(open(p))
state['Stamp']=time.strftime('%Y-%m-%dT%H:%M:%SZ',time.gmtime())
for i,d in enumerate(state['Peers']): d['MeshOnly']=sys.argv[1]=='lan' or (sys.argv[1]=='solo' and i==0) or (sys.argv[1]=='leave' and i==1)
state['Mesh']=[{'From':'mobile','To':'desktop','Protocol':'udp','Port':9901,'Expires':int(time.time())+60}] if sys.argv[1]=='allow' else []
json.dump(state,open(p,'w'))
PY
 sleep 6
 remote python3 /run/mesh.py "$mode"
done
echo 'Dual-stack Mesh isolation, port scope and revocation verified'
# No exit relay or external network. A fake listener checks the transparent
# proxy handoff. A distinct sink detects accidental direct connections.
cat >/run/listener.py <<'PY'
import socket,sys
server=socket.socket(socket.AF_INET6 if ":" in sys.argv[1] else socket.AF_INET)
server.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
server.bind((sys.argv[1],int(sys.argv[2])))
server.listen()
while True:
 c,_=server.accept()
 with c:
  try:c.sendall(sys.argv[3].encode())
  except OSError:pass
PY
target python3 /run/listener.py 203.0.113.7 9443 direct & workers="$workers $!"
python3 /run/listener.py 10.73.0.1 9040 relay & relay=$!
target python3 /run/listener.py 2001:db9::7 9443 direct & workers="$workers $!"
python3 /run/listener.py fd73:4c69:6665::1 9040 relay & relay6=$!
workers="$workers $relay $relay6"
cat >/run/tcp.py <<'PY'
import socket,sys
try:
 with socket.create_connection((sys.argv[1],int(sys.argv[2])),2) as s:
  result=s.recv(64).decode()
except OSError:result='blocked'
assert result==sys.argv[3],(result,sys.argv)
PY
tor_policy(){
 python3 - "$1" <<'PY'
import json,sys,time,os
p='/run/shield/control/peers.json'
state=json.load(open(p))
state['Stamp']=time.strftime('%Y-%m-%dT%H:%M:%SZ',time.gmtime())
state['Peers'][0]['TorTCP']=sys.argv[1]=='on'
json.dump(state,open(p+'.next','w'))
os.replace(p+'.next',p)
PY
 sleep 6
}
sleep 1
remote python3 /run/tcp.py 203.0.113.7 9443 direct
remote python3 /run/tcp.py 2001:db9::7 9443 direct
tor_policy on
remote python3 /run/tcp.py 2001:db9::7 9443 relay
other python3 /run/tcp.py 2001:db9::7 9443 direct
remote python3 /run/tcp.py fd73:4c69:6665::1 9040 blocked
remote python3 /run/tcp.py 203.0.113.7 9443 relay
remote python3 /run/tcp.py 169.254.169.254 9443 blocked
remote python3 /run/tcp.py 10.73.0.1 9040 blocked
other python3 /run/tcp.py 203.0.113.7 9443 direct
remote python3 /run/verify.py web
kill "$relay6"
wait "$relay6" || true
remote python3 /run/tcp.py 2001:db9::7 9443 blocked
kill "$relay"
wait "$relay" || true
remote python3 /run/tcp.py 203.0.113.7 9443 blocked
tor_policy off
remote python3 /run/tcp.py 2001:db9::7 9443 direct
remote python3 /run/tcp.py 203.0.113.7 9443 direct
echo 'Per-device redirect, fail-closed forwarding and recovery verified'
kill "$dns"
wait "$dns" || true
remote python3 /run/verify.py outage
"$agh" -c /run/agh/AdGuardHome.yaml -w /run/agh --no-check-update & workers="$workers $!"
sleep 1
python3 - <<'PY'
import socket,json
for d,blocked in [('ads0.example.org',True),('example.org',False)]:
 s=socket.socket(socket.AF_UNIX);s.settimeout(2);s.connect('/run/shield/report/lookup.sock')
 s.sendall(json.dumps({'ID':'mobile','Domain':d}).encode()+b'\n')
 assert json.loads(s.recv(1024))['Blocked']==blocked
 s.close()
print('Active policy simulation verified')
PY
python3 - <<'PY'
import json
p='/run/shield/control/peers.json'
state=json.load(open(p))
import time
state['Stamp']=time.strftime('%Y-%m-%dT%H:%M:%SZ',time.gmtime())
state['Peers'][0]['WebOnly']=True
json.dump(state,open(p,'w'))
PY
sleep 6
remote python3 /run/verify.py web
echo 'Restricted network policy verified'
echo '{}' >/run/shield/control/peers.json
sleep 6
kill -0 "$gw"
test -z "$(wg show wg0 peers)"
remote python3 /run/verify.py revoke
echo 'Revocation verified'
remote ip link delete tun
remote ip route get 198.51.100.1 >/dev/null
echo 'Original namespace link retained'
