package app.tandem

import android.Manifest.permission.*
import android.app.Activity
import android.content.ComponentName
import android.content.Intent
import android.content.res.Configuration
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import com.google.mlkit.vision.codescanner.GmsBarcodeScannerOptions
import com.google.mlkit.vision.codescanner.GmsBarcodeScanning
import org.json.JSONObject

/** The app's one screen: connecting, and choosing what the computer may use. */
class MainActivity : Activity() {
    private lateinit var web: WebView
    private var ready = false
    private var busy = ""
    private var trouble = ""
    private var edges = "inset(30,10)"
    private val redraw = { draw() }

    @android.annotation.SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        web = WebView(this)
        setContentView(web)
        web.settings.javaScriptEnabled = true
        web.settings.allowFileAccess = false
        web.settings.textZoom = (100 * resources.configuration.fontScale.coerceIn(.85f, 1.4f)).toInt()
        web.setBackgroundColor(getColor(R.color.page))
        web.isVerticalScrollBarEnabled = false
        // The wallpaper goes behind the status bar and the buttons at the bottom.
        if (Build.VERSION.SDK_INT >= 30) window.setDecorFitsSystemWindows(false)
        else @Suppress("DEPRECATION") { window.decorView.systemUiVisibility = android.view.View.SYSTEM_UI_FLAG_LAYOUT_STABLE or android.view.View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN or android.view.View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION }
        if (Build.VERSION.SDK_INT >= 29) window.isNavigationBarContrastEnforced = false
        @Suppress("DEPRECATION")
        web.setOnApplyWindowInsetsListener { _, i -> val d = resources.displayMetrics.density; edges = "inset(${(i.systemWindowInsetTop / d).toInt()},${(i.systemWindowInsetBottom / d).toInt()})"; if (ready) web.evaluateJavascript(edges, null); i }
        web.addJavascriptInterface(Bridge(), "phone")
        web.webViewClient = object : WebViewClient() {
            override fun shouldInterceptRequest(v: WebView, r: WebResourceRequest): WebResourceResponse {
                val p = r.url.path?.trimStart('/')?.ifEmpty { "index.html" } ?: "index.html"
                val type = when (p.substringAfterLast('.')) { "html" -> "text/html"; "css" -> "text/css"; "js" -> "text/javascript"; "svg" -> "image/svg+xml"; "woff2" -> "font/woff2"; "webp" -> "image/webp"; else -> "application/octet-stream" }
                return runCatching { WebResourceResponse(type, "utf-8", assets.open("ui/$p")) }.getOrElse { WebResourceResponse("text/plain", "utf-8", 404, "Not found", null, null) }
            }
            override fun shouldOverrideUrlLoading(v: WebView, r: WebResourceRequest) = true
            override fun onPageFinished(v: WebView, u: String) { ready = true; web.evaluateJavascript(edges, null); draw() }
        }
        web.loadUrl("https://tandem.invalid/index.html")
        if (b == null) incoming(intent)
    }

    override fun onNewIntent(i: Intent) { super.onNewIntent(i); incoming(i) }

    override fun onResume() {
        super.onResume()
        visible = true
        Link.watchers += redraw
        // Looking is shown on this screen, so it needs no notification.
        Link.start()
        if (Link.connected && LinkService.live == null) LinkService.start(this)
        LinkService.watch(this)
        Hub.info()
        if (Link.paired && NotifService.allowed()) NotifService.sendAll()
        draw()
    }

    override fun onPause() { visible = false; Link.watchers -= redraw; super.onPause() }
    override fun onConfigurationChanged(c: Configuration) { super.onConfigurationChanged(c); draw() }

    /** The "Connect this phone" button on the page that the code opens. */
    private var point = "" // a switch that the computer asked for
    private fun incoming(i: Intent?) {
        i?.getStringExtra("turn")?.let { point = it; draw() }
        val u = i?.data ?: return
        if (u.scheme != "tandem" || u.host != "pair") return
        val port = u.getQueryParameter("p")?.toIntOrNull() ?: return
        connect((u.getQueryParameter("h") ?: "").split(",").filter { it.isNotEmpty() }, port, u.getQueryParameter("c") ?: "", u.getQueryParameter("f") ?: "")
    }

    private fun connect(hosts: List<String>, port: Int, code: String, fp: String) {
        if (busy.isNotEmpty()) return
        busy = "Connecting"; trouble = ""; draw()
        Thread {
            val why = Link.pair(hosts, port, code, fp)
            runOnUiThread { busy = ""; trouble = why ?: ""; draw(); if (why == null) askNotifications() }
        }.start()
    }

    private fun askNotifications() { if (Build.VERSION.SDK_INT >= 33 && !Hub.has(POST_NOTIFICATIONS)) requestPermissions(arrayOf(POST_NOTIFICATIONS), 9) }

    private fun scan() {
        val o = GmsBarcodeScannerOptions.Builder().setBarcodeFormats(com.google.mlkit.vision.barcode.common.Barcode.FORMAT_QR_CODE).build()
        GmsBarcodeScanning.getClient(this, o).startScan()
            .addOnSuccessListener {
                val u = Uri.parse(it.rawValue ?: "")
                if (u.path?.startsWith("/j/") != true || u.fragment.isNullOrEmpty()) { trouble = "That isn’t a Tandem code. Scan the one Tandem shows on your computer."; draw() }
                else connect(listOf(u.host ?: ""), u.port - 1, u.lastPathSegment ?: "", u.fragment ?: "")
            }
            .addOnFailureListener { trouble = "The scanner didn’t open. Scan the code with your camera app instead, and tap Connect this phone on the page."; draw() }
    }

    private fun draw() = runOnUiThread {
        if (!ready) return@runOnUiThread
        val pm = getSystemService(PowerManager::class.java)
        val s = json("sdk" to Build.VERSION.SDK_INT, "status" to Link.status, "paired" to Link.paired, "pc" to Link.pc, "busy" to busy, "trouble" to trouble, "version" to Link.version(),
            "tile" to (Build.VERSION.SDK_INT < 33 || Prefs["tile"].isNotEmpty()),
            "caps" to Hub.caps().put("battery", pm.isIgnoringBatteryOptimizations(packageName)).put("notify", Build.VERSION.SDK_INT < 33 || Hub.has(POST_NOTIFICATIONS)))
        web.evaluateJavascript("draw(${JSONObject.quote(s.toString())})", null)
        if (point.isNotEmpty() && visible) { val k = JSONObject.quote(point); point = ""; web.postDelayed({ web.evaluateJavascript("point($k)", null) }, 400) }
    }

    private fun turnOn(what: String) {
        val p = packageName
        when (what) {
            "notifs" -> {
                val c = ComponentName(this, NotifService::class.java).flattenToString()
                val direct = Intent("android.settings.NOTIFICATION_LISTENER_DETAIL_SETTINGS").putExtra("android.provider.extra.NOTIFICATION_LISTENER_COMPONENT_NAME", c)
                runCatching { if (Build.VERSION.SDK_INT >= 30) startActivity(direct) else error("") }.onFailure { startActivity(Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS)) }
            }
            "access" -> startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))
            "sms" -> ask(1, READ_SMS, SEND_SMS)
            "contacts" -> ask(2, READ_CONTACTS)
            "calls" -> ask(3, CALL_PHONE, READ_PHONE_STATE, ANSWER_PHONE_CALLS, READ_CALL_LOG)
            "photos" -> if (Build.VERSION.SDK_INT >= 33) ask(4, READ_MEDIA_IMAGES, READ_MEDIA_VIDEO) else ask(4, *listOfNotNull(READ_EXTERNAL_STORAGE, WRITE_EXTERNAL_STORAGE.takeIf { Build.VERSION.SDK_INT <= 28 }).toTypedArray())
            "settings" -> startActivity(Intent(Settings.ACTION_MANAGE_WRITE_SETTINGS, Uri.parse("package:$p")))
            "dnd" -> runCatching { startActivity(Intent("android.settings.NOTIFICATION_POLICY_ACCESS_DETAIL_SETTINGS", Uri.parse("package:$p"))) }.onFailure { startActivity(Intent(Settings.ACTION_NOTIFICATION_POLICY_ACCESS_SETTINGS)) }
            "camera" -> ask(5, CAMERA)
            "calendar" -> ask(6, READ_CALENDAR, WRITE_CALENDAR)
            "files" -> if (Build.VERSION.SDK_INT >= 30) runCatching { startActivity(Intent(Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION, Uri.parse("package:$p"))) }.onFailure { startActivity(Intent(Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION)) }
                else ask(7, READ_EXTERNAL_STORAGE, WRITE_EXTERNAL_STORAGE)
            "battery" -> startActivity(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$p")))
            "notify" -> askNotifications()
            "info" -> startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:$p")))
        }
    }

    /** Android asks whether the switch may go into the pull-down panel. */
    private fun addTile() {
        if (Build.VERSION.SDK_INT < 33) return
        getSystemService(android.app.StatusBarManager::class.java).requestAddTileService(ComponentName(this, LinkTile::class.java), "Tandem",
            android.graphics.drawable.Icon.createWithResource(this, R.drawable.ic_notify), mainExecutor) { r ->
            if (r == android.app.StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ADDED || r == android.app.StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ALREADY_ADDED) Prefs["tile"] = "1"
            draw()
        }
    }

    private fun ask(code: Int, vararg p: String) = requestPermissions(p, code)

    override fun onRequestPermissionsResult(code: Int, p: Array<String>, r: IntArray) {
        // Refused, maybe without even showing the question: the screen says what to do about it.
        if (code < 9 && r.any { it != 0 }) web.evaluateJavascript("refused()", null)
        LinkService.watch(this); Contacts.forgetCache(); Hub.info(true); Calls.send(); draw()
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(req: Int, res: Int, d: Intent?) {
        if (req != 7 || res != RESULT_OK || d == null) return
        val c = d.clipData
        val l = if (c != null) List(c.itemCount) { c.getItemAt(it).uri } else listOfNotNull(d.data)
        if (l.isNotEmpty()) ShareActivity.send(this, l, close = false)
    }

    private inner class Bridge {
        @JavascriptInterface fun act(what: String, arg: String) = runOnUiThread {
            when (what) {
                "scan" -> { trouble = ""; draw(); scan() }
                "on" -> runCatching { turnOn(arg) }.onFailure { turnOn("info") }
                // Android has no way to give a permission back from here, so this opens the page where it's done.
                "off" -> runCatching { turnOn(if (arg in setOf("notifs", "access", "settings", "dnd", "files")) arg else "info") }.onFailure { turnOn("info") }
                "clip" -> Clip.send(this@MainActivity)
                "files" -> @Suppress("DEPRECATION") startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*").putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true), 7)
                "forget" -> Link.forget()
                "retry" -> Link.turn(true)
                "link" -> Link.turn(arg == "on")
                "tile" -> addTile()
            }
        }
    }

    companion object { @Volatile var visible = false }
}
