package app.tandem

import android.app.Notification
import android.app.RemoteInput
import android.content.ComponentName
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.graphics.Bitmap
import android.graphics.drawable.Drawable
import android.media.MediaMetadata
import android.media.session.MediaController
import android.media.session.MediaSessionManager
import android.media.session.PlaybackState
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.SystemClock
import android.provider.Settings
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import org.json.JSONObject

/** Reads the phone's notifications, and controls whatever is playing. */
class NotifService : NotificationListenerService() {
    override fun onListenerConnected() {
        live = this
        runCatching {
            sessions.addOnActiveSessionsChangedListener(changed, me, App.main)
            follow(sessions.getActiveSessions(me))
        }
        sendAll()
        Hub.info()
        if (Link.paired) LinkService.start(this)
    }

    override fun onListenerDisconnected() {
        live = null
        runCatching { sessions.removeOnActiveSessionsChangedListener(changed) }
        players.forEach { (c, cb) -> c.unregisterCallback(cb) }
        players = emptyList()
        Hub.info()
    }

    override fun onNotificationPosted(n: StatusBarNotification) { describe(n)?.let { Link.send("notif", it) } }
    override fun onNotificationRemoved(n: StatusBarNotification) = Link.send("notif.gone", json("key" to n.key))

    private val me get() = ComponentName(this, NotifService::class.java)
    private val sessions get() = getSystemService(MediaSessionManager::class.java)

    private fun describe(s: StatusBarNotification): JSONObject? {
        val n = s.notification
        if (s.packageName == packageName || n.flags and Notification.FLAG_GROUP_SUMMARY != 0) return null
        val x = n.extras
        val media = n.category == Notification.CATEGORY_TRANSPORT || x.containsKey(Notification.EXTRA_MEDIA_SESSION)
        if (media) return null
        val chat = x.getCharSequence(Notification.EXTRA_CONVERSATION_TITLE)?.toString()?.trim() ?: ""
        var title = chat.ifEmpty { x.getCharSequence(Notification.EXTRA_TITLE)?.toString()?.trim() ?: "" }
        var text = (x.getCharSequence(Notification.EXTRA_BIG_TEXT) ?: x.getCharSequence(Notification.EXTRA_TEXT))?.toString()?.trim() ?: ""
        // A conversation: who said what. Messages without a sender are the phone's owner's.
        @Suppress("DEPRECATION") val said = x.getParcelableArray(Notification.EXTRA_MESSAGES)?.mapNotNull { m ->
            val b = m as? Bundle ?: return@mapNotNull null
            val t = b.getCharSequence("text")?.toString() ?: return@mapNotNull null
            val who = (if (Build.VERSION.SDK_INT >= 28) b.getParcelable<android.app.Person>("sender_person")?.name else null) ?: b.getCharSequence("sender")
            Said(who?.toString(), t, b.getLong("time"))
        } ?: emptyList()
        if (said.isNotEmpty()) {
            val group = x.getBoolean(Notification.EXTRA_IS_GROUP_CONVERSATION)
            if (chat.isEmpty()) said.lastOrNull { it.who != null }?.let { title = it.who!! }
            text = said.takeLast(6).joinToString("\n") { (who, t) -> if (who == null) "You: $t" else if (group) "$who: $t" else t }
        }
        // The conversation itself, for the Messages screen. Some apps don't mark theirs as one.
        val talk = if (said.isEmpty() && n.category == Notification.CATEGORY_MESSAGE && title.isNotEmpty() && text.isNotEmpty() && n.actions?.any { reply(it) != null } == true) listOf(Said(title, text, s.postTime)) else said
        x.getCharSequenceArray(Notification.EXTRA_TEXT_LINES)?.let { if (text.isEmpty()) text = it.joinToString("\n") }
        if (title.isEmpty() && text.isEmpty()) return null
        @Suppress("DEPRECATION") val info = x.getParcelable<ApplicationInfo>("android.appInfo")
        val pm = packageManager
        val app = info?.let { apps[s.packageName] = it; pm.getApplicationLabel(it).toString() } ?: runCatching { pm.getApplicationLabel(pm.getApplicationInfo(s.packageName, 0)).toString() }.getOrDefault(s.packageName)
        val rank = Ranking()
        val quiet = currentRanking?.getRanking(s.key, rank) == true && rank.importance in 1..2
        return json("key" to s.key, "pkg" to s.packageName, "app" to app, "title" to title, "text" to text.take(3000), "time" to s.postTime,
            "kind" to n.category, "ongoing" to (s.isOngoing || n.flags and Notification.FLAG_FOREGROUND_SERVICE != 0), "silent" to (quiet || said.isNotEmpty() && said.last().who == null),
            "chat" to if (talk.isEmpty() || title.isEmpty()) null else json("title" to title, "group" to x.getBoolean(Notification.EXTRA_IS_GROUP_CONVERSATION),
                "sms" to (s.packageName == android.provider.Telephony.Sms.getDefaultSmsPackage(this)), "msgs" to talk.toJson { json("who" to (it.who ?: ""), "text" to it.text, "time" to it.time) }),
            "actions" to n.actions?.withIndex()?.filter { !it.value.title.isNullOrBlank() }?.toJson { (i, a) -> json("i" to i, "title" to a.title.toString(), "reply" to (reply(a) != null)) })
    }

