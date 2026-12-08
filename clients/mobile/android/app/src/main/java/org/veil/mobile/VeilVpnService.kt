// Veil Android — VpnService.
//
// Owns the TUN file descriptor and the libveil session on the
// Android side. The JS layer talks to this service through
// VeilBridge (a ReactNativeModule), which sends start / stop intents
// and forwards the session's events (eventSink) to JS as veil-event.
//
// libveil itself is a JNI-callable shared library generated from
// `core/pkg/cgo` with `go build -buildmode=c-shared`. The native
// methods declared in this file are bound at first use through
// System.loadLibrary("veil") and forward to the C ABI in
// core/pkg/cgo/include/veil.h.
//
// TUN routing:
//   1. Establish a TUN with a 10.x.x.x intra-tunnel address and
//      0.0.0.0/0 and ::/0 routes (full tunnel).
//   2. Hand libveil the configuration text plus the TUN fd. Its
//      tun2socks netstack on the fd opens each TCP/UDP flow on the
//      session in-process (no SOCKS5 listener), or dials it direct
//      through a socket protect() keeps out of the TUN when the
//      client's rules say so.
//
// A session that cannot start, ends on its own (VEIL_EVENT_STOPPED) or
// is revoked takes the whole VPN down, so traffic never bypasses the
// node behind a VPN that looks up; JS gets the reason with STOPPED.
// A session the user's device limit holds keeps the TUN and its routes:
// traffic stays captured, and goes nowhere, until a device is removed
// or the user disconnects. Nothing a server sends lifts the tunnel.
//
// Each session names this device to core (veil_set_device) by
// ANDROID_ID, which core hashes before it leaves the phone.

package org.veil.mobile

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.provider.Settings
import android.util.Log
import androidx.annotation.Keep
import java.io.File
import org.json.JSONArray
import org.json.JSONObject

class VeilVpnService : VpnService() {

    private var tun: ParcelFileDescriptor? = null
    // Read off the main thread by the device calls.
    @Volatile
    private var sessionHandle: Long = 0L
    // This phone is removing itself from the user's devices: the session's
    // STOPPED is a sign-out.
    @Volatile
    private var signingOut = false
    private val main = Handler(Looper.getMainLooper())

