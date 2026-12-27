package app.tandem

import android.accessibilityservice.AccessibilityService
import android.app.ActivityManager
import android.app.AlarmManager
import android.app.NotificationManager
import android.app.usage.StorageStatsManager
import android.content.Context
import android.content.Intent
import android.database.ContentObserver
import android.graphics.Bitmap
import android.hardware.camera2.CameraCharacteristics
import android.hardware.camera2.CameraManager
import android.media.AudioManager
import android.net.Uri
import android.os.BatteryManager
import android.os.Build
import android.os.SystemClock
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.storage.StorageManager
import android.provider.AlarmClock
import android.provider.Settings
import android.util.Log
import android.view.Display
import org.json.JSONObject
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.math.pow
import kotlin.math.roundToInt

/** The phone's own switches: light, sound, brightness, alarms, screenshots. */
object Control {
    private val ctx get() = App.app
    private val audio get() = ctx.getSystemService(AudioManager::class.java)
    private val notes get() = ctx.getSystemService(NotificationManager::class.java)
    private val cameras get() = ctx.getSystemService(CameraManager::class.java)
    private val system get() = ctx.contentResolver

    fun canChange() = Settings.System.canWrite(ctx)
    fun canQuiet() = notes.isNotificationPolicyAccessGranted

    private val streams = mapOf("media" to AudioManager.STREAM_MUSIC, "ring" to AudioManager.STREAM_RING, "alarm" to AudioManager.STREAM_ALARM,
        "call" to AudioManager.STREAM_VOICE_CALL, "notif" to AudioManager.STREAM_NOTIFICATION)

    // ---- what the computer sees ----

    @Volatile var heat = 0
    private var light: String? = null   // the camera with the flash
    @Volatile private var lit = false
    private var watching = false

    /** Follows changes that are made on the phone itself. */
    fun watch() {
        if (watching) return
        watching = true
        val tell = Runnable { Hub.info() }
        val o = object : ContentObserver(App.main) { override fun onChange(self: Boolean) { App.main.removeCallbacks(tell); App.main.postDelayed(tell, 150) } }
        for (k in listOf(Settings.System.SCREEN_BRIGHTNESS, Settings.System.SCREEN_BRIGHTNESS_MODE, Settings.System.ACCELEROMETER_ROTATION, Settings.System.SCREEN_OFF_TIMEOUT))
            system.registerContentObserver(Settings.System.getUriFor(k), false, o)
        for (k in listOf("bluetooth_on", "airplane_mode_on")) system.registerContentObserver(Settings.Global.getUriFor(k), false, o)
        runCatching {
            light = cameras.cameraIdList.firstOrNull { cameras.getCameraCharacteristics(it).run { get(CameraCharacteristics.FLASH_INFO_AVAILABLE) == true && get(CameraCharacteristics.LENS_FACING) == CameraCharacteristics.LENS_FACING_BACK } }
            cameras.registerTorchCallback(object : CameraManager.TorchCallback() {
                override fun onTorchModeChanged(id: String, on: Boolean) { if (id == light) { lit = on; Hub.info() } }
            }, App.main)
        }.onFailure { Log.w("Tandem", "light", it) }
    }

    fun state(o: JSONObject) {
        o.put("v", 2).put("app", Link.version())
        val a = audio
        o.put("volumes", JSONObject().apply { for ((k, s) in streams) put(k, org.json.JSONArray().put(a.getStreamVolume(s)).put(a.getStreamMaxVolume(s))) })
        o.put("ringer", when (a.ringerMode) { AudioManager.RINGER_MODE_SILENT -> "silent"; AudioManager.RINGER_MODE_VIBRATE -> "vibrate"; else -> "normal" })
        o.put("dnd", notes.currentInterruptionFilter.let { it != NotificationManager.INTERRUPTION_FILTER_ALL && it != NotificationManager.INTERRUPTION_FILTER_UNKNOWN })
        if (light != null) o.put("torch", lit)
        o.put("bright", ((sys(Settings.System.SCREEN_BRIGHTNESS, 128) - 1).coerceIn(0, 254) / 254.0).pow(1 / 2.2))
        o.put("autoBright", sys(Settings.System.SCREEN_BRIGHTNESS_MODE, 0) == 1).put("rotate", sys(Settings.System.ACCELEROMETER_ROTATION, 0) == 1).put("timeout", sys(Settings.System.SCREEN_OFF_TIMEOUT, 30000))
        o.put("bt", Settings.Global.getInt(system, "bluetooth_on", 0) != 0).put("airplane", Settings.Global.getInt(system, "airplane_mode_on", 0) != 0)
        if (heat > 0) o.put("temp", heat / 10.0)
        if (Hub.charging && Build.VERSION.SDK_INT >= 28) ctx.getSystemService(BatteryManager::class.java).computeChargeTimeRemaining().let { if (it > 0) o.put("chargeMins", (it / 60000.0).roundToInt()) }
        runCatching {
            val s = ctx.getSystemService(StorageStatsManager::class.java)
            val step = 100_000_000L // so that it isn't news every second
            o.put("storage", org.json.JSONArray().put(s.getFreeBytes(StorageManager.UUID_DEFAULT) / step * step).put(s.getTotalBytes(StorageManager.UUID_DEFAULT)))
        }
        ctx.getSystemService(AlarmManager::class.java).nextAlarmClock?.let { o.put("nextAlarm", it.triggerTime) }
    }

