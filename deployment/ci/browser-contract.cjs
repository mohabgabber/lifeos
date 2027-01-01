// Exercise MV3 handlers without a browser profile, network, or credentials.
const vm=require('node:vm'),fs=require('node:fs'),assert=require('node:assert/strict')
const root='backend/extension/daily/'
const manifest=JSON.parse(fs.readFileSync(root+'manifest.json'))
assert.equal(manifest.manifest_version,3)
assert.equal(manifest.incognito,'not_allowed')
assert(!manifest.permissions.includes('cookies'))
function store(){
 const data={}
 return {setAccessLevel(){},data,
   async get(k){return Object.fromEntries([k].flat().filter(x=>x in data).map(x=>[x,structuredClone(data[x])]))},
   async set(d){Object.assign(data,structuredClone(d))},async remove(k){for(const x of [k].flat())delete data[x]},
   async clear(){for(const k of Object.keys(data))delete data[k]}}
}
const event=()=>({addListener(fn){this.handler=fn}})
const local=store(),session=store(),out=[]
let tab={id:4,url:'https://www.example.net/private?q=secret',active:true},idle='active',focused=true
const captureTab={id:18}
let opened=''
const chrome={storage:{local,session},contextMenus:{onClicked:event(),removeAll(cb){cb()},create(){}},runtime:{getManifest:()=>manifest,onInstalled:event(),onStartup:event(),onMessage:event(),onMessageExternal:event(),getURL:p=>'chrome-extension://test/'+p},
permissions:{contains:async()=>true},
idle:{queryState:async()=>idle,onStateChanged:event()},alarms:{create:async()=>{},clear:async()=>{},onAlarm:event()},
tabs:{create:async()=>captureTab,update:async(id,{url})=>{opened=url},query:async(q)=>q.windowId===2?[captureTab]:[tab],onUpdated:event(),onActivated:event(),onRemoved:event()},
windows:{create:async()=>({id:2}),getLastFocused:async()=>({focused,type:'normal',id:1}),onFocusChanged:event()}}
let status=200
function worker(file){
 const sandbox=vm.createContext({chrome,URL,AbortSignal,TextEncoder,TextDecoder,crypto:require('node:crypto').webcrypto,
 fetch:async(url,r)=>{assert.equal(r.credentials,'omit');if(url.endsWith('/extension-version'))return {ok:true,json:async()=>({version:manifest.version,protocol:2,minimumProtocol:1})};assert.equal(r.redirect,'error');out.push(JSON.parse(r.body));return {ok:status===200,status,json:async()=>({groups:[]})}}})
 const run=src=>vm.runInContext(src,sandbox)
 run(fs.readFileSync(file,'utf8'))
 return run
}
async function main(){
 const legacy=worker('deployment/ci/browser-2.5.3.fixture')
 const send=msg=>new Promise(resolve=>chrome.runtime.onMessageExternal.handler(msg,{origin:'https://life.example.org',frameId:0,tab},resolve))
 const member='member',device='device',nonce='test',ticket='x'.repeat(43)
 const login={until:Date.now()+60000,nonce,device,tab:tab.id}
 await session.set({login})
 assert.equal((await send({op:'login',nonce})).device,device)
 assert.equal((await send({op:'finish',nonce,member,device,ticket})).ok,true)
 assert.equal((await send({op:'glance',member,end:Date.now()+60000})).ok,true)
 const capture=async kind=>{
   opened=''
   await chrome.contextMenus.onClicked.handler({menuItemId:kind,pageUrl:tab.url,selectionText:'private excerpt'},tab)
   assert.match(opened,/^https:\/\/life\.example\.org\/\?clip=[0-9a-f-]{36}$/)
   const nonce=new URL(opened).searchParams.get('clip')
   const receive=(member,client=captureTab)=>new Promise(resolve=>chrome.runtime.onMessageExternal.handler({op:'capture',member,nonce},{origin:'https://life.example.org',frameId:0,tab:client},resolve))
   assert.equal((await receive('someone else')).ok,false)
   assert.equal((await receive(member,tab)).ok,false)
   assert.equal((await receive(member)).kind,kind)
   assert.equal((await receive(member)).ok,false)
 }
 for(const kind of ['Project','Event','Music','Cinema','Card'])await capture(kind)
 await local.set({labels:{'example.net':'Learning'},nickname:'Fixture'})
 await session.set({sample:{at:Date.now()-1800,host:'example.net'}})
 await legacy('record()')
 status=503
 await assert.rejects(legacy('background(true)'))
 const previous=out.at(-1).samples
 assert(previous.length>0)
 await local.set({lifeOrigin:'https://life.example.org'})
 const run=worker(root+'daily.js')
 await run('ready')
 assert.equal(run("verifiedOrigin('http://wrong.example')"),'')
 assert.equal(run("verifiedOrigin('https://life.example.org:8443')"),'https://life.example.org:8443')
 assert.equal((await new Promise(resolve=>chrome.runtime.onMessageExternal.handler({op:'present'},{origin:'https://other.example.org',frameId:0,tab},resolve))).ok,false)
 const popup=msg=>new Promise(resolve=>chrome.runtime.onMessage.handler(msg,{url:chrome.runtime.getURL('picker.html')},resolve))
 const ids=[...fs.readFileSync(root+'picker.html','utf8').matchAll(/\sid="([^"]+)"/g)].map(m=>m[1])
 assert.equal(new Set(ids).size,ids.length,'duplicate popup or intervention element id')
 status=200
 await run('background(true)')
 assert.deepEqual(out.at(-1).samples,previous)
 assert.equal(local.data.labels['example.net'],'Learning')
 assert.equal(local.data.nickname,'Fixture')
 for(const kind of ['Project','Event','Assignment','Follow','Podcast','Focus','Music','Cinema','Card'])await capture(kind)
 const key=new URL(opened).searchParams.get('clip')
 const retry=msg=>new Promise(resolve=>chrome.runtime.onMessageExternal.handler({...msg,member,nonce:key},{origin:'https://life.example.org',frameId:0,tab:captureTab},resolve))
 assert.equal((await retry({op:'draft',data:{title:'private excerpt'}})).ok,true)
 assert(!JSON.stringify(local.data).includes('private excerpt'))
 await chrome.tabs.onRemoved.handler(captureTab.id)
 assert.equal((await popup({type:'retryDraft',nonce:key})).ok,true)
 assert.equal((await retry({op:'capture'})).values.title,'private excerpt')
 assert.equal((await retry({op:'draft',saved:true})).ok,true)
 assert.equal(local.data.drafts.length,0)
 assert(!JSON.stringify(out).includes('private excerpt'))
 idle='locked';assert.equal(await run('foreground()'),'');idle='active'
 focused=false;assert.equal(await run('foreground()'),'');focused=true
 const site=tab.url
 tab.url='chrome://extensions';assert.equal(await run('foreground()'),'');tab.url=site
 assert.equal(run("localClassification('University lecture')"),'Learning')
 assert.equal(run("localClassification('Lecture and trailer')"),'Other')
 assert.equal(run("localClassification('GamePlay highlights')"),'Leisure')
 const mix=run("(()=>{const r={start:0};addMix(r,{at:540000,since:0,host:'example.net',category:'Learning',mood:'Distracting'},540000,600000,'different.net',{},{},600000);return r.browser})()")
 assert.equal(mix.switches,1)
 assert.equal(mix.sustained,10)
 assert.equal(mix.categories.Learning,1)
 assert.equal(mix.labels.Distracting,1)
 assert.deepEqual(JSON.parse(JSON.stringify(mix.ranges)),[{at:540000,end:600000,category:'Learning'}])
 const ranges=run("(()=>{const r={start:0};for(const [at,category] of [[0,'Learning'],[1000,'Learning'],[2000,'Work'],[4000,'Work']])addMix(r,{at,since:at,host:'example.net',category},at,at+1000,'example.net',{},{},at+1000);return r.browser.ranges})()")
 assert.deepEqual(JSON.parse(JSON.stringify(ranges)),[{at:0,end:2000,category:'Learning'},{at:2000,end:3000,category:'Work'},{at:4000,end:5000,category:'Work'}])
 // Credit a continuous stretch once at the threshold, then only the increment.
 const streak=run("(()=>{const row={start:0}, totals=[];for(let minute=0;minute<11;minute++){const at=minute*60000;addMix(row,{at,since:0,host:'example.net'},at,at+60000,'example.net',{},{},at+60000);totals.push(row.browser.sustained)}return totals})()")
 assert.deepEqual([...streak].slice(-3),[0,10,11])
 await run('background(true)')
 assert.equal(out.at(-1).samples.length,0)
 assert.equal((await send({op:'sync',member:'other'})).state,'other')
 const beforeMismatch=out.length
 await local.set({companionBuild:{version:'3.0',protocol:3,minimumProtocol:3,at:Date.now()}})
 await assert.rejects(run('background(true)'))
 assert.equal(out.length,beforeMismatch)
 assert(local.data.ticket&&local.data.days)
 await local.remove('companionBuild')
 status=401
 await run('background(true)')
 assert(!local.data.ticket)
 assert(local.data.days)
 status=200
 assert.equal(run("spendable({id:'a',offline:8000,remaining:20000,leaseUntil:3000,reset:2000},1000,[{group:'a',start:20,end:520},{group:'b',start:5,end:750}])"),7500)
 assert.equal(run("spendable({id:'a',offline:8000,remaining:20000,leaseUntil:3000,reset:2000},2000)"),0)
 assert.equal(run("expirePass({until:8000},{offline:5000,remaining:7000,leaseUntil:3300,reset:10000},1000)"),3300)
 assert.equal(run("expirePass({emergency:true,until:3500},undefined,1000)"),3500)
 for(const limitsTicket of [undefined,'z'.repeat(43)]){
  await session.set({login})
  assert.equal((await send({op:'login',nonce:'wrong'})).ok,false)
  assert.equal((await send({op:'login',nonce})).supportsLimits,true)
  const clockTicket=limitsTicket?'c'.repeat(43):undefined
  assert.equal((await send({op:'finish',nonce,member,device,ticket,limitsTicket,clockTicket})).ok,true)
  assert.equal((await popup({type:'clock',command:'start'})).locked,true)
  const before=out.length
  await popup({type:'clock',command:'pause',version:27})
  assert.equal(out.length-before,clockTicket?1:0)
  if(clockTicket)assert.equal(out.at(-1).clock.version,27)
  assert.equal(local.data.limitsTicket,limitsTicket||'')
  assert.equal((await popup({type:'dashboard'})).locked,true)
  // Pairing flushes prior samples. Advance past that watermark even when
  // a fast runner executes successive uploads in the same millisecond.
  const start=Math.max(Date.now(),...Object.values(local.data.uploaded))
  await session.set({sample:{at:start,host:'example.net'}})
  await run(`record({at:${start+1500}}).then(()=>background(true))`)
  const list=out.at(-1).samples
  assert(list.length>0)
  assert(!JSON.stringify(out).includes('secret'))
  assert(!JSON.stringify(out).includes('/private'))
  assert.equal(out.some(x=>!!x.limits),!!limitsTicket)
  tab.incognito=true;assert.equal(await run('foreground()'),'');tab.incognito=false
  await run('pause()')
  assert.equal(local.data.enabled,false)
  assert.equal(session.data.sample,undefined)
 }
 await local.set({enabled:true,profileTicket:'p'.repeat(43),nickname:'Ignored'})
 tab.title='Calculus lecture private title'
 chrome.permissions.contains=async()=>false
 assert.equal((await popup({type:'context',enabled:true})).error,true)
 assert(!local.data.contextual)
 chrome.permissions.contains=async()=>true
 let profile={member,accountName:'Account name',choices:{}}
 run("upload=async(_ticket,body)=>{if(!body.profile)return true;globalThis.sent=JSON.stringify(body.profile);if(!globalThis.result)throw Error('offline');Object.assign(result.choices,body.profile.changes);return result}")
 assert.equal((await popup({type:'context',enabled:true})).manual,true)
 await run('syncingProfile')
 assert.equal(local.data.profileStatus,'offline')
 assert.equal(local.data.contextual,true)
 assert.equal((await popup({type:'label',host:'example.net',label:'Auto'})).label,'Learning')
 await run('syncingProfile')
 assert.equal(local.data.profilePending.titles.value,'on')
 run('globalThis.result='+JSON.stringify(profile))
 await run('requestProfile()')
 assert.equal(local.data.accountName,'Account name')
 assert.equal(local.data.nickname,undefined)
 assert.deepEqual(Object.keys(local.data.profilePending),[])
 assert(!run('sent').includes('private title'))
 assert(!JSON.stringify(session.data.sample).includes('private title'))
 tab.title='Movie trailer'
 await chrome.tabs.onUpdated.handler(tab.id,{title:tab.title},tab)
 assert.equal(session.data.sample.category,'Leisure')
 run("result.accountName='Renamed';result.choices.titles={value:'off',at:Date.now()+1};result.choices['category:example.net']={value:'Work',at:Date.now()+1}")
 await run('requestProfile()')
 assert.equal(local.data.contextual,false)
 assert.equal(local.data.labels['example.net'],'Work')
 assert.equal(local.data.accountName,'Renamed')
 run("result.member='someone else';result.accountName='Wrong account'")
 await run('requestProfile()')
 assert.equal(local.data.accountName,'Renamed')
 await popup('clear')
 assert.equal(local.data.ticket,undefined);assert.equal(local.data.days,undefined)
 assert.equal(local.data.nickname,undefined);assert.equal(session.data.sample,undefined)
 assert.equal((await popup({type:'selectServer',origin:'http://insecure.example'})).error,true)
 chrome.permissions.contains=async()=>false
 assert.equal((await popup({type:'selectServer',origin:'https://new.example:8443'})).error,true)
 chrome.permissions.contains=async()=>true
 assert.equal((await popup({type:'selectServer',origin:'https://new.example:8443'})).ok,true)
 assert.equal(local.data.lifeOrigin,'https://new.example:8443')
 assert.equal((await popup({type:'selectServer',origin:'https://different.example'})).error,true)
 assert.equal(run("matchSite([{targets:['site:example.net']}],'fakeexample.net')"),undefined)
 assert(run("matchSite([{targets:['site:example.net']}],'a.example.net')"))
}
main().catch(e=>{console.error(e);process.exitCode=1})
