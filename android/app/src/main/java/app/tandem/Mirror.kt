package app.tandem

import android.app.Activity
import android.app.Notification
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.graphics.Point
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.media.projection.MediaProjection
import android.media.projection.MediaProjectionConfig
import android.media.projection.MediaProjectionManager
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Bundle
import android.os.IBinder
import android.os.PowerManager
import android.os.SystemClock
import android.util.Log
import android.view.Display
import android.view.Surface
import java.nio.ByteBuffer

/** Shows Android's own question about sharing the screen. */
class ProjectionActivity : Activity() {
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        if (b != null) return
        val m = getSystemService(MediaProjectionManager::class.java)
        val i = if (Build.VERSION.SDK_INT >= 34) m.createScreenCaptureIntent(MediaProjectionConfig.createConfigForDefaultDisplay()) else m.createScreenCaptureIntent()
        @Suppress("DEPRECATION") startActivityForResult(i, 1)
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(req: Int, result: Int, data: Intent?) {
        if (result == RESULT_OK && data != null) startForegroundService(Intent(this, MirrorService::class.java).putExtra("data", data)) else MirrorService.refused()
        finish()
        @Suppress("DEPRECATION") overridePendingTransition(0, 0)
    }
}

/** Sends the screen to the computer as H.264 video. */
class MirrorService : Service() {
    private var projection: MediaProjection? = null
    private var display: VirtualDisplay? = null
    private var codec: MediaCodec? = null
    private var surface: Surface? = null
    @Volatile private var wire: Wire? = null
    @Volatile private var ended = false
    @Volatile private var lastKey = 0L
    private var w = 0
    private var h = 0
    private var awake: PowerManager.WakeLock? = null
    private var wifi: WifiManager.WifiLock? = null

    override fun onBind(i: Intent?): IBinder? = null

    override fun onStartCommand(i: Intent?, flags: Int, id: Int): Int {
        val n = Notification.Builder(this, "link").setSmallIcon(R.drawable.ic_notify).setContentTitle("Showing this screen on ${Link.pc}").setOngoing(true).build()
        if (Build.VERSION.SDK_INT >= 29) startForeground(2, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION) else startForeground(2, n)
        @Suppress("DEPRECATION") val data = i?.getParcelableExtra<Intent>("data")
        if (data == null || live != null) { if (live == null) stopSelf(); return START_NOT_STICKY }
        live = this
        try {
            val p = getSystemService(MediaProjectionManager::class.java).getMediaProjection(Activity.RESULT_OK, data)!!
            projection = p
            p.registerCallback(object : MediaProjection.Callback() { override fun onStop() = end("") }, App.main)
            getSystemService(DisplayManager::class.java).registerDisplayListener(turned, App.main)
            @Suppress("DEPRECATION")
            awake = getSystemService(PowerManager::class.java).newWakeLock(PowerManager.SCREEN_DIM_WAKE_LOCK, "tandem:mirror").apply { acquire(4 * 3600_000L) }
            wifi = getSystemService(WifiManager::class.java)?.createWifiLock(if (Build.VERSION.SDK_INT >= 29) WifiManager.WIFI_MODE_FULL_LOW_LATENCY else @Suppress("DEPRECATION") WifiManager.WIFI_MODE_FULL_HIGH_PERF, "tandem")?.apply { acquire() }
            Thread({ connect() }, "video-link").start()
        } catch (e: Exception) {
            Log.w("Tandem", "mirror", e)
            end("your phone couldn’t share its screen")
        }
        return START_NOT_STICKY
    }

    private fun connect() {
        try {
            val v = Link.extra("video")
            v.socket.soTimeout = 0
            wire = v
            App.main.post { if (!ended) { begin(); App.main.postDelayed(again, 700) } }
        } catch (e: Exception) { Log.w("Tandem", "video", e); App.main.post { end("the connection was lost") } }
    }

    private fun screen(): Point {
        val p = Point()
        @Suppress("DEPRECATION") getSystemService(DisplayManager::class.java).getDisplay(Display.DEFAULT_DISPLAY).getRealSize(p)
        return p
    }

    /** The size of the video: the screen's shape, in steps of 16 because encoders want that. */
    private fun target(): Pair<Int, Int> {
        val s = screen()
        val k = minOf(1f, size.toFloat() / maxOf(s.x, s.y))
        return ((s.x * k).toInt() + 8) / 16 * 16 to ((s.y * k).toInt() + 8) / 16 * 16
    }

    /** Restarts the video when the phone was turned or unfolded. */
    private fun fit() { if (codec != null && !ended && target() != w to h) begin() }

    // Some phones report a turn before the new size is known, so look again regularly.
    private val again = object : Runnable { override fun run() { if (!ended) { fit(); App.main.postDelayed(this, 700) } } }

