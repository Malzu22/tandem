package app.tandem

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.database.Cursor
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import android.provider.CallLog
import android.provider.ContactsContract
import android.telecom.TelecomManager
import android.telephony.SmsManager
import android.telephony.SubscriptionManager
import android.telephony.TelephonyManager
import org.json.JSONArray
import org.json.JSONObject
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

private val cr get() = App.app.contentResolver
fun Cursor.str(c: String): String = getColumnIndex(c).let { if (it < 0) "" else getString(it) ?: "" }
fun Cursor.num(c: String): Long = getColumnIndex(c).let { if (it < 0 || isNull(it)) 0 else getLong(it) }

fun <T> query(uri: Uri, cols: Array<String>?, where: String? = null, args: Array<String>? = null, sort: String? = null, max: Int = Int.MAX_VALUE, f: (Cursor) -> T?): List<T> {
    val out = ArrayList<T>()
    cr.query(uri, cols, where, args, sort)?.use { while (out.size < max && it.moveToNext()) f(it)?.let(out::add) }
    return out
}

private fun key(n: String) = n.filter(Char::isDigit).takeLast(9)

object Contacts {
    @Volatile private var names: Map<String, String>? = null

    fun forgetCache() { names = null }

    fun list(): JSONArray {
        Hub.need(Hub.has(android.Manifest.permission.READ_CONTACTS), "contacts")
        val P = ContactsContract.CommonDataKinds.Phone.CONTENT_URI
        val seen = HashSet<String>()
        return query(P, arrayOf("display_name", "data1", "data2", "data3", "starred"), sort = "starred DESC, display_name COLLATE NOCASE", max = 5000) {
            val n = it.str("data1")
            val name = it.str("display_name").ifEmpty { n }
            if (n.isEmpty() || !seen.add(name + key(n))) null
            else json("name" to name, "number" to n, "starred" to (it.num("starred") > 0),
                "type" to ContactsContract.CommonDataKinds.Phone.getTypeLabel(App.app.resources, it.num("data2").toInt(), it.str("data3")).toString())
        }.toJson { it }
    }

    fun name(number: String): String {
        if (number.isEmpty() || !Hub.has(android.Manifest.permission.READ_CONTACTS)) return ""
        val m = names ?: HashMap<String, String>().also { m ->
            query(ContactsContract.CommonDataKinds.Phone.CONTENT_URI, arrayOf("display_name", "data1")) { val k = key(it.str("data1")); if (k.length >= 5) m.putIfAbsent(k, it.str("display_name")); null }
            names = m
        }
        return m[key(number)] ?: ""
    }
}

object Sms {
    private val SMS = Uri.parse("content://sms")
    private val MMS = Uri.parse("content://mms")
    private fun allowed() = Hub.need(Hub.has(android.Manifest.permission.READ_SMS, android.Manifest.permission.SEND_SMS), "sms")

    fun threads(): JSONArray {
        allowed()
        val addr = HashMap<String, String>()
        query(Uri.parse("content://mms-sms/canonical-addresses"), arrayOf("_id", "address")) { addr[it.str("_id")] = it.str("address"); null }
        val unread = HashMap<Long, Int>()
        query(SMS, arrayOf("thread_id"), "read=0 AND type=1") { unread.merge(it.num("thread_id"), 1, Int::plus); null }
        runCatching { query(MMS, arrayOf("thread_id"), "read=0 AND msg_box=1") { unread.merge(it.num("thread_id"), 1, Int::plus); null } }
        return query(Uri.parse("content://mms-sms/conversations?simple=true"), arrayOf("_id", "date", "recipient_ids", "snippet", "message_count"), sort = "date DESC", max = 200) {
            val numbers = it.str("recipient_ids").split(" ").mapNotNull { r -> addr[r]?.takeIf(String::isNotEmpty) }
            if (numbers.isEmpty()) return@query null
            val id = it.num("_id")
            json("id" to id, "numbers" to JSONArray(numbers), "name" to numbers.joinToString(", ") { n -> Contacts.name(n).ifEmpty { if (numbers.size > 1) n else "" } },
                "snippet" to it.str("snippet"), "date" to it.num("date"), "unread" to (unread[id] ?: 0))
        }.toJson { it }
    }

    fun messages(thread: Long): JSONArray {
        allowed()
        val t = arrayOf(thread.toString())
        val l = ArrayList<JSONObject>()
        l += query(SMS, arrayOf("_id", "body", "date", "type"), "thread_id=?", t, "date DESC", 200) {
            val type = it.num("type").toInt()
            if (type == 3) null else json("id" to "s" + it.num("_id"), "text" to it.str("body"), "date" to it.num("date"), "me" to (type != 1), "failed" to (type == 5), "pending" to (type == 4 || type == 6))
        }
        l += query(MMS, arrayOf("_id", "date", "msg_box"), "thread_id=?", t, "date DESC", 60) { mms(it) }
        l.sortBy { it.getLong("date") }
        return l.takeLast(220).toJson { it }
    }

