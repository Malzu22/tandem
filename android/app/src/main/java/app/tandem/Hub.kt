package app.tandem

import android.Manifest.permission.*
import android.accessibilityservice.AccessibilityService
import android.app.ActivityOptions
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.media.AudioAttributes
import android.media.AudioManager
import android.media.MediaPlayer
import android.media.RingtoneManager
import android.media.ToneGenerator
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import android.util.Base64
import android.util.Log
import android.app.Notification
import org.json.JSONObject
import java.io.ByteArrayOutputStream

/** Answers the computer's questions and tells it what changes on the phone. */
object Hub {
    private val ctx get() = App.app
    @Volatile var battery = -1
    @Volatile var charging = false

    fun has(vararg p: String) = p.all { ctx.checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }

    fun photosAllowed() = when {
        Build.VERSION.SDK_INT >= 34 -> has(READ_MEDIA_IMAGES) || has(READ_MEDIA_VISUAL_USER_SELECTED)
        Build.VERSION.SDK_INT >= 33 -> has(READ_MEDIA_IMAGES)
        else -> has(READ_EXTERNAL_STORAGE)
    }

    fun caps() = json(
        "notifs" to NotifService.allowed(),
        "sms" to has(READ_SMS, SEND_SMS),
        "contacts" to has(READ_CONTACTS),
        "calls" to has(CALL_PHONE, READ_PHONE_STATE, ANSWER_PHONE_CALLS, READ_CALL_LOG),
        "photos" to photosAllowed(),
        "access" to TouchService.on,
        "settings" to Control.canChange(),
        "dnd" to Control.canQuiet(),
        "camera" to has(CAMERA),
        "calendar" to Agenda.allowed(),
        "files" to Storage.allowed(),
    )

    fun need(ok: Boolean, what: String) { if (!ok) throw Problem("permission:$what") }

    private var lastInfo = ""
    fun info(force: Boolean = false) {
        val a = ctx.getSystemService(AudioManager::class.java)
        val i = json(
            "model" to Build.MODEL, "android" to Build.VERSION.SDK_INT, "battery" to battery.takeIf { it >= 0 }, "charging" to charging,
            "volume" to a.getStreamVolume(AudioManager.STREAM_MUSIC), "maxVolume" to a.getStreamMaxVolume(AudioManager.STREAM_MUSIC), "caps" to caps(),
        )
        runCatching { Control.state(i) }.onFailure { Log.w("Tandem", "state", it) }
        val s = i.toString()
        if (!force && s == lastInfo) return
        lastInfo = s
        Link.send("info", i)
        Link.changed()
    }

    /** Everything a computer needs to know when it has just connected. */
    fun greet() {
        LinkService.watch(ctx)
        App.main.post { Control.watch() }
        info(true)
        NotifService.sendAll()
        Calls.send()
        MirrorService.sendState()
    }

    fun lost() { MirrorService.stop(); CameraActivity.stop() }

