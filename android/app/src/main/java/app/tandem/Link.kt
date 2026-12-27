package app.tandem

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.wifi.WifiManager
import android.os.Build
import android.provider.Settings
import android.util.Base64
import android.util.Log
import org.json.JSONArray
import org.json.JSONObject
import java.io.DataInputStream
import java.io.IOException
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.net.Socket
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.UUID
import java.util.concurrent.Executors
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import javax.net.ssl.X509TrustManager

/** One connection to the computer. See engine/frame.go for the format. */
class Wire(val socket: SSLSocket) {
    val input = DataInputStream(socket.inputStream.buffered(64 shl 10))
    private val out = socket.outputStream

    fun write(kind: Int, a: ByteArray, b: ByteArray = EMPTY, bOff: Int = 0, bLen: Int = b.size) = synchronized(out) {
        val n = a.size + bLen
        val head = byteArrayOf((n ushr 24).toByte(), (n ushr 16).toByte(), (n ushr 8).toByte(), n.toByte(), kind.toByte())
        if (n < 32 shl 10) {
            out.write(head + a + b.copyOfRange(bOff, bOff + bLen))
        } else {
            out.write(head + a)
            out.write(b, bOff, bLen)
        }
        out.flush()
    }

    fun raw(b: ByteArray, n: Int) = synchronized(out) { out.write(b, 0, n) }
    fun flush() = synchronized(out) { out.flush() }

    fun send(o: JSONObject) = write(1, o.toString().toByteArray())

    fun read(): Pair<Int, ByteArray> {
        val n = input.readInt()
        val kind = input.readByte().toInt()
        if (n < 0 || n > 32 shl 20) throw IOException("message too large")
        return kind to ByteArray(n).also(input::readFully)
    }

    fun json(): JSONObject = JSONObject(String(read().second))
    fun close() = runCatching { socket.close() }

    companion object { val EMPTY = ByteArray(0) }
}

/** Keeps the phone connected to the paired computer. */
object Link {
    private const val TAG = "Tandem"
    @Volatile var status = "off" // off, looking, on
        private set
    @Volatile private var wire: Wire? = null
    @Volatile private var turn = 0 // goes up each time the loop starts or stops
    @Volatile private var running = false
    private var thread: Thread? = null
    private val wake = LinkedBlockingQueue<Int>(1)
    private val sender = Executors.newSingleThreadExecutor()
    private val workers = Executors.newFixedThreadPool(6)
    val watchers = java.util.concurrent.CopyOnWriteArrayList<() -> Unit>()

    val paired get() = Prefs["key"].isNotEmpty()
    val pc get() = Prefs["pc"]
    val connected get() = status == "on"

    val deviceId: String
        get() = Prefs["id"].ifEmpty { UUID.randomUUID().toString().also { Prefs["id"] = it } }

    private fun setStatus(s: String) {
        if (status == s) return
        status = s
        watchers.forEach { it() }
    }

    fun changed() = watchers.forEach { it() }

    private fun phoneName(): String {
        val c = App.app.contentResolver
        val own = runCatching { Settings.Global.getString(c, Settings.Global.DEVICE_NAME) }.getOrNull()
        return own?.takeIf { it.isNotBlank() } ?: Build.MODEL
    }

    // ---- opening connections ----

    /** Accepts only the computer whose certificate was in the scanned code. */
    private class Pinned(val fp: String) : X509TrustManager {
        override fun checkClientTrusted(c: Array<X509Certificate>, a: String) = throw CertificateException()
        override fun getAcceptedIssuers() = emptyArray<X509Certificate>()
        override fun checkServerTrusted(c: Array<X509Certificate>, a: String) {
            if (fp.length < 40 || fingerprint(c[0]) != fp) throw CertificateException("not the paired computer")
        }
    }

    private fun fingerprint(c: X509Certificate) =
        Base64.encodeToString(MessageDigest.getInstance("SHA-256").digest(c.encoded), Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)

