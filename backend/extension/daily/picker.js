const toggle = document.querySelector('#toggle'),
  clear = document.querySelector('#clear'),
  retry = document.querySelector('#retry')
let next = 'login', painted=false,lastPreferences={},editing=false
const settingIDs=['contextual','label','productivity']
function showGreeting(raw){
  const h=new Date().getHours(), name=(raw||'').trim()
  $('hello').textContent=(h<5||h>=22?'Good night':h<12?'Good morning':h<18?'Good afternoon':'Good evening')+(name?', '+name:'')
}
function profileMessage(status){
  const messages={reconnect:'Reconnect once to sync your account name and preferences.',pending:'Saving preferences…',offline:'Preferences saved here. Sync will retry when online.',synced:'Browser preferences synced'}
  $('profileStatus').hidden=!messages[status]||status==='synced'&&!$('personal').open
  $('profileStatus').textContent=messages[status]||''
  $('profileStatus').toggleAttribute('data-attention',status==='reconnect'||status==='offline')
  $('reconnect').textContent=status==='reconnect'?'Reconnect to sync':'Review browser permissions'
}
function showPreferences(p){
  lastPreferences=p
  const {manual,host,label,contextual,canClassify,enabled}=p
  $('contextual').checked=!!contextual&&canClassify!==false
  $('site').hidden=!host
  $('productivity').value=p.productivity||'Neutral'
  const human=label==='Other'?'Unclassified':label
  $('label').options[0].textContent=manual||!human?'Automatic':'Auto · '+human
  $('label').value=manual?label:'Auto'
  $('classification').toggleAttribute('data-attention',canClassify===false)
  $('classification').textContent=canClassify===false?'Allow tab access in your browser settings to classify titles.':
    !contextual?'Off · Using site categories.':
    !enabled?'On · Resumes when you restart tracking.':
    manual?'On · This site has a manual category. Choose Automatic to use its titles.':
    host?'On · '+host+' · '+human:'On · Open a public website to see its category.'
}
async function setPreference(command){
  if(editing)return
  editing=true
  for(const id of settingIDs)$(id).disabled=true
  const result=await chrome.runtime.sendMessage(command).catch(()=>null)
  if(!result||result.error){
    showPreferences(lastPreferences)
    const error=result?.reason||'Unable to save. Reopen the popup and try again.'
    $('classification').textContent=error
    $('classification').toggleAttribute('data-attention',true)
    $('hint').textContent=error
  }else{
    showPreferences(result)
    profileMessage(result.profileStatus)
  }
  editing=false
  for(const id of settingIDs)$(id).disabled=false
}
async function update(command) {
  toggle.disabled = true
  const result = await chrome.runtime.sendMessage(command).catch(() => null)
  if (!result || result.error) {
    document.querySelector('strong').textContent = 'Could not connect'
    document.querySelector('#hint').textContent = 'Check your network and try again.'
    toggle.disabled = false
    return
  }
  if(command==='clear'){location.reload();return}
  painted=true
  const { connected, enabled, paired, lastSync, problem, glance } = result
  renderStats({...result,paired:!!connected})
  showBrowserOptions({...result,paired:connected})
  if(command==='status'||command==='retry'||command==='clear'||command==='pause'||command==='resume')showDashboard(result.dashboard)
  showTimer(!!result.timer)
  const drafts=document.getElementById('drafts')
  if(drafts){
    drafts.hidden=!result.drafts?.length
    drafts.replaceChildren()
    for(const {nonce,kind} of result.drafts||[]){
      const line=document.createElement('div')
      line.textContent=kind+' · unconfirmed'
      for(const [type,label] of [['retryDraft','Retry'],['discardDraft','Discard']]){
        const action=document.createElement('button')
        action.textContent=label
        action.className='secondary'
        action.onclick=async()=>{
          action.disabled=true
          const ok=await chrome.runtime.sendMessage({type,nonce}).catch(()=>null)
          if(ok?.ok&&type==='discardDraft')await update('status')
          action.disabled=false
        }
        line.append(action)
      }
      drafts.append(line)
    }
  }
  const pass=document.getElementById('endPass')
  pass.hidden=!result.pass
  pass.disabled=false
  pass.onclick=()=>{
    pass.disabled=true
    update({type:'endPass',stamp:result.pass})
  }
  const el = document.getElementById('glance')
  el.hidden = true
  clearInterval(window.refreshTime)
  if (glance) {
    const [tab] = await chrome.tabs.query({
      active: true,
      currentWindow: true,
    })
    const key = tab?.url?.startsWith('http')
      ? 'site:' + new URL(tab.url).hostname.replace(/^www\./, '')
      : ''
    const left = glance.allowances[key]
    const render = () => {
      const secs = Math.ceil((glance.end - Date.now()) / 1000)
      el.textContent = [
        !result.timer && secs > 0
          ? 'Focus · ' + Math.floor(secs / 60) + ':' + String(secs % 60).padStart(2, '0')
          : '',
        left != null ? Math.ceil(left) + ' min left on this site' : '',
      ]
        .filter(Boolean)
        .join(' · ')
      el.hidden = !el.textContent || Date.now() > glance.until
    }
    render()
    window.refreshTime = setInterval(render, 1000)
  }
  next = !connected ? 'login' : enabled ? 'pause' : 'resume'
  toggle.textContent = !connected ? 'Sign in' : enabled ? 'Pause' : 'Resume'
  toggle.classList.toggle('secondary',!!connected&&enabled)
  $('sync').toggleAttribute('data-attention',!!(problem||result.pending||!enabled))
  document.querySelector('strong').textContent = !connected
    ? 'Sign in to start'
    : !enabled
      ? 'Tracking paused'
      : problem
        ? problem.startsWith('Offline')?'Offline':'Sync pending'
        : result.pending ? 'Pending sync' : lastSync?'Synced':'Connecting…'
  document.querySelector('#hint').textContent = !connected
    ? 'Sign in once to sync directly with your server.'
    : !enabled
      ? 'Collection and uploads are paused.'
      : problem ||
        (lastSync
          ? 'Last synced at ' + new Date(lastSync).toLocaleTimeString()
          : 'Sending first update…')
  toggle.disabled = false
  if(result.disconnected)$('hint').textContent='Local data cleared. Revoke this device in LifeOS when online.'
  if(result.pending&&enabled&&!problem)$('hint').textContent=result.pending+' daily summaries waiting to sync.'
  clear.hidden = !paired && !(await chrome.storage.local.get('lifeOrigin')).lifeOrigin
  if(!connected&&paired)$('connection').after(clear)
  else $('personal').querySelector('.options').append(clear)
  retry.hidden = !enabled || !connected
}
toggle.onclick = async () => {
  if(next!=='login')return update(next)
  try{
    const url=new URL($('serverOrigin').value.trim())
    if(url.protocol!=='https:' || url.origin+ '/'!==url.href)throw Error('Enter a complete HTTPS address without a path.')
    const permission={origins:['https://'+url.hostname+'/*']}
    if(!await chrome.permissions.request(permission))throw Error('Allow access to this server to sign in.')
    const select=reset=>chrome.runtime.sendMessage({type:'selectServer',origin:url.origin,reset})
    let result=await select(false)
    if(result?.legacy){
      if(!confirm('This browser has an older connection. Clear its unsent activity and sign in again?'))return
      result=await select(true)
    }
    if(!result?.ok)throw Error('Disconnect the existing server first.')
    location.reload()
  }catch(e){$('hint').textContent=e instanceof TypeError?'Enter your LifeOS HTTPS address.':e.message}
}
clear.onclick = () => {if(confirm('Disconnect this browser and clear its local settings and any unsent activity?'))update('clear')}
retry.onclick = () => update('retry')
const $ = id => document.getElementById(id)
async function showBrowserOptions({paired,reminders,accountName,profileStatus}) {
  $('personal').hidden=$('hello').hidden=!paired
  $('reminders').hidden=true
  profileMessage(paired?profileStatus:'')
  if(!paired)return
  showGreeting(accountName)
  if(reminders){
    const permission={permissions:['notifications']}
    $('reminders').hidden=await chrome.permissions.contains(permission)
    $('reminders').onclick=async()=>{
      const allowed=await chrome.permissions.request(permission).catch(()=>false)
      $('reminders').hidden=allowed
      if(!allowed)$('hint').textContent='Notifications are off. Try again when you’re ready.'
    }
  }
}
async function showUpdate(){
  const {lifeOrigin}=await chrome.storage.local.get('lifeOrigin')
  $('serverChoice').hidden=false
  if(!lifeOrigin)return
  $('serverOrigin').value=lifeOrigin
  $('serverOrigin').readOnly=true
  $('companionUpdate').href=lifeOrigin+'/'
  let {companionBuild}=await chrome.storage.local.get('companionBuild')
  if(!companionBuild||Date.now()-companionBuild.at>86400000){
    const response=await fetch(lifeOrigin+'/api/v1/daily/extension-version',{credentials:'omit',redirect:'error',signal:AbortSignal.timeout(3500)})
    if(!response.ok)return
    const {version,protocol,minimumProtocol,operations}=await response.json()
    if(!/^\d+(\.\d+){1,3}$/.test(version))return
    companionBuild={version,protocol,minimumProtocol,operations,at:Date.now()}
    await chrome.storage.local.set({companionBuild})
  }
  const local=chrome.runtime.getManifest().version.split('.').map(Number)
  const difference=companionBuild.version.split('.').map((n,i)=>Number(n)-(local[i]||0)).find(n=>n!==0)
  if(difference>0){
    $('companionUpdate').hidden=false
    $('companionUpdate').textContent='Version '+companionBuild.version+' available. Update LifeOS on Windows and reload the extension, or download the ZIP.'
  }
}
function renderStats(result) {
  const {paired,host,minutes,buckets={}}=result
  if(!editing)showPreferences(result)
  $('contextual').onchange=()=>setPreference({type:'context',enabled:$('contextual').checked})
  $('reconnect').onclick=()=>update('login')
  $('productivity').onchange=()=>setPreference({type:'productivity',host,value:$('productivity').value})
  $('tools').hidden=!paired
  for(const button of document.querySelectorAll('[data-action]')){
    button.disabled=!host&&button.dataset.action!=='Focus'
    button.onclick=async()=>{
      button.disabled=true
      try{
        const result=await chrome.runtime.sendMessage({type:'capture',kind:button.dataset.action})
        if(!result?.ok)$('hint').textContent=result?.update?'Update LifeOS Browser Companion to capture.':'Open a public page or use the right-click menu on a link.'
      }catch{$('hint').textContent='Could not open the editor. Try again.'}
      finally{button.disabled=false}
    }
  }
  $('stats').hidden=!paired
  const colors={Work:'#84caff',Social:'#fba7ac',Learning:'#7ce0c1',Leisure:'#eed393',Other:'#bbb0ff'}
  const total=Object.values(buckets).reduce((a,b)=>a+b,0)
  $('overview').textContent=Math.round(total)+' min'
  if($('distribution').dataset.buckets!==JSON.stringify(buckets)){
  $('distribution').dataset.buckets=JSON.stringify(buckets)
  $('distribution').replaceChildren()
  const parts=[]
  for (const [name,time] of Object.entries(buckets).sort((a,b)=>b[1]-a[1])) {
    if (!time)continue
    const piece=document.createElement('span')
    piece.style.backgroundColor=colors[name]
    piece.style.width=time*100/total+'%'
    piece.title=(name==='Other'?'Unclassified':name)+' · '+Math.round(time)+' min'
    $('distribution').appendChild(piece)
    const point=document.createElement('i'),key=document.createElement('span')
    point.style.backgroundColor=colors[name]
    key.append(point,piece.title)
    parts.push(key)
  }
  $('legend').replaceChildren(...(parts.length?parts:['Activity appears as you browse.']))
  }
  $('current').textContent=host||''
  $('minutes').textContent=Math.round(minutes||0)+' min'
  $('label').onchange=()=>setPreference({type:'label',host,label:$('label').value})
}