    fun answer(m: String, p: JSONObject): Any = when (m) {
        "sms.threads" -> Sms.threads()
        "sms.messages" -> Sms.messages(p.getLong("thread"))
        "sms.send" -> Sms.send(p.getString("number"), p.getString("text"))
        "sms.open" -> {
            val to = p.getJSONArray("numbers")
            launch(Intent(Intent.ACTION_SENDTO, Uri.parse("smsto:" + Uri.encode((0 until to.length()).joinToString(";") { to.getString(it) }))))
        }
        "contacts" -> Contacts.list()
        "calls.log" -> Calls.log()
        "call.dial" -> Calls.dial(p.getString("number"))
        "call.answer" -> Calls.answer()
        "call.end" -> Calls.end()
        "notif.dismiss" -> NotifService.dismiss(p.getString("key"))
        "notif.clear" -> NotifService.clear()
        "notif.action" -> NotifService.act(p.getString("key"), p.getInt("i"), p.optString("text"))
        "notif.open" -> NotifService.openIt(p.getString("key"))
        "media.cmd" -> NotifService.media(p.getString("cmd"), p.optLong("pos"))
        "volume.set" -> {
            ctx.getSystemService(AudioManager::class.java).setStreamVolume(AudioManager.STREAM_MUSIC, p.getInt("v"), 0)
            info(); OK
        }
        "ctl.set" -> Control.set(p.getString("k"), p)
        "ctl.panel" -> Control.panel(p.getString("what"))
        "wake" -> { wakeUp(); OK }
        "vibrate" -> Control.vibrate()
        "screenshot" -> Control.screenshot()
        "url.open" -> Control.url(p.getString("url"))
        "alarm.set" -> Control.alarm(p)
        "timer.set" -> Control.timer(p)
        "cal.list" -> Agenda.list(p.getLong("from"), p.getLong("to"))
        "cal.add" -> Agenda.add(p)
        "cal.open" -> Agenda.open(p)
        "fs.list" -> Storage.list(p.optString("path"))
        "fs.get" -> Storage.get(p.getString("path"))
        "fs.delete" -> Storage.delete(p.getString("path"))
        "fs.rename" -> Storage.rename(p.getString("path"), p.getString("to"))
        "fs.mkdir" -> Storage.folder(p.getString("path"))
        "cam.start" -> CameraActivity.start()
        "cam.stop" -> { CameraActivity.stop(); OK }
        "cam.set" -> CameraActivity.set(p)
        "cam.flip" -> CameraActivity.flip()
        "cam.focus" -> CameraActivity.focus(p)
        "cam.shoot" -> CameraActivity.shoot()
        "setup.open" -> launch(Intent(ctx, MainActivity::class.java).putExtra("turn", p.optString("what")), "Turn something on in Tandem", "Tap to open it")
        "apps" -> apps()
        "app.open" -> launch(ctx.packageManager.getLaunchIntentForPackage(p.getString("pkg")) ?: throw Problem("gone"))
        "maps.open" -> maps(p.optString("q"), p.optString("mode"))
        "photos" -> Photos.list(p.optInt("offset"), p.optInt("limit", 60))
        "photo.get" -> Photos.send(p.getString("id"))
        "mirror.start" -> MirrorService.ask(p.optInt("size", 1280), p.optInt("fps", 60))
        "mirror.stop" -> { MirrorService.stop(); OK }
        "ring" -> { ring(p.optBoolean("on")); OK }
        "image" -> image(p.getString("kind"), p.getString("id"), p.optInt("size", 160).coerceIn(48, 2600))
        else -> throw Problem("this version of the phone app can’t do that yet")
    }

    // ---- apps ----

