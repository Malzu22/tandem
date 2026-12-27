package app.tandem

import android.annotation.SuppressLint
import android.app.Activity
import android.content.ContentValues
import android.content.Intent
import android.graphics.Color
import android.graphics.ImageFormat
import android.graphics.Rect
import android.hardware.camera2.CameraCaptureSession
import android.hardware.camera2.CameraCharacteristics
import android.hardware.camera2.CameraDevice
import android.hardware.camera2.CameraManager
import android.hardware.camera2.CameraMetadata
import android.hardware.camera2.CaptureRequest
import android.hardware.camera2.params.MeteringRectangle
import android.media.ImageReader
import android.media.MediaActionSound
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.os.Build
import android.os.Bundle
import android.os.Environment
import android.os.Handler
import android.os.HandlerThread
import android.provider.MediaStore
import android.util.Log
import android.util.Size
import android.view.Gravity
import android.view.OrientationEventListener
import android.view.Surface
import android.view.SurfaceHolder
import android.view.SurfaceView
import android.view.View
import android.view.WindowManager
import android.widget.Button
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView
import org.json.JSONObject
import java.nio.ByteBuffer
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.math.abs

/**
 * The camera, used from the computer. It always shows on the phone too, so
 * whoever holds the phone can see that it's on, and turn it off.
 */