async function pausePage(){
  document.body.className='pause'
  $('dashboard').hidden=true
  $('pause').hidden=false
  $('leave').onclick=()=>window.close()
  const data=await chrome.runtime.sendMessage('read').catch(()=>null)
  if(data?.focus)return focusPage(data)
  if(!data?.group){
    $('target').textContent='This pause expired'
    $('urgent').hidden=$('clock').hidden=true
    return
  }
  const {group:g,host,at,problem}=data
  $('group').textContent=g.name+' · '+host
  $('target').textContent='Relax.'
  $('message').textContent='Do you really want to be here?'
  $('why').textContent=g.blocked || Math.ceil(g.remaining/60000)+' min left today'
  $('leave').onclick=()=>chrome.runtime.sendMessage('leave')
  let busy=false
  const act=async msg=>{
    if(busy)return
    busy=true
    const result=await chrome.runtime.sendMessage(msg).catch(()=>null)
    if(!result?.ok){
      busy=false
      $('why').textContent='No time available. Check your limit or connection and try again.'
    }
  }
  $('urgent').onclick=()=>act('urgent')
  let retry=false
  const end=at+(problem?0:g.delay*1000)
  const field=$('answer')
  let check=()=>true
  function ask(prompt,validate){
    field.hidden=$('ask').hidden=false
    $('ask').textContent=prompt
    check=()=>validate(field.value.trim())
  }
  if (!g.blocked){
    const n=()=>Math.floor(Math.random()*8)+2
    switch(g.intervention){
      case 'Academy':{
        // Keep the card in this pause document only, outside extension storage.
        const question=$('ask'),actions=document.createElement('div')
        question.after(actions)
        actions.style.cssText='display:flex;flex-wrap:wrap;justify-content:center;gap:8px'
        let expired=false,answered=false
        const clear=()=>{
          expired=true
          question.textContent=''
          question.hidden=true
          actions.replaceChildren()
          check=()=>true
          render()
        }
        const button=(name,click)=>{
          const el=document.createElement('button')
          el.textContent=name
          el.onclick=click
          actions.append(el)
        }
        const timer=setTimeout(clear,Math.max(0,at+120000-Date.now()))
        window.addEventListener('pagehide',()=>{clearTimeout(timer);clear()},{once:true})
        chrome.storage.onChanged.addListener(changes=>{
          if(changes.ticket||changes.member||changes.enabled)clear()
        })
        chrome.runtime.sendMessage({type:'review'}).then(card=>{
          if(expired||busy||!card?.available||!card.front||!card.back||!card.key)return
          question.hidden=false
          question.textContent=card.front
          check=()=>answered
          render()
          button('Reveal answer',()=>{
            question.textContent=card.back
            actions.replaceChildren()
            for(const grade of ['Again','Hard','Good','Easy'])button(grade,async()=>{
              if(expired||answered)return
              answered=true
              actions.replaceChildren()
              question.textContent='Saving review…'
              render()
              const result=await chrome.runtime.sendMessage({type:'review',key:card.key,grade}).catch(()=>null)
              if(!expired)question.textContent=result?.saved?'Review saved':'Could not confirm review'
            })
          })
        }).catch(clear)
        break
      }
      case 'Arithmetic':{
        if(!problem){$('why').textContent='This challenge expired';return}
        field.inputMode='numeric'
        field.autocomplete='off'
        ask(problem.prompt,v=>{
          if(v!==problem.answer&&v.length>=problem.answer.length)retry=true
          return v===problem.answer
        })
        field.focus()
        break
      }
      case 'Memory':{
        const digits=''+n()+n()+n()+n()
        ask('Remember these digits · '+digits,v=>v===digits)
        setTimeout(()=>{$('ask').textContent='Enter the four digits'},3000)
        break
      }
      case 'Commitment':{
        const phrase=(g.message||'').trim()||'I will stop on time'
        field.autocomplete='off'
        field.spellcheck=false
        ask('Type “'+phrase+'”',v=>v===phrase)
        break
      }
      case 'Intention':ask('What are you here to do?',v=>v.length>=4);break
      case 'Breathe':$('clock').className='breath';break
    }
    const minutes=Math.min(g.session||1440,Math.ceil(g.remaining/60000))
    const b=document.createElement('button')
    b.textContent=g.remaining<60000?'Use remaining seconds':'Continue for '+minutes+' min'
    b.onclick=()=>act({minutes,...(problem?{answer:field.value.trim(),retry}:{})})
    $('allow').appendChild(b)
    field.onkeydown=e=>{if(e.key==='Enter')b.click()}
    if(g.intervention==='Pause'&&g.message){
      $('ask').hidden=false
      $('ask').textContent=g.message
    }
  }
  function render(){
    const sec=Math.max(0,Math.ceil((end-Date.now())/1000))
    $('clock').textContent=sec||'✓'
    $('clock').hidden=!!g.blocked||sec===0
    for(const el of $('allow').children) el.disabled=busy||sec>0||!check()
  }
  field.oninput=render
  render()
  setInterval(()=>{if(!document.hidden)render()},1000)
}
let dashboardSequence=0
async function showDashboard(enabled){
  const seq=++dashboardSequence,box=$('upcoming'),jobs=$('serverJobs')
  box.hidden=!enabled
  jobs.hidden=true
  if(!enabled){$('agenda').replaceChildren();return}
  const result=await chrome.runtime.sendMessage({type:'dashboard'}).catch(()=>null)
  if(seq!==dashboardSequence)return
  const agenda=$('agenda')
  agenda.replaceChildren()
  if(result?.locked){box.hidden=true;return}
  if(!result?.agenda){
    agenda.textContent='Upcoming events unavailable. Refresh when online.'
    return
  }
  function line(el,text){const p=document.createElement('p');p.textContent=text;el.appendChild(p)}
  if(!result.agenda.length)line(agenda,'No saved commitments in the next 48 hours.')
  for(const v of result.agenda)line(agenda,new Date(v.start).toLocaleString([], {weekday:'short',hour:'numeric',minute:'2-digit'})+' · '+v.title)
  jobs.replaceChildren()
  jobs.hidden=!result.jobs?.length
  for(const v of result.jobs||[]){
    const pct=v.total>0?Math.min(100,Math.round(v.bytes*100/v.total))+'%':''
    line(jobs,[v.app==='music'?'Music':'Cinema',v.status,pct,['error','failed'].includes(v.status)?'Open LifeOS to retry':''].filter(Boolean).join(' · '))
    if(v.total>0){
      const bar=document.createElement('progress')
      bar.max=v.total;bar.value=v.bytes;bar.setAttribute('aria-label',v.app+' download')
      jobs.append(bar)
    }
  }
}
$('forgetDashboard').onclick=async()=>{
  const result=await chrome.runtime.sendMessage({type:'dashboard',disconnect:true}).catch(()=>null)
  if(result&&!result.error)showDashboard(false)
  else $('agenda').textContent='Connect to revoke this permission.'
}
function focusPage({goal,host,end}){
  $('group').textContent='Focus'
  $('target').textContent=goal
  $('message').textContent='“Do one thing at a time.”'
  $('leave').textContent='Return to work'
  $('leave').onclick=()=>chrome.runtime.sendMessage('leave')
  const show=()=>{
    const left=Math.max(0,Math.ceil((end-Date.now())/1000))
    $('why').textContent=left?host+' is paused for this session.':'Focus ended. Continue when ready.'
    $('clock').textContent=Math.floor(left/60)+':'+String(left%60).padStart(2,'0')
    $('urgent').textContent=left?'Continue for 2 minutes':'Continue to site'
    $('urgent').onclick=async()=>{
      if(left&&!confirm('Allow this site for up to two minutes?'))return
      await chrome.runtime.sendMessage('override')
    }
  }
  $('clock').classList.add('focusClock')
  show()
  setInterval(()=>{if(!document.hidden)show()},1000)
}