    /** Starts, or restarts after the phone was turned. */
    private fun begin() {
        try {
            val (nw, nh) = target()
            w = nw
            h = nh
            val old = codec
            codec = null
            val c = MediaCodec.createEncoderByType("video/avc")
            c.configure(MediaFormat.createVideoFormat("video/avc", w, h).apply {
                setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface)
                setInteger(MediaFormat.KEY_BIT_RATE, 8_000_000)
                setInteger(MediaFormat.KEY_FRAME_RATE, fps)
                setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 10)
                setLong(MediaFormat.KEY_REPEAT_PREVIOUS_FRAME_AFTER, 100_000)
                setInteger(MediaFormat.KEY_PRIORITY, 0)
                if (Build.VERSION.SDK_INT >= 29) setInteger(MediaFormat.KEY_MAX_B_FRAMES, 0)
            }, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
            val inS = c.createInputSurface()
            c.start()
            codec = c
            Thread({ pump(c) }, "video").start()
            val dpi = resources.displayMetrics.densityDpi
            val d = display
            if (d == null) display = projection!!.createVirtualDisplay("Tandem", w, h, dpi, DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR, inS, null, App.main)
            else { d.surface = null; d.resize(w, h, dpi); d.surface = inS }
            surface?.release()
            surface = inS
            old?.runCatching { stop(); release() }
            state = "on"
            sendState()
        } catch (e: Exception) {
            Log.w("Tandem", "encoder", e)
            end("your phone couldn’t share its screen")
        }
    }

    private val turned = object : DisplayManager.DisplayListener {
        override fun onDisplayAdded(id: Int) {}
        override fun onDisplayRemoved(id: Int) {}
        override fun onDisplayChanged(id: Int) {
            if (id == Display.DEFAULT_DISPLAY) fit()
        }
    }

    private fun pump(c: MediaCodec) {
        val info = MediaCodec.BufferInfo()
        var setup = ByteArray(0)
        val head = ByteBuffer.allocate(9)
        try {
            while (!ended && codec === c) {
                val i = c.dequeueOutputBuffer(info, 200_000)
                if (i < 0) continue
                val b = c.getOutputBuffer(i)!!
                b.position(info.offset).limit(info.offset + info.size)
                val config = info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG != 0
                val key = info.flags and MediaCodec.BUFFER_FLAG_KEY_FRAME != 0
                // Every full picture carries the setup data, so a window can join at any time.
                val lead = if (key && !config) setup.size else 0
                val data = ByteArray(lead + info.size)
                if (lead > 0) System.arraycopy(setup, 0, data, 0, lead)
                b.get(data, lead, info.size)
                c.releaseOutputBuffer(i, false)
                if (config) setup = data
                head.clear()
                head.put((if (config) 1 else if (key) 2 else 0).toByte()).putLong(info.presentationTimeUs)
                (wire ?: break).write(2, head.array(), data)
                if (key) lastKey = SystemClock.elapsedRealtime()
            }
        } catch (e: Exception) {
            if (!ended && codec === c) { Log.w("Tandem", "video", e); App.main.post { end("the connection was lost") } }
        }
    }

    private var asked = 0L // when the computer started waiting for a full picture

    /**
     * A window on the computer is waiting for a full picture. The encoder only makes one when
     * something is drawn, so a screen where nothing moves has to be drawn again. The computer
     * keeps asking until it has one.
     */
    private fun fullPicture() {
        val c = codec ?: return
        val now = SystemClock.elapsedRealtime()
        if (lastKey > asked || asked == 0L) asked = now
        if (now - asked > 2500) { asked = now; begin(); return }
        runCatching { c.setParameters(Bundle().apply { putInt(MediaCodec.PARAMETER_KEY_REQUEST_SYNC_FRAME, 0) }) }
        App.main.postDelayed({
            if (ended || codec !== c || lastKey > now) return@postDelayed
            runCatching { display?.surface = null }
            App.main.postDelayed({ if (!ended && codec === c) runCatching { display?.surface = surface } }, 70)
        }, 200)
    }

    private fun end(why: String) {
        if (ended) return
        ended = true
        if (live === this) live = null
        state = "off"; reason = why
        sendState()
        runCatching { getSystemService(DisplayManager::class.java).unregisterDisplayListener(turned) }
        val c = codec
        codec = null
        runCatching { display?.release() }
        runCatching { projection?.stop() }
        Thread { wire?.close(); runCatching { c?.stop(); c?.release() }; runCatching { surface?.release() } }.start()
        runCatching { awake?.release() }
        runCatching { wifi?.release() }
        @Suppress("DEPRECATION") stopForeground(true)
        stopSelf()
    }

    override fun onDestroy() { end(""); super.onDestroy() }

    companion object {
        @Volatile private var live: MirrorService? = null
        @Volatile private var state = "off"
        @Volatile private var reason = ""
        private var size = 1280
        private var fps = 60

        fun ask(s: Int, f: Int): Any {
            size = s.coerceIn(480, 2400); fps = f.coerceIn(10, 60)
            if (live != null) { sendState(); return OK }
            state = "waiting"; reason = ""
            sendState()
            val i = Intent(App.app, ProjectionActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            try { Hub.launch(i, "Show this screen on ${Link.pc}?", "Tap to choose") } catch (e: Problem) { if (e.code != "tapphone") throw e }
            return OK
        }

        fun refused() { state = "off"; reason = "no"; sendState() }
        fun stop() = App.main.post { live?.end("") }.let { }
        fun refresh() = App.main.post { live?.fullPicture() }.let { }
        fun sendState() = Link.send("mirror", json("state" to state, "why" to reason, "w" to live?.w, "h" to live?.h))
    }
}