    private fun mms(c: Cursor): JSONObject? {
        val id = c.num("_id")
        val box = c.num("msg_box").toInt()
        if (box == 3) return null
        val text = StringBuilder()
        val parts = JSONArray()
        query(Uri.parse("content://mms/part"), arrayOf("_id", "ct", "text"), "mid=?", arrayOf(id.toString())) {
            val ct = it.str("ct")
            when {
                ct == "text/plain" -> text.append(it.str("text"))
                ct.startsWith("image/") -> parts.put(json("id" to it.str("_id"), "mime" to ct))
                ct.startsWith("video/") -> text.append("(Video. Open it on your phone.)")
                ct.startsWith("audio/") -> text.append("(Voice message. Open it on your phone.)")
            }
            null
        }
        val from = if (box == 1) query(Uri.parse("content://mms/$id/addr"), arrayOf("address", "type"), max = 1) { if (it.num("type") == 137L) it.str("address") else null }.firstOrNull() else null
        return json("id" to "m$id", "text" to text.toString(), "parts" to parts.takeIf { it.length() > 0 }, "date" to c.num("date") * 1000, "me" to (box != 1), "from" to from?.let { Contacts.name(it).ifEmpty { it } })
    }

    fun picture(id: String, size: Int): Bitmap {
        allowed()
        return Photos.decode(Uri.parse("content://mms/part/" + id.toLong()), size)
    }

    fun send(number: String, text: String): Any {
        allowed()
        val app = App.app
        val sub = SubscriptionManager.getDefaultSmsSubscriptionId()
        @Suppress("DEPRECATION")
        val m = when {
            Build.VERSION.SDK_INT >= 31 -> app.getSystemService(SmsManager::class.java).let { if (sub >= 0) it.createForSubscriptionId(sub) else it }
            sub >= 0 -> SmsManager.getSmsManagerForSubscriptionId(sub)
            else -> SmsManager.getDefault()
        }
        val parts = m.divideMessage(text)
        val left = CountDownLatch(parts.size)
        val bad = AtomicInteger(0)
        val action = "app.tandem.SENT." + System.nanoTime()
        val rx = object : BroadcastReceiver() {
            override fun onReceive(c: Context, i: Intent) { if (resultCode != android.app.Activity.RESULT_OK) bad.set(resultCode); left.countDown() }
        }
        if (Build.VERSION.SDK_INT >= 33) app.registerReceiver(rx, IntentFilter(action), Context.RECEIVER_NOT_EXPORTED) else app.registerReceiver(rx, IntentFilter(action))
        try {
            val sent = ArrayList(List(parts.size) { PendingIntent.getBroadcast(app, it, Intent(action).setPackage(app.packageName), PendingIntent.FLAG_IMMUTABLE) })
            m.sendMultipartTextMessage(number, null, parts, sent, null)
            left.await(20, TimeUnit.SECONDS)
        } finally {
            app.unregisterReceiver(rx)
        }
        if (bad.get() != 0) throw Problem("the text wasn’t sent. Check the phone’s signal and try again")
        Link.send("sms")
        return OK
    }
}

object Calls {
    @Volatile private var now: JSONObject? = null
    private var dialled = ""

    private fun allowed() = Hub.need(Hub.caps().getBoolean("calls"), "calls")

    fun send() = Link.send("call", now)

    fun onState(i: Intent) {
        @Suppress("DEPRECATION") val number = i.getStringExtra(TelephonyManager.EXTRA_INCOMING_NUMBER) ?: ""
        val old = now
        now = when (i.getStringExtra(TelephonyManager.EXTRA_STATE)) {
            TelephonyManager.EXTRA_STATE_RINGING -> call("ringing", number.ifEmpty { old?.optString("number") ?: "" })
            TelephonyManager.EXTRA_STATE_OFFHOOK -> call("active", number.ifEmpty { old?.optString("number")?.ifEmpty { null } ?: dialled }).put("since", old?.optLong("since")?.takeIf { it > 0 } ?: System.currentTimeMillis())
            else -> { dialled = ""; null }
        }
        if (now.toString() != old.toString()) send()
    }

    private fun call(state: String, number: String) = json("state" to state, "number" to number, "name" to Contacts.name(number))

    fun log(): JSONArray {
        Hub.need(Hub.has(android.Manifest.permission.READ_CALL_LOG), "calllog")
        return query(CallLog.Calls.CONTENT_URI, arrayOf("number", "name", "type", "date", "duration"), sort = "date DESC", max = 120) {
            val n = it.str("number")
            json("number" to n.ifEmpty { "Private number" }, "name" to it.str("name").ifEmpty { Contacts.name(n) }, "date" to it.num("date"), "secs" to it.num("duration"),
                "type" to when (it.num("type").toInt()) { 1, 7 -> "in"; 2 -> "out"; 5, 6 -> "rejected"; else -> "missed" })
        }.toJson { it }
    }

    fun dial(number: String): Any {
        allowed()
        dialled = number
        val tm = App.app.getSystemService(TelecomManager::class.java)
        try { tm.placeCall(Uri.fromParts("tel", number, null), null) } catch (e: SecurityException) { throw Problem("permission:calls") }
        return OK
    }

    fun answer(): Any {
        allowed()
        @Suppress("DEPRECATION", "MissingPermission") App.app.getSystemService(TelecomManager::class.java).acceptRingingCall()
        return OK
    }

    fun end(): Any {
        allowed()
        if (Build.VERSION.SDK_INT < 28) throw Problem("this phone only lets you hang up on the phone itself")
        @Suppress("DEPRECATION", "MissingPermission") App.app.getSystemService(TelecomManager::class.java).endCall()
        return OK
    }
}
