// Automatic reporting sends domain totals and aggregates only. Optional title classification stays on device.
// All events take the same serialized path, including pause and account changes.
// A session is bound to one explicit origin, including its port.
let trusted = ''
function verifiedOrigin(value) {
  try {
    const url = new URL(value)
    return url.protocol === 'https:' && value === url.origin ? value : ''
  } catch {return ''}
}
const storage = chrome.storage.local
storage.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' })
const ready = storage.get(['lifeOrigin','ticket']).then(async ({lifeOrigin,ticket}) => {
  trusted = verifiedOrigin(lifeOrigin)
  // Existing installs have no origin attached to their tickets. Never
  // send those credentials to a newly selected server.
  if (!trusted && ticket) await pause()
})
let queue = ready
function serial(work) {
  const task = queue.then(work)
  queue = task.catch(() => {})
  return task
}
const protocol=2
async function compatibility(operation) {
  if(!trusted)return false
  let {companionBuild: release}=await storage.get('companionBuild')
  if(!release || !release.protocol || Date.now()-release.at>86400000){
    try{
      const response=await fetch(trusted+'/api/v1/daily/extension-version',{
        credentials:'omit',redirect:'error',cache:'no-store',signal:AbortSignal.timeout(3500),
      })
      if(response.ok){
        const meta=await response.json()
        if(/^\d+(\.\d+){1,3}$/.test(meta.version)&&Number.isInteger(meta.protocol)&&Number.isInteger(meta.minimumProtocol)){
          release={version:meta.version,minimumProtocol:meta.minimumProtocol,protocol:meta.protocol,operations:meta.operations,at:Date.now()}
          await storage.set({companionBuild:release})
        }
      }
    } catch {}
  }
  if(!release?.protocol)return true
  const range=release.operations?.[operation]||[release.minimumProtocol,release.protocol]
  return protocol>=range[0] && protocol<=range[1]
}

function localClassification(title){
  const lecture=/\b(lectures?|lesson|seminar|university|tutorial|syllabus|course|calculus|webinar|workshop|explained|masterclass)\b|محاضرة|تعلم|شرح |دورة /i.test(title)
  const entertainment=/\b(gameplay|trailer|comedy|highlights|music video|prank|vlog|official video|walkthrough)\b|أغنية|كوميديا/i.test(title)
  if(lecture===entertainment)return 'Other'
  return lecture?'Learning':'Leisure'
}
async function titlesAllowed(){
  try{return await chrome.permissions.contains({permissions:['tabs']})}
  catch{return false}
}
async function browserCategory(host,labels,contextual){
  if(!host||!contextual||Object.hasOwn(labels,host)||!await titlesAllowed())return category(host,labels)
  try{
    const [tab]=await chrome.tabs.query({active:true,lastFocusedWindow:true})
    if(!tab||tab.incognito||!tab.url||!tab.title)return category(host,labels)
    const url=new URL(tab.url)
    if(!['https:','http:'].includes(url.protocol)||url.origin===trusted||url.hostname.replace(/^www\./,'')!==host)return category(host,labels)
    const result=localClassification(tab.title)
    if(result!=='Other'||/(^|\.)(youtube|vimeo|twitch)\./.test(host))return result
  }catch{}
  return category(host,labels)
}
function addMix(row,sample,at,stop,host,labels,productivity,now){
  const mix=row.browser??={categories:{},labels:{},hours:{},switches:0,sustained:0}
  const cat=sample.category||category(sample.host,labels)
  const mood=sample.mood||productivity[sample.host]||'Neutral'
  const duration=(stop-at)/60000
  const ranges=mix.ranges??=[],last=ranges[ranges.length-1]
  if(!last||at>=last.end){
    if(last?.category===cat&&last.end===at)last.end=stop
    else if(ranges.length<2400)ranges.push({at,end:stop,category:cat})
  }
  mix.categories[cat]=(mix.categories[cat]||0)+duration
  mix.labels[mood]=(mix.labels[mood]||0)+duration
  const since=Math.max(row.start,sample.since??sample.at)
  const after=(stop-since)/60000, before=(at-since)/60000
  if(after>=10) mix.sustained+=before>=10?duration:after
  if(host&&host!==sample.host&&stop===now)mix.switches++
  if(mood==='Distracting'){
    for(let start=at;start<stop;){
      const hour=new Date(start).getHours(), end=Math.min(stop,(Math.floor(start/60000)+1)*60000)
      mix.hours[hour]=(mix.hours[hour]||0)+(end-start)/60000
      start=end
    }
  }
}