    private data class Said(val who: String?, val text: String, val time: Long)

    private fun reply(a: Notification.Action) = a.remoteInputs?.firstOrNull { it.allowFreeFormInput }

    private fun find(key: String) = runCatching { getActiveNotifications(arrayOf(key)) }.getOrNull()?.firstOrNull()?.notification ?: throw Problem("gone")

    // ---- music ----

    // Every app with something to play is followed, because what is "playing" can move from
    // one to another, and an app can say so before it says what the song is.
    private var player: MediaController? = null
    private var players = emptyList<Pair<MediaController, MediaController.Callback>>()
    private val changed = MediaSessionManager.OnActiveSessionsChangedListener { follow(it ?: emptyList()) }

    private fun follow(l: List<MediaController>) {
        players.forEach { (c, cb) -> c.unregisterCallback(cb) }
        players = l.map { c ->
            c to object : MediaController.Callback() {
                override fun onMetadataChanged(m: MediaMetadata?) = pick()
                override fun onPlaybackStateChanged(s: PlaybackState?) = pick()
                override fun onSessionDestroyed() { runCatching { follow(sessions.getActiveSessions(me)) } }
            }.also { c.registerCallback(it, App.main) }
        }
        pick()
    }

    private fun pick() {
        val l = players.map { it.first }.filter { it.metadata != null }
        player = l.firstOrNull { it.playbackState?.state == PlaybackState.STATE_PLAYING } ?: l.firstOrNull { it.sessionToken == player?.sessionToken } ?: l.firstOrNull()
        sendMedia()
    }

    private var lastMedia = ""
    private fun sendMedia(force: Boolean = false) {
        val c = player
        val m = c?.metadata
        val s = c?.playbackState
        val going = s != null && s.state != PlaybackState.STATE_NONE && s.state != PlaybackState.STATE_STOPPED && s.state != PlaybackState.STATE_ERROR
        if (c == null || m == null || !going) { if (lastMedia != "" || force) { lastMedia = ""; Link.send("media") }; return }
        val on = s?.state == PlaybackState.STATE_PLAYING
        val title = m.getString(MediaMetadata.METADATA_KEY_DISPLAY_TITLE) ?: m.getString(MediaMetadata.METADATA_KEY_TITLE) ?: ""
        val artist = m.getString(MediaMetadata.METADATA_KEY_ARTIST) ?: m.getString(MediaMetadata.METADATA_KEY_DISPLAY_SUBTITLE) ?: m.getString(MediaMetadata.METADATA_KEY_ALBUM_ARTIST) ?: ""
        val pic = m.getBitmap(MediaMetadata.METADATA_KEY_ALBUM_ART) ?: m.getBitmap(MediaMetadata.METADATA_KEY_ART) ?: m.getBitmap(MediaMetadata.METADATA_KEY_DISPLAY_ICON)
        val link = m.getString(MediaMetadata.METADATA_KEY_ALBUM_ART_URI) ?: m.getString(MediaMetadata.METADATA_KEY_ART_URI)
        val id = Integer.toHexString((c.packageName + title + artist + (pic?.generationId ?: link)).hashCode())
        artId = id; artBitmap = pic; artUri = link
        var pos = s?.position ?: 0
        if (on && s != null) pos += ((SystemClock.elapsedRealtime() - s.lastPositionUpdateTime) * s.playbackSpeed).toLong().coerceAtLeast(0)
        val j = json("pkg" to c.packageName, "app" to runCatching { packageManager.getApplicationLabel(packageManager.getApplicationInfo(c.packageName, 0)).toString() }.getOrDefault("Music"),
            "title" to title, "artist" to artist, "album" to m.getString(MediaMetadata.METADATA_KEY_ALBUM), "art" to id.takeIf { pic != null || link?.startsWith("content") == true },
            "playing" to on, "pos" to pos.coerceAtLeast(0), "dur" to m.getLong(MediaMetadata.METADATA_KEY_DURATION).coerceAtLeast(0))
        val sig = json("a" to id, "p" to on, "at" to (if (on) s!!.lastPositionUpdateTime / 1000 else pos), "d" to m.getLong(MediaMetadata.METADATA_KEY_DURATION)).toString()
        if (!force && sig == lastMedia) return
        lastMedia = sig
        Link.send("media", j)
    }

