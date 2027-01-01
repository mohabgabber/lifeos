package co.gabber.expenseledger

import io.flutter.plugin.common.StandardMethodCodec
import android.app.PictureInPictureParams
import com.ryanheise.audioservice.LifePlaybackStatus
import android.content.res.Configuration
import android.os.Build
import android.util.Rational
import android.content.ClipData
import android.content.Intent
import android.hardware.biometrics.BiometricManager
import android.hardware.biometrics.BiometricPrompt
import android.os.CancellationSignal
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Bundle
import android.provider.MediaStore
import android.provider.OpenableColumns
import androidx.core.content.FileProvider
import com.ryanheise.audioservice.AudioServiceActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import java.io.ByteArrayOutputStream
import java.io.File
import java.util.concurrent.Executors

class MainActivity : AudioServiceActivity() {
    private var readingVoice: ReadingVoice? = null
    private var pipChannel: MethodChannel? = null
    private var playingVideo = false
    private var videoRatio = 16.0 / 9
    private val pipAvailable get() = packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE)

    private fun params() = PictureInPictureParams.Builder().apply {
        setAspectRatio(Rational((videoRatio.coerceIn(0.43, 2.37) * 1000).toInt(), 1000))
        if (Build.VERSION.SDK_INT >= 31) {
            setAutoEnterEnabled(playingVideo)
            setSeamlessResizeEnabled(true)
        }
    }.build()

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        if (Build.VERSION.SDK_INT < 31 && playingVideo && !isInPictureInPictureMode && pipAvailable) {
            runCatching { enterPictureInPictureMode(params()) }
        }
    }

    override fun onPictureInPictureModeChanged(inPip: Boolean, config: Configuration) {
        super.onPictureInPictureModeChanged(inPip, config)
        pipChannel?.invokeMethod("mode", inPip)
    }

    private var challenge: CancellationSignal? = null
    private val passkeys by lazy { PasskeyBridge(this) }
    private val cinema by lazy { CinemaFiles(this) }
    private val tones = PracticeAudio()
    private val mind by lazy { MindBridge(this) }
    private val daily by lazy { DailyBridge(this) }
    private val health by lazy { HealthBridge(this) }
    private var controls: PlaybackControls? = null
    private val io = Executors.newSingleThreadExecutor()
    private var reply: MethodChannel.Result? = null
    private var spokenInput: MethodChannel.Result? = null
    private var pendingBytes: ByteArray? = null
    private var pendingPrivacy: File? = null
    private val outgoing by lazy { File(cacheDir, "outgoing").apply { mkdirs() } }
    private val capture by lazy { File(outgoing, "receipt.jpg") }

    private val toolboxShare by lazy { ToolboxShare(applicationContext) }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        toolboxShare.receive(intent)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        DownloadRecovery.foreground()
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null) toolboxShare.receive(intent)
        // Hide financial details in the recent-apps snapshot.
    }

    private fun fileUri(file: File) = FileProvider.getUriForFile(this, "$packageName.files", file)

    override fun configureFlutterEngine(engine: FlutterEngine) {
        super.configureFlutterEngine(engine)
        toolboxShare.attach(engine.dartExecutor.binaryMessenger)
        readingVoice?.release()
        readingVoice=ReadingVoice(this,MethodChannel(engine.dartExecutor.binaryMessenger,"lifeos/reading"))
        MethodChannel(engine.dartExecutor.binaryMessenger, "lifeos/mesh-privacy")
            .setMethodCallHandler { call, result ->
                val secure = android.view.WindowManager.LayoutParams.FLAG_SECURE
                when (call.method) {
                    "protect" -> window.addFlags(secure)
                    "release" -> window.clearFlags(secure)
                    else -> { result.notImplemented(); return@setMethodCallHandler }
                }
                result.success(((window.attributes.flags and secure) != 0) == (call.method == "protect"))
            }
        MorseAlerts.channel=MethodChannel(engine.dartExecutor.binaryMessenger,"lifeos/morse").apply {
            setMethodCallHandler { call, result -> MorseAlerts.handle(this@MainActivity,call,result) }
        }
 MethodChannel(engine.dartExecutor.binaryMessenger,"lifeos/shield").setMethodCallHandler { call, result ->
  ShieldTunnel.handle(this,call,result)
 }
        MethodChannel(engine.dartExecutor.binaryMessenger, "lifeos/audio-service")
            .setMethodCallHandler { call, result ->
                if (call.method != "foreground") {
                    result.notImplemented()
                } else {
                    result.success(runCatching { LifePlaybackStatus.foreground() }.getOrNull())
                }
            }
        pipChannel = MethodChannel(engine.dartExecutor.binaryMessenger, "lifeos/pip").apply {
            setMethodCallHandler { call, result ->
                if (call.method == "keepScreenOn") {
                    // Never expose a private title or enable PiP for hidden content.
                    val flag = android.view.WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON
                    if (call.arguments == true) window.addFlags(flag) else window.clearFlags(flag)
                    result.success(true)
                } else if (!pipAvailable) {
                    result.success(false)
                } else when (call.method) {
                    "state" -> {
                        playingVideo = call.argument<Boolean>("playing") == true
                        videoRatio = call.argument<Double>("ratio") ?: 16.0 / 9
                        result.success(runCatching { setPictureInPictureParams(params()); true }.getOrDefault(false))
                    }
                    "enter" -> result.success(runCatching {
                        !isFinishing && !isInPictureInPictureMode && enterPictureInPictureMode(params())
                    }.getOrDefault(false))
                    else -> result.notImplemented()
                }
            }
        }
        // Local file work stays off the main thread and never occupies the updater's pending reply.
        val messenger = engine.dartExecutor.binaryMessenger
        MethodChannel(messenger, "lifeos/local-files",
            StandardMethodCodec.INSTANCE, messenger.makeBackgroundTaskQueue()
        ).setMethodCallHandler { call, result ->
            if (call.method != "open" && call.method != "protect") {
                result.notImplemented()
                return@setMethodCallHandler
            }
            val password = call.argument<String>("passphrase").orEmpty().toCharArray()
            val input = call.argument<ByteArray>("bytes")
            try {
                result.success(LocalArchive.transform(requireNotNull(input), password, call.method == "open"))
            } catch (_: Exception) {
                result.error("archive", if (call.method == "open") "Passphrase or file verification failed."
                    else "Could not protect this file.", null)
            } finally {
                password.fill('\u0000')
                input?.fill(0)
            }
        }
        MethodChannel(engine.dartExecutor.binaryMessenger, "lifeos/tones").setMethodCallHandler(tones::handle)
        MethodChannel(engine.dartExecutor.binaryMessenger, "lifeos/mind").setMethodCallHandler(mind::handle)
        Glances.attach(applicationContext, MethodChannel(engine.dartExecutor.binaryMessenger,"lifeos/companion"))
        MethodChannel(engine.dartExecutor.binaryMessenger, "lifeos/daily").setMethodCallHandler(daily::handle)
        MethodChannel(engine.dartExecutor.binaryMessenger, "lifeos/health").setMethodCallHandler(health::handle)
        MethodChannel(engine.dartExecutor.binaryMessenger, "lifeos/cinema").setMethodCallHandler(cinema::handle)
        controls = PlaybackControls(this, MethodChannel(engine.dartExecutor.binaryMessenger, "lifeos/playback"))
        MethodChannel(engine.dartExecutor.binaryMessenger, "ledger/passkeys")
            .setMethodCallHandler(passkeys::handle)
        MethodChannel(engine.dartExecutor.binaryMessenger, "ledger/auth").setMethodCallHandler { call, result ->
            if (call.method == "available") {
                val kind = runCatching {
                    val manager = getSystemService(BiometricManager::class.java)
                    val biometric = BiometricManager.Authenticators.BIOMETRIC_STRONG
                    val unlock = biometric or BiometricManager.Authenticators.DEVICE_CREDENTIAL
                    when {
                        manager?.canAuthenticate(biometric) == BiometricManager.BIOMETRIC_SUCCESS -> "biometric"
                        manager?.canAuthenticate(unlock) == BiometricManager.BIOMETRIC_SUCCESS -> "credential"
                        else -> "unavailable"
                    }
                }.getOrDefault("unavailable")
                result.success(kind)
                return@setMethodCallHandler
            }
            if (call.method != "authenticate") {
                result.notImplemented()
                return@setMethodCallHandler
            }
            if (challenge != null) {
                result.error("busy", "Complete the current authentication prompt.", null)
                return@setMethodCallHandler
            }
            val allowed = BiometricManager.Authenticators.BIOMETRIC_STRONG or
                BiometricManager.Authenticators.DEVICE_CREDENTIAL
            val signal = CancellationSignal()
            try {
                if (getSystemService(BiometricManager::class.java)?.canAuthenticate(allowed) != BiometricManager.BIOMETRIC_SUCCESS) {
                    result.error("unavailable", "Set up a device screen lock in Android settings.", null)
                    return@setMethodCallHandler
                }
                val prompt = BiometricPrompt.Builder(this)
                    .setTitle("Unlock LifeOS")
                    .setAllowedAuthenticators(allowed)
                    .build()
                challenge = signal
                prompt.authenticate(signal, mainExecutor, object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(auth: BiometricPrompt.AuthenticationResult) {
                        if (challenge !== signal) return
                        challenge = null
                        result.success(true)
                    }
                    override fun onAuthenticationError(errorCode: Int, errString: CharSequence) {
                        if (challenge !== signal) return
                        challenge = null
                        result.error("authentication", errString.toString(), null)
                    }
                })
            } catch (_: Exception) {
                challenge = null
                result.error("unavailable", "Device authentication is unavailable.", null)
            }
        }
        MethodChannel(engine.dartExecutor.binaryMessenger, "ledger/device").setMethodCallHandler { call, result ->
            // Checking versions and starting background work never take the
            // pending file chooser reply, which may be in use by another app.
            if (call.method == "voiceFreeSpace") {
                result.success(filesDir.usableSpace)
                return@setMethodCallHandler
            }
            if (call.method == "spokenInput") {
                if (spokenInput != null) {
                    result.error("busy","Finish the current voice entry first.",null)
                    return@setMethodCallHandler
                }
                spokenInput = result
                try {
                    val speech = Intent(android.speech.RecognizerIntent.ACTION_RECOGNIZE_SPEECH)
                        .putExtra(android.speech.RecognizerIntent.EXTRA_LANGUAGE_MODEL, android.speech.RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
                        .putExtra(android.speech.RecognizerIntent.EXTRA_PREFER_OFFLINE,true)
                        .putExtra(android.speech.RecognizerIntent.EXTRA_MAX_RESULTS,1)
                    startActivityForResult(speech,48261)
                } catch (_: Exception) {
                    spokenInput = null
                    result.error("voice","Voice typing is unavailable.",null)
                }
                return@setMethodCallHandler
            }
            if (call.method == "allowSpeculation") {
                val manager = getSystemService(android.content.Context.CONNECTIVITY_SERVICE) as android.net.ConnectivityManager
                result.success(!manager.isActiveNetworkMetered && manager.activeNetwork != null)
                return@setMethodCallHandler
            }
            if (call.method == "voicePowerSaving") {
                val power = getSystemService(android.content.Context.POWER_SERVICE) as android.os.PowerManager
                val battery = getSystemService(android.content.Context.BATTERY_SERVICE) as android.os.BatteryManager
                val percent = battery.getIntProperty(android.os.BatteryManager.BATTERY_PROPERTY_CAPACITY)
                result.success(power.isPowerSaveMode || percent in 0..15 ||
                    (android.os.Build.VERSION.SDK_INT >= 29 && power.currentThermalStatus >= 2))
                return@setMethodCallHandler
            }
            if (call.method == "version") {
                result.success(packageManager.getPackageInfo(packageName, 0).longVersionCode)
                return@setMethodCallHandler
            }
            if(call.method=="updateProgress"){
 result.success(Updates.progress(applicationContext,(call.argument<Number>("code")?:0).toLong()))
 return@setMethodCallHandler
 }
 if (call.method == "watchUpdates") {
                try {
                    Updates.configure(applicationContext, requireNotNull(call.argument<String>("origin")),
                        (call.argument<Number>("versionCode") ?: 0).toLong(), call.argument<Boolean>("wifiOnly"), call.argument<String>("channel") ?: "stable")
                    result.success(null)
                } catch (_: Exception) { result.error("updates", "Could not schedule background updates.", null) }
                return@setMethodCallHandler
            }
            if (call.method == "publishLifeOSDownload") {
                val filePath = call.argument<String>("file")
                val name = call.argument<String>("name")
                io.execute {
                    try {
                        val source = File(requireNotNull(filePath)).canonicalFile
                        require(source.parentFile?.parentFile == cacheDir.canonicalFile &&
                            source.parentFile?.name?.startsWith("lifeos-download-") == true &&
                            source.name == "download.part" && source.isFile)
                        val mime = when (name) {
                            "LifeOS-Setup-x64.exe" -> "application/octet-stream"
                            "LifeOS.apk", "LifeOS-arm64-v8a.apk", "LifeOS-armeabi-v7a.apk",
                            "LifeOS-x86_64.apk" -> "application/vnd.android.package-archive"
                            "LifeOS-Daily.zip" -> "application/zip"
                            else -> error("Unknown package")
                        }
                        val values = android.content.ContentValues().apply {
                            put(MediaStore.MediaColumns.DISPLAY_NAME, requireNotNull(name))
                            put(MediaStore.MediaColumns.MIME_TYPE, mime)
                            put(MediaStore.MediaColumns.IS_PENDING, 1)
                        }
                        val uri = requireNotNull(contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values))
                        try {
                            requireNotNull(contentResolver.openOutputStream(uri)).use { out ->
                                source.inputStream().use { input -> check(input.copyTo(out) == source.length()) }
                            }
                            values.clear()
                            values.put(MediaStore.MediaColumns.IS_PENDING, 0)
                            check(contentResolver.update(uri, values, null, null) == 1)
                        } catch (e: Exception) {
                            contentResolver.delete(uri, null, null)
                            throw e
                        }
                        runOnUiThread { result.success(true) }
                    } catch (_: Exception) {
                        runOnUiThread { result.error("save", "Could not save to Downloads.", null) }
                    }
                }
                return@setMethodCallHandler
            }
            if (reply != null) {
                result.error("busy", "Finish the current file action first.", null)
                return@setMethodCallHandler
            }
            reply = result
            try {
                when (call.method) {
                    "pick" -> startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        type = "*/*"
                        if (call.argument<Boolean>("csv") != true) {
                            putExtra(Intent.EXTRA_MIME_TYPES, arrayOf("image/jpeg", "image/png", "application/pdf"))
                        }
                    }, PICK)
                    "camera" -> {
                        if (checkSelfPermission(android.Manifest.permission.CAMERA) == android.content.pm.PackageManager.PERMISSION_GRANTED) {
                            capturePhoto()
                        } else {
                            requestPermissions(arrayOf(android.Manifest.permission.CAMERA), PHOTO_PERMISSION)
                        }
                    }
                    "save", "savePrivacy" -> {
                        if (call.method == "savePrivacy") {
                            val file = File(requireNotNull(call.argument<String>("file"))).canonicalFile
                            require(file.parentFile?.parentFile == cacheDir.canonicalFile &&
                                file.parentFile?.name?.startsWith("lifeos-private-") == true &&
                                file.name == "export.part" && file.isFile)
                            pendingPrivacy = file
                        } else pendingBytes = call.argument<ByteArray>("bytes")
                        startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                            addCategory(Intent.CATEGORY_OPENABLE)
                            type = call.argument<String>("type") ?: "application/octet-stream"
                            putExtra(Intent.EXTRA_TITLE, call.argument<String>("name") ?: "ledger")
                        }, SAVE)
                    }
                    "publication" -> {
                        val uri = Uri.parse(requireNotNull(call.argument<String>("url")))
                        require(uri.scheme in setOf("http", "https") && uri.userInfo == null && !uri.host.isNullOrBlank())
                        startActivity(Intent(Intent.ACTION_VIEW, uri).addCategory(Intent.CATEGORY_BROWSABLE))
                        finishRequest(true)
                    }
                    "report", "readingPdf" -> {
                        val name = requireNotNull(call.argument<String>("name"))
                        val rows = requireNotNull(call.argument<List<List<String>>>("lines"))
                        io.execute {
                            try {
                                val bytes = reportPdf(rows, reading = call.method == "readingPdf")
                                runOnUiThread {
                                    if (isDestroyed || isFinishing) return@runOnUiThread
                                    try {
                                        pendingBytes = bytes
                                        startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                                            addCategory(Intent.CATEGORY_OPENABLE)
                                            type = "application/pdf"
                                            putExtra(Intent.EXTRA_TITLE, name)
                                        }, SAVE)
                                    } catch (_: Exception) {
                                        fail("Could not open the PDF destination.")
                                    }
                                }
                            } catch (_: Exception) {
                                runOnUiThread { fail("Could not prepare the PDF report.") }
                            }
                        }
                    }
                    "update" -> {
                        val url = Uri.parse(requireNotNull(call.argument<String>("url")))
                        val code = requireNotNull(call.argument<Number>("versionCode")).toLong()
                        require(url.scheme == "https" && url.userInfo == null && url.path == "/api/app.apk" &&
                            url.query == null && url.fragment == null)
                        Updates.configure(applicationContext,"https://${url.encodedAuthority}",code,call.argument<Boolean>("wifiOnly"),call.argument<String>("channel") ?: "stable")
                        finishRequest(Updates.open(this,code))
                    }
                    else -> {
                        reply = null
                        result.notImplemented()
                    }
                }
            } catch (_: Exception) {
                fail("The device could not open this action.")
            }
        }
    }

    private fun finishRequest(value: Any?) {
        pendingBytes = null
        pendingPrivacy = null
        reply?.success(value)
        reply = null
    }

    private fun fail(message: String) {
        pendingBytes = null
        pendingPrivacy = null
        reply?.error("device", message, null)
        reply = null
    }

    private fun capturePhoto() {
        capture.delete()
        val dest = fileUri(capture)
        startActivityForResult(Intent(MediaStore.ACTION_IMAGE_CAPTURE).apply {
            putExtra(MediaStore.EXTRA_OUTPUT, dest)
            clipData = ClipData.newRawUri("receipt", dest)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION)
        }, CAMERA)
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode == PHOTO_PERMISSION) {
            if (reply != null && grantResults.firstOrNull() == android.content.pm.PackageManager.PERMISSION_GRANTED) {
                runCatching { capturePhoto() }.onFailure { finishRequest(null) }
            } else finishRequest(null)
            return
        }
        daily.returned(requestCode)
        health.returned(requestCode)
        mind.returned(requestCode)
    }

    @Deprecated("Flutter plugin activity result")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode == 48261) {
            val callback = spokenInput
            spokenInput = null
            callback?.success(if(resultCode==RESULT_OK) data?.getStringArrayListExtra(android.speech.RecognizerIntent.EXTRA_RESULTS)?.firstOrNull() else null)
            return
        }
 if(requestCode==ShieldTunnel.requestCode){ShieldTunnel.permission(this,resultCode==RESULT_OK);return}
        if (daily.returned(requestCode)) return
        if (health.scanReturned(requestCode, resultCode, data) || health.returned(requestCode)) return
        if (cinema.picked(requestCode, resultCode, data)) return
        if (requestCode !in PICK..SAVE || reply == null) return
        if (resultCode != RESULT_OK) {
            if (requestCode == CAMERA) capture.delete()
            finishRequest(null)
            return
        }
        io.execute {
            try {
                if (requestCode == SAVE) {
                    val target = requireNotNull(data?.data)
                    require(target.scheme == "content")
                    requireNotNull(contentResolver.openOutputStream(target)).use { output ->
                        val file = pendingPrivacy
                        if (file == null) output.write(requireNotNull(pendingBytes))
                        else file.inputStream().use { input -> check(input.copyTo(output) == file.length()) }
                    }
                    runOnUiThread { finishRequest(true) }
                } else {
                    val photo = requestCode == CAMERA
                    val uri = if (photo) fileUri(capture) else requireNotNull(data?.data)
                    require(uri.scheme == "content" && (photo || uri.authority != "$packageName.files"))
                    val name = contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
                        if (it.moveToFirst()) it.getString(0) else null
                    } ?: "attachment"
                    val bytes = ByteArrayOutputStream()
                    requireNotNull(contentResolver.openInputStream(uri)).use { input ->
                        val buffer = ByteArray(32768)
                        while (true) {
                            val n = input.read(buffer)
                            if (n <= 0) break
                            require(bytes.size() + n <= 10 * 1024 * 1024)
                            bytes.write(buffer, 0, n)
                        }
                    }
                    val payload = mapOf("name" to name, "bytes" to bytes.toByteArray())
                    runOnUiThread { finishRequest(payload) }
                }
            } catch (_: Exception) {
                runOnUiThread { fail("Could not access this file. Choose a file up to 10 MB.") }
            } finally {
                if (requestCode == CAMERA) capture.delete()
            }
        }
    }

    override fun onResume() {
        super.onResume()
        MorseAlerts.resume(this)
        DailyPlaces.resume(this)
        mind.voice.resume()
    }

    override fun onPause() {
        MorseAlerts.pause(this)
        mind.voice.pause()
        super.onPause()
    }

    override fun onDestroy() {
        readingVoice?.release(); readingVoice=null
        MorseAlerts.channel?.setMethodCallHandler(null)
        MorseAlerts.channel=null
        mind.voice.close()
        tones.close()
        daily.close()
        health.close()
        controls?.release()
        challenge?.cancel()
        passkeys.cancel()
        cinema.clear()
        challenge = null
        io.shutdown()
        super.onDestroy()
    }

    companion object {
        private const val PICK = 7101
        private const val PHOTO_PERMISSION = 7835
        private const val CAMERA = 7102
        private const val SAVE = 7103
    }
}