async function foreground() {
  if ((await chrome.idle.queryState(60)) !== 'active') return ''
  const w = await chrome.windows.getLastFocused()
  if (!w?.focused || w.state==='minimized' || w.incognito || w.type !== 'normal') return ''
  const [tab] = await chrome.tabs.query({ active: true, windowId: w.id })
  if (!tab?.url || tab.incognito || tab.discarded || tab.active===false) return ''
  const u = new URL(tab.url)
  if (!['https:', 'http:'].includes(u.protocol) || u.origin === trusted) return ''
  const host = u.hostname.replace(/^www\./, '')
  return host.length <= 180 &&
    host.includes('.') &&
    !host.endsWith('.local') &&
    !/^[\d.]+$/.test(host)
    ? host
    : ''
}
function midnight(ms) {
  const t = new Date(ms)
  t.setHours(0, 0, 0, 0)
  return t.getTime()
}
async function record(trace) {
  const { enabled, days = {}, labels={}, productivity={},contextual=false,uploaded={} } = await storage.get(['enabled', 'days','labels','productivity','contextual','uploaded'])
  if (!enabled || !(await storage.get('ticket')).ticket) return
  const { sample } = await chrome.storage.session.get('sample')
  const now = trace?.at??Date.now()
  if(trace&&sample?.at>now)return
  let changed = false
  const host = await (trace?.active??foreground().catch(() => ''))
  const cat=await browserCategory(host,labels,contextual)
  const mood=productivity[host]||'Neutral'
  const since=sample?.host===host&&sample.at<now&&now-sample.at<90000?(sample.since??sample.at):now
  // A missed wake / suspend must never turn into hours of inferred browsing.
  if (sample?.host && now > sample.at && now - sample.at < 90000) {
    let at = sample.at
    while (at < now) {
      const day = midnight(at)
      const next = new Date(day)
      next.setDate(next.getDate() + 1)
      // Some time zones skip midnight on the first day of daylight saving.
      next.setHours(0, 0, 0, 0)
      const stop = Math.min(next.getTime(), now)
      if (stop <= at) break
      if(!days[day]&&Object.keys(days).length>=30){
        for(const old of Object.keys(days)){
          if(+old<day-6*86400000 && uploaded[old]>=days[old].end)delete days[old]
        }
      }
      if(!days[day]&&Object.keys(days).length>=30){
        await storage.set({problem:'Queue full · reconnect before collecting more',enabled:false})
        await chrome.storage.session.remove('sample')
        return
      }
      const row = (days[day] ??= {
        start: day,
        zone: Intl.DateTimeFormat().resolvedOptions().timeZone,
        values: {},
      })
      const key = 'site:' + sample.host
      if (key in row.values || Object.keys(row.values).length < 700) {
        row.values[key] = (row.values[key] || 0) + (stop - at) / 60000
        addMix(row,sample,at,stop,host,labels,productivity,now)
        row.end = stop
        changed = true
      }
      at = stop
    }
  }
  const first = new Date(now)
  first.setDate(first.getDate() - 6)
  first.setHours(0, 0, 0, 0)
  for (const day of Object.keys(days))
    if (+day < first.getTime() && uploaded[day]>=days[day].end) {
      delete days[day]
      changed = true
    }
  if (changed) await storage.set({ days })
  await chrome.storage.session.set({ sample: { host, at: now, category:cat,mood,since } })
  if(trace?.preferences||trace&&Date.now()-now>3000)return
  if(host) reportActivity().catch(()=>{})
  await observeLimits(host, sample, now)
  if(host)await guardFocus(host,now)
}
const tick = (inactive=false) => {
  // Stamp the tab transition before waiting behind an offline upload.
  const trace={at:Date.now(),active:inactive===true?'':foreground().catch(()=>'')}
  return serial(async () => {
    await record(trace)
    await sendNow()
  })
}
chrome.tabs.onActivated.addListener(tick)
chrome.tabs.onUpdated.addListener((_id, change, tab) => {
  if (!tab.active||tab.incognito)return
  if (change.url)return tick()
  // A video or lesson can change in place with no tab navigation.
  if ('title' in change)return storage.get(['enabled','contextual']).then(p=>{
    if(p.enabled&&p.contextual)return tick()
  })
})
chrome.windows.onFocusChanged.addListener(id=>tick(id===chrome.windows.WINDOW_ID_NONE))
chrome.idle.onStateChanged.addListener(state=>tick(state!=='active'))
// The write-only ticket is never sent to a tab. Serialize disconnect and
// upload so a revoked account cannot receive a later queued snapshot.
async function upload(ticket, body) {
  if(!trusted || !ticket || (await storage.get('ticket')).ticket!==ticket) throw Error('Pair this browser first')
  const operation=body.profile?'profile':body.dashboard?'dashboard':body.clock?'clock':body.limits?'limits':body.reminder?'reminder':'upload'
  const {companionBuild}=await storage.get('companionBuild')
  if(!body.revoke && companionBuild?.protocol && !await compatibility(operation)) {
    const error=Error('Update required · unsent activity remains on this device')
    error.upgrade=true
    throw error
  }
  const response = await fetch(trusted + '/api/v1/daily/device-import', {
    method: 'POST',
    credentials: 'omit',
    redirect: 'error',
    cache: 'no-store',
    signal: AbortSignal.timeout(body.profile?6000:15000),
    headers: {
      'Content-Type': 'application/json',
      'X-Ledger': '1',
      Authorization: 'Device ' + ticket,
    },
    body: JSON.stringify(body),
  })
  if ([401, 403, 423].includes(response.status)) {
    if(body.profile)return {locked:true}
    if(body.dashboard){await storage.remove('dashboardTicket');return {locked:true}}
    if(body.clock){await storage.remove('clockTicket');return {locked:true}}
    if(body.reminder){
      if((await storage.get('ticket')).ticket===ticket)await storage.remove('reminders')
      return false
    }
    if(body.limits){
      await storage.remove('limitsTicket')
      return false
    }
    await pause()
    await storage.remove(['ticket','clockTicket','dashboardTicket','limitsTicket','reminderTicket','focusRule','lastSync'])
    await chrome.storage.session.clear()
    return false
  }
  if(response.status===426||response.status===409){
    const error=Error('Update required · unsent activity remains on this device')
    error.upgrade=true
    throw error
  }
  if (!response.ok) throw Error('Sync unavailable')
  if (body.profile || body.limits || body.reminder || body.clock || body.dashboard) return response.json()
  return true
}
async function background(force = false) {
  const {
    enabled,
    member,
    device,
    ticket,
    lastSync = 0,
    days = {},
    uploaded = {},
  } = await storage.get(['enabled', 'member', 'device', 'ticket', 'lastSync', 'days', 'uploaded'])
  if (!enabled || !member || !ticket || !device || (!force && Date.now() - lastSync < 20000)) return
  const all = Object.values(days).filter((d) => d.end)
  const samples = all
    .filter((d) => d.end > (uploaded[d.start] || 0))
    .map((d) => ({
      external: 'chrome/' + device + '/' + d.start,
      entry: {
        ...d,
        kind: 'browser',
        source: 'Chrome',
        title: 'Browsing time',
      },
    }))
  if (!samples.length && !force) return
  // Bound uploads after several days offline. Replaying an accepted batch
  // is safe because the external key is stable for each device and day.
  for(let offset=0;offset<samples.length;offset+=3){
    if(!await upload(ticket,{samples:samples.slice(offset,offset+3)}))return
  }
  if (samples.length || await upload(ticket, { samples })) {
    await storage.set({
      lastSync: Date.now(),
      uploaded: Object.fromEntries(all.map((d) => [d.start, d.end])),
    })
  }
}
async function revoke() {
  const { ticket } = await storage.get('ticket')
  if (ticket) await upload(ticket, { revoke: true })
  await storage.remove(['ticket', 'uploaded', 'lastSync'])
}

