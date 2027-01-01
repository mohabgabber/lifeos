package co.gabber.expenseledger

import android.content.Context
import android.speech.tts.TextToSpeech
import android.speech.tts.UtteranceProgressListener
import android.os.Handler
import android.os.Looper
import io.flutter.plugin.common.MethodChannel
import java.io.File

// Only installed offline voices may receive a private document.
internal class ReadingVoice(private val c:Context, private val bus: MethodChannel) {
    private val main = Handler(Looper.getMainLooper())
    private var voice:TextToSpeech? = null
    private var initialized=false
    private var waiting:MethodChannel.Result?=null
    private var generation=0
    private var capture:File?=null
    private fun stop(){
        generation++
        waiting?.success(false)
        waiting=null
        voice?.stop()
        capture?.delete()
        capture=null
    }
    init {
        bus.setMethodCallHandler{call,result->
            if(call.method=="stop"){
                stop()
                result.success(true)
                return@setMethodCallHandler
            }
            val synthesize=call.method=="synthesize"
            if(!synthesize && call.method!="speak"){result.notImplemented();return@setMethodCallHandler}
            val text=call.argument<String>("text").orEmpty()
            val language=call.argument<String>("language")
            stop()
            if(text.isBlank()||text.length>(if(synthesize)320 else 3000)||language !in setOf("ar","en")){result.success(null);return@setMethodCallHandler}
            val id=generation
            waiting=result
            fun complete(ok:Boolean, bytes:ByteArray?=null) {
                main.post{
                    if(generation==id){
                        capture?.delete()
                        capture=null
                        waiting?.success(if(synthesize)bytes else ok)
                        waiting=null
                    }
                }
            }
            fun play(){
                val engine=voice ?: return complete(false)
                runCatching {
                    val local=engine.voices?.filter{it.locale.language==language&&!it.isNetworkConnectionRequired&&
                        !it.features.orEmpty().contains(TextToSpeech.Engine.KEY_FEATURE_NOT_INSTALLED)}?.maxByOrNull{it.quality}
                    if(local==null||engine.setVoice(local)!=TextToSpeech.SUCCESS){complete(false);return}
                    val output=if(synthesize) File.createTempFile("lifeos-voice-", ".wav",c.cacheDir) else null
                    capture=output
                    engine.setOnUtteranceProgressListener(object:UtteranceProgressListener(){
                        override fun onStart(key:String?) {}
                        override fun onDone(key:String?) {
                            if(key!=id.toString())return
                            val bytes=if(output!=null)runCatching{
                                if(output.length() in 65L..16777216L)output.readBytes() else null
                            }.getOrNull() else null
                            complete(true,bytes)
                        }
                        @Deprecated("Android legacy callback")
                        override fun onError(key:String?){if(key==id.toString())complete(false)}
                    })
                    val status=if(output!=null)engine.synthesizeToFile(text,null,output,id.toString())
                    else engine.speak(text,TextToSpeech.QUEUE_FLUSH,null,id.toString())
                    if(status==TextToSpeech.ERROR)complete(false)
                }.onFailure{complete(false)}
            }
            if(initialized)play()
            else {
                voice?.shutdown()
                val engine=runCatching{
                    TextToSpeech(c.applicationContext){status->
                        main.post{
                            if(id==generation){
                                initialized=status==TextToSpeech.SUCCESS
                                if(initialized)play() else complete(false)
                            }
                        }
                    }
                }.getOrNull()
                voice=engine
                if(engine==null)complete(false)
            }
        }
    }
    fun release(){
        stop();voice?.shutdown();voice=null;initialized=false
        bus.setMethodCallHandler(null)
    }
}
