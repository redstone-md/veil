// Veil Android — VpnService.
//
// Owns the TUN file descriptor and the libveil session on the
// Android side. The JS layer talks to this service through
// VeilBridge (a ReactNativeModule) which sends start / stop intents
// and receives runtime events as broadcast LocalEvents.
//
// libveil itself is a JNI-callable shared library generated from
// `core/pkg/cgo` with `go build -buildmode=c-shared`. The native
// methods declared at the bottom of this file are bound at first
// use through System.loadLibrary("veil") and forward to the C ABI
// in core/pkg/cgo/include/veil.h.
//
// TUN routing strategy (Phase 4.6 v0):
//   1. Establish a TUN with a 10.x.x.x intra-tunnel address and
//      0.0.0.0/0 routes (full-tunnel), excluding the LAN ranges
//      operators usually want to reach directly.
//   2. Hand libveil the configuration text plus the TUN fd so the
//      Go side can run the SOCKS5 proxy on the loopback and
//      tun2socks on the fd.
//   3. (Future) replace the SOCKS5 + tun2socks bounce with a
//      direct VWP/1 TCP/UDP forwarder once libveil ships one.
//
// Many of the methods below are stubs that compile but do not
// fully exercise the libveil JNI surface yet — landing the file
// layout first lets the JS-facing UX iterate independently of the
// Go-side JNI work.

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
import android.os.ParcelFileDescriptor
import android.util.Log

class VeilVpnService : VpnService() {

    private var tun: ParcelFileDescriptor? = null
    private var sessionHandle: Long = 0L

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

        const val ACTION_START = "org.veil.mobile.START"
        const val ACTION_STOP  = "org.veil.mobile.STOP"
        const val EXTRA_CONFIG = "config_text"
        /** Boolean: Russian sites bypass the VPN (preset:ru direct). */
        const val EXTRA_RU_DIRECT = "ru_direct"
        /** String: veil_set_traffic_options JSON (traffic shaping, cover traffic). */
        const val EXTRA_TRAFFIC_OPTIONS = "traffic_options"
        /** Traffic options with both off. */
        const val TRAFFIC_OFF = "{}"
        /** String list: package names of the apps that bypass the VPN. */
        const val EXTRA_EXCLUDED_APPS = "excluded_apps"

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
            ACTION_START -> startSession(
                intent.getStringExtra(EXTRA_CONFIG),
                intent.getBooleanExtra(EXTRA_RU_DIRECT, true),
                intent.getStringExtra(EXTRA_TRAFFIC_OPTIONS) ?: TRAFFIC_OFF,
                intent.getStringArrayListExtra(EXTRA_EXCLUDED_APPS).orEmpty(),
            )
            ACTION_STOP  -> stopSession()
            else -> Log.w(TAG, "ignoring unknown action: ${intent?.action}")
        }
        return START_STICKY
    }

    private fun startSession(configText: String?, ruDirect: Boolean, trafficOptions: String, excludedApps: List<String>) {
        if (configText.isNullOrBlank()) {
            Log.e(TAG, "start without config")
            stopSelf()
            return
        }
        if (sessionHandle != 0L) {
            Log.w(TAG, "session already running")
            return
        }

        // 1. open the TUN.
        val builder = Builder()
            .setSession("Veil")
            .addAddress("10.42.0.2", 24)
            .addRoute("0.0.0.0", 0)
            .addRoute("::", 0)
            .addDnsServer("1.1.1.1")
            .addDnsServer("9.9.9.9")
            .setMtu(1380)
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
            Log.e(TAG, "VpnService.Builder.establish returned null; user revoked?")
            stopSelf()
            return
        }
        tun = tunPfd
        Log.i(TAG, "TUN established fd=${tunPfd.fd}")

        // 2. promote to foreground service so Android does not kill
        //    us when the JS app is backgrounded.
        startForeground(NOTIF_ID, buildNotification())

        // 3. start libveil with the TUN fd. The JNI side calls
        //    veil_create + veil_start, then sets up tun2socks. Flows
        //    the core routes direct dial sockets it hands to protect().
        //    A started session owns its fd and closes it on nativeStop,
        //    so it gets a copy: this service still closes tunPfd.
        var sessionFd: ParcelFileDescriptor? = null
        try {
            sessionFd = tunPfd.dup()
            sessionHandle = nativeStart(configText, sessionFd.fd, ruDirect, trafficOptions)
        } catch (e: Throwable) {
            Log.e(TAG, "nativeStart failed", e)
        }
        if (sessionHandle == 0L) {
            Log.e(TAG, "libveil session did not start")
            sessionFd?.close()
            stopSession()
            return
        }
        sessionFd?.detachFd()
        Log.i(TAG, "libveil session started: handle=$sessionHandle")
        running = this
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

    @Synchronized
    private fun stopSession() {
        if (running === this) running = null
        if (sessionHandle != 0L) {
            try {
                nativeStop(sessionHandle)
            } catch (e: Throwable) {
                Log.e(TAG, "nativeStop failed", e)
            }
            sessionHandle = 0L
        }
        try {
            tun?.close()
        } catch (ignored: Exception) {}
        tun = null
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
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

    // --- JNI surface --------------------------------------------------

    /**
     * Returns a non-zero opaque handle on success, 0 on failure. The
     * implementation in core/pkg/cgo/jni_android.go calls veil_create
     * (plus veil_add_direct_rules with preset:ru when ruDirect is set),
     * veil_set_traffic_options with trafficOptions, and
     * veil_mobile_start_with_tun on tunFd. It calls this service's
     * protect(fd) from Go for every direct socket.
     */
    private external fun nativeStart(configText: String, tunFd: Int, ruDirect: Boolean, trafficOptions: String): Long

    private external fun nativeStop(handle: Long)

    private external fun nativeMetrics(handle: Long): String?
}
