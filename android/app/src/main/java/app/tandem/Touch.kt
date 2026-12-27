package app.tandem

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.AccessibilityServiceInfo
import android.accessibilityservice.GestureDescription
import android.graphics.Path
import android.graphics.Point
import android.hardware.display.DisplayManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.os.SystemClock
import android.view.Display
import android.view.KeyCharacterMap
import android.view.KeyEvent
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo
import android.view.inputmethod.EditorInfo
import org.json.JSONObject

/** Turns clicks and typing on the computer into touches on the phone, while its screen is shared. */
class TouchService : AccessibilityService() {
    override fun onServiceConnected() {
        if (Build.VERSION.SDK_INT >= 33) serviceInfo = serviceInfo.apply { flags = flags or AccessibilityServiceInfo.FLAG_INPUT_METHOD_EDITOR }
        live = this
        Hub.info()
    }

    override fun onUnbind(i: android.content.Intent?): Boolean { live = null; Hub.info(); return super.onUnbind(i) }
    override fun onDestroy() { if (live === this) live = null; thread.quitSafely(); super.onDestroy() }
    override fun onInterrupt() {}

    private fun at(p: JSONObject): Point {
        val s = Point()
        @Suppress("DEPRECATION") getSystemService(DisplayManager::class.java).getDisplay(Display.DEFAULT_DISPLAY).getRealSize(s)
        return Point((p.optDouble("x") * s.x).toInt().coerceIn(0, s.x - 1), (p.optDouble("y") * s.y).toInt().coerceIn(0, s.y - 1))
    }

    // ---- one finger, followed live ----

    private var stroke: GestureDescription.StrokeDescription? = null
    private var here = Point()
    private var goal = Point()
    private var up = true      // the finger has been lifted on the computer
    private var busy = false   // a piece of the movement is on its way
    private var queued: Point? = null // pressed again before the last touch finished

    private fun handle(p: JSONObject) {
        when (p.optString("k")) {
            "down" -> if (stroke != null || busy) { queued = at(p); up = true } else press(at(p))
            "move" -> if (queued == null) { goal = at(p); step() }
            "up" -> if (queued != null) { val q = queued!!; tapAfter = q; queued = null } else { goal = at(p); up = true; step() }
            "wheel" -> wheel(at(p), p.optDouble("dy").toFloat())
            "nav" -> nav(p.optString("nav"))
            "text" -> type(p.optString("s"))
            "key" -> key(p.optString("key"))
        }
    }

    private var tapAfter: Point? = null

    private fun press(at: Point) {
        here = at; goal = at; up = false
        val s = GestureDescription.StrokeDescription(line(at, at), 0, 12, true)
        play(s)
    }

    private fun line(a: Point, b: Point) = Path().apply { moveTo(a.x.toFloat(), a.y.toFloat()); lineTo(b.x.toFloat() + if (a == b) .01f else 0f, b.y.toFloat()) }

    private fun play(s: GestureDescription.StrokeDescription) {
        stroke = s
        busy = true
        val ok = dispatchGesture(GestureDescription.Builder().addStroke(s).build(), object : GestureResultCallback() {
            override fun onCompleted(g: GestureDescription?) { busy = false; if (s.willContinue()) step() else over() }
            override fun onCancelled(g: GestureDescription?) { busy = false; over() }
        }, App.main)
        if (!ok) { busy = false; over() }
    }

    private fun over() {
        stroke = null
        tapAfter?.let { tapAfter = null; press(it); up = true; return }
        queued?.let { queued = null; press(it) }
    }

    private fun step() {
        val s = stroke ?: return
        if (busy || (here == goal && !up)) return
        val from = here
        here = goal
        play(s.continueStroke(line(from, goal), 0, if (up) 12 else 26, !up))
    }

    private var wheelEnd = 0L
    private fun wheel(at: Point, dy: Float) {
        val now = SystemClock.uptimeMillis()
        if (stroke != null || busy || now < wheelEnd || dy == 0f) return
        val s = Point()
        @Suppress("DEPRECATION") getSystemService(DisplayManager::class.java).getDisplay(Display.DEFAULT_DISPLAY).getRealSize(s)
        val d = (dy * s.y / 900f * 1.1f).coerceIn(-s.y * .4f, s.y * .4f)
        val to = Point(at.x, (at.y - d).toInt().coerceIn((s.y * .06f).toInt(), (s.y * .92f).toInt()))
        wheelEnd = now + 130
        dispatchGesture(GestureDescription.Builder().addStroke(GestureDescription.StrokeDescription(line(at, to), 0, 120)).build(), null, null)
    }

    private fun nav(n: String) {
        when (n) {
            "back" -> performGlobalAction(GLOBAL_ACTION_BACK)
            "home" -> performGlobalAction(GLOBAL_ACTION_HOME)
            "recents" -> performGlobalAction(GLOBAL_ACTION_RECENTS)
            "shade" -> performGlobalAction(GLOBAL_ACTION_NOTIFICATIONS)
            "lock" -> if (Build.VERSION.SDK_INT >= 28) performGlobalAction(GLOBAL_ACTION_LOCK_SCREEN)
        }
    }

    // ---- typing ----

    // Reading another app's screen can take a while, so it never happens on the main thread.
    private val thread = HandlerThread("typing").apply { start() }
    private val typing = Handler(thread.looper)
    @Volatile private var focused: AccessibilityNodeInfo? = null // the field that was last tapped
    private val waiting = ArrayDeque<(String, Int, Int) -> Pair<String, Int>>() // typed, not written yet
    private var tries = 0
    private val write = Runnable { flush() }

    override fun onAccessibilityEvent(e: AccessibilityEvent?) {
        if (Build.VERSION.SDK_INT >= 33 || e?.eventType != AccessibilityEvent.TYPE_VIEW_FOCUSED) return
        runCatching { e.source }.getOrNull()?.let { if (it.isEditable) focused = it }
    }