// Local changes are durable before a network request starts. Keep network
// latency off the UI queue and merge edits made during an outstanding request.
let syncingProfile,profileAgain=false
function requestProfile(force=true){
  if(syncingProfile){
    profileAgain=profileAgain||force
    return syncingProfile
  }
  syncingProfile=syncProfile(force).catch(()=>{}).finally(()=>{
    syncingProfile=null
    if(profileAgain){profileAgain=false;return requestProfile()}
  })
  return syncingProfile
}
async function syncProfile(force){
  const keys=['member','ticket','profileTicket','profilePending','profileMigrated','labels','contextual','productivity','profileAt','enabled']
  const p=await storage.get(keys)
  if(!p.member||!p.ticket||!p.profileTicket)return
  if(!force&&(!p.enabled||!Object.keys(p.profilePending||{}).length&&Date.now()-(p.profileAt||0)<300000))return
  const changes={}
  if(!p.profileMigrated){
    if(typeof p.contextual==='boolean')changes.titles={at:1,value:p.contextual?'on':'off'}
    for(const [field,map] of [['category',p.labels],['productivity',p.productivity]]){
      for(const [host,value] of Object.entries(map||{}))changes[field+':'+host]={value,at:1}
    }
  }
  Object.assign(changes,p.profilePending)
  let result
  try{
    result=await upload(p.ticket,{profile:{ticket:p.profileTicket,member:p.member,changes}})
  }catch{}
  return serial(async()=>{
    const current=await storage.get(keys)
    if(p.member!==current.member||p.ticket!==current.ticket||p.profileTicket!==current.profileTicket)return
    if(result?.locked){
      await storage.remove(['profileTicket','accountName'])
      await storage.set({profileStatus:'reconnect'})
      return
    }
    if(result?.member!==p.member||!result.choices||typeof result.accountName!=='string'){
      await storage.set({profileStatus:'offline'})
      return
    }
    const pending=current.profilePending||{}
    for(const [key,edit] of Object.entries(pending)){
      if(edit.at===changes[key]?.at&&edit.value===changes[key].value&&result.choices[key]?.at>=edit.at)delete pending[key]
    }
    const combined={...result.choices,...pending},labels={},productivity={}
    for(const [key,{value}] of Object.entries(combined)){
      const [field,host]=key.split(':')
      if(field==='category'&&host&&value!=='Auto')labels[host]=value
      if(field==='productivity'&&host&&value!=='Neutral')productivity[host]=value
    }
    const contextual=combined.titles?.value==='on'
    const changed=contextual!==current.contextual||JSON.stringify(labels)!==JSON.stringify(current.labels)||JSON.stringify(productivity)!==JSON.stringify(current.productivity)
    await storage.set({labels,productivity,contextual,profileMigrated:true,profilePending:pending,accountName:result.accountName,
      profileOffset:Number.isFinite(result.now)?result.now-Date.now():0,
      profileAt:Date.now(),profileStatus:Object.keys(pending).length?'pending':'synced'})
    await storage.remove('nickname')
    if(changed&&current.enabled)await record({at:Date.now(),preferences:true})
  })
}
async function start() {
  await compatibility('upload')
  await storage.set({ enabled: true, problem: '' })
  await chrome.alarms.create('sample', { periodInMinutes: 1 })
  if((await storage.get('profileTicket')).profileTicket)requestProfile()
  const {days={}}=await storage.get('days')
  if(Object.keys(days).length>=30)await sendNow(true)
  await record()
  await sendNow(true)
}
async function sendNow(force = false) {
  try {
    await background(force)
    const { ticket } = await storage.get('ticket')
    if (ticket) await storage.set({ problem: '' })
  } catch(e) {
    await storage.set({ problem: e.upgrade?e.message:'Offline · retrying automatically' })
  }
}
async function pause() {
  await storage.set({ enabled: false })
  await forgetReminder()
  await chrome.alarms.clear('sample')
  await chrome.storage.session.remove(['sample', 'login'])
  await chrome.storage.session.remove(['limits','allowed','limitsAt','glance','focusAllow'])
  await storage.remove('focusRule')
  await chrome.alarms.clear('limit-end')
  await chrome.alarms.clear('focus-end')
}
async function signIn() {
  if(!trusted)return
  const nonce = crypto.randomUUID()
  const { device } = await storage.get('device')
  // The tab ID and nonce must both match, even if a link is copied elsewhere.
  const tab = await chrome.tabs.create({ url: 'about:blank' })
  await chrome.storage.session.set({
    login: {
      nonce,
      tab: tab.id,
      device: device || crypto.randomUUID(),
      until: Date.now() + 600000,
    },
  })
  await chrome.tabs.update(tab.id, {
    url: trusted + '/#daily-connect/' + nonce,
  })
}
chrome.runtime.onInstalled.addListener(({ reason }) =>
  serial(async () => {
    const { enabled, ticket } = await storage.get(['enabled', 'ticket'])
    if (!trusted)return
    if (reason === 'install' || (reason === 'update' && enabled && !ticket)) await signIn()
    else if (trusted && enabled && ticket) await start()
  }),
)
chrome.runtime.onStartup.addListener(() =>
  serial(async () => {
    const { enabled, ticket } = await storage.get(['enabled', 'ticket'])
    if (trusted && enabled && ticket) await start()
  }),
)
chrome.alarms.onAlarm.addListener((alarm) => {
  if(alarm.name==='sample')requestProfile(false)
  if (alarm.name==='limit-end'||alarm.name==='focus-end') tick()
  if (alarm.name === 'sample') tick()
})
chrome.runtime.onMessage.addListener((msg, from, reply) => {
  if (from.url===chrome.runtime.getURL('picker.html')+'#pause' && from.tab?.id && !from.tab.incognito) {
    serial(()=>intervention(from.tab.id,msg)).then(reply,()=>reply({error:true}))
    return true
  }
  if (from.url !== chrome.runtime.getURL('picker.html')) return
  if(msg==='cachedOverview'){
    storage.get(['ticket','member','days','accountName','enabled']).then(({ticket,member,days,accountName,enabled})=>{
      if(!ticket||!member)return reply(null)
      const values=days?.[midnight(Date.now())]?.values||{}
      reply({enabled,accountName,minutes:Object.values(values).reduce((a,b)=>a+b,0)})
    },()=>reply(null))
    return true
  }
  serial(async () => {
    if(msg?.type==='selectServer'){
      const origin=verifiedOrigin(msg.origin)
      if(!origin || trusted && trusted!==origin)return {error:true}
      const pattern='https://'+new URL(origin).hostname+'/*'
      if(!await chrome.permissions.contains({origins:[pattern]}))return {error:true}
      if(!trusted){
        const {ticket,member}=await storage.get(['ticket','member'])
        if((ticket||member)&&!msg.reset)return {legacy:true}
        await storage.clear()
        await chrome.storage.session.clear()
        await storage.set({lifeOrigin:origin})
        trusted=origin
      }
      await signIn()
      return {ok:true}
    }
    if(msg?.type==='dashboard'){
      const {ticket,enabled,dashboardTicket}=await storage.get(['ticket','enabled','dashboardTicket'])
      if(!enabled||!ticket||!dashboardTicket)return {locked:true}
      const data=await upload(ticket,{dashboard:{ticket:dashboardTicket,disconnect:!!msg.disconnect}})
      if(msg.disconnect)await storage.remove('dashboardTicket')
      return data
    }
    if(msg?.type==='clock'){
      const {ticket,enabled,clockTicket}=await storage.get(['ticket','enabled','clockTicket'])
      if(!enabled||!ticket||!clockTicket||!['','pause','resume','finish','disconnect'].includes(msg.command))return {locked:true}
      const result=await upload(ticket,{clock:{ticket:clockTicket,command:msg.command,version:msg.version||0}})
      if(msg.command==='disconnect')await storage.remove('clockTicket')
      const {focusRule}=await storage.get('focusRule')
      if(focusRule)await updateFocusClock(result,focusRule)
      return result
    }
    if(msg==='status')compatibility('upload').catch(()=>{})
    if(msg?.type==='endPass')await record()
    if(msg?.type==='retryDraft'||msg?.type==='discardDraft'){
      const {ticket,member,drafts=[]}=await storage.get(['ticket','member','drafts'])
      const draft=drafts.find(x=>x.nonce===msg.nonce&&x.member===member)
      if(!ticket||!member||!draft)return {error:true}
      if(msg.type==='discardDraft'){
        await storage.set({drafts:drafts.filter(x=>x!==draft)})
        return {ok:true}
      }
      const viewer=await chrome.windows.create({type:'popup',width:520,height:680,url:'about:blank'})
      const [dest]=await chrome.tabs.query({windowId:viewer.id})
      await chrome.storage.session.set({['capture-'+dest.id]:{nonce:draft.nonce,member,kind:draft.kind,retry:true,until:Date.now()+120000}})
      await chrome.tabs.update(dest.id,{url:trusted+'/?clip='+draft.nonce})
      return {ok:true}
    }
    if(msg?.type==='capture'&&Object.hasOwn(commands,msg.kind)){
      const [tab]=await chrome.tabs.query({active:true,currentWindow:true})
      return await openCapture({menuItemId:msg.kind,pageUrl:tab?.url},tab) || {error:true}
    }
    if (msg === 'clear') {
      await pause()
      let revoked=true
      try{await revoke()}catch{revoked=false}
      await storage.clear()
      await chrome.storage.session.clear()
      const old=trusted
      trusted=''
      if(old)try{await chrome.permissions.remove({origins:['https://'+new URL(old).hostname+'/*']})}catch{}
      if(!revoked)return {disconnected:true}
    }
    if (msg === 'pause') {try{await record()}finally{await pause()}}
    if (msg === 'login') await signIn()
    if (msg === 'resume' && (await storage.get('ticket')).ticket) await start()
    if (msg === 'retry') {
      await record()
      await sendNow(true)
    }
    const { enabled, member, ticket, lastSync, problem } = await storage.get([
      'enabled',
      'member',
      'ticket',
      'lastSync',
      'problem',
    ])
    const { glance } = await chrome.storage.session.get('glance')
    const {days={},labels={},productivity={},uploaded={},contextual,profileTicket,accountName,profileStatus,profilePending={},profileOffset=0}=await storage.get(['days','labels','productivity','uploaded','contextual','profileTicket','accountName','profileStatus','profilePending','profileOffset'])
    let localContext=!!contextual
    const host=await foreground().catch(()=>'')
    let pass=''
    if(enabled&&ticket&&member&&host&&(await storage.get('limitsTicket')).limitsTicket){
      const session=chrome.storage.session
      const {limits=[],allowed={}}=await session.get(['limits','allowed'])
      const group=matchSite(limits,host)
      const current=group&&allowed[group.id]
      const now=Date.now()
      if(current?.until>now&&current.stamp){
        if(msg?.type==='endPass'&&msg.stamp===current.stamp){
          delete allowed[group.id]
          await session.set({allowed})
          await refreshLimits([eventRow(group,host,now,now,'leave')]).catch(()=>{})
          await observeLimits(host,null,now)
        }else pass=current.stamp
      }
    }
    const canClassify=await titlesAllowed()
    const setting=['context','label','productivity'].includes(msg?.type)
    if(setting){
      if(!member||!ticket)return {error:true,reason:'Sign in to save your preferences.'}
      let key,value
      if(msg.type==='context'&&typeof msg.enabled==='boolean'){
        if(msg.enabled&&!canClassify)return {error:true,reason:'Allow tab access in the browser extension settings to use page titles.'}
        localContext=msg.enabled
        key='titles';value=localContext?'on':'off'
      }else if(host&&msg.host===host&&msg.type==='label'&&['Auto','Work','Learning','Social','Leisure','Other'].includes(msg.label)){
        key='category:'+host;value=msg.label
        if(value==='Auto')delete labels[host];else labels[host]=value
      }else if(host&&msg.host===host&&msg.type==='productivity'&&['Neutral','Productive','Distracting'].includes(msg.value)){
        key='productivity:'+host;value=msg.value
        productivity[host]=value
      }else return {error:true,reason:'The active site changed. Reopen the popup to try again.'}
      profilePending[key]={value,at:Math.max(Date.now()+profileOffset,(profilePending[key]?.at||0)+1)}
      await storage.set({contextual:localContext,labels,productivity,profilePending,profileStatus:'pending'})
      if(enabled)await record({at:Date.now(),active:host,preferences:true}).catch(()=>{})
    }
    if(setting||msg==='status'||msg==='retry')requestProfile()
    const values=member &&ticket ? days[midnight(Date.now())]?.values||{} : {}
    const buckets={}
    for(const [site,minutes] of Object.entries(values)){
      const group=category(site.slice(5),labels)
      buckets[group]=(buckets[group]||0)+minutes
    }
    const today=days[midnight(Date.now())]
    const stored=today?.browser?.categories
    const inferred=await browserCategory(host,labels,enabled&&localContext)
    return {
      accountName:member&&ticket?accountName||'':'',canClassify,
      profileStatus:!profileTicket?'reconnect':setting?'pending':profileStatus,manual:Object.hasOwn(labels,host),
      drafts:member&&ticket?((await storage.get('drafts')).drafts||[]).filter(d=>d.member===member).map(({nonce,kind})=>({nonce,kind})):[],
      productivity:productivity[host]||'Neutral',contextual:localContext,
      dashboard:!!ticket&&enabled&&!!(await storage.get('dashboardTicket')).dashboardTicket,
      pending:Object.values(days).filter(d=>d.end>(uploaded[d.start]||0)).length,
      host:member&&ticket?host:'',label:inferred,minutes:values['site:'+host]||0,buckets:ticket&&stored&&Math.abs(Object.values(stored).reduce((a,b)=>a+b,0)-Object.values(values).reduce((a,b)=>a+b,0))<.001?stored:buckets,
      glance:
        enabled && member && glance?.member === member && glance.until > Date.now() ? glance : null,
      enabled,
      paired: !!member,
      connected: !!ticket,
      pass,
      timer:!!ticket&&enabled&&!!(await storage.get('clockTicket')).clockTicket,
      reminders: !!ticket && (await storage.get('reminders')).reminders===true,
      lastSync,
      problem,
    }
  }).then(reply, () => reply({ error: true }))
  return true
})
chrome.runtime.onMessageExternal.addListener((msg, from, reply) => {
  if (from.frameId !== 0 || !from.tab || from.tab.incognito || !msg)
    return
  serial(async () => {
    if(!trusted || from.origin!==trusted)return {ok:false}
    const { member, enabled, ticket, lastSync } = await storage.get([
      'member',
      'enabled',
      'ticket',
      'lastSync',
    ])
    if (msg.op === 'present') return { paired: !!(ticket && member && enabled),version:chrome.runtime.getManifest().version }
    if (msg.op === 'glance' && member && member === msg.member && enabled && ticket) {
      if(msg.focus && Number.isFinite(msg.end)){
        if(msg.end>Date.now()&&msg.end<Date.now()+181*60000&&Array.isArray(msg.focus.hosts)){
          const hosts=msg.focus.hosts.filter(h=>/^[a-z0-9-]+(\.[a-z0-9-]+)+$/.test(h)&&!trusted.includes(h)).slice(0,20)
          if(hosts.length){
            await storage.set({focusRule:{member,hosts,goal:String(msg.focus.goal||'Focus').slice(0,100),end:msg.end,at:Date.now()}})
            await chrome.alarms.create('focus-end',{when:msg.end})
          }
        }else await storage.remove('focusRule')
      }
      const allowances = Object.fromEntries(
        Object.entries(msg.allowances || {})
          .filter(([k, n]) => /^site:[a-z0-9.-]{1,180}$/i.test(k) && Number.isFinite(n) && n >= 0)
          .slice(0, 400),
      )
      await chrome.storage.session.set({
        glance: {
          member,
          until: Date.now() + 150000,
          end: Number(msg.end) || 0,
          allowances,
        },
      })
      return { ok: true }
    }
    if (msg.op === 'draft' && member && member === msg.member && ticket) {
      const key='editor-'+from.tab.id,editor=(await chrome.storage.session.get(key))[key]
      if(!editor||editor.member!==member||editor.nonce!==msg.nonce||editor.until<Date.now())return {ok:false}
      const {drafts=[]}=await storage.get('drafts')
      const keep=drafts.filter(d=>d.nonce!==msg.nonce)
      if(msg.saved){
        await storage.set({drafts:keep})
        await chrome.storage.session.remove(key)
        return {ok:true}
      }
      if(keep.length>=20||!msg.data||JSON.stringify(msg.data).length>16000)return {ok:false}
      const draft={nonce:msg.nonce,kind:editor.kind,member}
      const secret=await draftSecret(ticket,draft)
      const iv=crypto.getRandomValues(new Uint8Array(12))
      const sealed=await crypto.subtle.encrypt({name:'AES-GCM',iv},secret,new TextEncoder().encode(JSON.stringify(msg.data)))
      await storage.set({drafts:[...keep,{...draft,iv:[...iv],box:Array.from(new Uint8Array(sealed))}]})
      return {ok:true}
    }
    if (msg.op === 'capture' && member && member === msg.member && ticket) {
      const key = 'capture-' + from.tab.id,
        clip = (await chrome.storage.session.get(key))[key]
      if (clip?.nonce !== msg.nonce || clip?.until < Date.now() || clip?.member !== member)
        return { ok: false }
      await chrome.storage.session.remove(key)
      if(['Project','Card','Event','Assignment'].includes(clip.kind)){
        await chrome.storage.session.set({['editor-'+from.tab.id]:{member,nonce:clip.nonce,kind:clip.kind,until:Date.now()+3600000}})
        if(clip.retry){
          const {drafts=[]}=await storage.get('drafts')
          const draft=drafts.find(d=>d.nonce===clip.nonce&&d.member===member)
          if(!draft)return {ok:false}
          const bytes=await crypto.subtle.decrypt({name:'AES-GCM',iv:new Uint8Array(draft.iv)},await draftSecret(ticket,draft),new Uint8Array(draft.box))
          clip.values=JSON.parse(new TextDecoder().decode(bytes))
        }
      }
      return {...clip,device:(await storage.get('device')).device}
    }
    if (msg.op === 'sync') {
      if (member && member !== msg.member) return { state: 'other' }
      return {
        state: ticket ? (enabled ? 'ready' : 'paused') : 'unpaired',
        direct: true,
        lastSync,
      }
    }
    const { login } = await chrome.storage.session.get('login')
    if (
      !login ||
      login.until < Date.now() ||
      login.tab !== from.tab.id ||
      login.nonce !== msg.nonce
    )
      return { ok: false }
    if (msg.op === 'login') return { device: login.device, member: member || '', supportsProfile:true,supportsLimits:true, supportsReminders:true,supportsClock:true,supportsDashboard:true }
    if (
      msg.op !== 'finish' ||
      msg.device !== login.device ||
      !msg.member ||
      typeof msg.member !== 'string' ||
      (member && member !== msg.member) ||
      !/^[a-zA-Z0-9_-]{43}$/.test(msg.ticket || '')
    )
      return { ok: false }
    await forgetReminder()
    await chrome.storage.session.remove(['login', 'sample'])
    // Never attribute pre-login, unpaired activity to the next person using the browser.
    if (!member) {
      const { days } = await storage.get('days')
      if (days) await storage.set({ unassigned: days })
      await storage.remove('days')
    }
    await chrome.storage.session.remove(['allowed','limits','limitsAt'])
    await storage.remove('nickname')
    await storage.set({
      profileTicket:msg.profileTicket||'',
      accountName:msg.accountName||'',
      profileStatus:msg.profileTicket?'pending':'reconnect',
      member: msg.member,
      limitsTicket:msg.limitsTicket||'',
      device: login.device,
      ticket: msg.ticket,
      reminders: msg.reminders===true && !!msg.reminderTicket,
      reminderTicket:msg.reminderTicket||'',
      clockTicket:msg.clockTicket||'',
      dashboardTicket:msg.dashboardTicket||'',
      uploaded: {},
      lastSync: 0,
    })
    await start()
    return { ok: true }
  }).then(reply, () => reply({ ok: false }))
  return true
})
// A user gesture is required. No text, titles or page URLs are included in usage reports.
const commands = {
  Card: 'Make an Academy flashcard',
  Project: 'Create a project task',
  Event: 'Schedule in Daily',
  Podcast: 'Add podcast feed',
  Follow: 'Subscribe to podcast with alerts',
  Assignment: 'Add a Work Lab assignment reference',
  Focus: 'Focus in Daily',
  Music: 'Import audio in Music',
  Cinema: 'Import video in Cinema',
}
if (chrome.contextMenus) {
  chrome.runtime.onInstalled.addListener(() => {
    chrome.contextMenus.removeAll(() => {
      for (const [id, title] of Object.entries(commands))
        chrome.contextMenus.create({
          id,
          title,
          contexts: id==='Music'?['audio','link','page']:id==='Cinema'?['video','link','page']:['Podcast','Follow'].includes(id)?['page','link']:['page','link','selection'],
          documentUrlPatterns: ['http://*/*', 'https://*/*'],
        })
    })
  })
  chrome.contextMenus.onClicked.addListener((info, tab) =>serial(()=>openCapture(info,tab)))
  chrome.tabs.onRemoved.addListener((id) => chrome.storage.session.remove(['capture-' + id,'gate-'+id,'editor-'+id]))
}
async function draftSecret(ticket,{member,kind,nonce}){
  if(!ticket)throw Error('Sign in first')
  const {draftSeed}=await storage.get('draftSeed')
  const seed=draftSeed||crypto.randomUUID()+crypto.randomUUID()
  if(!draftSeed)await storage.set({draftSeed:seed})
  const bytes=new TextEncoder().encode(['capture-retry-v1',seed,member,kind,nonce].join('|'))
  return crypto.subtle.importKey('raw',await crypto.subtle.digest('SHA-256',bytes),'AES-GCM',false,['encrypt','decrypt'])
}
async function openCapture(info,tab) {
      if (!tab || tab.incognito || !Object.hasOwn(commands, info.menuItemId)) return
      const { member, ticket } = await storage.get(['member', 'ticket'])
      if (!member || !ticket) {
        await signIn()
        return
      }
      if(!await compatibility('capture'))return {update:true}
      const url = new URL(info.menuItemId==='Focus'?trusted:info.linkUrl || info.srcUrl || info.pageUrl)
      if (
        !['https:', 'http:'].includes(url.protocol) ||
        url.username ||
        url.password ||
        info.menuItemId!=='Focus' && (url.origin === trusted||url.href.length>4096)
      )
        return
      const nonce = crypto.randomUUID()
      const viewer=await chrome.windows.create({type:'popup',width:520,height:680,url:'about:blank'})
      const [dest]=await chrome.tabs.query({windowId:viewer.id})
      await chrome.storage.session.set({
        ['capture-' + dest.id]: {
          member,
          nonce,
          until: Date.now() + 120000,
          kind: info.menuItemId,
          url: info.menuItemId==='Focus'?'':url.href,
          title: info.menuItemId==='Focus'?'':(tab.title || url.hostname).slice(0, 100),
          text: ['Project','Event','Card','Assignment'].includes(info.menuItemId)?(info.selectionText || '').slice(0, 3000):'',
        },
      })
      await chrome.tabs.update(dest.id, {
        url: trusted + '/?clip=' + nonce,
      })
      return {ok:true}
}