    companion object {
        @Volatile private var live: NotifService? = null
        private val apps = java.util.concurrent.ConcurrentHashMap<String, ApplicationInfo>()
        @Volatile private var artId = ""
        @Volatile private var artBitmap: Bitmap? = null
        @Volatile private var artUri: String? = null

        fun allowed() = live != null || (Settings.Secure.getString(App.app.contentResolver, "enabled_notification_listeners") ?: "").contains(App.app.packageName + "/")
        private fun need(): NotifService = live ?: throw Problem("permission:notifs")

        fun sendAll() {
            val s = live
            if (s == null) { if (allowed()) runCatching { requestRebind(ComponentName(App.app, NotifService::class.java)) }; return }
            Link.send("notifs", runCatching { s.activeNotifications }.getOrNull()?.asIterable()?.toJson { s.describe(it) } ?: return)
            App.main.post { s.sendMedia(true) }
        }

        fun dismiss(key: String): Any { need().cancelNotification(key); return OK }
        fun clear(): Any { need().cancelAllNotifications(); return OK }

        fun act(key: String, i: Int, text: String): Any {
            val s = need()
            val a = s.find(key).actions?.getOrNull(i) ?: throw Problem("gone")
            val r = s.reply(a)
            if (r != null && text.isNotEmpty()) {
                val fill = Intent().addFlags(Intent.FLAG_RECEIVER_FOREGROUND)
                RemoteInput.addResultsToIntent(a.remoteInputs, fill, Bundle().apply { putCharSequence(r.resultKey, text) })
                if (Build.VERSION.SDK_INT >= 28) RemoteInput.setResultsSource(fill, RemoteInput.SOURCE_FREE_FORM_INPUT)
                Hub.sendIntent(a.actionIntent, fill)
            } else Hub.sendIntent(a.actionIntent)
            return OK
        }

        fun openIt(key: String): Any {
            val n = need().find(key)
            Hub.sendIntent(n.contentIntent ?: throw Problem("this one can’t be opened"))
            return OK
        }

        fun media(cmd: String, pos: Long): Any {
            val c = need().player?.transportControls ?: throw Problem("nothing is playing on your phone")
            when (cmd) { "play" -> c.play(); "pause" -> c.pause(); "next" -> c.skipToNext(); "prev" -> c.skipToPrevious(); "seek" -> c.seekTo(pos) }
            return OK
        }

        fun icon(pkg: String): Drawable? = apps[pkg]?.let { App.app.packageManager.getApplicationIcon(it) }

        fun art(id: String, size: Int): Bitmap {
            if (id != artId) throw Problem("gone")
            val b = artBitmap ?: return Photos.decode(Uri.parse(artUri ?: throw Problem("gone")), size)
            val s = maxOf(b.width, b.height).toFloat() / size
            val soft = if (Build.VERSION.SDK_INT >= 26 && b.config == Bitmap.Config.HARDWARE) b.copy(Bitmap.Config.ARGB_8888, false) else b
            return if (s <= 1) soft else Bitmap.createScaledBitmap(soft, (b.width / s).toInt().coerceAtLeast(1), (b.height / s).toInt().coerceAtLeast(1), true)
        }
    }
}