    companion object {
        private const val TAG = "VeilVpnService"
        private const val NOTIF_CHANNEL = "veil-tunnel"
        // Arbitrary positive int unique inside our own package's
        // notification ID space; collisions with other apps don't
        // matter (each app has its own notification table).
        private const val NOTIF_ID = 0x5E11

        /** The running service (same process as the RN bridge), or null. */
        @Volatile
        var running: VeilVpnService? = null
            private set

        /** libveil metrics JSON for the live session; see veil.h. */
        fun metricsJson(): String {
            val svc = running ?: return """{"running":false}"""
            return svc.metrics()
        }

        /** veil_set_device cuts a longer name; this one is cut whole characters first. */
        private const val DEVICE_NAME_BYTES = 64
        private const val NO_ANSWER = "the server did not answer"

        /**
         * The user's devices as the session's node lists them (veil_list_devices
         * JSON). Waits up to 15 s for the node: call it off the main thread.
         * Throws NotConnectedException without a session, else with libveil's
         * reason when the node does not answer.
         */
        fun listDevices(): String {
            val svc = running ?: throw NotConnectedException()
            return svc.deviceCall { svc.nativeListDevices(it) ?: throw IllegalStateException(lastErrorOr(NO_ANSWER)) }
        }

        /**
         * Frees device id's slot (veil_remove_device); like listDevices, off
         * the main thread. signOut: id is this phone, so the STOPPED that
         * follows forgets the saved start request (see onNativeEvent).
         */
        fun removeDevice(id: String, signOut: Boolean) {
            val svc = running ?: throw NotConnectedException()
            svc.signingOut = signOut
            try {
                svc.deviceCall { check(svc.nativeRemoveDevice(it, id) == 0) { lastErrorOr(NO_ANSWER) } }
            } catch (e: Throwable) {
                svc.signingOut = false
                throw e
            }
        }

        /**
         * Puts a profile's new link and traffic options into the saved start
         * request, keeping its other settings, so Always-on and sticky
         * restarts dial the current nodes. Does nothing without one.
         */
        fun updateStart(context: Context, config: String, trafficOptions: String) {
            StartRequest.load(context)?.copy(config = config, trafficOptions = trafficOptions)?.save(context)
        }

        private fun lastErrorOr(fallback: String) = nativeLastError().ifBlank { fallback }

        const val ACTION_START = "org.veil.mobile.START"
        const val ACTION_STOP  = "org.veil.mobile.STOP"
        const val EXTRA_CONFIG = "config_text"
        /** Boolean: Russian sites bypass the VPN (preset:ru direct). */
        const val EXTRA_RU_DIRECT = "ru_direct"
        /** String: veil_set_traffic_options JSON (traffic shaping, cover traffic, transport, group, node). */
        const val EXTRA_TRAFFIC_OPTIONS = "traffic_options"
        /** Traffic options with both off. */
        const val TRAFFIC_OFF = "{}"
        /** String list: package names of the apps that bypass the VPN. */
        const val EXTRA_EXCLUDED_APPS = "excluded_apps"

        /** veil.h VEIL_EVENT_STOPPED; the service sends it too, see stopSession. */
        const val EVENT_STOPPED = 6
        /** veil.h VEIL_EVENT_PROFILE_UPDATE: the message is the new link, the user's key in it. */
        const val EVENT_PROFILE_UPDATE = 8
        const val REVOKED = "VPN was turned off: another VPN app took over"

        /** Receives veil-event payloads for JS; set by VeilBridgeModule. */
        @Volatile
        var eventSink: ((Map<String, Any?>) -> Unit)? = null

        /** The session log libveil appends to; it rotates a full one to `<name>.1`. */
        fun logFile(context: Context) = File(context.filesDir, "veil.log")

        /**
         * Why the last tunnel went down unasked, next to the session log
         * so a log export has it after this process is gone (iOS keeps
         * the same file in its App Group). Removed at each start.
         */
        fun stopReasonFile(context: Context) = File(context.filesDir, "veil.stop-reason")

        /** Why the last tunnel went down unasked; "" if it did not. */
        fun lastStopReason(context: Context): String =
            stopReasonFile(context).takeIf { it.exists() }?.readText().orEmpty()

        /** Logs a tunnel lifecycle line to logcat and to the session log. */
        fun journal(message: String) {
            Log.i(TAG, message)
            try {
                nativeLogMessage("tunnel: $message")
            } catch (ignored: UnsatisfiedLinkError) {
                // libveil is missing; logcat has the line.
            }
        }

        // JNI surface needing no session; see core/pkg/cgo/jni_android.go.

        @JvmStatic external fun nativeSetLogPath(path: String): Int
        /** The in-memory session log, oldest line first. */
        @JvmStatic external fun nativeLogSnapshot(): String
        /** Why the last create or start failed; "" if it did not. */
        @JvmStatic external fun nativeLastError(): String
        @JvmStatic external fun nativeLogMessage(message: String)
        /** libveil's {"version","commit","date"} JSON. */
        @JvmStatic external fun nativeVersion(): String

        init {
            // libveil ships next to the APK as `libveil.so` per ABI
            // (arm64-v8a, armeabi-v7a, x86_64).
            // scripts/build-libveil-android.sh writes them into
            // src/main/jniLibs/<abi>/, which Gradle packages.
            try {
                System.loadLibrary("veil")
            } catch (e: UnsatisfiedLinkError) {
                Log.e(TAG, "libveil not found in apk; tunnel will not start", e)
            }
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_START -> {
                val request = StartRequest(
                    intent.getStringExtra(EXTRA_CONFIG).orEmpty(),
                    intent.getBooleanExtra(EXTRA_RU_DIRECT, true),
                    intent.getStringExtra(EXTRA_TRAFFIC_OPTIONS) ?: TRAFFIC_OFF,
                    intent.getStringArrayListExtra(EXTRA_EXCLUDED_APPS).orEmpty(),
                )
                request.save(this)
                startSession(request)
            }
            // stopSelf(startId): a START queued behind this STOP keeps the service.
            ACTION_STOP  -> stopSession(startId = startId)
            // Always-on VPN starts the service with SERVICE_INTERFACE and
            // no extras, and a sticky restart passes no intent: both
            // reconnect with what the app last asked for.
            VpnService.SERVICE_INTERFACE, null -> {
                val request = StartRequest.load(this)
                if (request == null) {
                    // Foreground first, for the reason startSession gives.
                    runCatching { startForeground(NOTIF_ID, buildNotification()) }
                    stopSession("No server to connect to: open Veil and connect once")
                } else {
                    startSession(request)
                }
            }
            else -> Log.w(TAG, "ignoring unknown action: ${intent?.action}")
        }
        return START_STICKY
    }

