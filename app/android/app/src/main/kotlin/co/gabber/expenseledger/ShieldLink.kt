package co.gabber.expenseledger

import android.net.Network
import java.io.Closeable
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetSocketAddress
import java.net.SocketAddress
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import okhttp3.Dns
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString
import kotlin.concurrent.thread

// Only WireGuard ciphertext crosses the loopback adapter. DNS and the outer
// transport are bound to a non-VPN network to avoid routing into the tunnel.
internal class ShieldLink(private val url:String, private val token:String, private val network:()->Network?): Closeable {
 private val local=DatagramSocket(InetSocketAddress("127.0.0.1",0))
 private val jobs=Executors.newSingleThreadScheduledExecutor()
 private val base=OkHttpClient.Builder().pingInterval(24,TimeUnit.SECONDS).connectTimeout(8,TimeUnit.SECONDS).build()
 private val request=Request.Builder().url(url).header("Authorization","Bearer $token").build()
 @Volatile private var socket:WebSocket?=null
 @Volatile private var from:SocketAddress?=null
 @Volatile private var closed=false
 @Volatile var connected=false
  private set
 private var attempts=0
 private var first:ByteString?=null
 private var serial=0
 val port get()=local.localPort
 init{
  require(url.startsWith("wss://")&&request.url.encodedPath=="/api/shield/tunnel"&&request.url.query==null)
  thread(name="Shield packets",isDaemon=true){
   val buf=ByteArray(2048)
   try{
    while(!closed){
     val d=DatagramPacket(buf,buf.size)
     local.receive(d)
     if(d.length<32 || !d.address.isLoopbackAddress)continue
     if(from==null && d.length==148 && buf[0].toInt()==1)from=d.socketAddress
     if(from!=d.socketAddress)continue
     val bytes=buf.toByteString(0,d.length)
     synchronized(this@ShieldLink){
      val ws=socket
      if(connected && ws!=null){
       if(ws.queueSize()<1024*1024)ws.send(bytes)
      }else if(d.length==148 && buf[0].toInt()==1)first=bytes
     }
    }
   }catch(_:java.io.IOException){ close() }
  }
  reconnect()
 }
 @Synchronized fun reconnect(){
  if(closed)return
  val id=++serial
  socket?.cancel()
  connected=false
  socket=null
  jobs.execute{open(id)}
 }
 @Synchronized private fun retry(id:Int){
  if(closed||serial!=id)return
  serial++
  val next=serial
  connected=false
  socket?.cancel()
  socket=null
  jobs.schedule({open(next)},1L shl (attempts++).coerceAtMost(5),TimeUnit.SECONDS)
 }
 @Synchronized private fun open(id:Int){
  if(closed||serial!=id)return
  val n=network()?:return retry(id)
  try{
   val client=base.newBuilder().socketFactory(n.socketFactory).dns(object:Dns{
    override fun lookup(hostname:String)=n.getAllByName(hostname).toList()
   }).build()
   socket=client.newWebSocket(request,object:WebSocketListener(){
    override fun onOpen(webSocket:WebSocket,response:Response){
     synchronized(this@ShieldLink){
      if(id!=serial||closed){webSocket.cancel();return}
      connected=true
      attempts=0
      first?.let{webSocket.send(it)}
      first=null
     }
    }
    override fun onMessage(webSocket:WebSocket,bytes:ByteString){
     if(webSocket!=socket || bytes.size !in 32..2048)return
     val sender=from?:return
     runCatching{local.send(DatagramPacket(bytes.toByteArray(),bytes.size,sender))}
    }
    override fun onClosing(webSocket:WebSocket,code:Int,reason:String){retry(id)}
    override fun onFailure(webSocket:WebSocket,t:Throwable,response:Response?){retry(id)}
   })
  }catch(_:Exception){retry(id)}
 }
 @Synchronized override fun close(){
  if(closed)return
  closed=true
  serial++
  connected=false
  local.close()
  socket?.cancel()
  first=null
  jobs.shutdownNow()
  base.connectionPool.evictAll()
  base.dispatcher.executorService.shutdown()
 }
}