function category(host, labels){
  if(Object.hasOwn(labels,host))return labels[host]
  if(/(^|\.)(instagram|tiktok|facebook|reddit|x)\.com$/.test(host))return 'Social'
  if(/(^|\.)(youtube|netflix|spotify|twitch)\./.test(host))return 'Leisure'
  if(/(^|\.)(edx|coursera|khanacademy|udemy|wikipedia)\./.test(host)||host.endsWith('.edu'))return 'Learning'
  if(/(^|\.)(github|gitlab|slack|atlassian|office)\./.test(host))return 'Work'
  return 'Other'
}

const matchSite=(groups,host)=>groups.find(g=>g.targets?.some(t=>t==='site:'+host||t.startsWith('site:')&&host.endsWith('.'+t.slice(5))))
function eventRow(group,host,start,end,event=''){
  const target=group.targets.find(t=>t==='site:'+host||t.startsWith('site:')&&host.endsWith('.'+t.slice(5)))
  return {id:crypto.randomUUID(),group:group.id,target,start,end,event,challenge:group.intervention==='Academy'?'':group.intervention}
}
// Overlapping foreground intervals are reconciled server-side. Before
// reconnect only the still-live balance held for this browser can be spent.
function spendable(group,now,pending=[]){
  if(!group||!(group.leaseUntil>now)||!(group.reset>now))return 0
  let amount=Math.min(group.remaining||0,group.offline||0)
  for(const row of pending)if(row.group===group.id&&!row.event)amount-=Math.max(0,row.end-row.start)
  return Math.max(0,amount)
}
function expirePass(pass,group,now){
  const balance=pass.emergency?pass.until-now:spendable(group,now)
  return Math.min(pass.until,now+balance,pass.emergency?Infinity:group.leaseUntil||0)
}
async function refreshLimits(rows=[],reserve=''){
  const {ticket,limitsTicket,pendingLimits=[]}=await storage.get(['ticket','limitsTicket','pendingLimits'])
  if(!limitsTicket||!ticket)return []
  const pending=pendingLimits.concat(rows).filter(row=>row.start>=Date.now()-7*86400000)
  if(pending.length>5000){await pause();await storage.set({problem:'Site queue full · reconnect to resume'});return []}
  if(rows.length)await storage.set({pendingLimits:pending})
  const intervals=pending.slice(0,100)
  const result=await upload(ticket,{limitsTicket,limits:{intervals,group:reserve,reserve:!!reserve}})
  if(!result||!Array.isArray(result.groups)){
    await chrome.storage.session.remove(['limits','allowed'])
    return []
  }
  const left=pending.slice(intervals.length)
  await storage.set({pendingLimits:left})
  for(const group of result.groups)group.offline=spendable(group,Date.now(),left)
  await chrome.storage.session.set({limits:result.groups, limitsAt:Date.now()})
  return result.groups
}
async function observeLimits(host,sample,now){
  if(!(await storage.get('limitsTicket')).limitsTicket)return
  const session=chrome.storage.session
  const {limits=[],limitsAt=0,allowed={}}=await session.get(['limits','limitsAt','allowed'])
  const before=sample?.host&&matchSite(limits,sample.host)
  const events=[]
  if(now<limitsAt||sample?.at>now){
    for(const k of Object.keys(allowed))delete allowed[k]
    for(const rule of limits)rule.offline=0
    await session.set({limits,allowed})
  }
  if(before&&sample.at<now&&now-sample.at<90000){
    const previous=allowed[before.id]
    const spent=previous&&!previous.emergency?Math.max(0,Math.min(now,before.reset,expirePass(previous,before,sample.at))-sample.at):0
    if(spent>0){
      events.push(eventRow(before,sample.host,sample.at,sample.at+spent))
      before.remaining=Math.max(0,before.remaining-spent)
      before.offline=Math.max(0,(before.offline||0)-spent)
    }
    if(allowed[before.id]&&allowed[before.id].until<=now){
      events.push(eventRow(before,sample.host,now,now,'exit'))
      delete allowed[before.id]
    }
  }
  let rules=limits
  const active=matchSite(limits,host)
  const renew=active&&allowed[active.id]&&!allowed[active.id].emergency?active.id:''
  if(events.length||now-limitsAt>60000||now<limitsAt){
    try{rules=await refreshLimits(events,renew)}catch{
      await session.set({limits,allowed})
    }
  }
  await session.set({allowed})
  if(!host)return
  const group=matchSite(rules,host)
  if(!group||group.needsDaily||group.rule==='Allowed')return
  const pass=allowed[group.id]
  if(pass?.until>now&&(pass.emergency||spendable(group,now)>0&&(!group.blocked||group.blocked==='Open limit reached'))){
    const until=expirePass(pass,group,now)
    if(until>now){
      if(pass.until-now<=60000&&!pass.warned){
        pass.warned=true
        await session.set({allowed})
        if(chrome.notifications&&await chrome.permissions?.contains({permissions:['notifications']})&&
           (await storage.get('reminders')).reminders===true)
          await chrome.notifications.create('limit-minute',{type:'basic',iconUrl:'lifeos.png',
            title:'LifeOS · Daily',message:'One minute or less left in this site session.'}).catch(()=>{})
      }
      await chrome.alarms.create('limit-end',{when:Math.min(until,now+30000)})
      return
    }
  }
  const [tab]=await chrome.tabs.query({active:true,lastFocusedWindow:true})
  if(!tab?.url||tab.incognito||new URL(tab.url).hostname.replace(/^www\./,'')!==host)return
  if(await foreground().catch(()=>'')!==host)return
  const key='gate-'+tab.id
  const gate={url:tab.url,host,group,at:Date.now()}
  if(group.intervention==='Arithmetic'&&!group.blocked){
    const {mathLevel=0}=await storage.get('mathLevel')
    gate.problem=dailyArithmetic(mathLevel)
  }
  await session.set({[key]:gate,sample:{host:'',at:now}})
  await chrome.tabs.update(tab.id,{url:chrome.runtime.getURL('picker.html')+'#pause'})
  await refreshLimits([eventRow(group,host,now,now,'attempt')]).catch(()=>{})
}
async function updateFocusClock(data,rule){
  if(data?.phase==='focus' && !data.pausedAt && data.end>Date.now()){
    const end=Math.min(rule.end,data.end)
    await storage.set({focusRule:{...rule,end}})
  }else if(!data?.locked)await storage.remove('focusRule')
}
async function guardFocus(host,now){
  const {focusRule:rule,member,ticket,clockTicket}=await storage.get(['focusRule','member','ticket','clockTicket'])
  if(!rule||rule.member!==member||!ticket)return
  if(rule.end<=now || now<rule.at || rule.end-now>181*60000){
    await storage.remove('focusRule');return
  }
  if(!rule.hosts.some(h=>host===h||host.endsWith('.'+h)))return
  const session=chrome.storage.session
  const {focusAllow,focusPing}=await session.get(['focusAllow','focusPing'])
  if(focusAllow?.at===rule.at&&focusAllow.host===host&&focusAllow.until>now)return
  if(clockTicket&&(!focusPing||now-focusPing>30000)){
    await session.set({focusPing:now})
    try{
      const data=await upload(ticket,{clock:{ticket:clockTicket}})
      await updateFocusClock(data,rule)
      if(!(await storage.get('focusRule')).focusRule)return
    }catch{}
  }
  const [tab]=await chrome.tabs.query({active:true,lastFocusedWindow:true})
  if(!tab?.url||tab.incognito||new URL(tab.url).hostname.replace(/^www\./,'')!==host)return
  await session.set({['gate-'+tab.id]:{url:tab.url,host,at:now,focus:rule.at},sample:{host:'',at:now}})
  await chrome.tabs.update(tab.id,{url:chrome.runtime.getURL('picker.html')+'#pause'})
}
function dailyArithmetic(level,random=Math.random){
  const limit=5+Math.floor(Math.max(0,Math.min(6,level))/2)
  const n=count=>Math.floor(random()*count)
  const a=limit+1+n(4),b=2+n(limit-1),pick=1+n(limit-1)
  const c=pick>=b?pick+1:pick
  return random()<.5
    ? {prompt:a+' + '+b+' − '+c,answer:String(a+b-c)}
    : {prompt:a+' − '+b+' + '+c,answer:String(a-b+c)}
}
async function intervention(id,msg){
  const session=chrome.storage.session,key='gate-'+id
  const {[key]:gate,allowed={}}=await session.get([key,'allowed'])
  if(!gate)return {error:true}
  if(gate.focus){
    const {focusRule:rule,member,enabled}=await storage.get(['focusRule','member','enabled'])
    const live=!!(enabled&&rule?.member===member&&rule?.at===gate.focus&&rule.end>Date.now())
    if(msg==='read')return {focus:true,host:gate.host,goal:live?rule.goal:'Focus ended',end:live?rule.end:0}
    if(msg==='leave'){await chrome.tabs.remove(id);return {ok:true}}
    if(msg!=='override')return {error:true}
    if(live){
      const until=Math.min(rule.end,Date.now()+120000)
      await session.set({focusAllow:{at:rule.at,host:gate.host,until}})
      await chrome.alarms.create('focus-end',{when:until})
    }
    await session.remove(key)
    await chrome.tabs.update(id,{url:gate.url})
    return {ok:true}
  }
  if(!(await storage.get('enabled')).enabled)return {error:true}
  const {host,group,at,url}=gate,now=Date.now()
  if(msg==='read'){
    if(!gate.problem&&group.intervention==='Arithmetic'&&!group.blocked){
      gate.problem=dailyArithmetic((await storage.get('mathLevel')).mathLevel||0)
      await session.set({[key]:gate})
    }
    return {host,group,at,problem:gate.problem}
  }
  if(msg?.type==='review'&&group.intervention==='Academy'&&!group.blocked){
    const {ticket,limitsTicket}=await storage.get(['ticket','limitsTicket'])
    if(!ticket||!limitsTicket||now-at>120000)return {available:false}
    const review=msg.grade?{grade:msg.grade,key:msg.key}:{}
    const result=await upload(ticket,{limitsTicket,limits:{group:group.id,review}})
    if(!result?.available)return {saved:result?.saved===true}
    return {available:true,front:result.front,back:result.back,key:result.key}
  }
  if(msg==='leave'){
    await chrome.tabs.remove(id)
    await refreshLimits([eventRow(group,host,now,now,'decline')]).catch(()=>{})
    return {ok:true}
  }
  const emergency=msg==='urgent'
  if(!emergency&&(!Number.isInteger(msg.minutes)||msg.minutes<=0||
      (group.intervention==='Arithmetic' ? !gate.problem||gate.problem.answer!==msg.answer : now<at+group.delay*1000)))return {error:true}
  let current,online=true
  try{current=matchSite(await refreshLimits([],group.id),host)}catch{
    online=false
    const latest=(await session.get('limits')).limits||[]
    current=matchSite(latest,host)
  }
  if(!emergency&&(!current||current.id!==group.id||current.blocked||!spendable(current,now)))return {error:true}
  const limit=emergency?120000:Math.min((current.session||1440)*60000,msg.minutes*60000,current.remaining,online?Infinity:spendable(current,now))
  if(!limit||limit<=0)return {error:true}
  if(!emergency&&gate.problem){
    const {mathLevel=0}=await storage.get('mathLevel')
    const delta=msg.retry||now-at>30000?-1:now-at<15000?1:0
    await storage.set({mathLevel:Math.min(6,Math.max(0,mathLevel+delta))})
  }
  const until=now+limit
  allowed[group.id]={until,emergency,stamp:crypto.randomUUID()}
  await session.set({allowed})
  await chrome.alarms.create('limit-end',{when:Math.min(now+30000,expirePass(allowed[group.id],current,now),...Object.values(allowed).map(v=>v.until).filter(t=>t>now))})
  await session.remove(key)
  await chrome.tabs.update(id,{url})
  await refreshLimits([eventRow(group,host,now,now,emergency?'emergency':'open')]).catch(()=>{})
  return {ok:true}
}


