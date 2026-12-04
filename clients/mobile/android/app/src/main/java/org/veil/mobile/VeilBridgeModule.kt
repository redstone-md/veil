// Veil Android — React Native bridge.
//
// The JS layer talks to the VpnService through this module. We
// cannot start a VpnService directly from JS without first calling
// VpnService.prepare() and showing the system consent dialog; that
// flow happens here behind the start() Promise.

package org.veil.mobile

import android.app.Activity
import android.content.Intent
import android.net.VpnService
import android.util.Log
import com.facebook.react.bridge.ActivityEventListener
import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReactContextBaseJavaModule
import com.facebook.react.bridge.ReactMethod
import com.facebook.react.bridge.ReadableMap
import com.facebook.react.bridge.WritableNativeMap
import com.facebook.react.modules.core.DeviceEventManagerModule

class VeilBridgeModule(private val ctx: ReactApplicationContext) :
    ReactContextBaseJavaModule(ctx), ActivityEventListener {

    companion object {
        private const val TAG = "VeilBridge"
        private const val REQ_VPN_PREPARE = 4671
        private const val EVENT_NAME = "veil-event"
    }

    private var pendingStart: PendingStart? = null

    init { ctx.addActivityEventListener(this) }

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

    @ReactMethod
    fun libraryVersion(promise: Promise) {
        promise.resolve("""{"version":"unavailable","commit":"","date":""}""")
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

    fun emitEvent(payload: Map<String, Any?>) {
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
