// Veil Android — React Native bridge.
//
// The JS layer talks to the VpnService through this module. We
// cannot start a VpnService directly from JS without first calling
// VpnService.prepare() and showing the system consent dialog; that
// flow happens here behind the start() Promise.

package org.veil.mobile

import android.app.Activity
import android.content.ClipData
import android.content.Intent
import android.net.VpnService
import android.util.Log
import androidx.core.content.FileProvider
import com.facebook.react.bridge.ActivityEventListener
import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReactContextBaseJavaModule
import com.facebook.react.bridge.ReactMethod
import com.facebook.react.bridge.ReadableMap
import com.facebook.react.bridge.WritableNativeMap
import com.facebook.react.modules.core.DeviceEventManagerModule
import java.io.File
import java.util.concurrent.Executors
import java.util.concurrent.RejectedExecutionException

class VeilBridgeModule(private val ctx: ReactApplicationContext) :
    ReactContextBaseJavaModule(ctx), ActivityEventListener {

    companion object {
        private const val TAG = "VeilBridge"
        private const val REQ_VPN_PREPARE = 4671
        private const val EVENT_NAME = "veil-event"
        // FileProvider authority, after the package name; see AndroidManifest.xml.
        private const val LOG_AUTHORITY_SUFFIX = ".logs"
        // A device call's rejection code with no session to ask (src/veil.js NOT_CONNECTED).
        private const val NOT_CONNECTED = "not_connected"
    }

    private var pendingStart: PendingStart? = null
    // The device calls wait up to 15 s for the node, so they run here,
    // one at a time, rather than on the bridge's thread.
    private val deviceCalls = Executors.newSingleThreadExecutor()

    init {
        ctx.addActivityEventListener(this)
        VeilVpnService.eventSink = ::emitEvent
    }

    override fun getName(): String = "VeilBridge"

    /** options: { ruDirect: boolean, excludedApps: string[], trafficOptions: string } — see src/veil.js. */
    @ReactMethod
    fun start(configText: String, options: ReadableMap, promise: Promise) {
        val start = StartRequest(
            configText = configText,
            ruDirect = !options.hasKey("ruDirect") || options.getBoolean("ruDirect"),
            trafficOptions = (if (options.hasKey("trafficOptions")) options.getString("trafficOptions") else null)
                ?: VeilVpnService.TRAFFIC_OFF,
            excludedApps = if (options.hasKey("excludedApps")) {
                options.getArray("excludedApps")?.toArrayList()?.filterIsInstance<String>().orEmpty()
            } else {
                emptyList()
            },
        )
        val intent = VpnService.prepare(ctx)
        if (intent == null) {
            // Already prepared.
            launchService(start)
            promise.resolve(null)
            return
        }
        val activity = ctx.currentActivity
        if (activity == null) {
            promise.reject("no_activity", "VeilBridge.start needs a foreground activity")
            return
        }
        pendingStart = PendingStart(start, promise)
        activity.startActivityForResult(intent, REQ_VPN_PREPARE)
    }

    /**
     * The launchable apps on the device other than Veil, as
     * [{ packageName, label }]. The manifest's <queries> block makes
     * launcher activities visible on Android 11+.
     */
    @ReactMethod
    fun installedApps(promise: Promise) {
        val pm = ctx.packageManager
        val launcher = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
        val apps = Arguments.createArray()
        pm.queryIntentActivities(launcher, 0)
            .map { it.activityInfo.applicationInfo }
            .distinctBy { it.packageName }
            .filter { it.packageName != ctx.packageName }
            .forEach { info ->
                apps.pushMap(Arguments.createMap().apply {
                    putString("packageName", info.packageName)
                    putString("label", pm.getApplicationLabel(info).toString())
                })
            }
        promise.resolve(apps)
    }

    @ReactMethod
    fun stop(promise: Promise) {
        val intent = Intent(ctx, VeilVpnService::class.java).apply {
            action = VeilVpnService.ACTION_STOP
        }
        ctx.startService(intent)
        promise.resolve(null)
    }

    @ReactMethod
    fun metricsJson(promise: Promise) {
        // Same-process call into the running VpnService's libveil
        // handle; {"running":false} when no tunnel is up.
        promise.resolve(VeilVpnService.metricsJson())
    }

    /** The user's devices as veil_list_devices JSON; rejects with libveil's reason. */
    @ReactMethod
    fun devices(promise: Promise) {
        deviceCall(promise, "devices") { VeilVpnService.listDevices() }
    }

    /**
     * Frees deviceId's slot. signOut: it is this phone, which core then
     * signs out (STOPPED follows) and the service forgets the saved start.
     */
    @ReactMethod
    fun removeDevice(deviceId: String, signOut: Boolean, promise: Promise) {
        deviceCall(promise, "remove_device") {
            VeilVpnService.removeDevice(deviceId, signOut)
            null
        }
    }

    /** Puts a profile update's link and traffic options into the saved start request; see src/veil.js updateStart. */
    @ReactMethod
    fun updateStart(configText: String, trafficOptions: String, promise: Promise) {
        VeilVpnService.updateStart(ctx, configText, trafficOptions)
        promise.resolve(null)
    }

    override fun invalidate() {
        deviceCalls.shutdown()
        super.invalidate()
    }

    /**
     * Runs a device call on deviceCalls and settles promise with its
     * result: code NOT_CONNECTED without a session, code with the reason
     * for any other failure, a missing libveil included.
     */
    private fun deviceCall(promise: Promise, code: String, call: () -> Any?) {
        try {
            deviceCalls.execute {
                try {
                    promise.resolve(call())
                } catch (e: NotConnectedException) {
                    promise.reject(NOT_CONNECTED, e.message, e)
                } catch (e: Throwable) {
                    promise.reject(code, e.message ?: "the server did not answer", e)
                }
            }
        } catch (e: RejectedExecutionException) {
            promise.reject(code, "Veil is closing", e)
        }
    }

    @ReactMethod
    fun libraryVersion(promise: Promise) {
        try {
            promise.resolve(VeilVpnService.nativeVersion())
        } catch (e: UnsatisfiedLinkError) {
            promise.resolve("""{"version":"unavailable","commit":"","date":""}""")
        }
    }

    /** The session log files as { current, previous }, "" for a missing one. */
    @ReactMethod
    fun readLog(promise: Promise) {
        val current = VeilVpnService.logFile(ctx)
        val previous = File(current.path + ".1")
        val read = { f: File -> if (f.exists()) f.readText() else "" }
        promise.resolve(Arguments.createMap().apply {
            putString("current", read(current))
            putString("previous", read(previous))
        })
    }

    /** Why the last tunnel went down unasked, "" if it did not. */
    @ReactMethod
    fun lastDisconnectError(promise: Promise) {
        try {
            promise.resolve(VeilVpnService.lastStopReason(ctx))
        } catch (e: Exception) {
            promise.reject("stop_reason", "reading the stop reason failed: ${e.message}", e)
        }
    }

    /**
     * Opens the share sheet with text as a file, veil-log.txt, which the
     * receiving app reads through the FileProvider. A file, not the
     * text itself: a log can outgrow what an Intent may carry. Resolves
     * once the sheet is up; Android does not say when it closes.
     */
    @ReactMethod
    fun shareLogExport(text: String, promise: Promise) {
        try {
            val dir = File(ctx.cacheDir, "logs").apply { mkdirs() }
            val file = File(dir, "veil-log.txt").apply { writeText(text) }
            val uri = FileProvider.getUriForFile(ctx, ctx.packageName + LOG_AUTHORITY_SUFFIX, file)
            val send = Intent(Intent.ACTION_SEND).apply {
                type = "text/plain"
                putExtra(Intent.EXTRA_STREAM, uri)
                clipData = ClipData.newRawUri("veil-log.txt", uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            val chooser = Intent.createChooser(send, "Export log")
            val activity = ctx.currentActivity
            if (activity != null) {
                activity.startActivity(chooser)
            } else {
                ctx.startActivity(chooser.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
            promise.resolve(null)
        } catch (e: Exception) {
            promise.reject("log_export", "sharing the log failed: ${e.message}", e)
        }
    }

    @ReactMethod
    fun addListener(eventName: String) { /* required for NativeEventEmitter */ }

    @ReactMethod
    fun removeListeners(count: Int)    { /* required for NativeEventEmitter */ }

    private fun launchService(start: StartRequest) {
        val intent = Intent(ctx, VeilVpnService::class.java).apply {
            action = VeilVpnService.ACTION_START
            putExtra(VeilVpnService.EXTRA_CONFIG, start.configText)
            putExtra(VeilVpnService.EXTRA_RU_DIRECT, start.ruDirect)
            putExtra(VeilVpnService.EXTRA_TRAFFIC_OPTIONS, start.trafficOptions)
            putStringArrayListExtra(VeilVpnService.EXTRA_EXCLUDED_APPS, ArrayList(start.excludedApps))
        }
        ctx.startForegroundService(intent)
    }

    // The service's events, on whichever thread it reports them.
    private fun emitEvent(payload: Map<String, Any?>) {
        if (!ctx.hasActiveReactInstance()) return
        val map = WritableNativeMap()
        for ((k, v) in payload) when (v) {
            is Int    -> map.putInt(k, v)
            is Long   -> map.putDouble(k, v.toDouble())
            is Double -> map.putDouble(k, v)
            is Boolean -> map.putBoolean(k, v)
            is String -> map.putString(k, v)
            null      -> map.putNull(k)
            else      -> map.putString(k, v.toString())
        }
        ctx.getJSModule(DeviceEventManagerModule.RCTDeviceEventEmitter::class.java)
            .emit(EVENT_NAME, map)
    }

    // --- ActivityEventListener ---

    override fun onActivityResult(activity: Activity, requestCode: Int, resultCode: Int, data: Intent?) {
        if (requestCode != REQ_VPN_PREPARE) return
        val pending = pendingStart ?: return
        pendingStart = null
        if (resultCode == Activity.RESULT_OK) {
            launchService(pending.start)
            pending.promise.resolve(null)
        } else {
            pending.promise.reject("vpn_consent_denied", "user denied VPN consent dialog")
            Log.w(TAG, "VPN consent denied: resultCode=$resultCode")
        }
    }

    override fun onNewIntent(intent: Intent) { /* unused */ }

    private data class StartRequest(
        val configText: String,
        val ruDirect: Boolean,
        val trafficOptions: String,
        val excludedApps: List<String>,
    )

    private data class PendingStart(val start: StartRequest, val promise: Promise)
}