class CameraActivity : Activity() {
    private lateinit var view: SurfaceView
    private lateinit var frame: FrameLayout
    private val thread = HandlerThread("camera").apply { start() }
    private val h = Handler(thread.looper)
    private var shown: Surface? = null
    private var device: CameraDevice? = null
    private var session: CameraCaptureSession? = null
    private var codec: MediaCodec? = null
    private var input: Surface? = null
    private var photos: ImageReader? = null
    private var chars: CameraCharacteristics? = null
    @Volatile private var wire: Wire? = null
    @Volatile private var ended = false
    private var id = ""
    private var opening = false    // one at a time: a second one would throw the first out
    private var tries = 0          // cameras that can't do everything at once get less to do
    private var front = false
    private var torchOn = false
    private var zoom = 1f
    private var tilt = 0           // how the phone is held, in quarter turns
    private var size = Size(1440, 1080)
    @Volatile private var fits: CountDownLatch? = null
    private val taken = ArrayBlockingQueue<ByteArray>(1)
    private val sound by lazy { MediaActionSound().apply { load(MediaActionSound.SHUTTER_CLICK) } }
    private var hold: OrientationEventListener? = null

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        if (Build.VERSION.SDK_INT >= 27) { setShowWhenLocked(true); setTurnScreenOn(true) }
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        if (!Link.connected || !Hub.has(android.Manifest.permission.CAMERA)) { finish(); return }
        live = this
        frame = FrameLayout(this).apply { setBackgroundColor(Color.BLACK) }
        view = SurfaceView(this)
        frame.addView(view, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT, Gravity.CENTER))
        val d = resources.displayMetrics.density
        frame.addView(LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setPadding(0, 0, 0, (36 * d).toInt())
            addView(TextView(context).apply { text = "Showing on ${Link.pc}"; setTextColor(Color.WHITE); textSize = 17f; gravity = Gravity.CENTER; setPadding(0, 0, 0, (14 * d).toInt()) })
            addView(Button(context).apply {
                text = "Stop"; isAllCaps = false; textSize = 17f; setTextColor(Color.WHITE)
                background = android.graphics.drawable.GradientDrawable().apply { cornerRadius = 30 * d; setColor(0x44FFFFFF) }
                minimumWidth = (150 * d).toInt()
                setOnClickListener { end("It was closed on the phone.") }
            }, LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, (52 * d).toInt()))
        }, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM))
        setContentView(frame)
        @Suppress("DEPRECATION")
        window.decorView.systemUiVisibility = View.SYSTEM_UI_FLAG_HIDE_NAVIGATION or View.SYSTEM_UI_FLAG_FULLSCREEN or View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
        view.holder.addCallback(object : SurfaceHolder.Callback {
            override fun surfaceCreated(s: SurfaceHolder) {}
            override fun surfaceChanged(s: SurfaceHolder, f: Int, w: Int, t: Int) {
                if (w != size.width || t != size.height) { s.setFixedSize(size.width, size.height); return }
                fits?.countDown()
                h.post { shown = s.surface; if (wire != null && device == null && !ended) open() }
            }
            override fun surfaceDestroyed(s: SurfaceHolder) { h.post { shown = null } }
        })
        hold = object : OrientationEventListener(this) {
            override fun onOrientationChanged(o: Int) {
                if (o == ORIENTATION_UNKNOWN) return
                val q = (o + 45) / 90 * 90 % 360
                // Not at the slightest tilt: it has to be clearly nearer to the new side.
                if (q != tilt && minOf(abs(o - tilt), 360 - abs(o - tilt)) > 58) { tilt = q; tell() }
            }
        }.also { if (it.canDetectOrientation()) it.enable() }
        h.post {
            try { wire = Link.extra("camera").also { it.socket.soTimeout = 0 }; if (shown != null) open() }
            catch (e: Exception) { Log.w("Tandem", "camera link", e); end("The connection was lost.") }
        }
        h.postDelayed({ if (device == null && !ended) end("Your phone’s camera didn’t start.") }, 12000)
    }

    override fun onNewIntent(i: Intent) { super.onNewIntent(i); tell() }
    override fun onStop() { super.onStop(); end("It was closed on the phone.") }
    override fun onDestroy() { end(""); hold?.disable(); super.onDestroy() }

    // ---- the camera ----

    private val manager get() = getSystemService(CameraManager::class.java)

    /** The picture's shape: 4 by 3, like the photos, and not more than a computer window needs. */
    private fun pick(l: Array<Size>?, long: Int): Size? {
        val all = l?.filter { maxOf(it.width, it.height) <= long } ?: return null
        return all.filter { abs(it.width * 3 - it.height * 4) < 16 }.maxByOrNull { it.width } ?: all.maxByOrNull { it.width.toLong() * it.height }
    }

    @SuppressLint("MissingPermission")
    private fun open() {
        if (opening || device != null || ended) return
        opening = true
        try {
            val side = if (front) CameraCharacteristics.LENS_FACING_FRONT else CameraCharacteristics.LENS_FACING_BACK
            val ids = manager.cameraIdList
            id = ids.firstOrNull { manager.getCameraCharacteristics(it).get(CameraCharacteristics.LENS_FACING) == side } ?: ids.firstOrNull() ?: return end("This phone has no camera.")
            val c = manager.getCameraCharacteristics(id)
            chars = c
            val map = c.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP)!!
            val s = pick(map.getOutputSizes(SurfaceHolder::class.java), if (tries > 1) 1280 else 1440) ?: Size(640, 480)
            if (s != size) { size = s; val l = CountDownLatch(1); fits = l; runOnUiThread { view.holder.setFixedSize(s.width, s.height) }; l.await(1500, TimeUnit.MILLISECONDS) }
            val jpeg = pick(map.getOutputSizes(ImageFormat.JPEG), if (tries == 0) 100000 else 1920) ?: s
            photos?.close()
            photos = ImageReader.newInstance(jpeg.width, jpeg.height, ImageFormat.JPEG, 2).apply {
                setOnImageAvailableListener({ r -> r.acquireNextImage()?.use { i -> val b = i.planes[0].buffer; val a = ByteArray(b.remaining()); b.get(a); taken.clear(); taken.offer(a) } }, h)
            }
            encoder()
            // the phone's own picture keeps its shape
            runOnUiThread {
                val w = frame.width; val t = w * s.width / s.height
                view.layoutParams = (view.layoutParams as FrameLayout.LayoutParams).apply { width = if (t > frame.height) frame.height * s.height / s.width else w; height = minOf(t, frame.height) }
            }
            manager.openCamera(id, object : CameraDevice.StateCallback() {
                override fun onOpened(d: CameraDevice) { opening = false; if (ended) { d.close(); return }; device = d; start() }
                override fun onDisconnected(d: CameraDevice) { opening = false; d.close(); if (device === d) end("Another app took the camera.") }
                override fun onError(d: CameraDevice, e: Int) { opening = false; Log.w("Tandem", "camera error $e"); d.close(); if (device === d || device == null) end("Your phone’s camera stopped working.") }
            }, h)
        } catch (e: Exception) { Log.w("Tandem", "camera", e); end("Your phone’s camera didn’t start.") }
    }

    private fun encoder() {
        codec?.let { old -> codec = null; runCatching { old.stop(); old.release() } }
        input?.release()
        val c = MediaCodec.createEncoderByType("video/avc")
        c.configure(MediaFormat.createVideoFormat("video/avc", size.width, size.height).apply {
            setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface)
            setInteger(MediaFormat.KEY_BIT_RATE, 7_000_000)
            setInteger(MediaFormat.KEY_FRAME_RATE, 30)
            setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 4)
            setInteger(MediaFormat.KEY_PRIORITY, 0)
            if (Build.VERSION.SDK_INT >= 29) setInteger(MediaFormat.KEY_MAX_B_FRAMES, 0)
        }, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
        input = c.createInputSurface()
        c.start()
        codec = c
        Thread({ pump(c) }, "camera-video").start()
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
                val lead = if (key && !config) setup.size else 0
                val data = ByteArray(lead + info.size)
                if (lead > 0) System.arraycopy(setup, 0, data, 0, lead)
                b.get(data, lead, info.size)
                c.releaseOutputBuffer(i, false)
                if (config) setup = data
                head.clear()
                head.put((if (config) 1 else if (key) 2 else 0).toByte()).putLong(info.presentationTimeUs)
                (wire ?: break).write(2, head.array(), data)
            }
        } catch (e: Exception) { if (!ended && codec === c) { Log.w("Tandem", "camera video", e); end("The connection was lost.") } }
    }

    @Suppress("DEPRECATION")
    private fun start() {
        val d = device ?: return
        val out = listOfNotNull(shown.takeIf { tries < 3 && it?.isValid == true }, input, photos?.surface)
        try {
            d.createCaptureSession(out, object : CameraCaptureSession.StateCallback() {
                override fun onConfigured(s: CameraCaptureSession) { if (ended || device !== d) return; session = s; repeat(); tell() }
                override fun onConfigureFailed(s: CameraCaptureSession) { again() }
            }, h)
        } catch (e: Exception) { Log.w("Tandem", "camera session", e); again() }
    }

    /** Some cameras can't make all three pictures at once. Ask for a little less each time. */
    private fun again() { if (ended) return; if (++tries > 3) end("Your phone’s camera didn’t start.") else { close(); open() } }

    private fun close() { session = null; device?.close(); device = null; opening = false }

    private fun request(kind: Int): CaptureRequest.Builder? = device?.createCaptureRequest(kind)?.apply {
        set(CaptureRequest.CONTROL_AF_MODE, if (chars?.get(CameraCharacteristics.CONTROL_AF_AVAILABLE_MODES)?.contains(CameraMetadata.CONTROL_AF_MODE_CONTINUOUS_PICTURE) == true) CameraMetadata.CONTROL_AF_MODE_CONTINUOUS_PICTURE else CameraMetadata.CONTROL_AF_MODE_AUTO)
        set(CaptureRequest.FLASH_MODE, if (torchOn) CameraMetadata.FLASH_MODE_TORCH else CameraMetadata.FLASH_MODE_OFF)
        if (Build.VERSION.SDK_INT >= 30) set(CaptureRequest.CONTROL_ZOOM_RATIO, zoom)
        else chars?.get(CameraCharacteristics.SENSOR_INFO_ACTIVE_ARRAY_SIZE)?.let { val w = (it.width() / zoom / 2).toInt(); val t = (it.height() / zoom / 2).toInt(); set(CaptureRequest.SCALER_CROP_REGION, Rect(it.centerX() - w, it.centerY() - t, it.centerX() + w, it.centerY() + t)) }
        focus?.let { set(CaptureRequest.CONTROL_AF_MODE, CameraMetadata.CONTROL_AF_MODE_AUTO); set(CaptureRequest.CONTROL_AF_REGIONS, arrayOf(it)); set(CaptureRequest.CONTROL_AE_REGIONS, arrayOf(it)) }
    }

    private fun views(r: CaptureRequest.Builder) { if (tries < 3) shown?.takeIf { it.isValid }?.let(r::addTarget); input?.let(r::addTarget) }

    private fun repeat() = runCatching { val r = request(CameraDevice.TEMPLATE_RECORD) ?: return@runCatching; views(r); session?.setRepeatingRequest(r.build(), null, h) }.onFailure { Log.w("Tandem", "camera repeat", it) }

    private var focus: MeteringRectangle? = null
    private val refocus = Runnable { focus = null; repeat() }

    /** x and y are on the picture as the computer shows it: upright, and mirrored for the front camera. */
    private fun focusAt(px: Float, y: Float) {
        val x = if (front) 1 - px else px
        val (u, v) = when (turn()) { 90 -> y to 1 - x; 180 -> 1 - x to 1 - y; 270 -> 1 - y to x; else -> x to y }
        val a = chars?.get(CameraCharacteristics.SENSOR_INFO_ACTIVE_ARRAY_SIZE) ?: return
        if ((chars?.get(CameraCharacteristics.CONTROL_MAX_REGIONS_AF) ?: 0) < 1) return
        val s = a.width() / 8
        focus = MeteringRectangle((a.width() * u - s / 2).toInt().coerceIn(0, a.width() - s), (a.height() * v - s / 2).toInt().coerceIn(0, a.height() - s), s, s, MeteringRectangle.METERING_WEIGHT_MAX - 1)
        repeat()
        runCatching { val r = request(CameraDevice.TEMPLATE_RECORD) ?: return; views(r); r.set(CaptureRequest.CONTROL_AF_TRIGGER, CameraMetadata.CONTROL_AF_TRIGGER_START); session?.capture(r.build(), null, h) }
        h.removeCallbacks(refocus); h.postDelayed(refocus, 5000)
    }

    /** How far the sensor's picture has to be turned, clockwise, to stand upright. */
    private fun turn(): Int { val s = chars?.get(CameraCharacteristics.SENSOR_ORIENTATION) ?: 90; return (s + (if (front) -tilt else tilt) + 360) % 360 }

    private fun shoot(): Any {
        val s = session ?: throw Problem("the camera isn’t on")
        taken.clear()
        h.post {
            runCatching {
                val r = request(CameraDevice.TEMPLATE_STILL_CAPTURE)!!
                r.addTarget(photos!!.surface)
                r.set(CaptureRequest.JPEG_ORIENTATION, turn()); r.set(CaptureRequest.JPEG_QUALITY, 95.toByte())
                s.capture(r.build(), null, h)
            }.onFailure { Log.w("Tandem", "photo", it) }
        }
        sound.play(MediaActionSound.SHUTTER_CLICK)
        val jpeg = taken.poll(9, TimeUnit.SECONDS) ?: throw Problem("your phone didn’t take the photo")
        val name = Control.stamp("Photo", "jpg")
        Files.later {
            runCatching { keep(name, jpeg) }.onFailure { Log.w("Tandem", "keep photo", it) }
            Files.send(jpeg.inputStream(), name, jpeg.size.toLong())?.let { App.toast(it) }
        }
        return json("ok" to true, "name" to name)
    }

    /** The photo also stays on the phone, with the others. */
    private fun keep(name: String, b: ByteArray) {
        if (Build.VERSION.SDK_INT < 29) return
        val r = contentResolver
        val u = r.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, ContentValues().apply {
            put(MediaStore.MediaColumns.DISPLAY_NAME, name); put(MediaStore.MediaColumns.MIME_TYPE, "image/jpeg")
            put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_DCIM + "/Camera"); put(MediaStore.MediaColumns.IS_PENDING, 1)
        }) ?: return
        r.openOutputStream(u)!!.use { it.write(b) }
        r.update(u, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
    }

    private fun limits(): Pair<Float, Float> {
        if (Build.VERSION.SDK_INT >= 30) chars?.get(CameraCharacteristics.CONTROL_ZOOM_RATIO_RANGE)?.let { return it.lower to it.upper }
        return 1f to (chars?.get(CameraCharacteristics.SCALER_AVAILABLE_MAX_DIGITAL_ZOOM) ?: 1f)
    }

    private fun tell() {
        if (ended || device == null) return
        val (a, b) = limits()
        Link.send("camera", json("state" to "on", "facing" to if (front) "front" else "back", "turn" to turn(), "zoom" to zoom.toDouble(), "min" to a.toDouble(), "max" to b.toDouble(),
            "flash" to (chars?.get(CameraCharacteristics.FLASH_INFO_AVAILABLE) == true), "torch" to torchOn))
    }

    private fun end(why: String) {
        if (ended) return
        ended = true
        if (live === this) { live = null; Link.send("camera", json("state" to "off", "why" to why, "at" to System.currentTimeMillis())) }
        runOnUiThread { hold?.disable(); if (!isFinishing) finish() }
        h.post {
            close()
            codec?.let { runCatching { it.stop(); it.release() } }
            input?.release()
            photos?.close()
            wire?.close()
            thread.quitSafely()
        }
    }

    companion object {
        @Volatile private var live: CameraActivity? = null

        fun start(): Any {
            Hub.need(Hub.has(android.Manifest.permission.CAMERA), "camera")
            live?.let { it.tell(); return OK }
            return Hub.launch(Intent(App.app, CameraActivity::class.java), "${Link.pc} wants to use the camera", "Tap to show what it sees")
        }

        fun stop() { live?.end("") }
        private fun on() = live ?: throw Problem("the camera isn’t on")
        fun shoot(): Any = on().shoot()

        fun flip(): Any {
            val c = on()
            c.h.post { c.front = !c.front; c.torchOn = false; c.zoom = 1f; c.focus = null; c.tries = 0; c.close(); c.open() }
            return OK
        }

        fun set(p: JSONObject): Any {
            val c = on()
            c.h.post {
                if (p.has("torch")) c.torchOn = p.getBoolean("torch")
                if (p.has("zoom")) { val (a, b) = c.limits(); c.zoom = p.getDouble("zoom").toFloat().coerceIn(a, b) }
                c.repeat(); c.tell()
            }
            return OK
        }

        fun focus(p: JSONObject): Any { val c = on(); c.h.post { c.focusAt(p.getDouble("x").toFloat(), p.getDouble("y").toFloat()) }; return OK }

        /** The light, while the camera has it. */
        fun torch(on: Boolean): Boolean { if (live == null) return false; set(json("torch" to on)); return true }

        fun key() { live?.let { c -> runCatching { c.codec?.setParameters(Bundle().apply { putInt(MediaCodec.PARAMETER_KEY_REQUEST_SYNC_FRAME, 0) }) } } }
    }
}
