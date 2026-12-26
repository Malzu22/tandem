package app.tandem

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.AccessibilityServiceInfo
import android.accessibilityservice.GestureDescription
import android.graphics.Path
import android.graphics.Point
import android.hardware.display.DisplayManager
import android.os.Build
import android.os.Bundle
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
    override fun onDestroy() { if (live === this) live = null; super.onDestroy() }
    override fun onAccessibilityEvent(e: AccessibilityEvent?) {}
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

    private fun look(): AccessibilityNodeInfo? =
        (rootInActiveWindow?.findFocus(AccessibilityNodeInfo.FOCUS_INPUT) ?: windows.firstNotNullOfOrNull { it.root?.findFocus(AccessibilityNodeInfo.FOCUS_INPUT) })
            ?.takeIf { it.refresh() && it.isEditable }

    /** The field that is being written in. Android remembers old screens, so when there's none, look again afresh. */
    private fun field(): AccessibilityNodeInfo? = look() ?: run { serviceInfo = serviceInfo; look() }

    private val waiting = ArrayDeque<(String, Int, Int) -> Pair<String, Int>>() // typed before the field was ready
    private var tries = 0
    private val later = Runnable { flush() }

    private fun flush() {
        App.main.removeCallbacks(later)
        val n = if (waiting.isEmpty()) return else field()
        if (n == null) {
            if (++tries > 8) { waiting.clear(); tries = 0 } else App.main.postDelayed(later, 150)
            return
        }
        tries = 0
        while (waiting.isNotEmpty()) change(n, waiting.removeFirst())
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
            "Enter" -> if (Build.VERSION.SDK_INT >= 30) field()?.performAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_IME_ENTER.id)
        }
    }

    /** Older phones: change the text of the field that is being written in. */
    private fun edit(f: (String, Int, Int) -> Pair<String, Int>) { waiting.addLast(f); flush() }

    private fun change(n: AccessibilityNodeInfo, f: (String, Int, Int) -> Pair<String, Int>) {
        n.refresh()
        val t = if (n.isShowingHintText) "" else n.text?.toString() ?: ""
        val a = n.textSelectionStart.let { if (it in 0..t.length) it else t.length }
        val b = n.textSelectionEnd.let { if (it in 0..t.length) it else t.length }
        val (next, cursor) = f(t, minOf(a, b), maxOf(a, b))
        if (next != t) n.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, Bundle().apply { putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, next) })
        n.performAction(AccessibilityNodeInfo.ACTION_SET_SELECTION, Bundle().apply { putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_START_INT, cursor); putInt(AccessibilityNodeInfo.ACTION_ARGUMENT_SELECTION_END_INT, cursor) })
    }

    companion object {
        @Volatile var live: TouchService? = null
            private set
        val on get() = live != null
        fun input(p: JSONObject) { App.main.post { live?.runCatching { handle(p) } } }
    }
}
