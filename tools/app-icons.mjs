// Parametric LifeOS emblems. Render the same files for Flutter with @resvg/resvg-js.
import fs from 'node:fs'
import {createRequire} from 'node:module'
const {Resvg}=createRequire(import.meta.url)('@resvg/resvg-js')
const path=(d,f='light')=>'<path fill="url(#'+f+')" d="'+d+'"/>'
const group=(transform,s)=>'<g transform="'+transform+'">'+s+'</g>'
const dot=(x,y,r,f='light')=>'<circle cx="'+x+'" cy="'+y+'" r="'+r+'" fill="url(#'+f+')"/>'
const turn=(n,shape)=>Array.from({length:n},(_,i)=>group('rotate('+i*360/n+' 50 50)',shape)).join('')
const marks={
 diary:['ffd7a6','e87570',path('M29 22Q29 17 35 17H70Q76 17 76 23V79Q76 83 72 83H33Q23 83 23 73V28Q23 22 29 22Z','shade')+path('M37 17H70Q76 17 76 23V69H37Z')+path('M23 28Q23 17 34 17V69Q27 69 23 73Z','mid')+path('M34 73H71V79H34Q27 79 27 76Q27 73 34 73Z')+path('M54 17H65V45L59.5 40L54 45Z','shade')],
 careers:['94ffdf','0bb096',path('M16 67L16 46L31 39L31 74Z','shade')+path('M40 78V33L55 26V78Z','mid')+path('M64 71V20L80 12V61Z')+path('M16 74L39 61L51 66L80 46V57L51 78L39 72L25 81Z')],
 finance:['70ffdd','05a485',path('M19 59L50 42L81 59L50 77Z','shade')+path('M19 49L50 32L81 49L50 67Z','mid')+path('M19 39L50 22L81 39L50 57Z')],
 markets:['73e6ff','3561f4',group('skewX(-16) translate(14)',[0,1,2].map(i=>path('M'+(22+i*20)+' 74v-'+(22+13*i)+'l15-6V68Z',['shade','mid','light'][i])).join(''))],
 cinema:['ffb784','ff4e5b',path('M33 20Q28 18 28 25V75Q28 82 34 79L80 53Q85 50 80 47Z','shade')+path('M34 79Q28 82 28 75V61L62 37L80 47Q85 50 80 53Z','mid')+path('M28 62V25Q28 17 35 21L63 37Q53 34 45 43Z')],
 music:['ffb9ee','a649fa',group('rotate(16 50 50)',[24,44,30,56,26].map((h,i)=>'<rect x="'+(19+13*i)+'" y="'+(50-h/2)+'" width="10" height="'+h+'" rx="5" fill="url(#'+['mid','light','mid','light','mid'][i]+')"/>').join(''))],
 daily:['a9c4ff','5659ef',turn(10,path('M46 17Q55 15 55 24L53 34Q45 35 45 28Z'))+dot(50,50,11,'mid')],
 health:['94ffda','1bc597',path('M50 79C41 70 14 52 17 33Q23 10 50 28Q77 10 83 33C86 52 59 70 50 79Z')+path('M17 46H35L43 34L54 56L61 44H82L79 50H64L54 68L43 46L38 52H20Z','shade')],
 projects:['ffdb91','ff6e4b',
  // Three steps in a project schedule, ending in a faceted milestone.
  path('M22 22H56Q60 22 60 26V32Q60 36 56 36H22Q17 36 17 31V27Q17 22 22 22Z')+
  path('M34 43H76Q81 43 81 48V52Q81 57 76 57H34Q30 57 30 53V47Q30 43 34 43Z','mid')+
  path('M22 64H51Q55 64 55 68V74Q55 78 51 78H22Q17 78 17 73V69Q17 64 22 64Z','mid')+
  path('M69 61Q71 59 73 61L81 69Q83 71 81 73L73 81Q71 83 69 81L61 73Q59 71 61 69Z')+
  path('M60 71H82L73 81Q71 83 69 81Z','mid')],
 forecasts:['e2bfff','8657ff',path('M15 71L38 48L49 56L71 26L78 32L51 70L39 61L23 77Z','mid')+dot(74,27,9)+dot(36,48,7)+path('M16 31Q42 15 59 26L54 33Q40 26 18 40Z')],
 hobbies:['c5fd92','4fc77a',turn(4,path('M22 22H47V34L35 47H22Z','mid')+path('M22 22H47L35 35H22Z'))+path('M50 38L62 50L50 62L38 50Z')],
 learning:['9be7ff','4288fe',path('M12 39L50 21L88 39L50 57Z')+path('M26 51L50 62L74 51V67Q50 84 26 67Z','mid')+path('M80 46L85 43V63H80Z')+dot(82,66,4)],
 toolbox:['ffd096','f57828',turn(4,path('M23 30Q23 23 30 23H47V47H23Z','mid')+path('M23 30Q23 23 30 23H47L23 47Z'))],
 shield:['7af7fb','00b99a',path('M50 18L78 29Q79 65 50 82Q21 65 22 29Z','shade')+path('M50 18L78 29L50 42V82Q21 65 22 29Z')+path('M50 42L22 29Q20 64 50 82Z','mid')],
 mesh:['89ebff','4272ef',turn(3,path('M43 30L57 30L74 62L61 65Z','mid')+dot(50,26,10))],
 atlas:['ffdf82','e27c32',path('M74 24L58 58L26 76L42 41Z','shade')+path('M74 24L58 58L42 41Z')],
 research:['ffbbdf','c4549f',turn(3,path('M50 20A22 22 0 1 1 50 64V53A11 11 0 1 0 50 31Z'))],
 settings:['dceafc','788fac',turn(6,path('M40 21L53 19L63 31L57 40L51 34L36 38Z'))+dot(50,50,9,'mid')],
}
function artwork(id) {
 const [a,b,shape]=marks[id]
 const gradient=(name,colors)=>'<linearGradient id="'+name+'" x1=".2" y1="0" x2=".85" y2="1">'+colors.map((c,i)=>'<stop offset="'+i/(colors.length-1)+'" stop-color="#'+c+'"/>').join('')+'</linearGradient>'
 const plate='x="1" y="1" width="98" height="98" rx="26"'
 return ('<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100"><defs>'+
 gradient('light',['ffffff',a,b])+gradient('mid',[a,b])+gradient('shade',[b,'171e37'])+
 gradient('base',['222c3a','0e1320','0b0e1a'])+gradient('rim',[a,'41495b','242a34',b])+
 '<radialGradient id="aura" cx=".38" cy=".12" r="1"><stop stop-color="#'+a+'" stop-opacity=".22"/><stop offset="1" stop-color="#'+b+'" stop-opacity=".05"/></radialGradient></defs>'+
 '<rect '+plate+' fill="url(#base)"/><rect '+plate+' fill="url(#aura)" stroke="url(#rim)" stroke-opacity=".53" stroke-width="1.4"/>'+shape+'</svg>').replaceAll('id="','id="'+id).replaceAll('url(#','url(#'+id)
}
const apps = {
  "diary": [
    "#ffbba0",
    "Private writing, photos and voice notes",
    "يومياتي الخاصة وصوري وتسجيلاتي الصوتية"
  ],
  "careers": [
    "#73efcd",
    "Quant research and corporate development",
    "محاكاة المهن المالية"
  ],
  "markets": [
    "#80d5fa",
    "Markets, charts and Quant Lab",
    "Markets"
  ],
  "mesh": [
    "#83beff",
    "Private devices and connections",
    "Private devices and connections"
  ],
  "shield": [
    "#54e3bc",
    "VPN, Mesh and private DNS",
    "VPN, Mesh and private DNS"
  ],
  "finance": [
    "#74dac6",
    "Accounts and activity",
    "الحسابات والنشاط"
  ],
  "cinema": [
    "#f3b389",
    "Films and videos",
    "الأفلام والفيديو"
  ],
  "music": [
    "#c0adff",
    "Songs and podcasts",
    "الأغاني والبودكاست"
  ],
  "projects": [
    "#ffbc88",
    "Tasks, milestones and budgets",
    "المهام والمراحل والميزانيات"
  ],
  "forecasts": [
    "#c8abff",
    "Predictions and accuracy",
    "Forecasts"
  ],
  "health": [
    "#8ce5c4",
    "Fitness, meals and wellbeing",
    "Health"
  ],
  "daily": [
    "#90afff",
    "Focus, time and places",
    "الجسم والذهن والخطط"
  ],
  "hobbies": [
    "#a4d79a",
    "Morse, geography and more",
    "مورس والتدريب"
  ],
  "atlas": [
    "#e5c36e",
    "Maps, history and journeys",
    "الخرائط والتاريخ والرحلات"
  ],
  "toolbox": [
    "#efb983",
    "Files, conversions and utilities",
    "الملفات والتحويلات والأدوات"
  ],
  "research": [
    "#e9b870",
    "Evidence, papers and notes",
    "الأدلة والأبحاث والملاحظات"
  ],
  "learning": [
    "#91c7ff",
    "Courses, flashcards and quizzes",
    "دورات وبطاقات واختبارات"
  ],
  "settings": [
    "#a3b3c9",
    "Account and preferences",
    "الحساب والتفضيلات"
  ]
}
const items = Object.entries(apps).map(([id,[color,en,ar]])=>[null,id,color.slice(1),en,ar])
if (items.length!==Object.keys(marks).length) throw Error('Missing app artwork')
const out=["// Generated by tools/app-icons.mjs.","const appArtwork = {"]
const dir=new URL('../mobile/assets/icons/',import.meta.url)
fs.mkdirSync(dir,{recursive:true})
for(const [,id,color,en,ar] of items){
 if (!marks[id]) throw Error(id)
 if(!process.env.ONLY_ICON || process.env.ONLY_ICON===id) fs.writeFileSync(new URL(id+'.png',dir),new Resvg(artwork(id),{fitTo:{mode:'width',value:240}}).render().asPng())
 out.push('  '+JSON.stringify(id)+': (0xff'+color+', '+JSON.stringify(en)+', '+JSON.stringify(ar)+'),')
}
out.push('};','')
if(!process.env.ONLY_ICON) fs.writeFileSync(new URL('../mobile/lib/app_icons.dart',import.meta.url),out.join('\n'))
if(process.argv[2]){
 const id=process.env.ONLY_ICON || 'projects'
 const samples=[[16,14],[24,48],[32,93],[48,149],[80,221],[120,332]]
 const grid=samples.map(([size,x])=>group('translate('+x+' '+(78-size/2)+') scale('+(size/100)+')',artwork(id))).join('')
 fs.writeFileSync(process.argv[2],new Resvg('<svg xmlns="http://www.w3.org/2000/svg" width="472" height="156"><rect width="472" height="156" fill="#10171e"/>'+grid+'</svg>').render().asPng())
}
