package co.gabber.expenseledger

import co.gabber.lifeos.R

import android.app.*
import org.json.JSONObject
import android.app.usage.UsageEvents.Event
import android.app.usage.UsageStatsManager
import android.content.Intent
import android.content.Context
import android.content.pm.ApplicationInfo
import android.graphics.PixelFormat
import android.graphics.Color
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.provider.Settings
import android.view.Gravity
import android.view.WindowManager
import android.widget.*
import java.time.LocalDate
import java.time.ZoneId
import java.time.LocalDateTime
import kotlinx.coroutines.*


/** Bounded, explicitly initiated session. Never blocks the system, emergency
 * functions, lock screen, accessibility, authentication or the LifeOS shell. */
class FocusWindow:Service(){
    companion object{
        private const val CHANNEL="daily.focus"
        // A positive list avoids guessing the role of an unfamiliar app.
        private val supported=setOf("com.instagram.android","com.facebook.katana","com.zhiliaoapp.musically",
            "com.twitter.android","com.reddit.frontpage","com.google.android.youtube","com.netflix.mediaclient",
            "com.pinterest","com.snapchat.android","com.instagram.barcelona","tv.twitch.android.app",
            "com.king.candycrushsaga","com.supercell.clashofclans","com.supercell.clashroyale")
        @Volatile var enforcing=false
            private set
        @Volatile var running=false
            private set

        // User-selected launcher apps. No QUERY_ALL_PACKAGES, no exported
        // inventory and no System UI, launchers, diallers or credential tools.
        @Suppress("DEPRECATION")
        fun installed(c:Context):Map<String,String> {
            val pm=c.packageManager
            val launcher=Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
            val home=Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME)
            val excluded=pm.queryIntentActivities(home,0).map{it.activityInfo.packageName}.toSet() +
                setOf(c.packageName,android.provider.Telephony.Sms.getDefaultSmsPackage(c),
                    c.getSystemService(android.telecom.TelecomManager::class.java)?.defaultDialerPackage)
            val essential=Regex("authenticator|passkey|password|bitwarden|keyguard|emergency|dialer|permissioncontroller|accessibility|keyboard|parental|devicepolicy|familylink|systemui|setupwizard|incallui|alarmclock|safetycenter",RegexOption.IGNORE_CASE)
            val assistance=pm.queryIntentServices(Intent("android.service.autofill.AutofillService"),0)
                .plus(pm.queryIntentServices(Intent("android.view.InputMethod"),0))
                .plus(pm.queryIntentServices(Intent("android.accessibilityservice.AccessibilityService"),0))
                .map{it.serviceInfo.packageName}.toSet()
            return pm.queryIntentActivities(launcher,0).mapNotNull { activity ->
                val info=activity.activityInfo.applicationInfo
                val pkg=info.packageName
                if(pkg in excluded || !info.enabled || !activity.activityInfo.exported ||
                    pkg in assistance || essential.containsMatchIn(pkg) ||
                    (pkg !in supported && ((info.flags and ApplicationInfo.FLAG_SYSTEM) != 0 || info.category==ApplicationInfo.CATEGORY_MAPS))) null
                else pkg to info.loadLabel(pm).toString().take(90)
            }.toMap()
        }
    }
    private val handler=Handler(Looper.getMainLooper())
    private val manager by lazy{getSystemService(NotificationManager::class.java)}
    private val window by lazy{getSystemService(WindowManager::class.java)}
    private var panel:ScrollView?=null
    private var mode=""
    private var blocked=setOf<String>()
    private var end=0L
    private var delay=0
    private var last=0L
    private var current=""
    private var displayed=""
    private val allowed=mutableMapOf<String,Long>()
    private val scope=CoroutineScope(Dispatchers.Main+SupervisorJob())
    private var account=""
    private var selected:Intent?=null
    private val usage=mutableMapOf<String,Long>()
    private var activityName=""
    private var ignoreUntil=0L
    private var solved=false
    private var leftToday=0L
    private var isDaily=false
    private var expiry=0L
    private var calendarDay: LocalDate? = null
    private var focus:Intent?=null
    private val focusAllow=mutableMapOf<String,Long>()
    private var focusActive=false
    private var challengeLevel=0
    private var groupClock:DailyGroupClock?=null
    private var chosenMinutes=5
    private var challengeType=""
    private var breathing:TextView?=null
    private fun scheduled():Boolean{
        val from=selected?.getIntExtra("from",0)?:0
        val to=selected?.getIntExtra("to",0)?:0
        val days=if(selected?.getBooleanExtra("repeat",false)==true) selected?.getIntArrayExtra("days") else null
        return DailyLimitRules.applies(LocalDateTime.now(),from,to,days)
    }

    private data class UsageSlice(
        val foreground: String,
        val activity: String,
        val spent: Map<String,Long>,
        val continuous: Long = 0
    )

    // Query the event log away from the UI. A single coroutine serializes the
    // poll loop. A pause followed by a delayed STOP from an older activity must
    // not dismiss a reminder for the new activity in the same package.
    private fun readUsage(
        apps: Set<String>, start: Long, until: Long, previous: String = "",
        previousActivity: String = "", ignoreBefore: Long = 0L
    ): UsageSlice {
        if (until <= start) return UsageSlice(previous, previousActivity, emptyMap())
        // UsageStats can publish a PAUSED/STOPPED event after the next poll.
        // Replay recent events, clipping their charges to this slice. A delivered
        // home/lock transition must clear the previous foreground identity.
        val from = if(previous.isBlank())start else maxOf(0L,start - 15000L)
        val stream = getSystemService(UsageStatsManager::class.java).queryEvents(from,until)
            ?: return UsageSlice("", "", emptyMap())
        val event = Event()
        var app = previous
        var activity = previousActivity
        var since = start
        val spent = mutableMapOf<String,Long>()
        fun finish(at: Long) {
            if (app in apps) {
                val elapsed = maxOf(0L, at - maxOf(since, ignoreBefore))
                spent[app] = (spent[app] ?: 0L) + elapsed
            }
            app = ""
            activity = ""
        }
        while (stream.hasNextEvent()) {
            stream.getNextEvent(event)
            val at = event.timeStamp.coerceIn(start, until)
            when (event.eventType) {
                Event.ACTIVITY_RESUMED -> {
                    finish(at)
                    app = event.packageName.orEmpty()
                    activity = event.className.orEmpty()
                    since = at
                }
                Event.ACTIVITY_PAUSED, Event.ACTIVITY_STOPPED -> {
                    if (event.packageName == app &&
                        (activity.isEmpty() || event.className.isNullOrEmpty() || event.className == activity)) {
                        finish(at)
                    }
                }
                Event.SCREEN_NON_INTERACTIVE, Event.KEYGUARD_SHOWN, Event.DEVICE_SHUTDOWN, Event.DEVICE_STARTUP -> finish(at)
            }
        }
        val lastApp = app
        val lastActivity = activity
        finish(until)
        return UsageSlice(lastApp, lastActivity, spent, if(lastApp in apps) maxOf(0L,until-maxOf(since,ignoreBefore)) else 0L)
    }
    private var began=0L
    private var button:Button?=null
    override fun onBind(i:Intent?)=null
    private fun notice(alert:Boolean):Notification{
        val stop=PendingIntent.getService(this,670,Intent(this,javaClass).setAction("stop"),PendingIntent.FLAG_IMMUTABLE)
        val open=PendingIntent.getActivity(this,671,Intent(this,MainActivity::class.java),PendingIntent.FLAG_IMMUTABLE)
        val builder=Notification.Builder(this,CHANNEL).setSmallIcon(R.drawable.lifeos_monochrome)
            .setContentTitle(if(alert)"Take a moment" else if(selected!=null && focus!=null)"Daily limits and focus are on" else if(selected!=null)"Daily app limits are on" else "Daily focus is on")
            .setContentText(if(alert)"Return to your session when you are ready." else "Watching only the apps you selected.")
            .setOngoing(!alert).setContentIntent(open).setVisibility(Notification.VISIBILITY_PRIVATE)
            .setOnlyAlertOnce(!alert)
        groupClock?.passID?.takeIf{it.isNotBlank()}?.let { stamp ->
            val intent=Intent(this,javaClass).setAction("endPass").putExtra("pass",stamp)
            val end=PendingIntent.getService(this,stamp.hashCode(),intent,PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_ONE_SHOT)
            builder.addAction(Notification.Action.Builder(null,"End session",end).build())
            if(alert)builder.setContentText("One minute or less left in this session.")
        }
        return builder.addAction(Notification.Action.Builder(null,"Stop all reminders",stop).build()).build()
    }
    override fun onStartCommand(i:Intent?,flags:Int,id:Int):Int{
        if(i?.action=="endPass"){
            if(!running)stopSelf()
            else if(account==DailyStore.owner(this)&&groupClock?.passID?.takeIf{it.isNotEmpty()}==i.getStringExtra("pass")&&i.hasExtra("pass")){
                groupClock?.leave(true)
                manager.cancel(671)
            }
            return START_NOT_STICKY
        }
        if(i==null||i.action=="stop"){
            DailyStore.prefs(this).edit().remove(DailyPrivate.SCHEDULE).apply()
            stopReminders();return START_NOT_STICKY
        }
        if(i.getBooleanExtra("restored",false)&&!DailyStore.prefs(this).contains(DailyPrivate.SCHEDULE)){
            if(!running)stopSelf()
            return START_NOT_STICKY
        }
        val owner=DailyStore.owner(this)
        if (owner.isEmpty() || owner!=i.getStringExtra("owner") || (account.isNotEmpty() && owner!=account)){
            stopReminders()
            return START_NOT_STICKY
        }
        account=owner
        val now=System.currentTimeMillis()
        when {
            i.action=="stopFocus" -> focus=null
            i.action=="stopBoundaries" -> selected=null
            i.getStringExtra("mode")=="Boundaries" -> {
                selected=i
                allowed.clear()
                val zone=ZoneId.systemDefault()
                expiry=if(i.getBooleanExtra("repeat",false))Long.MAX_VALUE
                    else LocalDate.now(zone).plusDays(1).atStartOfDay(zone).toInstant().toEpochMilli()
                challengeLevel=DailyStore.prefs(this).getInt("dailyChallenge",0).coerceIn(0,6)
            }
            else -> {
                focus=i
                focusAllow.clear()
                end=SystemClock.elapsedRealtime()+i.getIntExtra("minutes",25).coerceIn(1,180)*60000L
            }
        }
        if (focus==null && selected==null) { stopReminders();return START_NOT_STICKY }
        running=true
        manager.cancel(671)
        manager.createNotificationChannel(NotificationChannel(CHANNEL,"Daily focus",NotificationManager.IMPORTANCE_DEFAULT))
        startForeground(670,notice(false))
        reset(now)
        return START_NOT_STICKY
    }

    private fun reset(now:Long){
        enforcing=selected!=null
        scope.coroutineContext.cancelChildren()
        handler.removeCallbacksAndMessages(null)
        hide()
        val zone=ZoneId.systemDefault()
        val today=LocalDate.now(zone)
        calendarDay=today
        last=now
        allowed.clear()
        usage.clear()
        current=""
        ignoreUntil=0L
        activityName=""
        val apps=selected?.getStringArrayListExtra("blocked").orEmpty().toSet()
        blocked=apps+focus?.getStringArrayListExtra("blocked").orEmpty()
        groupClock=selected?.getStringExtra("groups")?.takeIf{it.isNotBlank()}?.let{
            DailyGroupClock(this,account,scope,it,apps){manager.notify(671,notice(true))}
        }
        val since=DailyStore.prefs(this).getLong("since/usage",now)
        val start=maxOf(since,today.atStartOfDay(zone).toInstant().toEpochMilli())
        scope.launch{
            try {
                val initial=withContext(Dispatchers.IO){readUsage(apps,start,now)}
                usage.putAll(initial.spent)
                current=initial.foreground
                activityName=initial.activity
                handler.post(::update)
            }catch(_:CancellationException){}catch(_:Exception){stopReminders()}
        }
    }

    private fun stopReminders() {
        scope.coroutineContext.cancelChildren()
        handler.removeCallbacksAndMessages(null)
        hide()
        stopSelf()
    }
    private fun sessionValid():Boolean {
        if(account.isEmpty() || account!=DailyStore.owner(this) || !DailyStore.on(this,"usage") || !DailyUsage.granted(this)) return false
        val overlay=Settings.canDrawOverlays(this)
        val wasDaily=selected!=null
        val wasFocus=focus!=null
        if (System.currentTimeMillis()>=expiry || !overlay) selected=null
        if(SystemClock.elapsedRealtime()>=end || (focus?.getStringExtra("mode")!="Gentle" && !overlay)) focus=null
        if (focus==null && selected==null) return false
        if(selected==null)groupClock=null
        if (wasDaily!=(selected!=null) || wasFocus!=(focus!=null)) {
            hide()
            startForeground(670,notice(false))
        }
        return blocked.isNotEmpty()
    }

    private fun interactive() = getSystemService(PowerManager::class.java).isInteractive &&
        !getSystemService(KeyguardManager::class.java).isKeyguardLocked

    private fun update() {
        scope.launch {
            try {
                if (!sessionValid()) { stopReminders(); return@launch }
                if (calendarDay!=LocalDate.now()) {handler.post { reset(System.currentTimeMillis()) };return@launch}
                if (!interactive()) {
                    hide()
                    current=""
                    activityName=""
                    last=System.currentTimeMillis()
                    handler.postDelayed(::update,8000)
                    return@launch
                }
                val until = System.currentTimeMillis()
                val start = last
                if (until < start) { handler.post {reset(until)}; return@launch }
                val previous = if(until-start<=5000) current else ""
                val priorActivity = if(previous.isEmpty()) "" else activityName
                val apps = blocked
                val skip = if (panel != null) until else ignoreUntil
                val slice = withContext(Dispatchers.IO) {
                    readUsage(apps, start, until, previous, priorActivity, skip)
                }
                if (!sessionValid()) { stopReminders(); return@launch }
                last = until
                if (!interactive()) {
                    hide()
                    current=""
                    activityName=""
                    handler.postDelayed(::update,8000)
                    return@launch
                }
                if (selected!=null) {
                    for ((pkg,elapsed) in slice.spent) {
                        usage[pkg] = (usage[pkg] ?: 0L) + elapsed
                    }
                }
                current = slice.foreground
                activityName = slice.activity
                refreshPanel(slice.continuous)
            } catch (_: CancellationException) {
                // A replacement session owns the overlay now.
            } catch (_: Exception) {
                stopReminders()
            }
        }
    }
    private var arithmetic:DailyLimitRules.Puzzle?=null
    private var mathRetry=false
    private var mathStarted=0L
    private var mathKey=""
    private var progress:ProgressBar?=null
    private var displayedPass=""
    private var displayedBlock=""
    private fun refreshPanel(continuous:Long) {
        val now = SystemClock.elapsedRealtime()
        val clock=groupClock
        val daily = if(clock!=null)clock.tick(current,panel!=null,focus!=null,continuous) else current in selected?.getStringArrayListExtra("blocked").orEmpty() && scheduled() && now >= (allowed[current] ?: 0L)
        val pass=clock?.passID.orEmpty()
        if(displayedPass!=pass){
            displayedPass=pass
            manager.notify(670,notice(false))
            if(pass.isEmpty())manager.cancel(671)
        }
        val inFocus = current in focus?.getStringArrayListExtra("blocked").orEmpty() && now >= (focusAllow[current] ?: 0L)
        val reason=if(daily)clock?.blocked.orEmpty() else ""
        val nextType=if(daily)clock?.active?.optString("intervention")?:"Pause" else "Pause"
        if (panel!=null && (displayed!=current || daily!=isDaily || inFocus!=focusActive || reason!=displayedBlock || challengeType!=nextType)) hide()
        displayedBlock=reason
        isDaily=daily
        focusActive=inFocus
        mode=if (inFocus) focus?.getStringExtra("mode").orEmpty() else "Boundaries"
        delay=if(mode=="Deep focus")focus?.getIntExtra("delay",15)?.coerceIn(5,120)?:15 else 0
        if(daily&&clock!=null)delay=maxOf(delay,if(nextType=="Arithmetic")0 else clock.active?.optInt("delay")?:0)
        val budget = (selected?.getIntExtra("max/$current", 0) ?: 0) * 60000L
        if (daily || inFocus) {
            leftToday = if(daily&&clock!=null)clock.maximum else budget - (usage[current] ?: 0L)
            val blocked=if(daily)clock?.blocked.orEmpty() else ""
            if (!daily && mode == "Gentle") {
                manager.notify(671, notice(true))
                focusAllow[current] = now + 300000L
            } else {
                if (panel == null) show()
                val total=delay*1000L
                val left=((began+total-now+999L).coerceAtLeast(0L)/1000L).toInt()
                progress?.let{
                    it.max=total.coerceAtLeast(1L).toInt()
                    it.setProgress((now-began).coerceIn(0L,total).toInt(),android.animation.ValueAnimator.areAnimatorsEnabled())
                    it.contentDescription="$left seconds remaining"
                }
                breathing?.text=if((now-began)%8000<4000)"Breathe in gently" else "Breathe out slowly"
                button?.isEnabled = blocked.isEmpty() && left <= 0 && solved && (!isDaily || leftToday > 0)
                button?.text = when {
                    blocked.isNotEmpty()->blocked
                    left > 0 -> "Continue in $left s"
                    isDaily && leftToday <= 0 -> "Daily limit reached"
                    !solved -> if(challengeType=="Arithmetic")"Enter the answer" else "Complete to continue"
                    isDaily -> "Continue for up to ${minOf(chosenMinutes.toLong(),(leftToday+59999)/60000)} min"
                    else -> "Allow for 5 minutes"
                }
            }
        }
        handler.postDelayed(::update, if (panel == null) 1800 else 700)
    }
    private fun show(){
        displayed=current;began=SystemClock.elapsedRealtime()
        val group=if(isDaily)groupClock?.active else null
        if(isDaily)groupClock?.attempt()
        chosenMinutes=if(group!=null)((leftToday+59999)/60000).coerceIn(1L,1440L).toInt() else 5
        challengeType=group?.optString("intervention")?:"Pause"
        solved=challengeType !in setOf("Arithmetic","Memory","Intention","Commitment")
        val w=WindowManager.LayoutParams.MATCH_PARENT
        fun dp(v:Int)=(v*resources.displayMetrics.density).toInt()
        val mint=Color.rgb(127,232,208)
        fun label(value:String,size:Int,color:Int=Color.WHITE)=TextView(this).apply{
            text=value;textSize=size.toFloat();gravity=Gravity.CENTER;setTextColor(color)
            setPadding(0,dp(5),0,dp(5))
        }
        fun quietButton(value:String, action:()->Unit)=Button(this).apply{
            text=value;isAllCaps=false;setTextColor(Color.rgb(178,192,209))
            setBackgroundColor(Color.TRANSPARENT);setOnClickListener{action()}
        }
        fun leaveScreen(){
            groupClock?.leave(true);hide()
            runCatching{startActivity(Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))}
        }
        val root=PauseCanvas(this).apply{
            orientation=LinearLayout.VERTICAL
            setPadding(dp(24),dp(24),dp(24),dp(16))
            gravity=Gravity.CENTER_HORIZONTAL
            fun space(){addView(Space(context),LinearLayout.LayoutParams(1,dp(14),1f))}
            addView(ImageView(context).apply{
                setImageResource(R.drawable.lifeos_monochrome)
                setColorFilter(mint);contentDescription="LifeOS"
            },dp(36),dp(36))
            space()
            addView(label("Relax.",41).apply{setTypeface(typeface,android.graphics.Typeface.BOLD)})
            addView(label("Do you really want to be here?",23))
            val subject=group?.optString("name")?.takeIf{it.isNotBlank()}?:
                runCatching{packageManager.getApplicationLabel(packageManager.getApplicationInfo(current,0)).toString()}.getOrDefault("Daily")
            val detail=if(isDaily)"${(maxOf(0L,groupClock?.remaining?:leftToday)+59999)/60000} min left" else "Focus"
            addView(label("$subject  ·  $detail",16,mint))
            val message=(group?.optString("message")?:selected?.getStringExtra("reminder")).orEmpty()
            if(message.isNotBlank()&&challengeType!="Commitment")addView(label(message,15,Color.LTGRAY))
            val resumes=group?.optLong("resumes")?:0L
            if(resumes>System.currentTimeMillis())addView(label("Available again "+java.text.DateFormat.getDateTimeInstance(java.text.DateFormat.SHORT,java.text.DateFormat.SHORT).format(java.util.Date(resumes)),15))
            space()
            if(isDaily){
                if(group!=null&&groupClock?.blocked.orEmpty().isEmpty()){
                    when(challengeType){
                        "Academy" -> if (leftToday > 0) {
                            val box = LinearLayout(context).apply {
                                orientation = LinearLayout.VERTICAL
                                gravity = Gravity.CENTER_HORIZONTAL
                            }
                            addView(box, w, LinearLayout.LayoutParams.WRAP_CONTENT)
                            val id = group.getString("id")
                            val owner = account
                            fun visible() = box.isAttachedToWindow && owner == DailyStore.owner(context) &&
                                groupClock?.active?.optString("id") == id
                            suspend fun review(request: JSONObject) = withContext(Dispatchers.IO) {
                                runCatching {
                                    DailySync.limitSync(context, owner, JSONObject().put("group",id).put("review",request))
                                }.getOrNull()
                            }
                            // Keep cards in this overlay only, never in the saved limit configuration.
                            reviewJob = scope.launch {
                                val result = withTimeoutOrNull(4000) { review(JSONObject()) }
                                if (!visible() || result?.optBoolean("available") != true) return@launch
                                val front = result.optString("front")
                                val back = result.optString("back")
                                val key = result.optString("key")
                                if (front.isBlank() || back.isBlank() || key.isBlank()) return@launch
                                solved = false
                                button?.isEnabled = false
                                box.addView(label("Academy  ·  Due review",14,mint))
                                box.addView(label(front,21))
                                box.addView(quietButton("Reveal answer") {
                                    if (!visible()) return@quietButton
                                    box.removeAllViews()
                                    box.addView(label(back,19))
                                    val ratings = GridLayout(context).apply { columnCount = 2 }
                                    box.addView(ratings)
                                    for (grade in listOf("Again","Hard","Good","Easy")) {
                                        ratings.addView(quietButton(grade) {
                                            if (visible() && ratings.parent === box) {
                                                box.removeAllViews()
                                                solved = true
                                                box.addView(label("Saving review…",15))
                                                scope.launch {
                                                    val saved = review(JSONObject().put("key",key).put("grade",grade))
                                                    if (visible()) {
                                                        box.removeAllViews()
                                                        box.addView(label(if (saved?.optBoolean("saved")==true) "Review saved" else "Could not confirm review",15,mint))
                                                    }
                                                }
                                            }
                                        })
                                    }
                                })
                                delay(120000)
                                if (visible()) { box.removeAllViews(); solved = true }
                            }
                        }
                        "Breathe"->{breathing=TextView(context).apply{setTextColor(Color.WHITE);textSize=19f};addView(breathing)}
                        "Intention"->{
                            for(label in listOf("Reply to someone","Learn something","Take a break"))addView(Button(context).apply{text=label;setOnClickListener{solved=true;text="Selected · $label"}})
                        }
                        "Commitment"->{
                            val phrase=group.optString("message").trim().ifEmpty{"I will stop on time"}
                            addView(TextView(context).apply{text="Type this commitment to continue\n$phrase";textSize=17f;setTextColor(Color.WHITE)})
                            addView(EditText(context).apply{
                                hint="Type the phrase as shown"
                                setHintTextColor(Color.LTGRAY)
                                setTextColor(Color.WHITE)
                                setSingleLine(true)
                                isSaveEnabled=false
                                importantForAutofill=android.view.View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
                                inputType=android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                                imeOptions=android.view.inputmethod.EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING or android.view.inputmethod.EditorInfo.IME_ACTION_DONE
                                addTextChangedListener(object:android.text.TextWatcher{
                                    override fun beforeTextChanged(s:CharSequence?,start:Int,count:Int,after:Int){}
                                    override fun onTextChanged(s:CharSequence?,start:Int,before:Int,count:Int){}
                                    override fun afterTextChanged(s:android.text.Editable?){
                                        solved=s?.toString()?.trim()==phrase
                                        if(!solved)button?.isEnabled=false
                                    }
                                })
                            })
                        }
                        "Memory"->{
                            val sequence=(1..3).shuffled()
                            var index=0
                            val prompt=TextView(context).apply{text="Remember: "+sequence.joinToString("   ");setTextColor(Color.WHITE);textSize=18f}
                            addView(prompt)
                            prompt.postDelayed({prompt.text="Repeat the sequence"},2500)
                            addView(LinearLayout(context).apply{
                                for(n in 1..3)addView(Button(context).apply{text="$n";setOnClickListener{
                                    if(!solved){
                                        if(sequence[index]==n)index++ else index=0
                                        solved=index==3
                                        prompt.text=if(solved)"Correct" else if(index==0)"Try again · "+sequence.joinToString("   ") else "$index of 3"
                                    }
                                }},LinearLayout.LayoutParams(0,LinearLayout.LayoutParams.WRAP_CONTENT,1f))
                            })
                        }
                    }
                }
                if(challengeType=="Arithmetic" && leftToday>0 && groupClock?.blocked.orEmpty().isEmpty()){
                    val key=group?.optString("id")?:current
                    if(arithmetic==null||key!=mathKey){
                        mathRetry=false
                        arithmetic=DailyLimitRules.sum(challengeLevel)
                        mathKey=key
                        mathStarted=SystemClock.elapsedRealtime()
                    }
                    val problem=checkNotNull(arithmetic)
                    addView(label(problem.prompt,26))
                    val field=EditText(context).apply{
                        hint="Answer";contentDescription="Answer"
                        setTextColor(Color.WHITE);setHintTextColor(Color.LTGRAY)
                        gravity=Gravity.CENTER;textSize=23f;setSingleLine(true)
                        setPadding(dp(12),dp(12),dp(12),dp(12))
                        background=android.graphics.drawable.GradientDrawable().apply{
                            cornerRadius=dp(16).toFloat();setColor(0x19ffffff);setStroke(dp(1),mint)
                        }
                        inputType=android.text.InputType.TYPE_CLASS_NUMBER
                        filters=arrayOf(android.text.InputFilter.LengthFilter(6))
                        importantForAutofill=android.view.View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
                        imeOptions=android.view.inputmethod.EditorInfo.IME_ACTION_DONE
                        setOnEditorActionListener { _,_,_ ->
                            if(solved)button?.performClick() else error="Try again"
                            true
                        }
                        addTextChangedListener(object:android.text.TextWatcher{
                            override fun beforeTextChanged(value:CharSequence?,start:Int,count:Int,after:Int){}
                            override fun onTextChanged(value:CharSequence?,start:Int,before:Int,count:Int){}
                            override fun afterTextChanged(value:android.text.Editable?){
                                val answer=value.toString()
                                if(answer.length>=problem.answer.length&&answer!=problem.answer)mathRetry=true
                                solved=answer==problem.answer
                                if(delay==0){
                                    button?.isEnabled=solved
                                    button?.text=if(solved)"Continue" else "Enter the answer"
                                }
                            }
                        })
                    }
                    addView(field,dp(202),LinearLayout.LayoutParams.WRAP_CONTENT)
                }
            }
            if(delay>0 && groupClock?.blocked.orEmpty().isEmpty()){
                progress=ProgressBar(context,null,android.R.attr.progressBarStyleHorizontal).apply{
                    isIndeterminate=false
                    progressTintList=android.content.res.ColorStateList.valueOf(mint)
                }
                addView(progress,dp(202),dp(14))
            }
            button=Button(context).apply{
                isEnabled=false;isAllCaps=false
                setPadding(dp(18),dp(10),dp(18),dp(10))
                setTextColor(Color.rgb(0,28,26))
                background=android.graphics.drawable.GradientDrawable().apply{cornerRadius=dp(24).toFloat();setColor(mint)}
                setOnClickListener{
                    if(!solved||!isEnabled)return@setOnClickListener
                    if(challengeType=="Arithmetic" && account==DailyStore.owner(context)){
                        challengeLevel=DailyLimitRules.nextLevel(challengeLevel,!mathRetry,SystemClock.elapsedRealtime()-mathStarted)
                        DailyStore.prefs(context).edit().putInt("dailyChallenge",challengeLevel).apply()
                        arithmetic=null;mathRetry=false
                    }
                    val until=SystemClock.elapsedRealtime()+if(isDaily)minOf(300000L,leftToday) else 300000L
                    if(isDaily){groupClock?.grant(chosenMinutes);allowed[current]=until}
                    if(focusActive) focusAllow[current]=until
                    hide()
                }
            }
            addView(button,LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT,LinearLayout.LayoutParams.WRAP_CONTENT).apply{topMargin=dp(18)})
            addView(quietButton("Leave this app",::leaveScreen))
            space()
            addView(quietButton("Emergency access · 2 min"){
                val until=SystemClock.elapsedRealtime()+120000
                if(isDaily)groupClock?.grant(2,true)
                allowed[current]=until;focusAllow[current]=until;hide()
            })
        }
        val scroller=ScrollView(this).apply{isFillViewport=true;addView(root)}
        window.addView(scroller,WindowManager.LayoutParams(w,WindowManager.LayoutParams.MATCH_PARENT,
            WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
            (if(challengeType=="Commitment"||challengeType=="Arithmetic")0 else WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE) or
                (if (challengeType=="Academy") WindowManager.LayoutParams.FLAG_SECURE else 0),PixelFormat.OPAQUE).apply{
                gravity=Gravity.CENTER
                @Suppress("DEPRECATION")
                softInputMode=WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE
            })
        panel=scroller
    }
    private var reviewJob: Job? = null
    private fun hide(){
        reviewJob?.cancel()
        reviewJob = null
        panel?.let{
            ignoreUntil=System.currentTimeMillis()
            runCatching{window.removeView(it)}
        }
        panel=null;button=null;progress=null;breathing=null;displayed=""
    }
    override fun onDestroy(){running=false;enforcing=false;scope.cancel();handler.removeCallbacksAndMessages(null);hide();manager.cancel(671);super.onDestroy()}
}

