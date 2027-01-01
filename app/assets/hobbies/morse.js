// Shared Android and web Morse instrument. All dynamic member labels use text nodes or escaping.
// The only template markup is bundled with the application.
window.createMorse = function (root, MORSE, host, enter, back) {
  const mobile = !!window.LifePractice
  const shell = document.createElement('div')
  if (mobile) shell.className = 'phoneHost'
  const ui = shell.attachShadow({ mode: 'open' })
  ui.innerHTML =
    '<style>\n:host{color-scheme:dark;--bg:#0c1013;--panel:#13191e;--line:#ffffff14;--fg:#f4f3f0;--muted:#a0a9b0;--a:#ffc16a;--green:#80d5bf;--warm:#392c1d}\n*{box-sizing:border-box}:host,h1,h2,p{margin:0}:host{font:15px/1.45 "Segoe UI",system-ui,sans-serif;color:var(--fg);background:radial-gradient(ellipse at 22% 0%,#251f18aa,transparent 50%),var(--bg);overflow:hidden}\nbutton,input,select{font:inherit;color:inherit}button,select{cursor:pointer}button{background:transparent;border:0;display:inline-flex;align-items:center;justify-content:center;gap:8px;padding:0;transition:background .16s ease,filter .16s ease;-webkit-tap-highlight-color:transparent}\nbutton:enabled:hover{filter:brightness(1.14);background-color:#ffffff0b}button:disabled{opacity:.37;cursor:default}button:focus-visible,select:focus-visible,input:focus-visible{outline:2px solid var(--a);outline-offset:2px}\nsvg{width:20px;height:20px;stroke:currentColor;stroke-width:1.75;fill:none;stroke-linecap:round;stroke-linejoin:round;flex:none}\n#app{margin:auto;width:min(1120px,94vw);height:100dvh;max-height:960px;display:flex;flex-direction:column;padding:0 0 26px}\nheader,.row,.between,.profile,.tools,.actions,.playrow,.keys,.press,.playrow span,.draft,.composeTop,.actionRight{display:flex;align-items:center;gap:12px}\nheader,.between,.composeTop,.draft{justify-content:space-between}\nheader{height:80px;flex:none}.logo{display:flex;align-items:center;gap:12px;font-size:14px;color:var(--muted)}\n.logo svg:first-child{color:var(--a);width:30px;height:30px}.logo b{font-size:19px;color:var(--fg);letter-spacing:-.5px}.logo .sep{font-size:16px;color:#70777e}\n.small{font-size:12.5px;color:var(--muted)}.label{font-size:10.5px;letter-spacing:1.7px;font-weight:700;color:var(--muted);text-transform:uppercase}.mark{color:var(--a);display:flex;align-items:center;gap:7px;font-weight:600}\n.panel{display:grid;grid-template-columns:30% minmax(0,1fr);border:1px solid var(--line);border-radius:24px;overflow:hidden;flex:1;min-height:0;background:var(--panel);box-shadow:0 20px 42px #0002}\naside,main{display:flex;min-height:0;flex-direction:column}aside{border-right:1px solid var(--line);padding:24px 14px 18px;background:#14191e;overflow:auto}\naside .between{padding:0 9px}h1{font-size:23px;letter-spacing:-.85px;font-weight:650}h2{font-size:16px;font-weight:650}\n.square{width:40px;height:40px;border-radius:12px;flex:none}.square.filled,.chip{background:#ffffff09;color:#d9dde1;border:1px solid var(--line)}.square.plus{color:var(--a);background:#ffc16a12}\n.search{display:flex;align-items:center;margin:20px 8px 22px;background:#0d1216;border:1px solid var(--line);border-radius:12px;gap:8px;padding:10px 12px;color:var(--muted)}\n.search svg{width:17px;height:17px}.search input{background:none;border:none;min-width:0;width:100%;font-size:14px}input::placeholder{color:#89949b}\naside .label{margin:0 10px 10px}#people{display:grid;gap:4px}.person{width:100%;display:flex;text-align:left;padding:14px 10px;gap:12px;border-radius:15px;border:1px solid transparent;overflow:hidden}\n.person.selected{background:linear-gradient(110deg,#372d22,#292522);border-color:#ce924131}\n.avatar{height:44px;width:44px;border-radius:50%;display:grid;place-items:center;flex:none;font-size:14px;font-weight:650;background:linear-gradient(150deg,color-mix(in srgb,var(--ink) 23%,#11161b),#191f24);border:1px solid color-mix(in srgb,var(--ink) 26%,#191f24);color:var(--ink)}\n.info{flex:1;min-width:0}.person strong{font-weight:600}.person .between{padding:0;gap:4px}.person time{font-size:11.5px;color:var(--muted)}\n.person .sub{margin-top:6px;color:var(--muted);white-space:nowrap;font-size:13px;height:20px}\n.count{display:grid;place-items:center;background:var(--a);color:#231a0e;font-size:11px;border-radius:50%;height:18px;width:18px;font-weight:700}\n.privacy{display:flex;gap:10px;padding:22px 9px 0;margin-top:auto;align-items:center}\n.privacy svg{width:16px}.person .code{color:#99a1a8;max-width:122px;overflow:hidden;flex-wrap:nowrap}.selected .code{color:var(--a)}\nmain{background:#101519}.toolbar{padding:16px clamp(16px,3vw,32px);background:#161c21;border-bottom:1px solid var(--line)}\n.profile{gap:12px}.tools{gap:10px}.profile .small{margin-top:2px}.chip{border-radius:11px;padding:0 10px;height:38px;font-size:13px;display:flex;align-items:center;gap:6px}.chip svg{width:17px}\nselect{background:transparent;border:0;font-weight:600;font-size:13px;padding:6px 0}option{background:#20272c}\n#log{flex:1;min-height:0;overflow-y:auto;scrollbar-width:thin;scrollbar-color:#41464a transparent;padding:20px clamp(16px,3vw,32px);display:flex;flex-direction:column;gap:20px;background:radial-gradient(ellipse at 80% 40%,#c4853010,transparent 57%)}\n.day{display:flex;align-items:center;align-self:stretch;gap:15px;font-size:12px;color:#909ca4}.day::before,.day::after{content:"";flex:1;border-top:1px solid #ffffff0c}\n.msg{align-self:start;max-width:85%;min-width:min(288px,100%)}.me{align-self:end;min-width:min(242px,100%)}\n.bubble{border:1px solid #ffffff10;background:#1c242a;border-radius:6px 20px 20px 20px;padding:16px 18px 12px;box-shadow:0px 4px 8px #0000000d}\n.me .bubble{border-radius:20px 6px 20px 20px;background:linear-gradient(120deg,#382d21,#2e271f);border-color:#c695502f}\n.playrow{gap:16px}.play{border-radius:50%;height:42px;width:42px;flex:none;background:var(--a);color:#24190b}.play:enabled:hover,.send:enabled:hover{background:#ffce86}.play svg{width:18px;height:18px;fill:currentColor}\n.code{display:flex;align-items:center;gap:11px;flex-wrap:wrap;color:var(--a);min-height:16px}.group{display:flex;gap:4px;align-items:center;min-height:12px}.unit{display:inline-block;flex-shrink:0;width:7px;height:7px;background:currentColor;border-radius:6px}.unit.long{width:21px}.unit.now{color:white;box-shadow:0 0 10px 3px #ffa633aa}.space{height:12px;border-right:1px solid currentColor;opacity:.5;transform:rotate(25deg)}\n.sub .code{gap:7px}.sub .group{gap:3px}.sub .unit{height:4px;width:4px}.sub .long{width:12px}\n.wave{flex:1;min-width:0}.wave .small{margin-top:4px;font-variant-numeric:tabular-nums;font-size:12px}.actions{margin-top:11px;gap:6px;flex-wrap:wrap}\n.actions button{color:#d1d7da;font-weight:500;font-size:13px;min-height:32px;padding:3px 8px;border-radius:8px;margin-left:-4px}\n.actions button svg{width:16px;height:16px}.actions button.on{color:var(--a)}.actions time,.stamp{margin-left:auto;color:var(--muted);font-size:11.5px;display:flex;align-items:center;gap:5px}.stamp svg{width:16px;color:var(--green)}\n.answer{font-weight:600;font-size:16px;margin-top:10px;letter-spacing:.8px;overflow-wrap:anywhere}.guess{display:flex;align-items:center;gap:8px;padding-top:8px;flex-wrap:wrap}.guess input{border:1px solid var(--line);width:130px;flex:1;min-width:60px;background:#11171b;border-radius:8px;padding:7px 10px;text-transform:uppercase}.guess button{color:var(--a);padding:5px 4px}.guess p{width:100%;font-size:13px;color:var(--green)}\n.composer{padding:15px clamp(14px,3vw,32px) 19px;background:#161c21;border-top:1px solid var(--line)}\n.composeTop{min-height:44px;margin-bottom:12px}.draft{gap:12px;min-width:0;justify-content:start}.draft .code{max-height:54px;overflow:auto;gap:8px}.draft .unit{height:6px;width:6px}.draft .long{width:18px}#letters{font-size:14px;letter-spacing:.5px;overflow-wrap:anywhere}.draft .empty{display:flex;align-items:center;gap:10px;color:var(--muted);font-size:14px}\n.actionRight{gap:2px}.keys{gap:9px}.key,.pad,.send{height:64px;border-radius:15px;background:#242d34;border:1px solid #ffffff0f;box-shadow:inset 0 -3px 0 #0002;touch-action:none;user-select:none;-webkit-user-select:none}\n.key{flex:1;gap:11px;flex-direction:row;color:var(--a);background:linear-gradient(#393023,#30291f);border:1px solid #e9a44855;font-weight:650}\n.key.active,.pad:active{background:var(--a);color:#24190b;box-shadow:0 0 25px #ffc16a26;transform:translateY(1px)}.key svg{width:24px;height:24px}\n.pad{flex:0 1 66px;font-size:24px;color:#e5e8eb}.send{flex:0 1 96px;background:var(--a);color:#211607;font-weight:650}.send:disabled{background:#3b454c;color:#a3afb7;opacity:.78}.hint{text-align:center;color:var(--muted);font-size:12px;margin-top:11px}\nkbd{font-family:inherit;border:1px solid #ffffff25;padding:1px 6px;border-radius:5px}.back,.phone{display:none}\ndialog{border:1px solid #ffffff25;background:#1a2127;border-radius:20px;max-width:min(92vw,420px);padding:20px;color:var(--fg)}dialog::backdrop{background:#040608bb;backdrop-filter:blur(4px)}dialog p{margin:15px 0;font-size:14px;line-height:1.5;color:#c6cdd2}.alphabet{display:grid;grid-template-columns:repeat(4,1fr);gap:10px;font-size:13px}.alphabet b{font-weight:650;color:var(--a);font-family:monospace}\n@media(max-width:840px){#app{width:98vw}.panel{grid-template-columns:265px 1fr}.person{padding:12px 7px}.person .code{max-width:90px}.desktop{display:none}.phone{display:inline}.tools{gap:4px}.toolbar{padding:12px}#log{padding:16px}.me,.msg{max-width:95%}}\n@media(max-width:700px){#app{width:100%;padding:0;max-height:none}header{height:52px;padding:0 16px;background:#12181d}.logo{font-size:13px;gap:8px}.logo b{font-size:16px}.logo svg:first-child{width:24px}header .mark{font-size:11px}.panel{border-radius:0;border:0;display:flex}.panel>*{flex:1;min-width:0}aside{display:none;border:none}.inbox aside{display:flex}.inbox main{display:none}.back{display:inline-flex;width:28px}.profile{gap:8px}.avatar{height:38px;width:38px;font-size:13px}.profile h2{font-size:15px}.profile .small{font-size:11.5px}.chip{border:none;background:transparent;padding:0 1px}.chip svg{display:none}#log{gap:15px;padding:15px 14px}.bubble{padding:12px 14px 9px}.msg{min-width:min(244px,100%)}.me{min-width:min(207px,100%)}.playrow{gap:12px}.code{gap:9px}.unit{width:6px;height:6px}.unit.long{width:17px}.group{gap:3px}.actions{margin-top:6px}.actions button{font-size:12.5px;min-height:36px}.composer{padding:10px 14px max(13px,env(safe-area-inset-bottom))}.keys{gap:7px}.pad{flex:0 0 47px}.send{flex:0 0 54px}.key,.pad,.send{height:60px}.key{gap:7px;font-size:14px}.send span{display:none}.composeTop{margin-bottom:7px}.draft .empty{font-size:13px}.actionRight{gap:0}.hint{margin-top:9px}.person .code{max-width:140px}}\n@media(max-height:610px){header{display:none}.hint{display:none}.toolbar{padding:6px 10px}.composer{padding:6px 10px}.key,.pad,.send{height:48px}.composeTop{margin-bottom:3px}.panel{border-radius:0}#app{padding:0}}\n\n.modes{display:flex;padding:3px;gap:2px;background:#0d1216;border:1px solid #ffffff0c;border-radius:12px}\n.modes button{font-size:13px;padding:6px 14px;border-radius:9px;color:var(--muted);font-weight:600}\n.modes button[aria-pressed=true]{color:var(--a);background:#352c21;box-shadow:inset 0 0 0 1px #f6bb641f}\n.modeRow{display:flex;align-items:center;justify-content:space-between;gap:10px}\n.modeRow button svg{width:16px;height:16px}\n.composer{padding-top:12px;padding-bottom:14px}\n.composeTop{margin:7px 0 8px;gap:8px}.draft{flex:1}.draft>div{width:100%;min-width:0}.draft .empty{color:#a7b0b6}\n#letters{white-space:nowrap;overflow-x:auto;scrollbar-width:none;color:#ede7dd;font-size:14px;margin-top:3px}\n#rig,.retro .pad,.retro .send span{display:none}.retro .key>span{display:none!important}\n.retro #rig{display:block;width:100%;height:auto;pointer-events:none}\n#rig svg{width:100%;height:auto;max-height:clamp(109px,19dvh,184px);display:block;fill:initial;stroke:none;stroke-width:1;overflow:visible}\n.retro .key,.retro .key:hover,.retro .key.active{box-shadow:none;border:0;background:none;transform:none;filter:none;height:auto;margin:auto;max-width:518px;cursor:pointer;touch-action:none}\n.retro .keys{justify-content:center}\n.retro .send{height:40px;width:48px;flex:0 0 48px;border-radius:12px;opacity:1;margin-left:6px}\n#lamp{opacity:0}#lever{transform-origin:219px 84px;transition:transform .058s cubic-bezier(.44,1.4,.4,1)}\n.key.active #lever,.sounding #lever{transform:rotate(5.15deg);transition:transform 20ms ease-out}\n.key.active #lamp,.sounding #lamp{opacity:1;filter:drop-shadow(0 0 6px #ffbc36) drop-shadow(0 0 13px #ffc970)}\n#ribbon{display:flex;align-items:center;height:18px;gap:3px;flex:1;max-width:210px;overflow:hidden;mask-image:linear-gradient(90deg,transparent,#000 55%);color:#73858a}\n#ribbon i{display:block;min-width:3px;height:3px;flex:1;border-radius:6px;background:currentColor}\n#ribbon i.hot{background:var(--a);height:13px}#ribbon i:nth-child(3n).hot{height:18px}\n#textEntry::placeholder{text-transform:none;font-size:14px}.typing #textEntry{display:block}.typing #letters,.typing .empty{display:none}.typing #draft{display:block}\n#soundState{font-size:12px;min-width:54px;font-family:Consolas,monospace;letter-spacing:1px;color:var(--muted)}\n#soundState.on{color:var(--a)}\n#draftContent:empty{display:none}.key.active{border-color:#ffda9a}\n.hint{margin-top:8px}\n.retro .hint{margin-top:5px}\n@media(max-width:700px){.modes button{padding:6px 12px;font-size:12.5px}.modes button svg{display:none}\n#ribbon{max-width:120px}.composer{padding:9px 14px max(9px,env(safe-area-inset-bottom))}.composeTop{margin:4px 0 6px}.actionRight .square{width:34px}\n.retro .send{width:41px;flex:0 0 41px;margin-left:4px}.retro .keys{gap:0}\n.retro #rig svg{max-height:159px}#log{gap:12px;padding-top:11px;padding-bottom:12px}.hint{font-size:11.75px}.draft .empty{font-size:13px}\n#ribbon{gap:2px}#ribbon i{min-width:1px}.draft .code{max-height:34px}\n}\n@media(max-width:357px){#soundState,.draft .empty svg,.label.live{display:none}.draft .empty{font-size:12px}.modeRow{gap:5px}.actionRight .square{width:32px}}\n@media(max-height:620px){.retro #rig svg{max-height:103px}#ribbon{display:none}.hint{display:none}.composeTop{margin:0}.modeRow{height:38px}.composer{padding:6px 12px}}\n@media(max-height:480px) and (min-width:500px){.composer{display:grid;grid-template-columns:1fr 1fr;align-items:center;gap:4px 12px}.modeRow{grid-area:1/1}.keys{grid-area:1/2/3/3}.composeTop{grid-area:2/1}.composer .pad{flex-basis:34px}.composer .key>span:first-child,.composer .send span{display:none}.composer .send{flex-basis:42px}}\n@media(min-width:701px){#log{gap:16px;padding-top:16px;padding-bottom:16px}.bubble{padding:14px 18px 10px}.actions{margin-top:9px}}\n@media(max-width:700px){.retro .key{width:100%}}\n:host{height:100dvh}\n@media(prefers-reduced-motion:reduce){#lever{transition:none!important}}\n\n:host{display:block;background:none;height:auto;overflow:visible}\n[hidden]{display:none!important}\n#app{width:100%;max-height:none;height:clamp(460px,calc(100dvh - 200px),910px);padding:0}\n#app header{display:flex;height:56px;padding:0 6px 0 0;background:transparent}\n#app .logo{gap:7px}\n#app .logo .desktop{display:none}\n#app .logo svg{width:20px;height:20px}\n#app .logo b{font-size:16px}\n#app .tools{gap:5px}\n#app .profile{min-width:0}\n#who{max-width:30vw;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}\n#app .person strong{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}\n#app .privacy{line-height:1.55}\n#app .msg.live .bubble{border-left-color:#74d4b2}\n#app .older{width:100%;padding:6px;color:var(--a);font-size:13px}\n#app .stamp{font-variant-numeric:tabular-nums}\n#app .msg .code{max-height:120px;overflow:auto;padding:4px 0}\n#app .msg .wave,#app .info{min-width:0}\n#status{font-size:12px;max-width:160px;line-height:1.1}\n#app .panel.empty{display:block}\n#app .empty aside{display:flex;height:100%}\n#app .empty main{display:none}\n#connect{color:var(--a)}\n#app.live #connect{background:#813436;color:#fff;border-color:#f18d8a90}\n#app.live .person:not(.selected),#app.live #back,#app.live #new,#app.live .actions .try,#app.live .actionRight,#app.live #send{display:none}\n#app.live #detail{color:var(--green)}\n#app.receiving #detail{color:white;text-shadow:0 0 8px #55fbad}\n#app.receiving .toolbar{background:#124333}\n#incoming{width:100vw;max-width:none;height:100dvh;max-height:none;margin:0;position:fixed;border:0;border-radius:0;padding:0;inset:0;background:radial-gradient(ellipse at 50% 30%,#3a3022,#10171a 72%)}\n#incoming::backdrop{background:#10171a}\n.callBody{display:flex;flex-direction:column;align-items:center;justify-content:center;gap:22px;min-height:100%;text-align:center;padding:32px 20px}\n.callBody h1{font-size:clamp(24px,4vw,37px);overflow-wrap:anywhere;max-width:100%}\n.callBody p{margin:0}\n.pulseCall{width:118px;height:118px;border-radius:50%;color:#ffc275;background:#ffbc5d18;border:1px solid #e0b56d66;display:flex;align-items:center;justify-content:center;animation:ripple 2s infinite}\n.pulseCall svg{width:54px;height:54px}\n@keyframes ripple{0%{box-shadow:0 0 0 0 #ffcf8755}100%{box-shadow:0 0 0 32px transparent}}\n@media(prefers-reduced-motion:reduce){.pulseCall{animation:none}}\n.callActions{display:flex;gap:60px;margin-top:6vh}\n.callActions button{flex-direction:column;gap:12px;font-weight:600}\n.callActions button span{border-radius:50%;width:72px;height:72px;display:grid;align-items:center;justify-content:center;color:white;background:#c7464f}\n.callActions button span svg{height:30px;width:30px}\n#accept span{background:#1e996d}\n@media(max-width:700px){#app{height:calc(100dvh - 150px);min-height:395px}#app .toolbar{padding:8px 9px}#app .logo span[data-icon]{display:none!important}#app .logo{gap:3px}#app .chip{padding:0}#app #status{max-width:118px}.profile{gap:5px}#app .toolbar .avatar{height:32px;width:32px}#app #face{display:none}#who{max-width:38vw}#app .toolbar .small{font-size:11px}}\n:host(.phoneHost) #app{height:100dvh;min-height:0}\n:host(.phoneHost) .panel{border-radius:0}\n@media(max-height:510px){#app header{height:42px}.callBody{gap:8px}.pulseCall{height:70px;width:70px}.callActions{margin-top:5px}}\n</style>\n<div id="app" class="inbox">\n<header><div class="logo"><button class="square" id="exit" aria-label="Return to Morse" data-icon="back"></button><span data-icon="wave"></span><span class="desktop">Hobbies</span><span class="sep desktop">/</span>Morse<span class="sep">/</span><b>Chat</b></div><div class="tools"><span class="small mark" id="status" role="status">Connecting…</span><button id="alerts" class="square" aria-label="Phone alerts" data-icon="bell" hidden></button><button class="square" id="help" data-icon="help" aria-label="Morse guide"></button></div></header>\n<div class="panel">\n<aside><div class="between"><h1>Messages</h1><button class="square plus" data-icon="new" id="new" aria-label="New message"></button></div>\n<label class="search"><span data-icon="search"></span><input id="search" type="search" placeholder="Find a member" aria-label="Find a member"></label><div class="label" id="listTitle">Direct messages</div><div id="people"></div>\n<p class="small privacy"><span data-icon="lock"></span>Only Morse signals are shared. Your guesses stay on this device.</p></aside>\n<main><div class="toolbar between">\n<div class="profile"><button class="square back" id="back" data-icon="back" aria-label="All messages"></button><div id="face"></div><div><h2 id="who"></h2><p class="small" id="detail">Morse · Direct message</p></div></div>\n<div class="tools"><label class="chip"><span data-icon="speed"></span><select id="speed" aria-label="Playback speed in words per minute"><option>8 WPM</option><option selected>12 WPM</option><option>16 WPM</option><option>20 WPM</option><option>25 WPM</option></select></label><button id="connect" class="square filled" data-icon="cable" aria-label="Start a live Morse call"></button></div></div>\n<div id="log" role="log" aria-label="Conversation"></div>\n<div class="composer">\n<div class="modeRow"><div class="modes" role="group" aria-label="Key style"><button id="simple" aria-pressed="true">Simple</button><button id="retro" aria-pressed="false">Retro</button></div><span id="ribbon" aria-hidden="true"></span><span id="soundState">READY</span></div><div class="composeTop"><div class="draft" id="draft"><div id="draftContent" aria-live="polite"></div></div><div class="actionRight">\n<button class="square" id="review" aria-label="Listen to draft"></button><button class="square" id="undo" data-icon="erase" aria-label="Delete last signal"></button></div></div>\n<div class="keys">\n<button class="pad" id="dot" aria-label="Dot"><i class="unit"></i></button><button class="pad" id="dash" aria-label="Dash"><i class="unit long"></i></button>\n<button class="key" id="key" aria-label="Morse key, tap for dot or hold for dash"><div id="rig" aria-hidden="true">\n<svg viewBox="0 0 520 188" preserveAspectRatio="xMidYMid meet">\n<defs>\n <linearGradient id="wood" x2="0" y2="1"><stop stop-color="#956044"/><stop offset=".15" stop-color="#623822"/><stop offset=".93" stop-color="#321b11"/><stop offset="1" stop-color="#67391f"/></linearGradient>\n <pattern id="grain" width="80" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(-2)"><path d="M0 1H80M0 3Q40 5 80 3M0 6H80" stroke="#efa168" stroke-opacity=".11" stroke-width=".8" fill="none"/></pattern>\n <linearGradient id="plate" x2=".2" y2="1"><stop stop-color="#40423c"/><stop offset=".35" stop-color="#2a302e"/><stop offset="1" stop-color="#171e1e"/></linearGradient>\n <linearGradient id="brass"><stop stop-color="#5a3617"/><stop offset=".11" stop-color="#b2803e"/><stop offset=".24" stop-color="#fce0a2"/><stop offset=".4" stop-color="#c2914e"/><stop offset=".7" stop-color="#8e5a2c"/><stop offset=".88" stop-color="#efbd70"/><stop offset="1" stop-color="#5a3617"/></linearGradient>\n <linearGradient id="strip" x2="0" y2="1"><stop stop-color="#ffdf90"/><stop offset=".12" stop-color="#eac180"/><stop offset=".19" stop-color="#94602b"/><stop offset=".42" stop-color="#ffd990"/><stop offset=".7" stop-color="#b67b37"/><stop offset=".93" stop-color="#684117"/><stop offset="1" stop-color="#efc98e"/></linearGradient>\n <linearGradient id="rubber"><stop stop-color="#0b0a0b"/><stop offset=".18" stop-color="#242527"/><stop offset=".33" stop-color="#444344"/><stop offset=".6" stop-color="#141316"/><stop offset=".9" stop-color="#08090a"/><stop offset="1" stop-color="#45423a"/></linearGradient>\n <radialGradient id="cap" cx="34%" cy="15%" r="82%"><stop stop-color="#626266"/><stop offset=".3" stop-color="#333235"/><stop offset=".75" stop-color="#151518"/><stop offset="1" stop-color="#060609"/></radialGradient>\n <radialGradient id="dial" cx=".43" cy=".32"><stop stop-color="#ffda86"/><stop offset=".45" stop-color="#c5772f"/><stop offset="1" stop-color="#733910"/></radialGradient>\n <g id="bolt"><circle r="5" fill="#070907"/><circle r="4.3" cy="-.6" fill="url(#brass)"/><path d="M-3 1.3L3 -2" stroke="#674528" stroke-width="1.5"/></g>\n <g id="terminal"><rect x="-15" y="-7" width="30" height="11" rx="3" fill="url(#brass)"/><rect x="-6" y="-44" width="12" height="39" fill="url(#brass)"/><rect x="-13" y="-36" width="26" height="16" rx="3" fill="url(#brass)"/><ellipse cy="-36" rx="12" ry="3" fill="url(#strip)"/><path d="M-11 -32v9m3-9v9m3-9v9m3-9v9m3-9v9m3-9v9m3-9v9m3-9v9" fill="none" stroke="#553115" stroke-width="1" opacity=".68"/><ellipse cy="-43" rx="6" ry="2" fill="#c38c52"/></g>\n</defs>\n<rect x="2" y="3" width="516" height="182" rx="23" fill="url(#wood)" stroke="#a46d49"/>\n<rect x="3" y="4" width="514" height="180" rx="23" fill="url(#grain)"/>\n<rect x="11" y="11" width="498" height="163" rx="15" fill="#130f0c" stroke="#a3744e"/>\n<rect x="14" y="13" width="492" height="158" rx="14" fill="url(#plate)" stroke="#48463e"/>\n<use href="#bolt" x="29" y="28"/><use href="#bolt" x="491" y="28"/><use href="#bolt" x="29" y="157"/><use href="#bolt" x="491" y="157"/>\n<g fill="#ddc59b" font-size="11" font-family="Consolas,monospace" font-weight="600" letter-spacing="2">\n<text x="54" y="37">T E L E G R A P H</text><text x="58" y="64" font-size="10">TX</text><text x="234" y="36" fill="#b29b72">MK. 01</text>\n</g>\n<circle cx="92" cy="60" r="11" fill="url(#brass)"/><circle cx="92" cy="60" r="9.4" fill="#17130c"/><circle cx="92" cy="60" r="7.3" fill="url(#dial)"/>\n<circle id="lamp" cx="92" cy="60" r="7" fill="#fff4b4"/><ellipse cx="90" cy="57" rx="3" ry="1.7" fill="#fff3c7" opacity=".75"/>\n<ellipse cx="278" cy="143" rx="203" ry="15" fill="#000" opacity=".39"/>\n<rect x="58" y="133" width="404" height="14" rx="6" fill="url(#rubber)" stroke="#0b0c09" stroke-width="2"/>\n<rect x="60" y="129" width="400" height="9" rx="4" fill="#352721" stroke="#ca9c58"/>\n<rect x="63" y="129" width="394" height="4" rx="2" fill="url(#strip)"/>\n<use href="#terminal" x="91" y="125"/>\n<path d="M92 110Q103 124 149 120M149 120H403" stroke="#b75c24" stroke-width="3" fill="none"/>\n<rect x="135" y="54" width="14" height="69" rx="5" fill="url(#brass)"/>\n<rect x="124" y="54" width="36" height="13" rx="4" fill="url(#brass)"/>\n<rect x="120" y="68" width="44" height="5" rx="2" fill="url(#strip)"/>\n<rect x="123" y="120" width="39" height="8" rx="2" fill="url(#brass)"/>\n<rect x="309" y="119" width="44" height="9" rx="4" fill="url(#brass)"/>\n<path d="M315 120l32-6-32-3 32-6-32-3 32-6-32-3 32-6-32-3" stroke="#827866" stroke-width="4" stroke-linejoin="round" fill="none"/>\n<path d="M315 119l32-6-32-3 32-6-32-3 32-6-32-3 32-6-32-3" stroke="#ebddc1" stroke-width="1.4" stroke-linejoin="round" fill="none"/>\n<rect x="377" y="117" width="44" height="11" rx="3" fill="url(#brass)"/><rect x="387" y="106" width="24" height="13" rx="2" fill="url(#brass)"/><rect x="391" y="103" width="16" height="5" rx="1" fill="#bdb5a1"/>\n<g id="lever">\n <path d="M128 82L409 67l1 16-282 15Z" fill="#100e0b" opacity=".6"/>\n <g transform="rotate(-3 219 84)">\n <rect x="122" y="75" width="298" height="17" rx="4" fill="url(#strip)" stroke="#f6d393" stroke-width=".7"/>\n <rect x="393" y="89" width="14" height="7" fill="url(#brass)"/>\n <rect x="388" y="53" width="24" height="22" fill="url(#brass)"/>\n <rect x="363" y="58" width="74" height="9" rx="4" fill="url(#strip)"/>\n <rect x="346" y="37" width="108" height="27" rx="13" fill="url(#rubber)" stroke="#0c0a08" stroke-width="1.4"/>\n <ellipse cx="400" cy="39" rx="54" ry="18" fill="url(#cap)" stroke="#797064" stroke-width="1.5"/>\n <ellipse cx="400" cy="39" rx="43" ry="12" fill="none" stroke="#6b6660" stroke-opacity=".5"/>\n <path d="M355 36 Q373 20 417 26" fill="none" stroke="#c9bb9c" stroke-width="1.5" opacity=".58"/>\n </g>\n</g>\n<path d="M184 129L201 76Q218 51 237 76L254 129Z" fill="url(#brass)" stroke="#513116" stroke-width="2"/>\n<rect x="178" y="120" width="82" height="9" rx="3" fill="url(#brass)"/>\n<circle cx="219" cy="84" r="21" fill="url(#strip)" stroke="#493219"/><circle cx="219" cy="84" r="15" fill="#443220"/><circle cx="219" cy="84" r="12.5" fill="url(#brass)"/><path d="M211 89l16-10" stroke="#604127" stroke-width="3.5" stroke-linecap="round"/>\n</svg></div><span data-icon="wave"></span><span id="keyName">Hold to key</span></button>\n<button class="send" id="send" disabled aria-label="Send Morse"><span>Send</span><i data-icon="send"></i></button></div>\n<div class="hint"><span class="desktop">Hold <kbd>Space</kbd> or tap the key </span><span class="phone">Tap for dot · Hold for dash </span>· Pause for a new letter</div>\n</div></main></div></div>\n<dialog id="guide"><div class="between"><h2>Morse guide</h2><button class="square" id="dismiss" data-icon="close" aria-label="Close"></button></div><p>Play a message at your own speed. Try decoding it by ear, or tap Translate at any time.</p><p>Tap for a dot or hold for a dash. A short pause starts another letter. Wait a little longer for a word break. The lever sounds while you press it. Switch between Simple and Retro at any time. Press Space to key on a computer. The arrow sends when you’re ready.</p><div class="alphabet" id="alphabet"></div><p class="small">Start a wire call to key together. Only after acceptance will each signal be heard and saved in the DM as you go.</p></dialog>\n<dialog id="incoming"><div class="callBody"><div class="label" id="callLabel">Incoming Morse call</div><div class="pulseCall" data-icon="cable"></div><h1 id="caller"></h1><p>Morse only · Signals appear in this chat</p><div class="callActions"><button id="decline"><span data-icon="close"></span><b>Decline</b></button><button id="accept"><span data-icon="cable"></span>Accept</button></div></div></dialog>\n<dialog id="alertPanel"><div class="between"><h2>Phone alerts</h2><button id="closeAlerts" class="square" data-icon="close" aria-label="Close"></button></div><p>Messages are grouped by conversation. To hide the idle status, turn off only Morse connection in Android settings. Calls and messages stay on.</p><button id="indicator" class="chip">Hide connection status</button> <button id="delivery" class="chip"></button><p id="fsInfo"></p><button id="fullSettings" class="chip">Full-screen call settings</button></dialog>'
  document.body.append(shell)

  const icons = {
    cable:
      'M3 8h5v8H3m0-4H1m7-2h3M8 14h3M21 8h-5v8h5m0-4h2m-7-2h-3m3 4h-3M7 5l2-3M7 19l2 3M17 5l-2-3m2 17-2 3',
    bell: 'M4 18h16l-2-3V9a6 6 0 0 0-12 0v6zM10 21h4',
    wave: 'M2 10v4m4-8v12m4-16v20M14 7v10m4-13v16m4-10v4',
    new: 'M14 4H6a3 3 0 0 0-3 3v11a3 3 0 0 0 3 3h11a3 3 0 0 0 3-3v-7M17 3l4 4m-1-5 2 2-11 11-4 1 1-4Z',
    search: 'M17 10A7 7 0 1 1 3 10a7 7 0 1 1 14 0m-2 5 6 6',
    lock: 'M5 10h14v11H5zM8 10V7a4 4 0 0 1 8 0v3m-4 5v1',
    back: 'm15 5-7 7 7 7',
    speed: 'M3 18a10 10 0 1 1 18 0M12 14l5-6m-5 6v.5',
    help: 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M9 9a3 3 0 1 1 5 2c-1 1-2 1-2 3m0 3v.2',
    erase: 'M3 12 9 4h13v16H9Z M12 9l6 6m0-6-6 6',
    send: 'M22 2 2 10l8 4 4 8Z M10 14 22 2',
    play: 'M7 4 20 12 7 20Z',
    stop: 'M6 6h12v12H6z',
    listen: 'M3 17v-5a9 9 0 0 1 18 0v5M3 13h4v7H5a2 2 0 0 1-2-2Zm18 0h-4v7h2a2 2 0 0 0 2-2Z',
    translate: 'M2 5h12M8 2v3m4 0c0 5-4 10-9 12m2-9c1 3 3 5 6 7m1 6 5-13 5 13m-8-4h6',
    pen: 'm4 16 13-13 4 4L8 20l-5 1Zm10-10 4 4',
    read: 'm1 12 5 5 10-10m-6 8 2 2L23 6',
    close: 'M6 6l12 12m0-12L6 18',
  }
  const $ = (id) => ui.getElementById(id),
    svg = (k) => '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="' + icons[k] + '"/></svg>'
  ui.querySelectorAll('[data-icon]').forEach((e) => {
    e.innerHTML = svg(e.dataset.icon)
    if (!e.matches('button')) e.style.display = 'flex'
    else if (e.ariaLabel) e.title = e.ariaLabel
  })
  $('alphabet').innerHTML = Object.keys(MORSE)
    .sort()
    .filter((c) => /^[A-Z0-9]$/.test(c))
    .map((c) => '<div>' + c + ' <b>' + MORSE[c] + '</b></div>')
    .join('')

  $('app').hidden = true
  const inverse = Object.fromEntries(Object.entries(MORSE).map(([k, v]) => [v, k]))
  const decode = (s) =>
    s
      .trim()
      .split(' ')
      .map((v) => (v === '/' ? ' ' : inverse[v] || '□'))
      .join('')
  function signal(code) {
    return (
      '<div class="code" role="img" aria-label="' +
      code.replaceAll('.', ' dot ').replaceAll('-', ' dash ').replaceAll('/', ' word ') +
      '">' +
      code
        .split(' ')
        .map((g) =>
          g === '/'
            ? '<i class="space"></i>'
            : '<div class="group">' +
              [...g].map((s) => '<i class="unit ' + (s === '-' ? 'long' : '') + '"></i>').join('') +
              '</div>',
        )
        .join('') +
      '</div>'
    )
  }
  function unitTime() {
    return 1.2 / parseInt($('speed').value)
  }
  function segments(code) {
    let t = 0
    const list = []
    for (const word of code.trim().split(' / ')) {
      for (const group of word.split(' ')) {
        for (const ch of group) {
          const d = ch === '.' ? 1 : 3
          list.push({ t, d })
          t += d + 1
        }
        t += 2
      }
      t += 4
    }
    return list
  }

  // The host owns the socket on Android. No account token enters the WebView.
  let member,
    call,
    remoteStop,
    remoteTimeout,
    ringTimer,
    wireTick,
    timing,
    session,
    connectedAt = 0
  let chats = [],
    visible = false,
    online = false,
    enabled = false,
    dead = false,
    reconnect,
    attempts = 0,
    requested = '',
    opening = false,
    backlog = [],
    statusTimer
  const app = $('app'),
    dialog = $('incoming'),
    panel = ui.querySelector('.panel'),
    log = $('log'),
    isLive = () => call?.state === 'live'
  function status(text, flash = false) {
    clearTimeout(statusTimer)
    $('status').textContent = text
    if (flash) statusTimer = setTimeout(() => status(online ? 'Connected' : 'Reconnecting…'), 3500)
  }
  function escapeName(s) {
    const el = document.createElement('span')
    el.textContent = s
    return el.innerHTML
  }
  const avatar = (c) =>
    '<div class="avatar" style="--ink:' +
    c.color +
    '">' +
    escapeName(
      c.name
        .split(/\s+/)
        .slice(0, 2)
        .map((w) => w[0])
        .join(''),
    ) +
    '</div>'
  function people() {
    $('people').replaceChildren()
    const match = $('search').value.trim().toLowerCase()
    panel.classList.toggle('empty', chats.length === 0)
    chats
      .filter((c) => c.name.toLowerCase().includes(match))
      .sort((a, b) => b.recent - a.recent)
      .forEach((c) => {
        const el = document.createElement('button'),
          last = c.messages.at(-1)
        el.className = 'person' + (c === member ? ' selected' : '')
        el.innerHTML =
          avatar(c) +
          '<div class="info"><div class="between"><strong>' +
          escapeName(c.name) +
          '</strong><time>' +
          (last?.time || '') +
          '</time></div><div class="between sub">' +
          (c.draft
            ? 'Draft'
            : last
              ? signal(last.code.slice(0, 22))
              : c.recent
                ? 'Open messages'
                : 'Start a chat') +
          (c.unread ? '<span class="count">' + c.unread + '</span>' : '') +
          '</div></div>'
        el.onclick = () => {
          if (!call) select(c)
        }
        $('people').append(el)
      })
    if (!$('people').childElementCount)
      $('people').textContent = !online
        ? 'Connecting…'
        : chats.length
          ? 'No matching members'
          : 'No other household members have access to Hobbies.'
  }
  function select(c) {
    if (!c) return
    stop()
    abortKey()
    member = c
    $('search').value = ''
    app.classList.remove('inbox')
    for (const v of ribbon.children) v.classList.remove('hot')
    render()
    emit({ op: 'history', peer: c.id })
  }
  function render() {
    people()
    log.replaceChildren()
    if (!member) return
    $('face').innerHTML = avatar(member)
    $('who').textContent = member.name
    if (member.more) {
      const btn = document.createElement('button')
      btn.className = 'older'
      btn.textContent = 'Older messages'
      btn.onclick = () =>
        emit({
          op: 'history',
          peer: member.id,
          before: member.messages[0]?.id,
        })
      log.append(btn)
    }
    if (!member.messages.length) log.innerHTML = '<div class="day">Key your first message</div>'
    for (const m of member.messages) paint(m)
    draft()
    scrollToEnd()
  }
  function paint(m) {
    const i = m.id
    const a = document.createElement('article'),
      seq = segments(m.code),
      last = seq.at(-1),
      dur = (last.t + last.d) * unitTime()
    a.className = 'msg' + (m.mine ? ' me' : '') + (m.live ? ' live' : '')
    a.dataset.mid = m.id
    a.innerHTML =
      '<div class="bubble"><div class="playrow"><button class="play" aria-label="Play message ' +
      (i + 1) +
      '">' +
      svg('play') +
      '</button><div class="wave">' +
      signal(m.code) +
      '<div class="small">' +
      dur.toFixed(1) +
      ' s</div></div></div><div class="answer" hidden></div><div class="actions"><button class="reveal">' +
      svg('translate') +
      'Translate</button>' +
      (!m.mine ? '<button class="try">' + svg('pen') + 'Try</button>' : '') +
      '<span class="stamp">' +
      (m.live ? 'Wire · ' : '') +
      m.time +
      (m.mine && m.seen ? svg('read') : '') +
      '</span></div></div>'
    const find = (s) => a.querySelector(s),
      answer = find('.answer'),
      reveal = find('.reveal'),
      btn = find('.play')
    btn.onclick = () => play(m.code, btn, find('.code'))
    const show = () => {
      answer.textContent = decode(m.code)
      answer.hidden = !m.shown
      reveal.innerHTML = svg('translate') + (m.shown ? 'Hide' : 'Translate')
      reveal.classList.toggle('on', !!m.shown)
    }
    show()
    reveal.onclick = () => {
      m.shown = !m.shown
      show()
      if (m.shown) {
        find('form')?.remove()
        a.scrollIntoView({ block: 'nearest' })
      }
    }
    if (!m.mine)
      find('.try').onclick = () => {
        if (find('form')) {
          find('form').remove()
          return
        }
        m.shown = false
        show()
        const form = document.createElement('form')
        form.className = 'guess'
        form.innerHTML =
          '<input aria-label="Your translation" placeholder="Your guess" maxlength="100" autocomplete="off"><button>Check</button><p role="status"></p>'
        form.onsubmit = (e) => {
          e.preventDefault()
          const typed = find('input').value.trim().toUpperCase()
          find('form p').textContent =
            typed === decode(m.code) ? 'Exactly right.' : 'Listen again, or tap Translate.'
        }
        find('.bubble').append(form)
        find('input').focus()
        a.scrollIntoView({ block: 'nearest' })
      }

    const old = log.querySelector('[data-mid="' + m.id + '"]')
    if (old) old.replaceWith(a)
    else {
      log.querySelector('.day')?.remove()
      log.append(a)
    }
  }
  function acknowledge() {
    if (
      !visible ||
      !enabled ||
      !member ||
      document.hidden ||
      getComputedStyle(ui.querySelector('main')).display === 'none' ||
      !member.messages.length
    )
      return
    const last = member.messages.at(-1)
    if (member.unread || member.messages.some((m) => !m.mine && !m.seen)) {
      emit({ op: 'read', peer: member.id, before: last.id })
      member.unread = 0
      for (const m of member.messages) if (!m.mine) m.seen = true
      people()
    }
  }
  function merge(c, x) {
    const old = c.messages.find((m) => m.id === x.id)
    if (old && old.at > x.at) return old
    const t = new Date(x.at),
      today = new Date().toDateString() === t.toDateString()
    const msg = Object.assign(old || {}, {
      code: x.signal,
      id: x.id,
      at: x.at,
      mine: x.mine,
      seen: x.seen,
      live: x.live,
      time:
        (today
          ? ''
          : t.toLocaleDateString(undefined, {
              month: 'short',
              day: 'numeric',
            }) + ' ') + t.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }),
    })
    if (!old) c.messages.push(msg)
    c.recent = Math.max(c.recent, x.id)
    return msg
  }
  function remoteOff() {
    clearTimeout(remoteTimeout)
    remoteStop?.(0.045)
    remoteStop = null
    app.classList.remove('receiving')
  }
  function finish(note) {
    if (!call) return
    abortKey()
    remoteOff()
    stop()
    clearInterval(ringTimer)
    clearInterval(wireTick)
    if (dialog.open) dialog.close()
    call = null
    app.classList.remove('live')
    $('connect').innerHTML = svg('cable')
    $('connect').ariaLabel = 'Start a live Morse call'
    $('detail').textContent = 'Morse · Direct message'
    hints()
    draft()
    if (note) status(note, true)
  }
  function leave() {
    if (!call) return
    emit({ op: call.state === 'ring' ? 'decline' : 'end', call: call.id })
    finish('Ended')
  }
  function accept() {
    if (call?.state !== 'ring') return
    call.accepting = true
    audio()
    emit({ op: 'accept', call: call.id })
    $('accept').disabled = true
  }
  function showCall() {
    const c = chats.find((c) => c.id === call.peer)
    const incoming = call.state === 'ring'
    $('caller').textContent = c?.name || 'Household member'
    $('accept').hidden = !incoming
    $('accept').disabled = false
    $('decline').querySelector('b').textContent = incoming ? 'Decline' : 'Cancel'
    $('callLabel').textContent = incoming ? 'Incoming Morse call' : 'Calling…'
    if (!dialog.open) dialog.showModal()
    if (incoming && requested === call.id) {
      requested = ''
      accept()
      return
    }
    if (!mobile || visible) {
      const ping = () => {
        if (context?.state === 'running') {
          beep(context.currentTime, 0.135, 590)
          beep(context.currentTime + 0.18, 0.135, 740)
        }
      }
      ping()
      clearInterval(ringTimer)
      ringTimer = setInterval(ping, 3500)
    }
  }
  function receive(x) {
    if (dead || !enabled) return
    if (x.event === 'offline') {
      disconnected()
      return
    }
    if (x.event === 'ping') {
      emit({ op: 'pong' })
      return
    }
    if (x.event === 'ready') {
      online = true
      attempts = 0
      status('Connected')
      emit({ op: 'list' })
      draft()
      return
    }
    if (x.event === 'list') {
      chats = x.people.map((item, i) =>
        Object.assign(
          chats.find((c) => c.id === item.id) || {
            messages: [],
            draft: '',
            color: ['#87d8bd', '#93baf4', '#df9eb0', '#b9a2fd'][i % 4],
            end: 0,
          },
          item,
        ),
      )
      if (!chats.includes(member)) member = null
      if (!member && chats.length) member = chats[0]
      if (visible) {
        render()
        if (member) emit({ op: 'history', peer: member.id })
      } else people()
      if (call && call.state !== 'live' && !dialog.open) showCall()
      signalNotice()
      if (opening) {
        const action = opening
        opening = false
        enter()
        const c = chats.find((c) => 'dm:' + c.thread === action) || chats.find((c) => c.unread > 0)
        if (c && !call) select(c)
      }
      for (const v of backlog.splice(0)) if (chats.some((c) => c.id === v.peer)) receive(v)
      return
    }
    if (x.event === 'error') {
      if (x.op === 'ring' || x.op === 'accept') finish()
      for (const c of chats) if (c.pending === x.nonce) c.pending = null
      status(x.reason, true)
      draft()
      return
    }
    if (x.event === 'ended' || x.event === 'clear') {
      if (call?.id === x.call && !isLive() && x.event === 'clear' && call.accepting) return
      if (call?.id === x.call) finish(x.reason)
      return
    }
    if (x.event === 'down' || x.event === 'up' || x.event === 'cancel') {
      if (!isLive() || x.call !== call.id) return
      remoteOff()
      if (x.event === 'down') {
        remoteStop = beep(audio().currentTime, undefined, 780)
        app.classList.add('receiving')
        remoteTimeout = setTimeout(remoteOff, 4000)
      }
      return
    }
    const c = chats.find((v) => v.id === x.peer)
    if (!c && x.peer) {
      if (backlog.length === 0) emit({ op: 'list' })
      if (backlog.length < 30) backlog.push(x)
      return
    }
    if (x.event === 'ring' || x.event === 'calling') {
      stop()
      abortKey()
      call = { id: x.call, state: x.event, peer: x.peer, end: 0 }
      showCall()
      return
    }
    if (x.event === 'live') {
      clearInterval(ringTimer)
      if (dialog.open) dialog.close()
      call = { id: x.call, state: 'live', peer: x.peer, end: 0 }
      if (!visible) enter()
      select(c)
      app.classList.add('live')
      $('connect').innerHTML = svg('close')
      $('connect').ariaLabel = 'End Morse call'
      hints()
      connectedAt = Date.now()
      const tick = () => {
        const n = Math.floor((Date.now() - connectedAt) / 1000)
        $('detail').textContent =
          'Live wire · ' + Math.floor(n / 60) + ':' + String(n % 60).padStart(2, '0')
      }
      tick()
      wireTick = setInterval(tick, 1000)
      audio()
      return
    }
    if (x.event === 'history') {
      const prior = log.scrollHeight
      if (!x.before) c.messages = []
      for (const item of x.items) merge(c, item)
      c.messages.sort((a, b) => a.id - b.id)
      c.more = x.more
      if (visible && c === member) {
        render()
        if (x.before) log.scrollTop = Math.max(0, log.scrollHeight - prior)
        acknowledge()
      }
      return
    }
    if (x.event === 'message') {
      const m = merge(c, x)
      if (x.mine && x.nonce && c.retry === x.nonce) {
        c.pending = null
        c.retry = null
        c.draft = ''
        if (member === c) draft()
      }
      if (!x.mine && !x.live) {
        c.unread++
        window.dispatchEvent(new Event('lifeos:morse-unread'))
      }
      if (visible && c === member) {
        const follow =
          log.scrollHeight - log.scrollTop - log.clientHeight < 80 || x.mine || isLive()
        paint(m)
        if (follow) {
          scrollToEnd()
          acknowledge()
        }
      }
      people()
      if (!x.mine && !x.live && c.unread > 0) signalNotice()
    }
    if (x.event === 'read') {
      c.unread = c.messages.filter((m) => !m.mine && !m.seen && m.id > x.through).length
      people()
    }
    if (x.event === 'seen') {
      for (const m of c.messages)
        if (m.mine && !m.seen && m.id <= x.through) {
          m.seen = true
          if (c === member && visible) {
            const el = log.querySelector('[data-mid="' + m.id + '"] .stamp')
            if (el) el.insertAdjacentHTML('beforeend', svg('read'))
          }
        }
    }
  }

  let context,
    current = null,
    held = null,
    tone = null
  const composer = ui.querySelector('.composer')
  const reference = document.createElement('details')
  const caption = document.createElement('summary')
  caption.textContent = 'Morse keyboard'
  reference.append(caption)
  const keysheet = document.createElement('div')
  keysheet.style.cssText =
    'display:grid;grid-template-columns:repeat(auto-fit,minmax(38px,1fr));gap:4px;padding:6px 0;max-height:25dvh;overflow:auto'
  for (const c of 'QWERTYUIOPASDFGHJKLZXCVBNM1234567890') {
    if (!MORSE[c]) continue
    const cell = document.createElement('div'),
      code = document.createElement('div')
    cell.style.cssText =
      'background:#ffffff0b;border-radius:8px;padding:4px 1px;text-align:center;font-weight:bold'
    code.style.cssText = 'font:12px monospace;color:var(--a)'
    cell.textContent = c
    code.textContent = MORSE[c]
    cell.append(code)
    keysheet.append(cell)
  }
  reference.style.cssText =
    'grid-column:1/-1;color:var(--fg);font-size:13px;padding:6px 0;cursor:pointer'
  reference.append(keysheet)
  composer.prepend(reference)
  const ribbon = $('ribbon'),
    keys = ui.querySelector('.keys'),
    actions = ui.querySelector('.actionRight')
  let retro = false,
    sounding = false,
    signalFrame = 0,
    releaseFlash = 0,
    synthQueue = []
  ribbon.innerHTML = '<i></i>'.repeat(32)
  function ink(on) {
    if (sounding === on) return
    sounding = on
    composer.classList.toggle('sounding', on)
    $('soundState').classList.toggle('on', on)
    $('soundState').textContent = on ? 'TX ●' : 'READY'
    const step = () => {
      ribbon.firstElementChild.remove()
      const line = document.createElement('i')
      if (sounding) line.className = 'hot'
      ribbon.append(line)
      if (sounding) signalFrame = setTimeout(step, 38)
    }
    clearTimeout(signalFrame)
    step()
  }
  function clack(release = false) {
    if (!retro) return
    const ctx = audio(),
      t = ctx.currentTime
    const n = Math.floor(ctx.sampleRate * 0.028),
      buffer = ctx.createBuffer(1, n, ctx.sampleRate),
      data = buffer.getChannelData(0)
    for (let i = 0; i < n; i++) data[i] = (Math.random() * 2 - 1) * Math.exp((-8 * i) / n)
    const hit = ctx.createBufferSource(),
      gain = ctx.createGain(),
      filter = ctx.createBiquadFilter()
    hit.buffer = buffer
    filter.type = 'bandpass'
    filter.frequency.value = release ? 2040 : 1250
    filter.Q.value = 1.3
    gain.gain.value = release ? 0.17 : 0.29
    hit.connect(filter).connect(gain).connect(ctx.destination)
    hit.start(t)
    for (const hz of release ? [590, 1460] : [260, 975]) {
      const a = ctx.createOscillator(),
        g = ctx.createGain()
      a.frequency.setValueAtTime(hz, t)
      a.frequency.exponentialRampToValueAtTime(hz * 0.67, t + 0.036)
      g.gain.setValueAtTime(release ? 0.035 : 0.064, t)
      g.gain.exponentialRampToValueAtTime(0.0001, t + 0.044)
      a.connect(g).connect(ctx.destination)
      a.start(t)
      a.stop(t + 0.05)
    }
  }
  function scrollToEnd() {
    const log = $('log')
    log.scrollTop = log.scrollHeight
  }
  function switchMode(isRetro) {
    abortKey()
    stop()
    retro = isRetro
    composer.classList.toggle('retro', retro)
    $('simple').setAttribute('aria-pressed', !retro)
    $('retro').setAttribute('aria-pressed', retro)
    ;(retro ? actions : keys).append($('send'))
    hints()
    requestAnimationFrame(scrollToEnd)
  }

  function hints() {
    ui.querySelector('.hint').textContent = isLive()
      ? 'Live · Each press is sent and saved'
      : retro
        ? 'Press the lever · Tap for dot · Hold for dash'
        : 'Tap for dot · Hold for dash · Pause for a new letter'
  }
  $('simple').onclick = () => switchMode(false)
  $('retro').onclick = () => switchMode(true)
  function cutTones() {
    clearTimeout(releaseFlash)
    for (const n of synthQueue) n.cancel()
    synthQueue = []
    ink(false)
    $('draft')
      .querySelectorAll('.unit.now')
      .forEach((n) => n.classList.remove('now'))
  }
  function audio() {
    if (!context) context = new AudioContext({ latencyHint: 'interactive' })
    if (context.state === 'suspended') context.resume()
    return context
  }
  function beep(at, duration, hz = 620) {
    const ctx = audio(),
      osc = ctx.createOscillator(),
      gain = ctx.createGain()
    osc.frequency.value = hz
    osc.connect(gain).connect(ctx.destination)
    gain.gain.setValueAtTime(0, at)
    gain.gain.linearRampToValueAtTime(0.12, at + 0.005)
    osc.start(at)
    function end(t) {
      gain.gain.setValueAtTime(0.12, t)
      gain.gain.linearRampToValueAtTime(0, t + 0.006)
      osc.stop(t + 0.01)
    }
    if (duration) end(at + duration - 0.006)
    return (min = 0) => {
      const n = Math.max(ctx.currentTime, min ? at + min : 0)
      gain.gain.cancelScheduledValues(n)
      end(n)
    }
  }
  function stop() {
    cutTones()
    if (!current) return
    const c = current
    current = null
    cancelAnimationFrame(c.raf)
    c.tones.forEach((fn) => fn())
    c.nodes.forEach((n) => n.classList.remove('now'))
    c.button.innerHTML = c.html
    c.button.ariaLabel = c.label
  }
  function play(code, button, block) {
    const same = button === current?.button
    stop()
    if (same || !code || held) return
    const ctx = audio(),
      start = ctx.currentTime + 0.045,
      u = unitTime(),
      seq = segments(code)
    const c = (current = {
      button,
      html: button.innerHTML,
      label: button.ariaLabel,
      nodes: [...block.querySelectorAll('.unit')],
      tones: seq.map((s) => beep(start + s.t * u, s.d * u)),
    })
    button.innerHTML = svg('stop')
    button.ariaLabel = 'Stop playback'
    function paint() {
      if (current !== c) return
      const t = (ctx.currentTime - start) / u,
        last = seq.at(-1)
      if (t >= last.t + last.d) {
        stop()
        return
      }
      ink(seq.some((s) => t >= s.t && t < s.t + s.d))
      seq.forEach(({ t: at, d }, i) => c.nodes[i]?.classList.toggle('now', t >= at && t < at + d))
      c.raf = requestAnimationFrame(paint)
    }
    paint()
  }
  function draft() {
    if (!member) return
    const s = isLive() ? '' : member.draft
    $('draftContent').innerHTML = s
      ? '<div>' + signal(s) + '<div id="letters"></div></div>'
      : '<div class="empty">' +
        svg('wave') +
        (isLive() ? 'Wire connected' : 'Key a reply') +
        '</div>'
    if (s) {
      $('letters').textContent = decode(s)
      const letters = $('letters')
      letters.scrollLeft = letters.scrollWidth
      const sig = $('draft').querySelector('.code')
      sig.scrollTop = sig.scrollHeight
    }
    $('send').disabled = !s || !!held || !online || !!member.pending
    $('undo').disabled = !s || !!member.pending
    $('review').disabled = !s
    $('review').innerHTML = svg('listen')
  }

  function canKey() {
    return member && (!member.pending || isLive()) && (!call || isLive())
  }
  function add(symbol, at, now) {
    if (!member) return
    const gap = at - (isLive() ? call.end : member.end)
    if (isLive()) {
      call.end = now
      emit({
        op: 'up',
        call: call.id,
        signal: symbol,
        gap: gap >= 1510 ? 2 : gap >= 590 ? 1 : 0,
      })
      return
    }
    if (member.draft.length > 1396) {
      status('Send this message first', true)
      return
    }
    if (member.draft)
      member.draft +=
        gap >= 1510 ? ' / ' : gap >= 590 || member.draft.split(' ').at(-1).length >= 16 ? ' ' : ''
    member.retry = null
    member.draft += symbol
    member.end = now
    draft()
    people()
  }
  function paddle(s) {
    if (held || !canKey()) return
    if (isLive()) {
      down('pad')
      clearTimeout(timing)
      timing = setTimeout(() => up('pad'), s === '.' ? 90 : 255)
      return
    }
    stop()
    const now = performance.now()
    const duration = s === '.' ? 0.09 : 0.25
    const ctx = audio()
    const cancel = beep(ctx.currentTime, duration)
    synthQueue.push({ cancel })
    ink(true)
    releaseFlash = setTimeout(() => {
      ink(false)
      synthQueue = []
    }, duration * 1000)
    add(s, now, now)
  }
  function down(source) {
    if (held || !canKey()) return
    stop()
    held = { start: performance.now(), source }
    tone = beep(audio().currentTime)
    ink(true)
    clack()
    if (isLive()) emit({ op: 'down', call: call.id })
    $('key').classList.add('active')
    $('keyName').textContent = 'Keying…'
    $('send').disabled = true
    timing = setTimeout(() => up(source), 3500)
  }
  function abortKey(valid = false) {
    clearTimeout(timing)
    if (!held) return
    if (isLive() && valid !== true) emit({ op: 'cancel', call: call.id })
    tone(valid === true ? 0.052 : 0)
    clack(true)
    ink(false)
    held = null
    $('key').classList.remove('active')
    $('keyName').textContent = 'Hold to key'
    draft()
  }
  function up(source) {
    if (!held || held.source !== source) return
    const start = held.start,
      end = performance.now()
    abortKey(true)
    add(end - start < 190 ? '.' : '-', start, end)
  }
  $('key').onpointerdown = (e) => {
    if (e.button === 0 && !held) {
      e.preventDefault()
      e.currentTarget.setPointerCapture(e.pointerId)
      down(e.pointerId)
    }
  }
  $('key').onpointerup = (e) => up(e.pointerId)
  $('key').onpointercancel = abortKey
  $('key').onlostpointercapture = (e) => {
    if (held?.source === e.pointerId) abortKey()
  }
  $('key').oncontextmenu = (e) => e.preventDefault()
  $('key').onclick = (e) => {
    if (e.detail === 0 && e.pointerType !== 'touch') paddle('.')
  }
  $('dot').onclick = () => paddle('.')
  $('dash').onclick = () => paddle('-')
  $('review').onclick = () => play(member.draft, $('review'), $('draft'))
  $('undo').onclick = () => {
    stop()
    member.draft = member.draft.slice(0, -1).replace(/( \/ )? *$/, '')
    member.retry = null
    member.end = performance.now()
    draft()
    people()
  }

  $('send').onclick = () => {
    if (!member?.draft || held || call || member.pending) return
    stop()
    member.retry ??= Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
      b.toString(16).padStart(2, '0'),
    ).join('')
    if (
      emit({
        op: 'send',
        peer: member.id,
        signal: member.draft,
        nonce: member.retry,
      })
    ) {
      member.pending = member.retry
      draft()
    }
  }
  $('exit').onclick = () => {
    leave()
    back()
  }
  $('speed').onchange = () => {
    abortKey()
    stop()
    render()
  }
  $('help').onclick = () => {
    stop()
    abortKey()
    $('guide').showModal()
  }
  $('dismiss').onclick = () => $('guide').close()
  $('back').onclick = () => {
    stop()
    abortKey()
    app.classList.add('inbox')
    people()
  }
  $('new').onclick = () => {
    $('search').value = ''
    people()
    $('search').focus()
  }
  $('search').oninput = people
  $('connect').onclick = () => {
    if (call) {
      leave()
      return
    }
    if (!online || !member) {
      status('Waiting for connection', true)
      return
    }
    audio()
    emit({ op: 'ring', peer: member.id })
  }
  $('accept').onclick = accept
  $('decline').onclick = leave
  dialog.oncancel = (e) => {
    e.preventDefault()
    leave()
  }
  log.onscroll = () => {
    if (log.scrollHeight - log.scrollTop - log.clientHeight < 70) acknowledge()
  }
  const controller = new AbortController()
  function on(target, kind, fn) {
    target.addEventListener(kind, fn, { signal: controller.signal })
  }
  on(window, 'keydown', (e) => {
    if (
      !visible ||
      !enabled ||
      ui.activeElement?.matches('input,select,textarea') ||
      ui.querySelector('dialog[open]') ||
      e.altKey ||
      e.metaKey ||
      e.ctrlKey ||
      !member ||
      getComputedStyle(ui.querySelector('main')).display === 'none'
    )
      return
    if (e.code === 'Space') {
      e.preventDefault()
      if (!e.repeat) down('keyboard')
    } else if (e.key === '.' || e.key === '-') {
      e.preventDefault()
      if (!e.repeat) paddle(e.key)
    } else if (e.key === 'Backspace' && !isLive()) {
      e.preventDefault()
      $('undo').click()
    } else if (e.key === 'Escape') {
      stop()
      abortKey()
    }
  })
  on(window, 'keyup', (e) => {
    if (e.code === 'Space') {
      if (held) e.preventDefault()
      up('keyboard')
    }
  })
  on(window, 'blur', () => {
    abortKey()
    stop()
  })
  on(document, 'visibilitychange', () => {
    if (document.hidden) {
      abortKey()
      stop()
    } else {
      acknowledge()
      if (enabled && !session && !mobile) connect()
    }
  })
  on(window, 'online', () => {
    if (enabled && !online) connect()
  })
  function emit(x) {
    if (!enabled || !online) return false
    if (mobile) {
      host('wireSend', x).catch(disconnected)
      return true
    }
    if (session?.readyState === 1) {
      session.send(JSON.stringify(x))
      return true
    }
    return false
  }
  function disconnected() {
    if (!enabled || dead) return
    online = false
    session = null
    stop()
    abortKey()
    finish()
    status('Reconnecting…')
    for (const c of chats) c.pending = null
    draft()
    clearTimeout(reconnect)
    reconnect = setTimeout(connect, Math.min(20000, 800 * Math.pow(2, attempts++)))
  }
  function connect() {
    if (dead || !enabled) return
    clearTimeout(reconnect)
    if (mobile) {
      host('wireOpen', {}).catch(disconnected)
      return
    }
    if (session && session.readyState <= 1) return
    const s = (session = new WebSocket(
      (location.protocol === 'https:' ? 'wss://' : 'ws://') +
        location.host +
        '/api/v1/hobbies/wire',
    ))
    s.onmessage = (e) => {
      if (session === s) receive(JSON.parse(e.data))
    }
    s.onclose = () => {
      if (session === s) disconnected()
    }
  }
  function hide() {
    if (!visible) return
    if (isLive() || call?.state === 'calling') leave()
    visible = false
    stop()
    abortKey()
    app.hidden = true
    for (const el of [$('guide'), $('alertPanel')]) if (el.open) el.close()
    document.body.append(shell)
  }
  function focus(want) {
    if (enabled === want || dead) return
    if (!want) {
      if (isLive() || call?.state === 'calling') leave()
      finish()
      stop()
      abortKey()
      enabled = false
      online = false
      clearTimeout(reconnect)
      session?.close()
      session = null
      if (mobile) host('wireClose', {}).catch(() => {})
    } else {
      enabled = true
      connect()
    }
  }
  function launch(id) {
    if (!id) return
    if (id === 'chat' || id.startsWith('dm:')) {
      if (online && chats.length) {
        enter()
        const c = chats.find((c) => 'dm:' + c.thread === id) || chats.find((c) => c.unread > 0)
        if (c) select(c)
      } else opening = id
      return
    }
    requested = id
    if (call?.id === id && call.state === 'ring') accept()
  }
  function signalNotice() {
    if (!visible)
      host('wireUnread', {
        count: chats.reduce((v, c) => v + c.unread, 0),
      }).catch(() => {})
  }
  if (mobile) {
    $('alerts').hidden = false
    const options = async (action) => {
      const opt = await host('wireOptions', { action })
      $('indicator').hidden = !opt.enabled || !opt.allowed
      $('indicator').onclick = () => options('indicator')
      $('delivery').textContent = opt.enabled
        ? 'Turn off background delivery'
        : 'Enable background delivery'
      $('delivery').onclick = () => options(opt.enabled ? 'disable' : 'enable')
      $('fsInfo').textContent = !opt.allowed
        ? 'Allow notifications in Android settings to receive alerts.'
        : opt.full
          ? 'Full-screen incoming calls allowed.'
          : 'Allow full-screen calls on the lock screen in Android settings.'
      $('fullSettings').hidden = opt.allowed && opt.full
      $('fullSettings').textContent = opt.allowed
        ? 'Full-screen call settings'
        : 'Notification settings'
      $('fullSettings').onclick = () => options('settings')
    }
    $('alerts').onclick = () => {
      options('status')
      $('alertPanel').showModal()
    }
    $('closeAlerts').onclick = () => $('alertPanel').close()
  }
  return {
    receive,
    focus,
    launch,
    hide,
    back() {
      for (const panel of [$('guide'), $('alertPanel')]) {
        if (panel.open) {
          panel.close()
          return true
        }
      }
      if (call) leave()
      else if (!visible) return false
      else if (!app.classList.contains('inbox') && matchMedia('(max-width: 700px)').matches)
        $('back').click()
      else $('exit').click()
      return true
    },
    show() {
      visible = true
      app.hidden = false
      root.append(shell)
      people()
      if (member) {
        render()
        emit({ op: 'history', peer: member.id })
      } else if (online) emit({ op: 'list' })
      host('wireUnread', { count: 0 }).catch(() => {})
    },
    destroy() {
      focus(false)
      dead = true
      controller.abort()
      clearTimeout(statusTimer)
      context?.close()
      shell.remove()
    },
  }
}