    private fun startSession(request: StartRequest) {
        val (configText, ruDirect, trafficOptions, excludedApps) = request
        // Foreground first: the bridge started this service with
        // startForegroundService, and Android kills an app whose such
        // service stops without having called startForeground, which
        // would lose the failure below. It also keeps us alive while
        // the JS app is backgrounded.
        try {
            startForeground(NOTIF_ID, buildNotification())
        } catch (e: Exception) {
            stopSession("Android refused the VPN service: ${e.message}")
            return
        }
        if (configText.isBlank()) {
            stopSession("No server config to start with")
            return
        }
        if (sessionHandle != 0L) {
            Log.w(TAG, "session already running")
            return
        }
        try {
            if (nativeSetLogPath(logFile(this).path) != 0) Log.w(TAG, "session log file: ${nativeLastError()}")
        } catch (e: UnsatisfiedLinkError) {
            stopSession("libveil is missing from this app")
            return
        }
        journal("starting")
        stopReasonFile(this).delete()
        signingOut = false

        // 1. open the TUN.
        val builder = Builder()
            .setSession("Veil")
            .addAddress("10.42.0.2", 24)
            .addRoute("0.0.0.0", 0)
            .addRoute("::", 0)
            .addDnsServer("1.1.1.1")
            .addDnsServer("9.9.9.9")
            .setMtu(1380) // libveil's netstack MTU (mobile.MTU in core/internal/mobile)
            .setBlocking(false)
        // Exempt our own process so libveil can dial out without
        // looping the new TUN through itself.
        try {
            builder.addDisallowedApplication(packageName)
        } catch (ignored: Exception) {
            // addDisallowedApplication is unavailable on some OEM forks
        }
        // The apps the user picked bypass the VPN entirely, whatever
        // ruDirect says. One uninstalled since it was picked is skipped.
        for (app in excludedApps) {
            try {
                builder.addDisallowedApplication(app)
            } catch (e: PackageManager.NameNotFoundException) {
                Log.i(TAG, "excluded app not installed: $app")
            }
        }
        val tunPfd = builder.establish()
        if (tunPfd == null) {
            stopSession("Android did not allow the VPN; connect again to grant it")
            return
        }
        tun = tunPfd
        journal("TUN established")

        // 2. start libveil with the TUN fd. The JNI side calls
        //    veil_create + veil_start, then sets up tun2socks. Flows
        //    the core routes direct dial sockets it hands to protect().
        //    A started session owns its fd and closes it on nativeStop,
        //    so it gets a copy: this service still closes tunPfd.
        var sessionFd: ParcelFileDescriptor? = null
        var failure = "libveil session did not start"
        try {
            sessionFd = tunPfd.dup()
            sessionHandle = nativeStart(configText, sessionFd.fd, ruDirect, trafficOptions, deviceJson())
            if (sessionHandle == 0L) failure = nativeLastError().ifBlank { failure }
        } catch (e: Throwable) {
            Log.e(TAG, "nativeStart failed", e)
            failure = e.message ?: failure
        }
        if (sessionHandle == 0L) {
            sessionFd?.close()
            stopSession(failure)
            return
        }
        sessionFd?.detachFd()
        journal("libveil session started")
        running = this
    }

