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
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import android.telephony.TelephonyManager
import android.util.Log

/**
 * Keeps the connection open while the app isn't on the screen. Android shows its notification for as long as
 * it runs, so it runs only while the phone is connected, and for the minute that it looks for the computer.
 */
class LinkService : Service() {
    private var last = 0
    private val redraw = { App.main.post { if (live === this) { if (Link.busy) show() else finish() } }; Unit }

    override fun onBind(i: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        live = this
        show()
        Link.watchers += redraw
        watch(this)
    }

    override fun onStartCommand(i: Intent?, flags: Int, id: Int): Int {
        last = id
        show()
        when (i?.action) {
            "quiet" -> Hub.ring(false)
            "off" -> Link.turn(false)
            else -> Link.start()
        }
        if (!Link.busy) finish()
        return START_STICKY
    }

    /** Not when it has just been started once more: that has to be answered first. */
    private fun finish() {
        @Suppress("DEPRECATION") stopForeground(true)
        stopSelf(last)
    }

    override fun onDestroy() {
        if (live === this) live = null
        Link.watchers -= redraw
        super.onDestroy()
    }

    private fun show() {
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val off = PendingIntent.getService(this, 4, Intent(this, LinkService::class.java).setAction("off"), PendingIntent.FLAG_IMMUTABLE)
        val pc = Link.pc.ifEmpty { "your computer" }
        val b = Notification.Builder(this, "link").setSmallIcon(R.drawable.ic_notify).setContentIntent(open).setOngoing(true).setShowWhen(false)
            .setContentTitle(if (Link.connected) "Connected to $pc" else "Looking for $pc").setColor(0xFF5B54F0.toInt())
        if (!Link.connected) b.setContentText("Stops by itself after a minute")
        else {
            // Android only lets an app read the clipboard while it's on the screen, so this opens one for an instant.
            val clip = PendingIntent.getActivity(this, 2, Intent(this, ClipActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE)
            b.addAction(Notification.Action.Builder(null, "Copy to laptop", clip).build())
        }
        b.addAction(Notification.Action.Builder(null, "Turn off", off).build())
        if (Build.VERSION.SDK_INT >= 31) b.setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
        try {
            if (Build.VERSION.SDK_INT >= 29) startForeground(1, b.build(), ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE) else startForeground(1, b.build())
        } catch (e: Exception) { Log.w("Tandem", "foreground", e) }
    }

    companion object {
        var live: LinkService? = null
            private set
        private val watching = HashSet<String>()

        fun start(c: Context) { if (Link.wanted) runCatching { c.startForegroundService(Intent(c, LinkService::class.java)) }.onFailure { Log.w("Tandem", "service", it) } }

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

/** What Tandem listens to while its switch is on: the phone's own state, and signs that the computer may be near. */
object Watch {
    private var on = false

    @Synchronized fun start() {
        if (on || !Link.wanted) return
        on = true
        val f = IntentFilter().apply {
            addAction(Intent.ACTION_BATTERY_CHANGED); addAction("android.media.VOLUME_CHANGED_ACTION")
            addAction(TelephonyManager.ACTION_PHONE_STATE_CHANGED); addAction(Intent.ACTION_SCREEN_ON); addAction(Intent.ACTION_USER_PRESENT)
            addAction(AudioManager.RINGER_MODE_CHANGED_ACTION); addAction(NotificationManager.ACTION_INTERRUPTION_FILTER_CHANGED)
            addAction(AlarmManager.ACTION_NEXT_ALARM_CLOCK_CHANGED); addAction(NotificationManager.ACTION_NOTIFICATION_POLICY_ACCESS_GRANTED_CHANGED)
        }
        val c = App.app
        if (Build.VERSION.SDK_INT >= 33) c.registerReceiver(events, f, Context.RECEIVER_EXPORTED) else c.registerReceiver(events, f)
        runCatching {
            c.getSystemService(ConnectivityManager::class.java).registerNetworkCallback(NetworkRequest.Builder().removeCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
                .addTransportType(NetworkCapabilities.TRANSPORT_WIFI).build(), net)
        }
    }

    @Synchronized fun stop() {
        if (!on) return
        on = false
        runCatching { App.app.unregisterReceiver(events) }
        runCatching { App.app.getSystemService(ConnectivityManager::class.java).unregisterNetworkCallback(net) }
    }

    private val net = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) = Link.joined()
    }

    private val events = object : BroadcastReceiver() {
        override fun onReceive(c: Context, i: Intent) {
            when (i.action) {
                Intent.ACTION_BATTERY_CHANGED -> {
                    Hub.battery = i.getIntExtra(BatteryManager.EXTRA_LEVEL, 0) * 100 / i.getIntExtra(BatteryManager.EXTRA_SCALE, 100).coerceAtLeast(1)
                    Hub.charging = i.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0) != 0
                    Control.heat = (i.getIntExtra(BatteryManager.EXTRA_TEMPERATURE, 0) + 5) / 10 * 10
                    if (Link.connected) Hub.info()
                }
                TelephonyManager.ACTION_PHONE_STATE_CHANGED -> Calls.onState(i)
                Intent.ACTION_SCREEN_ON, Intent.ACTION_USER_PRESENT -> Link.start(quiet = true)
                else -> if (Link.connected) Hub.info()
            }
        }
    }
}

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        // A new version has just been installed, most likely from the computer: go back to it.
        if (i.action == Intent.ACTION_MY_PACKAGE_REPLACED) LinkService.start(c) else Link.start(quiet = true)
    }
}

/** The switch in the phone's pull-down panel. */
class LinkTile : TileService() {
    private val redraw = { App.main.post { draw() }; Unit }

    override fun onTileAdded() { Prefs["tile"] = "1"; Link.changed() }
    override fun onTileRemoved() { Prefs["tile"] = ""; Link.changed() }
    override fun onStartListening() { Link.watchers -= redraw; Link.watchers += redraw; draw() }
    override fun onStopListening() { Link.watchers -= redraw }
    override fun onDestroy() { Link.watchers -= redraw; super.onDestroy() }

    private fun draw() {
        val t = qsTile ?: return
        t.state = if (Link.busy) Tile.STATE_ACTIVE else Tile.STATE_INACTIVE
        t.label = "Tandem"
        if (Build.VERSION.SDK_INT >= 29) t.subtitle = when (Link.status) { "on" -> "Connected"; "looking" -> "Looking"; "idle" -> "Not connected"; else -> "Off" }
        t.updateTile()
    }

    @Suppress("DEPRECATION")
    override fun onClick() {
        if (Link.paired) return Link.turn(!Link.busy)
        val i = Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (Build.VERSION.SDK_INT >= 34) startActivityAndCollapse(PendingIntent.getActivity(this, 5, i, PendingIntent.FLAG_IMMUTABLE)) else startActivityAndCollapse(i)
    }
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
            !Link.connected -> {
                Link.start(quiet = true)
                App.toast(if (Link.wanted) "Your computer isn’t connected" else if (Link.paired) "Tandem is turned off. Open it and turn it on first." else "Open Tandem and connect your computer first")
            }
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
