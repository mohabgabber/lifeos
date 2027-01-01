package co.gabber.expenseledger

import android.app.Activity
import android.app.Application
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Notification
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkRequest
import android.net.wifi.WifiInfo
import android.os.Build
import android.net.LinkProperties
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit
import android.net.NetworkCapabilities
import android.os.SystemClock
import java.net.Inet4Address
import java.net.Inet6Address
import java.net.DatagramSocket
import java.net.DatagramPacket
import java.net.InetAddress
import java.security.SecureRandom
import android.provider.Settings
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import com.wireguard.android.backend.GoBackend
import com.wireguard.android.backend.Tunnel
import com.wireguard.config.Config
import com.wireguard.crypto.KeyPair
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.security.KeyStore
import java.util.concurrent.Executors
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

class LifeApplication: Application(){
 override fun onCreate(){
  super.onCreate()
  GoBackend.setAlwaysOnCallback { ShieldTunnel.restore(this) }
  ShieldTunnel.watch(this)
 }
}
internal object ShieldTunnel:Tunnel{
 const val requestCode=38931
 private const val alias="lifeos.shield.v1"
 private val executor=Executors.newSingleThreadExecutor()
 @Volatile private var started=0L
 @Volatile private var recovering=false
 private var backend:GoBackend?=null
 private var pending:Pair<MethodCall,MethodChannel.Result>?=null
 private var app:Context?=null
 private var pair:KeyPair?=null
 private var scope=""
 private fun service(c:Context):GoBackend{
  app=c.applicationContext
  return backend?:GoBackend(c.applicationContext).also{backend=it}
 }
 override fun getName()="LifeOS"
 override fun onStateChange(newState:Tunnel.State){
  val c=app?:return
  val nm=c.getSystemService(NotificationManager::class.java)
  if(newState==Tunnel.State.DOWN){started=0L;link?.close();link=null;nm.cancel(8821);return}
  if(started==0L)started=SystemClock.elapsedRealtime()
  nm.cancel(8821)
 }
 private fun prefs(c:Context)=c.getSharedPreferences(alias,Context.MODE_PRIVATE)
 private fun secret():SecretKey{
  val store=KeyStore.getInstance("AndroidKeyStore").apply{load(null)}
  (store.getKey(alias,null) as? SecretKey)?.let{return it}
  val gen=KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,"AndroidKeyStore")
  gen.init(KeyGenParameterSpec.Builder(alias,KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
   .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
  return gen.generateKey()
 }
 private fun save(c:Context,s:String,raw:String){
  val cipher=Cipher.getInstance("AES/GCM/NoPadding")
  cipher.init(Cipher.ENCRYPT_MODE,secret())
  cipher.updateAAD(s.toByteArray())
  val blob=Base64.encodeToString(cipher.iv+cipher.doFinal(raw.toByteArray()),Base64.NO_WRAP)
  check(prefs(c).edit().putString(s,blob).commit())
 }
 private fun load(c:Context,s:String):String?{
  val blob=Base64.decode(prefs(c).getString(s,null)?:return null,Base64.NO_WRAP)
  val cipher=Cipher.getInstance("AES/GCM/NoPadding")
  cipher.init(Cipher.DECRYPT_MODE,secret(),GCMParameterSpec(128,blob,0,12))
  cipher.updateAAD(s.toByteArray())
  return String(cipher.doFinal(blob,12,blob.size-12),Charsets.UTF_8)
 }
 private val exposedNetworks=java.util.concurrent.ConcurrentHashMap.newKeySet<Network>()
 private val trusted=java.util.concurrent.ConcurrentHashMap.newKeySet<Network>()
 private val wifiLinks=java.util.concurrent.ConcurrentHashMap.newKeySet<Network>()
 private val signals=Executors.newSingleThreadExecutor()
 private val revision=java.util.concurrent.atomic.AtomicLong()
 private fun sendPolicy(c:Context){
  val ticket=revision.incrementAndGet()
  signals.execute{
   if(ticket!=revision.get())return@execute
   runCatching{
    val owner=prefs(c).getString("enabled",null)?:return@execute
    val n=vpnLink(c)?.first?:return@execute
    val boost=prefs(c).getBoolean("boost:$owner",false)&&exposedNetworks.any{it !in trusted}
    val data=byteArrayOf(1,if(boost)1 else 0,SecureRandom().nextInt(256).toByte())
    DatagramSocket().use{sock->
     sock.soTimeout=1200
     n.bindSocket(sock)
     sock.connect(InetAddress.getByName("10.73.0.1"),52820)
     repeat(3){
      if(ticket!=revision.get()||prefs(c).getString("enabled",null)!=owner)return@execute
      sock.send(DatagramPacket(data,data.size))
      val reply=DatagramPacket(ByteArray(4),4)
      runCatching{sock.receive(reply)}
      if(reply.length==3 && reply.data.copyOf(3).contentEquals(data))return@execute
     }
    }
   }
  }
 }
 // Split only the local IPv4 ranges. Keep the private Shield resolver in the VPN.
 private fun routes(mode:String,lan:Boolean):String{
  if(mode=="DNS only")return "10.73.0.1/32, fd73:4c69:6665::1/128"
  if(!lan)return "0.0.0.0/0, ::/0"
  val local=listOf(0x0a000000L..0x0affffffL,0xac100000L..0xac1fffffL,0xc0a80000L..0xc0a8ffffL)
  val result=mutableListOf("::/0","10.73.0.1/32")
  fun emit(start:Long,prefix:Int){
   val size=1L shl (32-prefix)
   val last=start+size-1
   if(local.any{start in it && last in it})return
   if(local.none{start<=it.last && last>=it.first}){
    result+=listOf(24,16,8,0).joinToString("."){((start shr it) and 255L).toString()}+"/$prefix"
    return
   }
   emit(start,prefix+1)
   emit(start+size/2,prefix+1)
  }
  emit(0L,0)
  return result.joinToString(", ")
 }
 private val paths=java.util.concurrent.ConcurrentHashMap.newKeySet<Network>()
 private val timer=Executors.newSingleThreadScheduledExecutor()
 @Volatile private var link:ShieldLink?=null
 private var generation=0L
 private fun physical(c:Context):Network?{
  val cm=c.getSystemService(ConnectivityManager::class.java)
  return paths.filter{cm.getNetworkCapabilities(it)?.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)==true}
   .maxByOrNull{val caps=cm.getNetworkCapabilities(it)
    (if(caps?.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)==true)4 else 0)+
    (if(caps?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)==true)2 else 0)}
 }
 // Transport preference is short-lived and specific to the physical
 // Android network object. Never associate it with an SSID or retain it on disk.
 private var recentLink:Triple<String,Network,Long>?=null
 private fun startTunnel(c:Context,wg:GoBackend,s:String,raw:String,forceLink:Boolean=false){
  val id=++generation
  val token=load(c,"link:$s")
  val method=prefs(c).getString("method:$s","Automatic")
  check(method!="HTTPS"||token!=null)
  val prior=recentLink
  val remembered=prior!=null&&prior.first==s&&prior.second==physical(c)&&SystemClock.elapsedRealtime()-prior.third in 0L..600000L
  val use=token!=null&&(forceLink||method=="HTTPS"||(method=="Automatic"&&remembered))
  val adapter=if(use)ShieldLink(token!!.substringBefore('\n'),token.substringAfter('\n')){physical(c)} else null
  val profile=if(adapter==null)raw else raw.lines().joinToString("\n"){
   if(it.startsWith("Endpoint ="))"Endpoint = 127.0.0.1:${adapter.port}" else it
  }
  try{
   wg.setState(this,Tunnel.State.UP,Config.parse(profile.byteInputStream()))
  }catch(e:Exception){
   adapter?.close();throw e
  }
  link?.close()
  link=adapter
  prefs(c).edit().putString("enabled",s).apply()
  sendPolicy(c)
  if(!use && method=="Automatic"&&token!=null)checkDirect(c,wg,s,id)
 }
 private fun checkDirect(c:Context,wg:GoBackend,s:String,id:Long,baseline:Long=0){
  timer.schedule({executor.execute{
   if(id!=generation||prefs(c).getString("enabled",null)!=s||wg.getState(this)!=Tunnel.State.UP||physical(c)==null)return@execute
   if(runCatching{wg.getStatistics(this).totalRx()>baseline}.getOrDefault(false))return@execute
   recovering=true
   try{
    val raw=load(c,s)?:return@execute
    startTunnel(c,wg,s,raw,true)
   }catch(_:Exception){link?.close();link=null}finally{recovering=false}
  }},2500,TimeUnit.MILLISECONDS)
 }
 private fun changed(c:Context){
  if(started==0L)return
  executor.execute{
   val s=prefs(c).getString("enabled",null)?:return@execute
   val adapter=link
   if(adapter!=null)adapter.reconnect()
   else if(prefs(c).getString("method:$s","Automatic")=="Automatic"&&prefs(c).contains("link:$s")){
    val wg=service(c)
    checkDirect(c,wg,s,++generation,runCatching{wg.getStatistics(this).totalRx()}.getOrDefault(0L))
   }
   sendPolicy(c)
  }
 }
 fun watch(c:Context){
  // Observe physical links only. The VPN's own link must never trigger a connect loop.
  val cm=c.getSystemService(ConnectivityManager::class.java)
  val physical=NetworkRequest.Builder()
   .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
   .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN).build()
  cm.registerNetworkCallback(physical,object:ConnectivityManager.NetworkCallback(){
   private val seen=mutableMapOf<Network,Boolean>()
   override fun onLost(network:Network){
    seen.remove(network)
    wifiLinks.remove(network)
    trusted.remove(network)
    exposedNetworks.remove(network)
    paths.remove(network)
    changed(c)
   }
   override fun onCapabilitiesChanged(network:Network,cap:NetworkCapabilities){
    val wifi=cap.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)
    val type=if(wifi && Build.VERSION.SDK_INT>=31)(cap.transportInfo as? WifiInfo)?.currentSecurityType else null
    // Treat redacted, open, obsolete and captive networks conservatively.
    // Do not obtain or persist SSIDs, BSSIDs, location or network identifiers.
    val exposed=wifi && (type==null || type in setOf(WifiInfo.SECURITY_TYPE_OPEN,WifiInfo.SECURITY_TYPE_OWE,
     WifiInfo.SECURITY_TYPE_WEP,WifiInfo.SECURITY_TYPE_UNKNOWN) || cap.hasCapability(NetworkCapabilities.NET_CAPABILITY_CAPTIVE_PORTAL))
    if(seen.put(network,exposed)==exposed)return
    paths.add(network)
    if(wifi)wifiLinks.add(network)
    if(exposed)exposedNetworks.add(network) else exposedNetworks.remove(network)
    if(network !in trusted)restore(c,wifi,exposed)
    changed(c)
   }
  })
 }
 fun restore(c:Context,wifi:Boolean=false,publicWifi:Boolean=false){
  executor.execute{
   val owner=prefs(c).getString("autoWifi",null)
   val eligible=wifi&&(publicWifi || prefs(c).getString("wifiPolicy","All")=="All")
   val s=prefs(c).getString("enabled",null) ?: (if(eligible)owner else null) ?: return@execute
   if(VpnService.prepare(c)!=null)return@execute
   val wg=service(c)
   if(wg.getState(this)==Tunnel.State.UP)return@execute
   recovering=true
   try{
    val raw=load(c,s)?:return@execute
    startTunnel(c,wg,s,raw)
   }catch(_:Exception){
    runCatching{
     val nm=c.getSystemService(NotificationManager::class.java)
     nm.createNotificationChannel(NotificationChannel(alias,"VPN",NotificationManager.IMPORTANCE_LOW))
     nm.notify(8821,Notification.Builder(c,alias).setContentTitle("Shield · VPN unavailable")
      .setContentText("Open Shield to reconnect").setOnlyAlertOnce(true)
      .setSmallIcon(android.R.drawable.ic_lock_lock).build())
    }
   }finally{recovering=false}
  }
 }
 private fun vpnLink(c:Context):Pair<Network,LinkProperties>?{
  val cm=c.getSystemService(ConnectivityManager::class.java)
  // DNS-only VPNs are not necessarily the default data network. Wait for
  // Android to publish our own tunnel address before binding the test socket.
  val scope=prefs(c).getString("enabled",null)?:return null
  val ip=load(c,scope)?.lineSequence()?.firstOrNull{it.startsWith("Address = ")}
    ?.substringAfter("Address = ")?.substringBefore("/")?:return null
  val result=ArrayBlockingQueue<Pair<Network,LinkProperties>>(1)
  val request=NetworkRequest.Builder().removeCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
    .addTransportType(NetworkCapabilities.TRANSPORT_VPN).build()
  val watcher=object:ConnectivityManager.NetworkCallback(){
   override fun onLinkPropertiesChanged(network:Network,properties:LinkProperties){
    if(properties.linkAddresses.any{it.address.hostAddress==ip})result.offer(network to properties)
   }
  }
  cm.registerNetworkCallback(request,watcher)
  return try{result.poll(4,TimeUnit.SECONDS)}finally{cm.unregisterNetworkCallback(watcher)}
 }
 private fun checkTunnel(c:Context):Map<String,Any>{
  val dns=InetAddress.getByName("10.73.0.1")
  val (n,link)=vpnLink(c)?:return mapOf("vpn" to false)
  fun test(name:String,rcode:Int):Boolean=runCatching{
   val id=SecureRandom().nextInt(65536)
   val bytes=java.io.ByteArrayOutputStream()
   val packet=java.io.DataOutputStream(bytes)
   packet.writeShort(id);packet.writeShort(256);packet.writeShort(1)
   repeat(3){packet.writeShort(0)}
   name.split('.').forEach{packet.writeByte(it.length);packet.writeBytes(it)}
   packet.writeByte(0);packet.writeShort(1);packet.writeShort(1)
   DatagramSocket().use{sock->
    sock.soTimeout=2500
    n.bindSocket(sock)
    sock.connect(dns,53)
    sock.send(DatagramPacket(bytes.toByteArray(),bytes.size()))
    val reply=DatagramPacket(ByteArray(2048),2048)
    sock.receive(reply)
    val data=java.io.DataInputStream(reply.data.inputStream())
    val ok=reply.length>=12 && data.readUnsignedShort()==id && data.readUnsignedShort().and(0x800f)==0x8000+rcode && data.readUnsignedShort()==1
    ok && (rcode!=0||data.readUnsignedShort()>0)
   }
  }.getOrDefault(false)
  val t=SystemClock.elapsedRealtime()
  val answer=test("example.com",0)
  val ms=SystemClock.elapsedRealtime()-t
  return mapOf("vpn" to true,"ipv4" to link.routes.any{it.isDefaultRoute&&it.destination.address is Inet4Address},
   "ipv6" to link.routes.any{it.isDefaultRoute&&it.destination.address is Inet6Address},
   "dns" to (link.dnsServers==listOf(dns)),"resolver" to answer,"ms" to ms,
   "block" to test("blocked.lifeos.invalid",3))
 }
 fun handle(a:Activity,call:MethodCall,result:MethodChannel.Result){
  if(call.method=="settings"){a.startActivity(Intent(Settings.ACTION_VPN_SETTINGS));result.success(null);return}
  if(call.method=="connect"){
   val request=VpnService.prepare(a)
   if(request!=null){
    if(pending!=null){result.error("busy","VPN permission is pending",null);return}
    pending=call to result
    a.startActivityForResult(request,requestCode)
    return
   }
  }
  execute(a,call,result)
 }
 fun permission(a:Activity,ok:Boolean){
  val (call,result)=pending?:return
  pending=null
  if(ok)execute(a,call,result) else result.error("denied","VPN permission was declined",null)
 }
 private fun execute(a:Activity,call:MethodCall,result:MethodChannel.Result){
  executor.execute{
   try{
    val s=requireNotNull(call.argument<String>("scope"))
    require(s.matches(Regex("[0-9a-f]{64}")))
    val wg=service(a)
    val enabled=prefs(a).getString("enabled",null)
    val value:Any?=when(call.method){
     "key"->{
      scope=s
      val old=load(a,s)
      if(old!=null&&call.argument<Boolean>("new")!=true)Config.parse(old.byteInputStream()).getInterface().keyPair.publicKey.toBase64()
      else KeyPair().also{pair=it}.publicKey.toBase64()
     }
     "save"->{
      require(scope==s)
      val raw=requireNotNull(call.argument<String>("profile")).replace("LOCAL_KEY",requireNotNull(pair).privateKey.toBase64())
      Config.parse(raw.byteInputStream())
      val access=call.argument<String>("linkToken")
      if(access!=null){
       val url=requireNotNull(call.argument<String>("linkUrl"))
       require(access.matches(Regex("[a-zA-Z0-9+/]{43}=")) && url.startsWith("wss://") && !url.contains('\n'))
       save(a,"link:$s",url+"\n"+access)
      }else prefs(a).edit().remove("link:$s").apply()
      save(a,s,raw);pair=null;true
     }
     "options"->{
      require(enabled!=s)
      val raw=requireNotNull(load(a,s))
      val mtu=requireNotNull(call.argument<Int>("mtu"))
      require(mtu in 1280..1420)
      val mode=requireNotNull(call.argument<String>("mode"))
      val apps=if(mode=="Custom")call.argument<String>("exclude").orEmpty().split(',').map{it.trim()}.filter{it.isNotEmpty()}.distinct()else emptyList()
      require(apps.size<=50 && apps.all{it!=a.packageName && it.matches(Regex("[a-zA-Z][a-zA-Z0-9_]*(?:[.][a-zA-Z0-9_]+)+"))})
      val lan=mode=="Custom"&&call.argument<Boolean>("lan")==true
      val updated=raw.lines().filterNot{it.startsWith("ExcludedApplications")}.joinToString("\n"){line->
       when {
        line.startsWith("MTU") -> "MTU = $mtu"+if(apps.isEmpty())"" else "\nExcludedApplications = "+apps.joinToString(", ")
        line.startsWith("AllowedIPs")->"AllowedIPs = "+routes(mode,lan)
        else->line
       }
      }
      Config.parse(updated.byteInputStream())
      save(a,s,updated);true
     }
     "boost","trust"->{
      require(prefs(a).contains(s)&&(enabled==s||enabled==null))
      val on=call.argument<Boolean>("value")==true
      if(call.method=="trust"){
       if(on)trusted.addAll(wifiLinks) else trusted.clear()
      }else prefs(a).edit().putBoolean("boost:$s",on).apply()
      if(enabled==s)sendPolicy(a.applicationContext)
      true
     }
     "wifi"->{
      val policy=call.argument<String>("policy")?:"Off"
      require(policy in listOf("All","Public","Off"))
      val edit=prefs(a).edit()
      if(policy!="Off"){
       require((enabled==s||enabled==null)&&prefs(a).contains(s)&&VpnService.prepare(a)==null)
       edit.putString("autoWifi",s).putString("wifiPolicy",policy)
      }else if(prefs(a).getString("autoWifi",null)==s)edit.remove("autoWifi")
      edit.apply();true
     }
     "check"->{require(enabled==s&&wg.getState(this)==Tunnel.State.UP);checkTunnel(a)}
     "connect"->{
      require(enabled==null||enabled==s||wg.getState(this)==Tunnel.State.DOWN)
      val raw=requireNotNull(load(a,s))
      startTunnel(a.applicationContext,wg,s,raw);true
     }
     "method"->{
      require(enabled!=s && prefs(a).contains("link:$s"))
      val method=requireNotNull(call.argument<String>("method"))
      require(method in listOf("Automatic","Direct","HTTPS"))
      recentLink=null
      prefs(a).edit().putString("method:$s",method).remove("fallback:$s").apply();true
     }
     "disconnect","forget"->{
      if(enabled==s){
       generation++
       link?.close()
       link=null
       prefs(a).edit().remove("enabled").apply()
       wg.setState(this,Tunnel.State.DOWN,null)
      }
      if(call.method=="forget"&&prefs(a).getString("autoWifi",null)==s)prefs(a).edit().remove("autoWifi").apply()
      if(call.method=="forget"&&recentLink?.first==s)recentLink=null
      if(call.method=="forget"){trusted.clear();prefs(a).edit().remove(s).remove("link:$s").remove("method:$s").remove("fallback:$s").remove("boost:$s").apply()}
      true
     }
     "status"->{
      val up=enabled==s&&wg.getState(this)==Tunnel.State.UP
      val stats=if(up)wg.getStatistics(this) else null
      val raw=load(a,s).orEmpty()
      fun field(name:String)=raw.lineSequence().firstOrNull{it.startsWith("$name = ")}?.substringAfter(" = ").orEmpty()
      val apps=field("ExcludedApplications")
      val lan=field("AllowedIPs").startsWith("::/0, 10.73.0.1/")
      if(up && link?.connected==true && (stats?.totalRx()?:0L)>0L && prefs(a).getString("method:$s","Automatic")=="Automatic"){
       physical(a)?.let { recentLink=Triple(s,it,SystemClock.elapsedRealtime()) }
      }
      mapOf("method" to prefs(a).getString("method:$s","Automatic"),"supportsLink" to prefs(a).contains("link:$s"),
       "linked" to (up&&link!=null),"linkReady" to (up&&link?.connected==true),
       "lan" to lan,"onWifi" to wifiLinks.isNotEmpty(),"trusted" to (wifiLinks.isNotEmpty()&&trusted.containsAll(wifiLinks)),
       "boost" to prefs(a).getBoolean("boost:$s",false),
       "mode" to (if(lan||apps.isNotEmpty())"Custom" else if(field("AllowedIPs").startsWith("10.73."))"DNS only" else "Full protection"),
       "mtu" to (field("MTU").toIntOrNull()?:1380),"exclude" to apps,
       "wifi" to (if(prefs(a).getString("autoWifi",null)==s)prefs(a).getString("wifiPolicy","All") else "Off"),"recovering" to (recovering&&enabled==s),
       "seconds" to (if(up&&started!=0L)(SystemClock.elapsedRealtime()-started)/1000 else 0L),
       "up" to up,"enrolled" to prefs(a).contains(s),"rx" to stats?.totalRx(),"tx" to stats?.totalTx(),
       "always" to runCatching{up&&wg.isAlwaysOn()}.getOrDefault(false),
       "lockdown" to runCatching{up&&wg.isLockdownEnabled()}.getOrDefault(false))
     }
     else->null
    }
    a.runOnUiThread{result.success(value)}
   }catch(_:Exception){a.runOnUiThread{result.error("vpn","Could not change the connection. Try again when the network is available.",null)}}
  }
 }
}
