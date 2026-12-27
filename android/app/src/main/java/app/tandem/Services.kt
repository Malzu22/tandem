package app.tandem

import android.app.Activity
import android.app.AlarmManager
import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.BroadcastReceiver
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.database.ContentObserver
import android.media.AudioManager
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.Uri
import android.os.BatteryManager
import android.os.Build
import android.os.Bundle
import android.os.IBinder
import android.provider.MediaStore
import android.service.quicksettings.TileService
import android.telephony.TelephonyManager
import android.util.Log

/** Keeps the connection open while the app isn't on the screen. */
class LinkService : Service() {
    private val redraw = { App.main.post { if (live === this) show() }; Unit }

    override fun onBind(i: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        live = this
        show()
        Link.watchers += redraw
        val f = IntentFilter().apply {
            addAction(Intent.ACTION_BATTERY_CHANGED); addAction("android.media.VOLUME_CHANGED_ACTION")
            addAction(TelephonyManager.ACTION_PHONE_STATE_CHANGED); addAction(Intent.ACTION_SCREEN_ON)
            addAction(AudioManager.RINGER_MODE_CHANGED_ACTION); addAction(NotificationManager.ACTION_INTERRUPTION_FILTER_CHANGED)
            addAction(AlarmManager.ACTION_NEXT_ALARM_CLOCK_CHANGED); addAction(NotificationManager.ACTION_NOTIFICATION_POLICY_ACCESS_GRANTED_CHANGED)
        }
        if (Build.VERSION.SDK_INT >= 33) registerReceiver(events, f, Context.RECEIVER_EXPORTED) else registerReceiver(events, f)
        val cm = getSystemService(ConnectivityManager::class.java)
        runCatching {
            cm.registerNetworkCallback(NetworkRequest.Builder().removeCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                .addTransportType(NetworkCapabilities.TRANSPORT_WIFI).build(), net)
        }
        watch(this)
    }

    override fun onStartCommand(i: Intent?, flags: Int, id: Int): Int {
        show()
        when (i?.action) {
            "quiet" -> Hub.ring(false)
            else -> Link.start()
        }
        return START_STICKY
    }

    override fun onDestroy() {
        if (live === this) live = null
        Link.watchers -= redraw
        runCatching { unregisterReceiver(events) }
        runCatching { getSystemService(ConnectivityManager::class.java).unregisterNetworkCallback(net) }
        super.onDestroy()
    }

    private fun show() {
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val b = Notification.Builder(this, "link").setSmallIcon(R.drawable.ic_notify).setContentIntent(open).setOngoing(true).setShowWhen(false)
            .setContentTitle(if (Link.connected) "Connected to ${Link.pc}" else "Looking for ${Link.pc.ifEmpty { "your computer" }}")
            .setColor(0xFF5B54F0.toInt())
        if (Link.connected) {
            // Android only lets an app read the clipboard while it's on the screen, so this opens one for an instant.
            val clip = PendingIntent.getActivity(this, 2, Intent(this, ClipActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE)
            b.addAction(Notification.Action.Builder(null, "Copy to laptop", clip).build())
        }
        if (Build.VERSION.SDK_INT >= 31) b.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
        try {
            if (Build.VERSION.SDK_INT >= 29) startForeground(1, b.build(), ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE) else startForeground(1, b.build())
        } catch (e: Exception) { Log.w("Tandem", "foreground", e) }
    }

    private val net = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = Link.nudge()
    }