    /** The Wi-Fi or cable network, even while the phone prefers mobile data. */
    private fun local(): Network? {
        val cm = App.app.getSystemService(ConnectivityManager::class.java)
        @Suppress("DEPRECATION")
        return cm.allNetworks.firstOrNull {
            val c = cm.getNetworkCapabilities(it)
            c != null && !c.hasTransport(NetworkCapabilities.TRANSPORT_VPN) &&
                (c.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || c.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET))
        }
    }

    private fun dial(host: String, port: Int, fp: String): Wire {
        var last: Exception? = null
        for (n in listOf(local(), null).distinct()) {
            val s = if (n != null) runCatching { n.socketFactory.createSocket() }.getOrNull() ?: continue else Socket()
            try {
                s.tcpNoDelay = true
                s.connect(InetSocketAddress(host, port), 2500)
                val ctx = SSLContext.getInstance("TLS")
                ctx.init(null, arrayOf(Pinned(fp)), null)
                val t = ctx.socketFactory.createSocket(s, host, port, true) as SSLSocket
                t.soTimeout = 15000
                t.startHandshake()
                return Wire(t)
            } catch (e: Exception) {
                runCatching { s.close() }
                last = e
            }
        }
        throw last ?: IOException("no network")
    }

    /** Wi-Fi drops out for a moment now and then; that shouldn't lose a photo. */
    private fun insist(): Wire {
        var last: Exception? = null
        for (i in 1..3) try { return dial(Prefs["host"], Prefs["port"].toInt(), Prefs["fp"]) } catch (e: IOException) { last = e; Thread.sleep(700) }
        throw last ?: IOException("no network")
    }

    /** Opens one more connection to the computer, for a file or for the screen. */
    fun extra(role: String, vararg more: Pair<String, Any?>): Wire {
        if (!paired) throw IOException("not connected")
        val w = insist()
        try {
            w.send(json("t" to "hello", "role" to role, "device" to deviceId, "key" to Prefs["key"], *more))
            val r = w.json()
            if (r.optString("t") != "ok") throw IOException(r.optString("why", "refused"))
            return w
        } catch (e: Exception) {
            w.close()
            throw e
        }
    }

    // ---- pairing ----

    /** Pairs with the computer in a scanned code. Returns null, or what went wrong. */
    fun pair(hosts: List<String>, port: Int, code: String, fp: String): String? {
        var w: Wire? = null
        var host = ""
        for (h in hosts) {
            w = runCatching { dial(h, port, fp) }.onFailure { Log.i(TAG, "pair $h: $it") }.getOrNull()
            if (w != null) { host = h; break }
        }
        if (w == null) return "Your phone can’t reach the computer. Put both on the same Wi‑Fi, and click Allow if Windows asks about the network."
        try {
            w.send(json("t" to "hello", "role" to "control", "device" to deviceId, "pair" to code, "name" to phoneName(), "model" to Build.MODEL, "app" to version()))
            val r = w.json()
            if (r.optString("t") != "ok") return if (r.optString("why") == "code") "That code has expired. Show a new one on the computer and scan it." else "The computer didn’t accept this phone."
            Prefs["key"] = r.getString("key")
            Prefs["pc"] = r.getString("pc")
            Prefs["pcid"] = r.getString("pcid")
            Prefs["fp"] = fp
            Prefs["host"] = host
            Prefs["port"] = port.toString()
            Prefs["hosts"] = (listOf(host) + strings(r.optJSONArray("hosts"))).distinct().joinToString(",")
            return null
        } catch (e: Exception) {
            return "The connection was lost. Try again."
        } finally {
            w.close()
            if (paired) { stopLoop(); LinkService.start(App.app); start() }
        }
    }

    private fun strings(a: JSONArray?) = if (a == null) emptyList() else List(a.length()) { a.getString(it) }

    fun forget(tell: Boolean = true) {
        if (tell && connected) send("forget")
        App.main.postDelayed({
            for (k in listOf("key", "pc", "pcid", "fp", "host", "hosts", "port")) Prefs[k] = ""
            stopLoop()
            LinkService.stop(App.app)
            setStatus("off")
            changed()
        }, if (tell) 400 else 0)
    }

    fun version(): String = runCatching { App.app.packageManager.getPackageInfo(App.app.packageName, 0).versionName }.getOrNull() ?: ""

    // ---- staying connected ----

    @Synchronized fun start() {
        if (running || !paired) return
        running = true
        val t = ++turn
        thread = Thread({ loop(t) }, "link").also { it.start() }
    }

    @Synchronized fun stopLoop() {
        running = false
        turn++
        wire?.close()
        thread?.interrupt()
        thread = null
    }

    /** Try again now: the network came back or the person opened the app. */
    fun nudge() { if (!connected) wake.offer(1) }

    private fun loop(t: Int) {
        var wait = 1
        while (turn == t && paired) {
            setStatus("looking")
            var up = false
            for (h in Prefs["hosts"].split(",").filter { it.isNotEmpty() }) {
                if (session(t, h, Prefs["port"].toIntOrNull() ?: 47820)) { up = true; break }
                if (turn != t || !paired) break
            }
            if (turn != t || !paired) break
            if (!up) discover()?.let { (h, p) ->
                Prefs["port"] = p.toString()
                Prefs["hosts"] = (listOf(h) + Prefs["hosts"].split(",")).distinct().take(6).joinToString(",")
                up = session(t, h, p)
            }
            if (turn != t) break
            wait = if (up) 1 else minOf(wait * 2, 60)
            try { if (wake.poll(wait.toLong(), TimeUnit.SECONDS) != null) wait = 1 } catch (e: InterruptedException) { }
        }
        if (turn == t) { running = false; setStatus("off") }
    }

    /** Runs one connection until it ends. Returns whether it was ever up. */
    private fun session(t: Int, host: String, port: Int): Boolean {
        val w = try { dial(host, port, Prefs["fp"]) } catch (e: Exception) { Log.i(TAG, "$host: $e"); return false }
        var up = false
        try {
            w.send(json("t" to "hello", "role" to "control", "device" to deviceId, "key" to Prefs["key"], "name" to phoneName(), "model" to Build.MODEL, "app" to version()))
            val r = w.json()
            if (r.optString("t") != "ok") {
                if (r.optString("why") == "unpaired") { w.close(); forget(tell = false) }
                return false
            }
            up = true
            Prefs["host"] = host
            Prefs["pc"] = r.optString("pc", pc)
            Prefs["hosts"] = (listOf(host) + strings(r.optJSONArray("hosts"))).distinct().joinToString(",")
            w.socket.soTimeout = 65000
            wire = w
            setStatus("on")
            Hub.greet()
            while (turn == t) {
                val (kind, b) = w.read()
                if (kind == 1) receive(w, JSONObject(String(b)))
            }
        } catch (e: Exception) {
            Log.i(TAG, "link: $e")
        } finally {
            if (wire === w) wire = null
            w.close()
            if (up && turn == t) setStatus("looking")
            if (up) Hub.lost()
        }
        return up
    }

    private fun receive(w: Wire, m: JSONObject) {
        val p = m.optJSONObject("p") ?: JSONObject()
        when (m.optString("t")) {
            "ping" -> post { w.send(json("t" to "pong")) }
            "req" -> workers.execute {
                val res = json("t" to "res", "id" to m.getLong("id"))
                try {
                    res.put("r", Hub.answer(m.optString("m"), p))
                } catch (e: Problem) {
                    res.put("e", e.code)
                } catch (e: SecurityException) {
                    Log.w(TAG, m.optString("m"), e); res.put("e", "your phone didn’t allow it")
                } catch (e: Throwable) {
                    Log.w(TAG, m.optString("m"), e); res.put("e", "that didn’t work on your phone")
                }
                post { w.send(res) }
            }
            "offer" -> workers.execute { Files.receive(p) }
            "clip" -> Clip.set(p.optString("text"))
            "input" -> TouchService.input(p)
            "mirror.stop" -> MirrorService.stop()
            "mirror.key" -> MirrorService.refresh()
            "cam.stop" -> CameraActivity.stop()
            "cam.key" -> CameraActivity.key()
            "forget" -> forget(tell = false)
        }
    }

    private fun post(f: () -> Unit) = sender.execute { try { f() } catch (e: Exception) { Log.i(TAG, "send: $e") } }

    /** Tells the computer something. Dropped when it isn't connected. */
    fun send(t: String, p: Any? = null) {
        val w = wire ?: return
        post { w.send(JSONObject().put("t", t).put("p", p ?: JSONObject.NULL)) }
    }

    /** Asks the network where the paired computer is now. */
    private fun discover(): Pair<String, Int>? {
        val id = Prefs["pcid"].ifEmpty { return null }
        val port = Prefs["port"].toIntOrNull() ?: 47820
        val lock = App.app.getSystemService(WifiManager::class.java)?.createMulticastLock("tandem")
        try {
            lock?.acquire()
            DatagramSocket().use { s ->
                s.broadcast = true
                s.soTimeout = 700
                runCatching { local()?.bindSocket(s) }
                val ask = "TANDEM? $id".toByteArray()
                val to = mutableListOf(InetAddress.getByName("255.255.255.255"))
                runCatching {
                    for (i in NetworkInterface.getNetworkInterfaces()) if (i.isUp && !i.isLoopback) i.interfaceAddresses.mapNotNullTo(to) { it.broadcast }
                }
                for (round in 0 until 2) {
                    for (a in to.distinct()) for (p in listOf(port, 47820).distinct()) runCatching { s.send(DatagramPacket(ask, ask.size, a, p)) }
                    val buf = DatagramPacket(ByteArray(256), 256)
                    try { s.receive(buf) } catch (e: IOException) { continue }
                    val r = String(buf.data, 0, buf.length).split(" ")
                    if (r.size == 3 && r[0] == "TANDEM!" && r[1] == id) return buf.address.hostAddress!! to r[2].toInt()
                }
            }
        } catch (e: Exception) {
            Log.i(TAG, "discover: $e")
        } finally {
            runCatching { lock?.release() }
        }
        return null
    }

    fun context(): Context = App.app
}