    /**
     * Called by libveil on one of its threads for each event of the
     * session [handle], with the event's JSON as UTF-8. The JNI side
     * holds a lock across this call that nativeStop takes, so a STOPPED
     * is handled on the main thread rather than in place.
     *
     * After this phone signed itself out, STOPPED also forgets the saved
     * start request, so neither Always-on nor a sticky restart dials
     * again and takes the slot back. A profile update's link goes into
     * that request; like every payload here, it is never logged.
     */
    @Keep
    @Suppress("unused")
    private fun onNativeEvent(handle: Long, type: Int, json: ByteArray) {
        val event = JSONObject(String(json, Charsets.UTF_8))
        if (type == EVENT_STOPPED) {
            if (signingOut) StartRequest.forget(this)
            val reason = event.optString("message")
            main.post { if (sessionHandle == handle) stopSession(reason) }
            return
        }
        if (type == EVENT_PROFILE_UPDATE) {
            // The saved traffic options stay: libveil reads a group or node
            // the new link lacks as Auto, so an Always-on restart still starts.
            val link = event.optString("message")
            if (link.isNotEmpty()) StartRequest.load(this)?.copy(config = link)?.save(this)
        }
        eventSink?.invoke(event.keys().asSequence().associateWith { event.get(it) })
    }

    /**
     * veil_set_device JSON for this phone: ANDROID_ID (per app signing key
     * and user, kept across reinstalls) and "<model> · Android <version> ·
     * Veil <version>". "" without an ID, which announces no device.
     */
    private fun deviceJson(): String {
        val id = Settings.Secure.getString(contentResolver, Settings.Secure.ANDROID_ID).orEmpty()
        if (id.isEmpty()) return ""
        val version = runCatching { packageManager.getPackageInfo(packageName, 0).versionName }.getOrNull().orEmpty()
        val name = "${Build.MODEL} · Android ${Build.VERSION.RELEASE} · Veil $version"
        val fitting = generateSequence(name) { it.dropLast(1) }.first { it.toByteArray(Charsets.UTF_8).size <= DEVICE_NAME_BYTES }
        return JSONObject().put("id", id).put("name", fitting).toString()
    }

    /**
     * Runs a device call on the live session's handle, outside this
     * service's lock so a slow node does not hold up metrics or a stop.
     * A handle stopped meanwhile answers with libveil's bad-handle error.
     */
    private fun <T> deviceCall(call: (Long) -> T): T {
        val h = sessionHandle
        if (h == 0L) throw NotConnectedException()
        return call(h)
    }

    // Another VPN app took over, or the user turned the VPN off in the
    // system settings.
    override fun onRevoke() {
        stopSession(REVOKED)
    }

    @Synchronized
    private fun metrics(): String {
        val h = sessionHandle
        if (h == 0L) return """{"running":false}"""
        return try {
            nativeMetrics(h) ?: """{"running":false}"""
        } catch (e: Throwable) {
            """{"running":false}"""
        }
    }

    /**
     * Takes the session and the VPN down, then stops the service through
     * stopSelf([startId]). A [reason] means the tunnel went down unasked
     * (a failed start, a session that ended, a revoke): it is kept for
     * the log export and sent to JS as STOPPED. A stop JS asked for sends
     * nothing, so it cannot land on a connect that follows it.
     */
    @Synchronized
    private fun stopSession(reason: String? = null, startId: Int = -1) {
        if (reason != null) {
            journal("stopping: $reason")
            try {
                stopReasonFile(this).writeText(reason)
            } catch (e: Exception) {
                journal("saving the stop reason failed: ${e.message}")
            }
        }
        if (running === this) running = null
        if (sessionHandle != 0L) {
            try {
                nativeStop(sessionHandle)
            } catch (e: Throwable) {
                Log.e(TAG, "nativeStop failed", e)
            }
            sessionHandle = 0L
            journal("libveil session stopped")
        }
        tun?.let {
            try {
                it.close()
            } catch (ignored: Exception) {}
            journal("TUN closed")
        }
        tun = null
        if (reason != null) eventSink?.invoke(mapOf("type" to EVENT_STOPPED, "message" to reason))
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf(startId)
    }

