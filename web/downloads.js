'use strict'

// Retire the old offline reader without touching saved data or other workers.
if ('serviceWorker' in navigator) {
  navigator.serviceWorker.getRegistration('/').then((registration) => {
    if (registration?.active?.scriptURL === location.origin + '/media-worker.js')
      return registration.unregister()
  }).catch(() => {})
}
const message = document.querySelector('[role=status]')
const signOut = document.querySelector('button')
async function post(path, data) {
  const response = await fetch('/api/' + path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-Ledger': '1' },
    body: JSON.stringify(data),
    credentials: 'same-origin',
    cache: 'no-store',
    redirect: 'error',
  })
  if (!response.ok) throw response
  return response
}

signOut.onclick = async () => {
  signOut.disabled = true
  try {
    await post('logout', {})
    location.replace('/')
  } catch (err) {
    if (err.status === 401) return location.replace('/')
    signOut.disabled = false
    message.textContent = 'Could not sign out. Check your connection and try again.'
  }
}
window.addEventListener('pageshow', (e) => { if (e.persisted) location.reload() })

// Only the extension can prove a live gesture for this particular tab and nonce.
function extension(data) {
  return window.chrome.runtime.sendMessage('dpkdaodfpjhoglekhbcfbbfdoeiakiog', data)
}

async function connect(nonce) {
  const proof = await extension({ op: 'login', nonce })
  if (!proof?.device) throw Error()
  const device = proof.device
  let limits=false,reminders=false,clock=false,dashboard=false
  if(proof.supportsLimits) {
    const form=document.createElement('form'), label=document.createElement('label'), check=document.createElement('input'), submit=document.createElement('button')
    check.type='checkbox'
    label.append(check,document.createTextNode(' Apply Daily limits in this browser. Allow the extension to read website rules and report group usage.'))
    submit.type='submit'
    submit.textContent='Connect browser'
    if(proof.supportsProfile){
      const info=document.createElement('p')
      info.textContent='Your account name, title classification preference and site rules sync across paired browsers. Page titles stay on the device.'
      form.append(info)
    }
    form.append(label)
    const remind=document.createElement('input')
    if(proof.supportsReminders){
      remind.type='checkbox'
      const title=document.createElement('label')
      title.append(remind,document.createTextNode(' Offer Daily wellbeing reminders here when Chrome is active. Enable notifications in the extension after pairing.'))
      form.append(title)
    }
    const timer=document.createElement('input')
    if(proof.supportsClock){
      timer.type='checkbox'
      const line=document.createElement('label')
      line.append(timer,document.createTextNode(' Show active timer and allow Pause, Resume and Finish in the browser popup.'))
      form.append(line)
    }
    const overview=document.createElement('input')
    if(proof.supportsDashboard){
      overview.type='checkbox'
      const line=document.createElement('label')
      line.append(overview,document.createTextNode(' Show up to three upcoming Daily commitments and progress of downloads started in this browser.'))
      form.append(line)
    }
    form.append(submit)
    message.replaceChildren(form)
    await new Promise(resolve=>{form.onsubmit=e=>{e.preventDefault();limits=check.checked;reminders=remind.checked;clock=timer.checked;dashboard=overview.checked;submit.disabled=true;resolve()}})
  }
  const response = await post('v1/daily/browser-connect', { device, member: proof.member || '', ...(limits ? {limits:true} : {}),...(reminders?{reminders:true}:{}),...(clock?{clock:true}:{}),...(dashboard?{dashboard:true}:{}) })
  const { member, ticket, limitsTicket, clockTicket, dashboardTicket, reminderTicket,profileTicket,accountName } = await response.json()
  const saved = await extension({ op: 'finish', nonce, device, member, ticket, limitsTicket,clockTicket,dashboardTicket,reminderTicket,reminders,profileTicket,accountName })
  if (!saved?.ok) throw Error()
  message.textContent = 'Chrome is connected to Daily. You can close this tab.'
}