$('running').textContent='v'+chrome.runtime.getManifest().version
if(location.hash==='#pause')pausePage()
else {
  chrome.storage.onChanged.addListener((changes,area)=>{
    if(area!=='local'||!painted||$('personal').hidden)return
    if(changes.accountName)showGreeting(changes.accountName.newValue)
    if(changes.profileStatus)profileMessage(changes.profileStatus.newValue)
    if(!editing&&(changes.labels||changes.productivity||changes.contextual)){
      chrome.runtime.sendMessage('preferenceView').then(result=>{
        if(result?.connected&&!editing)showPreferences(result)
      }).catch(()=>{})
    }
  })
  $('personal').addEventListener('toggle',()=>{
    if($('personal').open){
      $('personal').scrollIntoView({block:'nearest'})
      if(!$('profileStatus').hidden)$('profileStatus').scrollIntoView({block:'nearest'})
    }
  })
  chrome.runtime.sendMessage('cachedOverview').then(result=>{
    if(!result||painted)return
    $('stats').hidden=false
    $('hello').hidden=false
    showGreeting(result.accountName)
    $('overview').textContent=Math.round(result.minutes)+' min'
    $('legend').textContent=result.enabled?'Saved on this device · refreshing':'Tracking paused'
  }).catch(()=>{})
  update('status')
  showUpdate().catch(()=>{})
}