    private fun apps(): Any {
        val pm = ctx.packageManager
        return pm.queryIntentActivities(Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER), 0)
            .map { it.activityInfo.packageName to it.loadLabel(pm).toString() }
            .filter { it.first != ctx.packageName }.distinctBy { it.first }
            .sortedBy { it.second.lowercase() }.toJson { json("pkg" to it.first, "name" to it.second) }
    }

    private fun maps(q: String, mode: String): Any {
        val maps = "com.google.android.apps.maps"
        val i = when {
            q.isEmpty() -> ctx.packageManager.getLaunchIntentForPackage(maps) ?: Intent(Intent.ACTION_VIEW, Uri.parse("geo:0,0"))
            mode == "drive" -> Intent(Intent.ACTION_VIEW, Uri.parse("google.navigation:q=" + Uri.encode(q))).setPackage(maps)
            else -> Intent(Intent.ACTION_VIEW, Uri.parse("geo:0,0?q=" + Uri.encode(q))).setPackage(maps)
        }
        if (i.resolveActivity(ctx.packageManager) == null) {
            i.setPackage(null).data = Uri.parse("geo:0,0?q=" + Uri.encode(q))
            if (i.resolveActivity(ctx.packageManager) == null) throw Problem("your phone has no map app")
        }
        return launch(i)
    }

    /**
     * Opens something on the phone. Android only lets an app do that from the
     * background while its screen control is on; otherwise the person taps a notification.
     */
    fun launch(i: Intent, title: String = "Your computer wants to open something", text: String = "Tap to open it"): Any {
        wakeUp()
        val t = TouchService.live
        i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        when {
            t != null -> t.startActivity(i)
            MainActivity.visible || Settings.canDrawOverlays(ctx) -> ctx.startActivity(i)
            else -> {
                val pi = PendingIntent.getActivity(ctx, i.filterHashCode(), i, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
                ctx.getSystemService(NotificationManager::class.java).notify(20, Notification.Builder(ctx, "ask").setSmallIcon(R.drawable.ic_notify)
                    .setContentTitle(title).setContentText(text).setContentIntent(pi).setAutoCancel(true).setTimeoutAfter(60000).build())
                throw Problem("tapphone")
            }
        }
        return OK
    }

    fun sendIntent(pi: PendingIntent, fill: Intent? = null) {
        wakeUp()
        val o = if (Build.VERSION.SDK_INT >= 34) ActivityOptions.makeBasic().setPendingIntentBackgroundActivityStartMode(ActivityOptions.MODE_BACKGROUND_ACTIVITY_START_ALLOWED).toBundle() else null
        pi.send(TouchService.live ?: ctx, 0, fill, null, null, null, o)
    }

    fun wakeUp() {
        val pm = ctx.getSystemService(PowerManager::class.java)
        if (pm.isInteractive) return
        @Suppress("DEPRECATION")
        pm.newWakeLock(PowerManager.SCREEN_BRIGHT_WAKE_LOCK or PowerManager.ACQUIRE_CAUSES_WAKEUP, "tandem:wake").acquire(4000)
    }

    // ---- pictures ----

    private fun image(kind: String, id: String, size: Int): Any {
        val (b, png) = when (kind) {
            "icon" -> icon(id, size) to true
            "art" -> NotifService.art(id, size) to false
            "thumb" -> Photos.thumb(id, size) to false
            "photo" -> Photos.big(id, size) to false
            "part" -> Sms.picture(id, size) to false
            "file" -> Storage.picture(id, size) to false
            else -> throw Problem("gone")
        }
        val out = ByteArrayOutputStream()
        b.compress(if (png) Bitmap.CompressFormat.PNG else Bitmap.CompressFormat.JPEG, 86, out)
        return json("mime" to if (png) "image/png" else "image/jpeg", "data" to Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP))
    }

    private fun icon(pkg: String, size: Int): Bitmap {
        val d = try { ctx.packageManager.getApplicationIcon(pkg) } catch (e: PackageManager.NameNotFoundException) { NotifService.icon(pkg) ?: throw Problem("gone") }
        return Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888).also { d.setBounds(0, 0, size, size); d.draw(Canvas(it)) }
    }

    // ---- find my phone ----

    private var player: MediaPlayer? = null
    private var tone: ToneGenerator? = null

    private fun play(u: Uri): MediaPlayer? {
        val m = MediaPlayer()
        try {
            m.setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_ALARM).setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build())
            m.setDataSource(ctx, u); m.isLooping = true; m.prepare(); m.start()
            return m
        } catch (e: Exception) {
            Log.w("Tandem", "ring $u", e)
            m.release()
            return null
        }
    }

    private var oldVolume = -1
    private val quiet = Runnable { ring(false) }

    fun ring(on: Boolean) { App.main.post { doRing(on) } }

    private fun doRing(on: Boolean) {
        val a = ctx.getSystemService(AudioManager::class.java)
        val nm = ctx.getSystemService(NotificationManager::class.java)
        App.main.removeCallbacks(quiet)
        player?.runCatching { stop(); release() }
        player = null
        tone?.release()
        tone = null
        if (oldVolume >= 0) { runCatching { a.setStreamVolume(AudioManager.STREAM_ALARM, oldVolume, 0) }; oldVolume = -1 }
        nm.cancel(21)
        if (!on) return
        oldVolume = a.getStreamVolume(AudioManager.STREAM_ALARM)
        runCatching { a.setStreamVolume(AudioManager.STREAM_ALARM, a.getStreamMaxVolume(AudioManager.STREAM_ALARM), 0) }
        // The phone's own ringtone can be a file that Tandem may not read, so there are others to fall back on.
        val sounds = listOfNotNull(runCatching { RingtoneManager.getActualDefaultRingtoneUri(ctx, RingtoneManager.TYPE_RINGTONE) }.getOrNull(),
            Settings.System.DEFAULT_ALARM_ALERT_URI, RingtoneManager.getDefaultUri(RingtoneManager.TYPE_NOTIFICATION))
        player = sounds.firstNotNullOfOrNull { play(it) }
        if (player == null) tone = runCatching { ToneGenerator(AudioManager.STREAM_ALARM, 100).apply { startTone(ToneGenerator.TONE_CDMA_ALERT_CALL_GUARD, 40000) } }.getOrNull()
        val stop = PendingIntent.getService(ctx, 1, Intent(ctx, LinkService::class.java).setAction("quiet"), PendingIntent.FLAG_IMMUTABLE)
        nm.notify(21, Notification.Builder(ctx, "ask").setSmallIcon(R.drawable.ic_notify).setContentTitle("Here I am").setContentText("${Link.pc} is looking for this phone")
            .setContentIntent(stop).setAutoCancel(true).addAction(Notification.Action.Builder(null, "Stop", stop).build()).build())
        App.main.postDelayed(quiet, 40000)
    }
}
