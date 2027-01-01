package co.gabber.expenseledger

import android.app.Activity
import android.os.CancellationSignal
import androidx.credentials.CreateCredentialResponse
import androidx.credentials.CreatePublicKeyCredentialRequest
import androidx.credentials.CreatePublicKeyCredentialResponse
import androidx.credentials.CredentialManager
import androidx.credentials.CredentialManagerCallback
import androidx.credentials.GetCredentialRequest
import androidx.credentials.GetCredentialResponse
import androidx.credentials.GetPublicKeyCredentialOption
import androidx.credentials.PublicKeyCredential
import androidx.credentials.exceptions.CreateCredentialException
import androidx.credentials.exceptions.GetCredentialException
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel

internal class PasskeyBridge(private val activity: Activity) {
    private val credentials by lazy { CredentialManager.create(activity) }
    private var pending: CancellationSignal? = null

    fun cancel() {
        pending?.cancel()
        pending = null
    }

    fun handle(call: MethodCall, reply: MethodChannel.Result) {
        if (call.method != "register" && call.method != "login") {
            reply.notImplemented()
            return
        }
        if (pending != null) {
            reply.error("busy", "Finish the current passkey request.", null)
            return
        }
        val signal = CancellationSignal()
        pending = signal
        fun complete(json: String?) {
            if (pending !== signal) return
            pending = null
            if (json.isNullOrEmpty()) {
                reply.error("passkey", "Passkey cancelled or unavailable for this server.", null)
            } else reply.success(json)
        }
        try {
            val challenge = requireNotNull(call.argument<String>("publicKey"))
            if (call.method == "register") {
                credentials.createCredentialAsync(
                    activity,
                    CreatePublicKeyCredentialRequest(requestJson = challenge),
                    signal,
                    activity.mainExecutor,
                    object : CredentialManagerCallback<CreateCredentialResponse, CreateCredentialException> {
                        override fun onResult(result: CreateCredentialResponse) {
                            complete((result as? CreatePublicKeyCredentialResponse)?.registrationResponseJson)
                        }
                        override fun onError(e: CreateCredentialException) = complete(null)
                    }
                )
            } else {
                val option = GetPublicKeyCredentialOption(requestJson = challenge)
                credentials.getCredentialAsync(
                    activity,
                    GetCredentialRequest(listOf(option)),
                    signal,
                    activity.mainExecutor,
                    object : CredentialManagerCallback<GetCredentialResponse, GetCredentialException> {
                        override fun onResult(result: GetCredentialResponse) {
                            complete((result.credential as? PublicKeyCredential)?.authenticationResponseJson)
                        }
                        override fun onError(e: GetCredentialException) = complete(null)
                    }
                )
            }
        } catch (_: Exception) {
            complete(null)
        }
    }
}