function showTimer(enabled){
  const box=$('liveTimer'),toggle=$('clockToggle'),finish=$('clockFinish'),counter=$('counter'),disconnect=$('clockDisconnect')
  box.hidden=!enabled
  clearInterval(window.timerTick)
  clearInterval(window.timerSync)
  const seq=window.timerSeq=(window.timerSeq||0)+1
  if(!enabled)return
  let busy=false,version=0
  async function issue(command=''){
    if(busy||seq!==window.timerSeq||document.hidden)return
    busy=true
    toggle.disabled=finish.disabled=disconnect.disabled=true
    try{
      const v=await chrome.runtime.sendMessage({type:'clock',command,version})
      if(seq!==window.timerSeq)return
      if(!v||v.error)throw Error()
      clearInterval(window.timerTick)
      if(command==='disconnect'){showTimer(false);return}
      toggle.hidden=finish.hidden=!v.phase
      if(!v.phase){counter.textContent=v.locked?'Timer unavailable':'No active timer';return}
      version=v.version
      const offset=v.now-Date.now()
      const render=()=>{
        const at=v.pausedAt||Date.now()+offset
        const seconds=Math.max(0,Math.floor((v.mode==='Timer'?at-v.start:v.end-at)/1000))
        counter.textContent=[v.stale?'Updated elsewhere':'',v.activity,v.phase==='focus'?v.mode||'Focus':v.phase,
          Math.floor(seconds/60)+':'+String(seconds%60).padStart(2,'0'),v.pausedAt?'Paused':''].filter(Boolean).join(' · ')
      }
      render()
      window.timerTick=setInterval(()=>{if(!document.hidden)render()},1000)
      toggle.textContent=v.pausedAt?'Resume':'Pause'
      toggle.onclick=()=>issue(v.pausedAt?'resume':'pause')
      finish.onclick=()=>issue('finish')
    }catch{
      clearInterval(window.timerTick)
      toggle.hidden=finish.hidden=true
      counter.textContent='Could not refresh timer'
    }finally{
      busy=false
      if(seq===window.timerSeq)toggle.disabled=finish.disabled=disconnect.disabled=false
    }
  }
  disconnect.onclick=()=>issue('disconnect')
  issue()
  document.onvisibilitychange=()=>{if(!document.hidden)issue()}
  window.timerSync=setInterval(()=>{if(!document.hidden&&seq===window.timerSeq)issue()},30000)
}