function civilMoment(value, zone){
  // Resolve the typed wall clock in the selected zone, including DST gaps.
  const fmt=new Intl.DateTimeFormat('sv-SE',{timeZone:zone,calendar:'gregory',hourCycle:'h23',
    year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'})
  const wall=Date.parse(value+'Z')
  let stamp=wall
  for(let i=0;i<4;i++){
    const parts=Object.fromEntries(fmt.formatToParts(stamp).map(p=>[p.type,p.value]))
    const represented=Date.UTC(+parts.year,+parts.month-1,+parts.day,+parts.hour,+parts.minute)
    if(wall===represented)return stamp
    stamp+=wall-represented
  }
  throw Error('time')
}
async function dueReview(member) {
  const allowed=async()=>{
    const access=await(await post('v1/learning/access',{})).json()
    return access.member===member&&!access.locked&&!access.pinEnabled&&!access.restricted
  }
  const close=()=>{message.textContent='Review closed. The normal pause is available.'}
  if(!await allowed())return close()
  const card=await(await post('v1/learning/academy',{action:'dailyCard'})).json()
  if(!card.course||!card.card||!card.front||!card.back||document.hidden||!await allowed())return close()
  document.querySelector('h1').textContent='Academy · Due review'
  for(const a of document.querySelectorAll('main a[download],#extensionGuide'))a.hidden=true
  const until=Date.now()+120000
  let closed=false
  const expire=()=>{if(!closed){closed=true;close()}}
  document.addEventListener('visibilitychange',()=>{if(document.hidden)expire()})
  setTimeout(expire,120000)
  const valid=async()=>await allowed()&&!document.hidden&&!closed&&Date.now()<until
  const event=crypto.randomUUID().replaceAll('-','')
  const button=(name,act)=>{
    const b=document.createElement('button')
    b.textContent=name
    b.onclick=async()=>{
      message.textContent='Checking…'
      try{if(!await valid())return expire();await act()}catch{expire()}
    }
    message.append(b)
  }
  message.textContent=card.front
  button('Reveal answer',async()=>{
    message.textContent=card.back
    for(const grade of ['Again','Hard','Good','Easy'])button(grade,async()=>{
      await post('v1/learning/review',{id:card.course,version:card.version,event,day:card.day,card:card.card,courseRevision:card.revision,grade,action:'rate'})
      closed=true
      message.textContent='Saved in Academy. You can return to your pause.'
    })
  })
}
async function capture(nonce) {
  const {member}=await(await post('v1/daily/access',{})).json()
  const clip=await extension({op:'capture',member,nonce})
  if(!clip||clip.nonce!==nonce||clip.member!==member)throw Error()
  const kind=clip.kind==='Markets'?'Assignment':clip.kind
  if(kind==='DueReview')return dueReview(member)
  const destinations={Focus:'Daily · Focus',Project:'Projects · Personal tasks',Card:'Academy · Review cards',
    Event:'Daily · Calendar',Music:'Music · Server downloads',Cinema:'Cinema · Server downloads',
    Podcast:'Music · Podcast library',Follow:'Music · Podcast alerts',Assignment:'Work Lab · Assignment reference'}
  if(!Object.hasOwn(destinations,kind))throw Error()
  const queueable=['Card','Project','Event','Assignment'].includes(kind)
  let pending
  const action=async(values={})=>{
    if(queueable&&values.title)pending=values
    return (await post('v1/daily/browser-action',{member,device:clip.device||'',key:nonce,kind,...values})).json()
  }
  document.querySelector('h1').textContent=destinations[kind]
  for(const a of document.querySelectorAll('main a[download],#extensionGuide'))a.hidden=true
  const form=document.createElement('form')
  message.replaceChildren(form)
  const add=(name,text)=>{const node=document.createElement(name);node.textContent=text;form.append(node);return node}
  function entry(label,value,type='text',optional=false){
    const box=add('label',label),input=document.createElement(type==='note'?'textarea':type==='select'?'select':'input')
    if(type==='note')input.rows=4
    else if(type!=='select')input.type=type
    input.value=value
    input.required=!optional
    input.autocomplete='off'
    box.append(input)
    return input
  }
  const submit=document.createElement('button')
  submit.type='submit'
  submit.textContent='Save'
  let save,finish,focus,summary='Saved to '+destinations[kind]+'.'
  if(clip.retry&&queueable){
    const app={Card:'learning',Project:'projects',Event:'daily',Assignment:'careers'}[kind]
    const access=await(await post('v1/'+app+'/access',{})).json()
    if(access.member!==member||access.locked||access.restricted)throw Error()
    add('p','This save was never confirmed. Retry it with the same details to avoid a duplicate.')
    for(const value of [clip.values.title,clip.values.text,clip.values.url,clip.values.due,clip.values.start&&new Date(clip.values.start).toLocaleString()])if(value)add('p',value)
    submit.textContent='Retry save'
    save=()=>action(clip.values)
  }else if(kind==='Focus'){
    const result=await action()
    const t=result.timer
    const active=['focus','break','long break'].includes(t.phase)
    if(active || t.phase==='elapsed'){
      add('p',t.plan?.label||t.activity||'Current session')
      submit.textContent=active?(t.pausedAt?'Resume':'Pause'):'Finish'
      if(active){
        finish=add('button','Finish')
        finish.type='submit'
      }
      save=event=>action({command:!active||event.submitter===finish?'finish':t.pausedAt?'resume':'pause',version:result.version})
    }else{
      const goal=entry('Objective',''), duration=entry('Minutes','25','number')
      duration.min=1;duration.max=180;goal.maxLength=100
      const sites=entry('Pause these domains during focus (optional)','','text',true)
      sites.placeholder='example.org, social.example.com'
      add('small','Stored in this browser only until the timer ends. A two-minute override is available.')
      submit.textContent='Start focus'
      save=()=>{
        const hosts=sites.value.toLowerCase().split(/[,\s]+/).filter(Boolean)
        if(hosts.length>20||hosts.some(h=>!/^([a-z0-9-]+\.)+[a-z0-9-]+$/.test(h)||location.hostname===h||location.hostname.endsWith('.'+h)))throw Error('domains')
        focus={hosts,goal:goal.value.trim()}
        return action({command:'start',version:result.version,title:goal.value.trim(),minutes:Number(duration.value)})
      }
    }
  }else{
    const source=new URL(clip.url)
    if(!['https:','http:'].includes(source.protocol)||source.username||source.password)throw Error()
    const title=entry(kind==='Card'?'Question':'Title',String((['Project','Event'].includes(kind)&&clip.text)||clip.title||source.hostname).replace(/[\r\n]+/g,' ').slice(0,100))
    title.maxLength=100
    const details={}
    if(kind==='Card'||kind==='Assignment'){
      const field=entry(kind==='Card'?'Answer':'Reference note',clip.text||'','note',kind==='Assignment')
      field.maxLength=3000
      details.text=()=>field.value.trim()
    }
    if(kind==='Assignment'){
      const choices=entry('Assignment','','select')
      choices.add(new Option('Choose an assignment',''))
      const {assignments}=await action({kind:'Assignments'})
      for(const item of assignments)choices.add(new Option((item.track==='quant'?'Quant Lab':'Corporate Dev')+' · '+item.title,item.id))
      details.assignment=()=>choices.value
    }
    if(kind==='Project'){
      const due=entry('Due date (optional)','','date',true)
      details.due=()=>due.value
    }
    if(kind==='Event'){
      const now=new Date(),local=Intl.DateTimeFormat().resolvedOptions().timeZone
      const date=entry('Starts',new Date(+now-now.getTimezoneOffset()*60000).toISOString().slice(0,16),'datetime-local')
      const zone=entry('Timezone','','select')
      for(const tz of new Set([local,'UTC',...(Intl.supportedValuesOf?.('timeZone')||[])]))zone.add(new Option(tz,tz))
      const minutes=entry('Duration in minutes','30','number')
      minutes.min=1;minutes.max=1440
      details.zone=()=>zone.value
      details.start=()=>civilMoment(date.value,zone.value)
      details.end=()=>details.start()+Number(minutes.value)*60000
    }
    if(kind==='Podcast'||kind==='Follow'){
      add('small',kind==='Follow'?'Refresh the feed and enable alerts for new episodes.':'Refresh the feed without enabling alerts. Existing alert settings stay unchanged.')
      submit.textContent=kind==='Follow'?'Subscribe with alerts':'Add podcast'
    }
    const media=['Music','Cinema'].includes(kind)
    if(media){
      submit.textContent='Send to server'
      summary='Server accepted the download. You can close Chrome and follow progress in LifeOS.'
    }
    // Never silently copy search parameters, anchors, credentials or private media tokens.
    const video=/^(www\.|m\.)?youtube\.com$/i.test(source.hostname)&&source.searchParams.get('v')
    source.hash='';source.search=''
    if(media&&video)source.searchParams.set('v',video)
    const link=entry('Attached source · review before saving',source.href,'url')
    link.maxLength=4096
    add('small','Use a public HTTPS link. Review query parameters before sharing. No cookies or browser credentials are forwarded.')
    save=()=>{
      const u=new URL(link.value)
      if(u.protocol!=='https:'||u.username||u.password)throw Error('link')
      const data={title:title.value.trim(),url:u.href}
      for(const [name,read] of Object.entries(details))data[name]=read()
      return action(data)
    }
  }
  const status=add('small','')
  status.setAttribute('role','status')
  form.appendChild(submit)
  form.onsubmit=async event=>{
    event.preventDefault()
    if(submit.disabled)return
    submit.disabled=true
    if(finish)finish.disabled=true
    status.textContent='Saving…'
    try{
      const result=await save(event)
      if(queueable)await extension({op:'draft',nonce,member,saved:true}).catch(()=>{})
      if(result.timer){
        const t=result.timer
        await extension({op:'glance',member,end:t.pausedAt||t.phase!=='focus'?0:t.end,focus}).catch(()=>{})
      }
      message.textContent=(result.duplicate?'Already saved. No duplicate created.':result.existing?(kind==='Follow'?'This podcast is already in Music. Alerts enabled.':'This podcast is already in Music.'):summary)+' You can close this window.'
    }catch(err){
      status.textContent=err.message==='time'?'Choose a valid time in this timezone.':
        err.message==='domains'?'Enter up to 20 domain names without paths. Leave LifeOS available for sign-in.':
        err.message==='link'?'Choose an HTTPS link without login credentials.':
        err.status===409?'Already saved or changed elsewhere. Reopen from the original page.':
        err.status===423?'Unlock the destination first, then retry.':
        [401,403].includes(err.status)?'Sign in to the paired account and check permissions.':
        err.status===400?'Check the fields and supported link type, then retry.':'No confirmation. Retry this same save safely.'
      if(pending&&(!err.status||err.status>=500)){
        const retry=await extension({op:'draft',nonce,member,data:pending}).catch(()=>null)
        if(retry?.ok)status.textContent+=' Or reopen this save from the extension after reconnecting.'
      }
      submit.disabled=false
      if(finish)finish.disabled=false
    }
  }
}

async function start() {
  const zip=document.querySelector('a[href="/api/v1/daily/extension.zip"]')
  zip.onclick=async event=>{
    event.preventDefault()
    if(zip.getAttribute('aria-busy')==='true')return
    zip.setAttribute('aria-busy','true')
    message.textContent='Checking the browser package…'
    try{
      const options={credentials:'same-origin',cache:'no-store',redirect:'error'}
      const meta=await(await fetch('/api/v1/daily/extension-version',options)).json()
      const response=await fetch(zip.href,options)
      if(!response.ok||meta.size>2_000_000)throw Error()
      const file=await response.arrayBuffer()
      const hash=Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',file)),n=>n.toString(16).padStart(2,'0')).join('')
      if(hash!==meta.sha256||file.byteLength!==meta.size)throw Error()
      const link=document.createElement('a')
      link.href=URL.createObjectURL(new Blob([file],{type:'application/zip'}))
      link.download='LifeOS-Browser-'+meta.version+'.zip'
      link.click()
      setTimeout(()=>URL.revokeObjectURL(link.href),30000)
      message.textContent='Verified LifeOS '+meta.version+' · '+meta.notes
    }catch{message.textContent='Could not verify the browser package. Refresh and retry.'}
    finally{zip.removeAttribute('aria-busy')}
  }
  const hash = location.hash
  const clip = location.search.match(/^\?clip=([a-f0-9-]{36})$/)
  const pairing = hash.match(/^#daily-connect\/([a-f0-9-]{36})$/)
  if (hash || location.search) history.replaceState(null, '', '/')
  if (/^#(join|verify-email)=[A-Za-z0-9_-]{43}$/.test(hash))
    return location.replace('/signin.html' + hash)
  try {
    if (pairing) await connect(pairing[1])
    else if (clip) await capture(clip[1])
  } catch (err) {
    message.textContent = err.status === 403 || err.status === 423
      ? 'Check your account and app permissions, then try again.'
      : 'Could not complete the request. Try again from the Chrome extension.'
  }
}
start()
