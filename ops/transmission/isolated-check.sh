#!/bin/bash
# Disposable daemon with loopback only. All test data is generated in tmpfs.
set -euo pipefail
t=$(docker run --rm -d --network none --user 61081:65532 --cap-drop ALL --security-opt no-new-privileges --read-only --tmpfs /tmp:rw,noexec,nosuid,size=24m --tmpfs /stage:rw,noexec,nosuid,size=24m,uid=61081,gid=65532 --entrypoint /bin/sh lifeos-transmission:4 -c '
set -eu
echo "{\"rpc_bind_address\":\"127.0.0.1\",\"dht_enabled\":false,\"pex_enabled\":false,\"lpd_enabled\":false,\"port_forwarding_enabled\":false,\"ratio_limit\":0,\"ratio_limit_enabled\":true,\"seed_queue_enabled\":true,\"seed_queue_size\":0,\"start_added_torrents\":false,\"umask\":\"027\"}" >/tmp/settings.json
mkdir /stage/lifeos-check-title
printf "Cinema sample" > /stage/lifeos-check-title/clip.mp4
exec transmission-daemon -f -g /tmp')
trap 'docker stop -t 3 "$t" >/dev/null || true' EXIT
pid=$(docker inspect -f '{{.State.Pid}}' "$t")
sleep 2
nsenter -t "$pid" -n -- python3 - <<'PY'
import urllib.request as ur,urllib.error as ue,hashlib,json,base64,time
sess=''
def rpc(method,args):
 global sess
 for n in range(2):
  req=ur.Request('http://127.0.0.1:9091/transmission/rpc',data=json.dumps(dict(method=method,arguments=args)).encode(),headers={'X-Transmission-Session-Id':sess,'Content-Type':'application/json'})
  try: res=ur.build_opener(ur.ProxyHandler({})).open(req,timeout=6)
  except ue.HTTPError as e:
   if e.code!=409:raise
   sess=e.headers['X-Transmission-Session-Id']
   continue
  data=json.load(res)
  assert data['result']=='success',(method,data['result'])
  return data['arguments']
 raise ValueError('No RPC')
piece=hashlib.sha1(b'Cinema sample').digest()
torrent=b'd4:infod6:lengthi13e4:name8:clip.mp412:piece lengthi16384e6:pieces20:'+piece+b'ee'
args={'metainfo':base64.b64encode(torrent).decode(),'paused':True,'download-dir':'/stage/lifeos-check-title','labels':['lifeos-check']}
id=rpc('torrent-add',args)['torrent-added']['hashString']
def job():
 return rpc('torrent-get',{'ids':[id],'fields':'hashString name labels downloadDir status error files wanted queuePosition rateDownload rateUpload percentDone metadataPercentComplete downloadLimit uploadLimit downloadLimited uploadLimited leftUntilDone haveUnchecked haveValid seedRatioMode seedRatioLimit'.split()})['torrents'][0]
def settled():
 for i in range(60):
  j=job()
  if j['status'] not in (1,2) and j['haveValid']>0:return j
  time.sleep(.25)
 return job()
initial=job()
print('Assigned label, selected files and status',initial['labels'],initial['wanted'],initial['status'])
assert initial['labels']==['lifeos-check'] and initial['wanted']==[1]
rpc('torrent-set',{'ids':[id],'files-wanted':[0],'downloadLimited':False,'uploadLimited':False,'seedRatioMode':1,'seedRatioLimit':0,'honorsSessionLimits':True})
time.sleep(1)
rpc('torrent-verify',{'ids':[id]})
j=settled()
assert j['haveValid']==13 and j['percentDone']==1 and j['haveUnchecked']==0 and j['leftUntilDone']==0,j
assert j['seedRatioMode']==1 and j['seedRatioLimit']==0 and not j['uploadLimited'] and not j['downloadLimited']
print('Verified original ready for import',j['status'],j['haveValid'],j['wanted'],type(j['wanted'][0]).__name__)
assert j['status']==0
PY