// An optional, independently consented reminder uses only a recent-activity
// signal. Do not hold up website accounting while the server selects a device.
let reminderBusy=false, nextReminderCheck=0, reminderEpoch=0
async function forgetReminder(){
  reminderEpoch++
  nextReminderCheck=0
  const {offer}=await chrome.storage.session.get('offer')
  await chrome.storage.session.remove('offer')
  if(offer&&chrome.notifications)await chrome.notifications.clear('daily-'+offer.id).catch(()=>{})
}
async function reportActivity(){
  if(reminderBusy||Date.now()<nextReminderCheck||!chrome.notifications||!chrome.permissions)return
  const epoch=reminderEpoch
  reminderBusy=true
  try{
    const {member,ticket,reminders,reminderTicket,enabled}=await storage.get(['member','ticket','reminders','reminderTicket','enabled'])
    if(!member||!enabled||!reminders||!ticket)return
    if(!await chrome.permissions.contains({permissions:['notifications']})||
       await chrome.notifications.getPermissionLevel()!=='granted')return
    const zone=Intl.DateTimeFormat().resolvedOptions().timeZone
    const send=(action,id)=>upload(ticket,{reminderTicket,reminder:{action,id,zone}})
    const active=async()=>epoch===reminderEpoch&&(await chrome.idle.queryState(15))==='active'&&!!(await foreground())
    if(!await active())return
    nextReminderCheck=Date.now()+30000
    let response=await send('claim')
    if(response?.enabled===false)nextReminderCheck=Date.now()+300000
    if(response?.nextIn>0)nextReminderCheck=Date.now()+Math.min(180000,response.nextIn)
    if(response?.wait>0){
      await new Promise(done=>setTimeout(done,Math.min(2500,response.wait)+50))
      if(!await active())return
      response=await send('collect')
    }
    const id=response?.id
    if(!id||epoch!==reminderEpoch)return
    if(!await active()||!Array.isArray(response.labels))return send('failed',id)
    const key='daily-'+id
    const offer={id,member,until:Date.now()+85000}
    await chrome.storage.session.set({offer})
    if(epoch!==reminderEpoch)return
    try{
      await chrome.notifications.create(key,{type:'basic',iconUrl:'lifeos.png',
        title:'Daily · '+response.labels.join(' · '),message:'Click here to skip. No health data will be logged.',
        buttons:[{title:'Done'},{title:'Snooze 10m'}]})
    }catch{
      await chrome.storage.session.remove('offer')
      await send('failed',id)
      return
    }
    if(epoch!==reminderEpoch){await chrome.notifications.clear(key);return}
    // Lost acknowledgement is not evidence of a failed notification.
    await send('shown',id)
  }finally{reminderBusy=false}
}
function reminderResponse(key,action){
  if(!key.startsWith('daily-'))return
  serial(async()=>{
    const {offer}=await chrome.storage.session.get('offer')
    if(!offer||'daily-'+offer.id!==key)return
    await chrome.storage.session.remove('offer')
    if(!action)return
    await chrome.notifications.clear(key)
    const {ticket,member,enabled,reminders,reminderTicket}=await storage.get(['ticket','member','enabled','reminders','reminderTicket'])
    if(!ticket||!enabled||!reminders||offer.member!==member||Date.now()>offer.until)return
    await upload(ticket,{reminderTicket,reminder:{id:offer.id,action}})
  })
}
chrome.notifications?.onButtonClicked?.addListener((key,index)=>reminderResponse(key,index===0?'done':'snooze'))
chrome.notifications?.onClicked?.addListener(key=>reminderResponse(key,'skip'))
chrome.notifications?.onClosed?.addListener(key=>reminderResponse(key,''))