    private fun buildNotification(): Notification {
        val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val ch = NotificationChannel(
                NOTIF_CHANNEL,
                "Veil tunnel",
                NotificationManager.IMPORTANCE_LOW,
            )
            ch.setShowBadge(false)
            nm.createNotificationChannel(ch)
        }
        val openAppIntent = packageManager.getLaunchIntentForPackage(packageName)
        val pi = openAppIntent?.let {
            PendingIntent.getActivity(this, 0, it, PendingIntent.FLAG_IMMUTABLE)
        }
        val builder = Notification.Builder(this, NOTIF_CHANNEL)
            .setContentTitle("Veil VPN")
            .setContentText("Tunnel running")
            .setSmallIcon(android.R.drawable.ic_lock_lock)
            .setOngoing(true)
        if (pi != null) builder.setContentIntent(pi)
        return builder.build()
    }

    override fun onDestroy() {
        super.onDestroy()
        stopSession()
    }

    // --- JNI surface of a session ------------------------------------

    /**
     * Returns a non-zero opaque handle on success, 0 on failure. The
     * implementation in core/pkg/cgo/jni_android.go calls veil_create
     * (plus veil_add_direct_rules with preset:ru when ruDirect is set),
     * veil_set_traffic_options with trafficOptions, veil_set_device with
     * deviceJson unless it is empty, and
     * veil_mobile_start_with_tun on tunFd. It calls this service's
     * protect(fd) from Go for every direct socket and onNativeEvent for
     * every event; nativeLastError says why it returned 0.
     */
    private external fun nativeStart(configText: String, tunFd: Int, ruDirect: Boolean, trafficOptions: String, deviceJson: String): Long

    private external fun nativeStop(handle: Long)

    private external fun nativeMetrics(handle: Long): String?

    /** veil_list_devices JSON, or null with nativeLastError saying why; blocks up to 15 s. */
    private external fun nativeListDevices(handle: Long): String?

    /** veil_remove_device's VeilError code; blocks up to 15 s. */
    private external fun nativeRemoveDevice(handle: Long, id: String): Int
}

/**
 * What the app last asked the service to start with: the profile's
 * config and the routing and traffic settings. Kept in the app's
 * private files (backups are off), so Always-on VPN and a sticky
 * restart can reconnect while the app is not running.
 */
internal data class StartRequest(
    val config: String,
    val ruDirect: Boolean,
    val trafficOptions: String,
    val excludedApps: List<String>,
) {
    fun save(context: Context) {
        try {
            file(context).writeText(
                JSONObject()
                    .put("config", config)
                    .put("ruDirect", ruDirect)
                    .put("trafficOptions", trafficOptions)
                    .put("excludedApps", JSONArray(excludedApps))
                    .toString()
            )
        } catch (e: Exception) {
            VeilVpnService.journal("saving the start request failed: ${e.message}")
        }
    }

    companion object {
        private fun file(context: Context) = File(context.filesDir, "veil.last-start.json")

        /** The last saved request, or null if there is none or it does not parse. */
        fun load(context: Context): StartRequest? = try {
            val json = JSONObject(file(context).takeIf { it.exists() }?.readText() ?: return null)
            val apps = json.optJSONArray("excludedApps") ?: JSONArray()
            StartRequest(
                json.getString("config"),
                json.optBoolean("ruDirect", true),
                json.optString("trafficOptions", VeilVpnService.TRAFFIC_OFF),
                List(apps.length()) { apps.getString(it) },
            )
        } catch (e: Exception) {
            VeilVpnService.journal("reading the saved start request failed: ${e.javaClass.simpleName}")
            null
        }

        /** Removes the saved request: a restart the app did not ask for then has nothing to dial. */
        fun forget(context: Context) {
            if (!file(context).delete()) VeilVpnService.journal("no saved start request to forget")
        }
    }
}

/** A device call with no session to ask. */
internal class NotConnectedException : IllegalStateException("Not connected")