    private fun sys(k: String, d: Int) = Settings.System.getInt(system, k, d)

    // ---- what it can change ----

    private var quietBefore = false

    fun set(k: String, p: JSONObject): Any {
        when {
            k.startsWith("vol.") -> {
                val s = streams[k.drop(4)] ?: throw Problem("gone")
                val low = if (Build.VERSION.SDK_INT >= 28) audio.getStreamMinVolume(s) else 0
                try { audio.setStreamVolume(s, p.getInt("v").coerceIn(low, audio.getStreamMaxVolume(s)), 0) } catch (e: SecurityException) { throw Problem("permission:dnd") }
            }
            k == "ringer" -> ringer(p.getString("v"))
            k == "dnd" -> { Hub.need(canQuiet(), "dnd"); notes.setInterruptionFilter(if (p.getBoolean("v")) NotificationManager.INTERRUPTION_FILTER_PRIORITY else NotificationManager.INTERRUPTION_FILTER_ALL) }
            k == "torch" -> torch(p.getBoolean("v"))
            k == "lock" -> {
                val t = TouchService.live ?: throw Problem("permission:access")
                if (Build.VERSION.SDK_INT < 28 || !t.performGlobalAction(AccessibilityService.GLOBAL_ACTION_LOCK_SCREEN)) throw Problem("your phone didn’t allow it")
            }
            else -> {
                Hub.need(canChange(), "settings")
                when (k) {
                    "bright" -> {
                        Settings.System.putInt(system, Settings.System.SCREEN_BRIGHTNESS_MODE, 0)
                        Settings.System.putInt(system, Settings.System.SCREEN_BRIGHTNESS, 1 + (p.getDouble("v").coerceIn(0.0, 1.0).pow(2.2) * 254).roundToInt()) // the way eyes see it
                    }
                    "autoBright" -> Settings.System.putInt(system, Settings.System.SCREEN_BRIGHTNESS_MODE, if (p.getBoolean("v")) 1 else 0)
                    "rotate" -> Settings.System.putInt(system, Settings.System.ACCELEROMETER_ROTATION, if (p.getBoolean("v")) 1 else 0)
                    "timeout" -> Settings.System.putInt(system, Settings.System.SCREEN_OFF_TIMEOUT, p.getInt("v").coerceIn(15000, 1800000))
                    else -> throw Problem("this version of the phone app can’t do that yet")
                }
            }
        }
        App.main.postDelayed({ Hub.info() }, 120)
        return OK
    }

    private fun ringer(v: String) {
        val m = when (v) { "silent" -> AudioManager.RINGER_MODE_SILENT; "vibrate" -> AudioManager.RINGER_MODE_VIBRATE; else -> AudioManager.RINGER_MODE_NORMAL }
        if (m == audio.ringerMode) return
        // Android counts silence as a kind of Do not disturb.
        if (m == AudioManager.RINGER_MODE_SILENT || audio.ringerMode == AudioManager.RINGER_MODE_SILENT) Hub.need(canQuiet(), "dnd")
        val quiet = canQuiet() && notes.currentInterruptionFilter != NotificationManager.INTERRUPTION_FILTER_ALL
        if (m == AudioManager.RINGER_MODE_SILENT) quietBefore = quiet
        try { audio.ringerMode = m } catch (e: SecurityException) { throw Problem("permission:dnd") }
        if (m != AudioManager.RINGER_MODE_SILENT && quiet && !quietBefore) notes.setInterruptionFilter(NotificationManager.INTERRUPTION_FILTER_ALL)
    }

    private fun torch(on: Boolean) {
        if (CameraActivity.torch(on)) return
        val id = light ?: throw Problem("this phone has no flashlight")
        try { cameras.setTorchMode(id, on) } catch (e: Exception) { throw Problem("the camera is in use on your phone") }
    }

