package co.gabber.expenseledger

import android.content.Intent
import com.google.zxing.client.android.Intents
import com.journeyapps.barcodescanner.CaptureActivity
import com.journeyapps.barcodescanner.ScanOptions
import android.app.Activity
import android.app.AlertDialog
import android.os.Build
import android.os.Bundle
import androidx.health.connect.client.HealthConnectClient
import androidx.health.connect.client.PermissionController
import androidx.health.connect.client.permission.HealthPermission
import androidx.health.connect.client.records.StepsRecord
import androidx.health.connect.client.request.AggregateRequest
import androidx.health.connect.client.time.TimeRangeFilter
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import java.time.LocalDate
import java.time.ZoneId

class ProductScanner : CaptureActivity()

class HealthRationale : Activity() {
    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        AlertDialog.Builder(this).setTitle("Daily health access")
            .setMessage("Daily can count steps on this phone and import the Health Connect activity, sleep and measurement summaries you select into your private account. Disable imports under Daily or revoke access in Android settings.")
            .setPositiveButton("Close") { _, _ -> finish() }
            .setOnCancelListener { finish() }.show()
    }
}

internal class HealthBridge(private val activity: Activity) {
    private val scope = CoroutineScope(Dispatchers.Main + SupervisorJob())
    private var reply: MethodChannel.Result? = null
    private var scanner: MethodChannel.Result? = null
    private val barcodeRequest = 7834
    private val request = 7826
    private val motionRequest = 7828
    private var motionOwner = ""
    private val permission = HealthPermission.getReadPermission(StepsRecord::class)

    fun handle(call: MethodCall, result: MethodChannel.Result) {
        if (call.method == "barcode" || call.method == "serverQR") {
            if (scanner != null) {
                result.error("busy", "A scan is already in progress.", null)
                return
            }
            scanner = result
            try {
                val options = ScanOptions().setCaptureActivity(ProductScanner::class.java)
                if (call.method == "serverQR") {
                    options.setDesiredBarcodeFormats("QR_CODE").setPrompt("Scan the LifeOS server address")
                } else {
                    options.setDesiredBarcodeFormats(ScanOptions.EAN_8, ScanOptions.EAN_13, ScanOptions.UPC_A, ScanOptions.ITF)
                        .setPrompt("Center the product barcode in the frame")
                }
                val intent = options
                    .setBeepEnabled(false).setBarcodeImageEnabled(false)
                    .setOrientationLocked(false).setTimeout(90000L)
                    .addExtra(Intents.Scan.SHOW_MISSING_CAMERA_PERMISSION_DIALOG, false)
                    .createScanIntent(activity)
                activity.startActivityForResult(intent, barcodeRequest)
            } catch (_: Exception) {
                scanner = null
                result.error("unavailable", "Could not open the camera.", null)
            }
            return
        }
        val zone = ZoneId.systemDefault()
        if (call.method == "zone") {
            result.success(zone.id)
            return
        }
        if (call.method in listOf("sensor", "startSensor", "stopSensor")) {
            val owner = call.argument<String>("owner").orEmpty()
            try {
                if (call.method == "stopSensor") {
                    StepCounterService.disable(activity)
                } else if (call.method == "startSensor" && StepCounterService.available(activity)) {
                    if (!StepCounterService.permitted(activity)) {
                        check(reply == null)
                        motionOwner = owner
                        reply = result
                        activity.requestPermissions(arrayOf(android.Manifest.permission.ACTIVITY_RECOGNITION), motionRequest)
                        return
                    }
                    StepCounterService.enable(activity, owner)
                }
                result.success(StepCounterService.report(activity, owner))
            } catch (_: Exception) {
                if (reply == result) reply = null
                result.success(mapOf("state" to "unavailable"))
            }
            return
        }
        if (call.method !in listOf("status", "authorize", "read", "revoke")) {
            result.notImplemented()
            return
        }
        if (reply != null) {
            result.error("busy", "Finish the current permission request first.", null)
            return
        }
        scope.launch {
            try {
                val status = HealthConnectClient.getSdkStatus(activity)
                if (status != HealthConnectClient.SDK_AVAILABLE) {
                    result.success(mapOf("state" to if (status == HealthConnectClient.SDK_UNAVAILABLE_PROVIDER_UPDATE_REQUIRED) "update" else "unsupported"))
                    return@launch
                }
                val client = HealthConnectClient.getOrCreate(activity)
                val access = client.permissionController
                if (call.method == "revoke") access.revokeAllPermissions()
                if (permission !in access.getGrantedPermissions()) {
                    if (call.method == "authorize") {
                        reply = result
                        if (Build.VERSION.SDK_INT >= 34) {
                            activity.requestPermissions(arrayOf(permission), request)
                        } else {
                            val contract = PermissionController.createRequestPermissionResultContract()
                            activity.startActivityForResult(contract.createIntent(activity, setOf(permission)), request)
                        }
                    } else result.success(mapOf("state" to "denied"))
                    return@launch
                }
                if (call.method != "read") {
                    result.success(mapOf("state" to "granted"))
                    return@launch
                }
                val day = LocalDate.parse(requireNotNull(call.argument<String>("day")))
                val start = day.atStartOfDay(zone).toInstant()
                val end = day.plusDays(1).atStartOfDay(zone).toInstant()
                val data = client.aggregate(AggregateRequest(
                    metrics = setOf(StepsRecord.COUNT_TOTAL),
                    timeRangeFilter = TimeRangeFilter.between(start, end)
                ))
                if (permission !in access.getGrantedPermissions()) {
                    result.success(mapOf("state" to "denied"))
                    return@launch
                }
                result.success(mapOf("state" to "granted", "steps" to data[StepsRecord.COUNT_TOTAL],
                    "zone" to zone.id, "at" to start.toString(), "end" to end.toString(),
                    "external" to "steps/" + day + "/" + zone.id))
            } catch (_: SecurityException) {
                reply = null
                result.success(mapOf("state" to "denied"))
            } catch (_: Exception) {
                reply = null
                result.success(mapOf("state" to "unavailable"))
            }
        }
    }
    fun scanReturned(code: Int, status: Int, data: Intent?): Boolean {
        if (code != barcodeRequest) return false
        val pending = scanner ?: return true
        scanner = null
        when {
            status == Activity.RESULT_OK -> pending.success(data?.getStringExtra(Intents.Scan.RESULT))
            data?.getBooleanExtra(Intents.Scan.MISSING_CAMERA_PERMISSION, false) == true ->
                pending.error("permission", "Camera access denied.", null)
            data?.getBooleanExtra(Intents.Scan.TIMEOUT, false) == true ->
                pending.error("timeout", "No barcode found.", null)
            else -> pending.success(null)
        }
        return true
    }
    fun returned(code: Int): Boolean {
        if (code == motionRequest) {
            val result = reply ?: return true
            reply = null
            val method = if (StepCounterService.permitted(activity)) "startSensor" else "sensor"
            handle(MethodCall(method, mapOf("owner" to motionOwner)), result)
            motionOwner = ""
            return true
        }
        if (code != request) return false
        val result = reply ?: return true
        reply = null
        handle(MethodCall("status", null), result)
        return true
    }
    fun close() {
        scanner = null
        reply = null
        scope.cancel()
    }
}