    private val events = object : BroadcastReceiver() {
        override fun onReceive(c: Context, i: Intent) {
            when (i.action) {
                Intent.ACTION_BATTERY_CHANGED -> {
                    Hub.battery = i.getIntExtra(BatteryManager.EXTRA_LEVEL, 0) * 100 / i.getIntExtra(BatteryManager.EXTRA_SCALE, 100).coerceAtLeast(1)
                    Hub.charging = i.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0) != 0
                    Control.heat = (i.getIntExtra(BatteryManager.EXTRA_TEMPERATURE, 0) + 5) / 10 * 10
                    Hub.info()
                }
                TelephonyManager.ACTION_PHONE_STATE_CHANGED -> Calls.onState(i)
                Intent.ACTION_SCREEN_ON -> Link.nudge()
                else -> Hub.info()
            }
        }
    }

    companion object {
        var live: LinkService? = null
            private set
        private val watching = HashSet<String>()

        fun start(c: Context) { runCatching { c.startForegroundService(Intent(c, LinkService::class.java)) }.onFailure { Log.w("Tandem", "service", it) } }
        fun stop(c: Context) { c.stopService(Intent(c, LinkService::class.java)) }

        /** Tells the computer about new texts and photos, once the phone allows reading them. */
        @Synchronized fun watch(c: Context) {
            fun add(name: String, ok: Boolean, uri: Uri, delay: Long, f: () -> Unit) {
                if (!ok || name in watching) return
                val run = Runnable(f)
                runCatching {
                    c.applicationContext.contentResolver.registerContentObserver(uri, true, object : ContentObserver(App.main) {
                        override fun onChange(self: Boolean) { App.main.removeCallbacks(run); App.main.postDelayed(run, delay) }
                    })
                    watching += name
                }
            }
            add("sms", Hub.has(android.Manifest.permission.READ_SMS), Uri.parse("content://mms-sms/"), 500) { Link.send("sms") }
            add("photos", Hub.photosAllowed(), MediaStore.Images.Media.EXTERNAL_CONTENT_URI, 2500) { Link.send("photos") }
            add("calendar", Agenda.allowed(), android.provider.CalendarContract.CONTENT_URI, 1500) { Link.send("cal") }
            add("contacts", Hub.has(android.Manifest.permission.READ_CONTACTS), android.provider.ContactsContract.Contacts.CONTENT_URI, 1000) { Contacts.forgetCache() }
        }
    }
}

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) { if (Link.paired) LinkService.start(c) }
}

// ---- clipboard ----

object Clip {
    fun set(t: String) {
        if (t.isEmpty()) return
        App.main.post { runCatching { App.app.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("From ${Link.pc}", t)) } }
    }

    fun send(a: Activity) {
        val t = runCatching { a.getSystemService(ClipboardManager::class.java).primaryClip?.getItemAt(0)?.coerceToText(a)?.toString() }.getOrNull()
        when {
            t.isNullOrEmpty() -> App.toast("Copy some text first")
            !Link.connected -> App.toast("Your computer isn’t connected")
            else -> { Link.send("clip", json("text" to t)); App.toast("Ready to paste on ${Link.pc}") }
        }
    }
}

/** An invisible screen that reads the clipboard and closes. */
class ClipActivity : Activity() {
    private var done = false
    override fun onWindowFocusChanged(has: Boolean) {
        super.onWindowFocusChanged(has)
        if (has && !done) { done = true; Clip.send(this); finish(); @Suppress("DEPRECATION") overridePendingTransition(0, 0) }
    }
}

class ClipTile : TileService() {
    @Suppress("DEPRECATION")
    override fun onClick() {
        val i = Intent(this, ClipActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (Build.VERSION.SDK_INT >= 34) startActivityAndCollapse(PendingIntent.getActivity(this, 3, i, PendingIntent.FLAG_IMMUTABLE)) else startActivityAndCollapse(i)
    }
}

/** Share from any app, then Tandem. */
class ShareActivity : Activity() {
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        @Suppress("DEPRECATION")
        val files: List<Uri> = when (intent.action) {
            Intent.ACTION_SEND_MULTIPLE -> intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM) ?: emptyList()
            else -> listOfNotNull(intent.getParcelableExtra(Intent.EXTRA_STREAM) as? Uri)
        }
        val text = intent.getStringExtra(Intent.EXTRA_TEXT)
        when {
            !Link.connected -> { Link.nudge(); App.toast(if (Link.paired) "Your computer isn’t connected" else "Open Tandem and connect your computer first") }
            files.isNotEmpty() -> { send(this, files); return }
            !text.isNullOrEmpty() -> { Link.send("clip", json("text" to text)); App.toast("Ready to paste on ${Link.pc}") }
        }
        finish()
    }

    companion object {
        /** The activity stays until everything is sent: it holds the permission to read the files. */
        fun send(a: Activity, files: List<Uri>, close: Boolean = true) {
            App.toast(if (files.size == 1) "Sending to ${Link.pc}" else "Sending ${files.size} files to ${Link.pc}")
            Files.later {
                val bad = files.mapNotNull { Files.send(it) }
                App.toast(if (bad.isEmpty()) "Saved on ${Link.pc}" else bad.first())
                if (close) App.main.post { a.finish() }
            }
            if (close) a.moveTaskToBack(true)
        }
    }
}