    fun vibrate(): Any { ctx.getSystemService(Vibrator::class.java).vibrate(VibrationEffect.createWaveform(longArrayOf(0, 500, 200, 500, 200, 500), -1)); return OK }

    // ---- things that open on the phone ----

    /** Pages that only the person can use: Android doesn't let apps flip these switches. */
    fun panel(what: String): Any {
        val pages = when (what) {
            "wifi" -> listOf(Settings.ACTION_WIFI_SETTINGS)
            "bluetooth" -> listOf(Settings.ACTION_BLUETOOTH_SETTINGS)
            "hotspot" -> listOf("android.settings.TETHER_SETTINGS", Settings.ACTION_WIRELESS_SETTINGS)
            "airplane" -> listOf(Settings.ACTION_AIRPLANE_MODE_SETTINGS, Settings.ACTION_WIRELESS_SETTINGS)
            "display" -> listOf(Settings.ACTION_DISPLAY_SETTINGS)
            "sound" -> listOf(Settings.ACTION_SOUND_SETTINGS)
            "battery" -> listOf(Intent.ACTION_POWER_USAGE_SUMMARY)
            else -> listOf(Settings.ACTION_SETTINGS)
        }
        for (p in pages) try { return Hub.launch(Intent(p)) } catch (e: android.content.ActivityNotFoundException) { } catch (e: SecurityException) { }
        return Hub.launch(Intent(Settings.ACTION_SETTINGS))
    }

    fun url(s: String): Any {
        val u = Uri.parse(s)
        if (u.scheme?.lowercase() !in setOf("http", "https")) throw Problem("only web links can be opened")
        return try { Hub.launch(Intent(Intent.ACTION_VIEW, u)) } catch (e: android.content.ActivityNotFoundException) { throw Problem("your phone has no browser") }
    }

    fun alarm(p: JSONObject): Any = clock(Intent(AlarmClock.ACTION_SET_ALARM).putExtra(AlarmClock.EXTRA_HOUR, p.getInt("h")).putExtra(AlarmClock.EXTRA_MINUTES, p.getInt("m")), p)
    fun timer(p: JSONObject): Any = clock(Intent(AlarmClock.ACTION_SET_TIMER).putExtra(AlarmClock.EXTRA_LENGTH, p.getInt("secs").coerceIn(1, 86400)), p)
    private fun clock(i: Intent, p: JSONObject): Any {
        if (p.optString("name").isNotEmpty()) i.putExtra(AlarmClock.EXTRA_MESSAGE, p.optString("name"))
        i.putExtra(AlarmClock.EXTRA_SKIP_UI, true)
        try { return Hub.launch(i, "Your computer wants to set the clock", "Tap to set it") } catch (e: android.content.ActivityNotFoundException) { throw Problem("your phone has no clock app that allows this") }
    }

    // ---- screenshots ----

    fun stamp(kind: String, ext: String) = "$kind ${SimpleDateFormat("yyyy-MM-dd HH.mm.ss", Locale.US).format(Date())}.$ext"

    /** Takes a picture of the screen and sends it to the computer. */
    fun screenshot(): Any {
        if (Build.VERSION.SDK_INT < 30) throw Problem("this needs Android 11 or newer")
        val t = TouchService.live ?: throw Problem("permission:access")
        val done = CountDownLatch(1)
        var shot: Bitmap? = null
        var why = 0
        t.takeScreenshot(Display.DEFAULT_DISPLAY, ctx.mainExecutor, object : AccessibilityService.TakeScreenshotCallback {
            override fun onSuccess(r: AccessibilityService.ScreenshotResult) {
                shot = r.hardwareBuffer.use { b -> Bitmap.wrapHardwareBuffer(b, r.colorSpace)?.copy(Bitmap.Config.ARGB_8888, false) }
                done.countDown()
            }
            override fun onFailure(code: Int) { why = code; done.countDown() }
        })
        done.await(8, TimeUnit.SECONDS)
        val b = shot ?: throw Problem(if (why == AccessibilityService.ERROR_TAKE_SCREENSHOT_INTERVAL_TIME_SHORT) "wait a second between screenshots" else "your phone didn’t allow a screenshot of this")
        val name = stamp("Screenshot", "png")
        val f = File(ctx.cacheDir, "shot-${SystemClock.uptimeMillis()}.png")
        f.outputStream().use { b.compress(Bitmap.CompressFormat.PNG, 100, it) }
        Files.later { try { Files.send(f, name)?.let { Log.w("Tandem", "screenshot: $it") } } finally { f.delete() } }
        return json("ok" to true, "name" to name)
    }
}