    private fun usable(n: AccessibilityNodeInfo?, sure: Boolean = true) = n?.takeIf { it.refresh() && it.isEditable && it.isVisibleToUser && (it.isFocused || !sure) }
    // The field that was tapped last stays the one, even while Android is slow to say that it has the focus.
    private fun field() = usable(focused, false) ?: usable(rootInActiveWindow?.findFocus(AccessibilityNodeInfo.FOCUS_INPUT))?.also { focused = it }

    private fun flush() {
        typing.removeCallbacks(write)
        if (waiting.isEmpty()) return
        val n = field()
        if (n == null) {
            // Android remembers old screens; setting the service up again makes it look afresh.
            if (tries % 8 == 0) runCatching { serviceInfo = serviceInfo }
            if (++tries > 40) { android.util.Log.i("Tandem", "typing: no field, had ${focused?.viewIdResourceName}"); waiting.clear(); tries = 0 } else typing.postDelayed(write, 150)
            return
        }
        tries = 0
        change(n)
    }

    private fun type(s: String) {
        if (s.isEmpty()) return
        if (Build.VERSION.SDK_INT >= 33) inputMethod?.currentInputConnection?.let { it.commitText(s, 1, null); return }
        edit { t, a, b -> t.replaceRange(a, b, s) to a + s.length }
    }

    private fun key(k: String) {
        if (Build.VERSION.SDK_INT >= 33) inputMethod?.let { im ->
            val c = im.currentInputConnection ?: return@let
            if (k == "Enter") {
                val o = im.currentInputEditorInfo?.imeOptions ?: 0
                val a = o and EditorInfo.IME_MASK_ACTION
                if (a != EditorInfo.IME_ACTION_NONE && a != EditorInfo.IME_ACTION_UNSPECIFIED && o and EditorInfo.IME_FLAG_NO_ENTER_ACTION == 0) { c.performEditorAction(a); return }
            }
            val code = mapOf("Enter" to KeyEvent.KEYCODE_ENTER, "Backspace" to KeyEvent.KEYCODE_DEL, "Delete" to KeyEvent.KEYCODE_FORWARD_DEL, "ArrowLeft" to KeyEvent.KEYCODE_DPAD_LEFT, "ArrowRight" to KeyEvent.KEYCODE_DPAD_RIGHT)[k] ?: return
            val t = SystemClock.uptimeMillis()
            for (a in intArrayOf(KeyEvent.ACTION_DOWN, KeyEvent.ACTION_UP)) c.sendKeyEvent(KeyEvent(t, t, a, code, 0, 0, KeyCharacterMap.VIRTUAL_KEYBOARD, 0, KeyEvent.FLAG_SOFT_KEYBOARD))
            return
        }
        when (k) {
            "Backspace" -> edit { t, a, b -> if (a != b) t.removeRange(a, b) to a else if (a > 0) t.removeRange(a - 1, a) to a - 1 else t to a }
            "Delete" -> edit { t, a, b -> if (a != b) t.removeRange(a, b) to a else if (a < t.length) t.removeRange(a, a + 1) to a else t to a }
            "ArrowLeft" -> edit { t, a, _ -> t to maxOf(0, a - 1) }
            "ArrowRight" -> edit { t, _, b -> t to minOf(t.length, b + 1) }
            "Enter" -> if (Build.VERSION.SDK_INT >= 30) typing.post { flush(); field()?.performAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_IME_ENTER.id) }
        }
    }

    /** Older phones: change the text of the field that is being written in. */
    private fun edit(f: (String, Int, Int) -> Pair<String, Int>) { typing.post { waiting.addLast(f); flush() } }

    private var wrote = "" // what was written last, where the cursor went, and when
    private var cursor = 0
    private var wroteAt = 0L

    /** Writes everything that was typed since the last time in one go. */
    private fun change(n: AccessibilityNodeInfo) {
        val before = if (n.isShowingHintText) "" else n.text?.toString() ?: ""
        var t = before
        var a = n.textSelectionStart.let { if (it in 0..t.length) it else t.length }
        var b = n.textSelectionEnd.let { if (it in 0..t.length) it else t.length }
        // Right after writing, some fields still tell where the cursor was before.
        // One that says the very beginning usually just doesn't know.
        if (before.isNotEmpty() && before == wrote && (SystemClock.uptimeMillis() - wroteAt < 1500 || a == 0 && b == 0)) { a = cursor; b = cursor }
        android.util.Log.i("Tandem", "typing: ${before.length} letters, at $a to $b, told ${n.textSelectionStart} to ${n.textSelectionEnd}, hint ${n.isShowingHintText}, ${waiting.size} waiting")
        while (waiting.isNotEmpty()) {
            val (next, at) = waiting.removeFirst()(t, minOf(a, b), maxOf(a, b))
            t = next; a = at; b = at
        }
        if (t != before) n.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, Bundle().apply { putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, t) })
        n.performAction(AccessibilityNodeInfo.ACTION_SET_SELECTION, Bundle().apply { putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_START_INT, a); putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_END_INT, a) })
        // The next key builds on this text, so it has to be there first.
        for (i in 1..12) { if (n.refresh() && n.text?.toString() == t) break; Thread.sleep(25) }
        wrote = t; cursor = a; wroteAt = SystemClock.uptimeMillis()
        if (n.text?.toString() != t) android.util.Log.i("Tandem", "typing: the field has ${n.text?.length} letters, not ${t.length}")
    }

    companion object {
        @Volatile var live: TouchService? = null
            private set
        val on get() = live != null
        fun input(p: JSONObject) { App.main.post { live?.runCatching { handle(p) } } }
    }
}