// Reuse soft shaders. No bitmap allocation or blur pass per frame.
private class PauseCanvas(c:Context):LinearLayout(c){
    private val lights=listOf(0x552fafaa,0x555732aa,0x443165e0).map{color->
        android.graphics.Paint().apply{
            shader=android.graphics.RadialGradient(0f,0f,1f,color,color and 0x00ffffff,android.graphics.Shader.TileMode.CLAMP)
        }
    }
    init {setWillNotDraw(false);setBackgroundColor(Color.BLACK)}
    override fun onDraw(canvas:android.graphics.Canvas){
        super.onDraw(canvas)
        val animate=android.animation.ValueAnimator.areAnimatorsEnabled()
        val phase=if(animate)SystemClock.elapsedRealtime()/6500.0 else 0.0
        val dx=kotlin.math.sin(phase).toFloat()*width*.065f
        val radius=maxOf(width,height)*.55f
        fun glow(x:Float,y:Float,n:Int){
            canvas.save();canvas.translate(x,y);canvas.scale(radius,radius)
            canvas.drawCircle(0f,0f,1f,lights[n]);canvas.restore()
        }
        glow(dx,height*.1f,0);glow(width-dx,height*.52f,1);glow(-dx,height*.95f,2)
        if(animate&&isShown)postInvalidateDelayed(66)
    }
}
