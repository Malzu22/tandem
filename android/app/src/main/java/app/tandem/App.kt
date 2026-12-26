package app.tandem

import android.app.Application
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.widget.Toast
import org.json.JSONArray
import org.json.JSONObject

class App : Application() {
    override fun onCreate() {
        super.onCreate()
        app = this
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel("link", "Connection to your computer", NotificationManager.IMPORTANCE_LOW))
        nm.createNotificationChannel(NotificationChannel("ask", "Requests from your computer", NotificationManager.IMPORTANCE_HIGH))
        nm.createNotificationChannel(NotificationChannel("files", "Received files", NotificationManager.IMPORTANCE_DEFAULT))
        if (Link.paired) LinkService.start(this)
    }

    companion object {
        lateinit var app: App
        val main = Handler(Looper.getMainLooper())
        fun toast(s: String) = main.post { Toast.makeText(app, s, Toast.LENGTH_SHORT).show() }
    }
}

/** An answer to the computer that says what went wrong, in a word it knows or in plain words. */
class Problem(val code: String) : Exception(code)

/** Small lasting settings. */
object Prefs {
    private val p get() = App.app.getSharedPreferences("tandem", Context.MODE_PRIVATE)
    operator fun get(k: String): String = p.getString(k, "") ?: ""
    operator fun set(k: String, v: String) = p.edit().putString(k, v).apply()
}

fun json(vararg kv: Pair<String, Any?>) = JSONObject().apply { for ((k, v) in kv) if (v != null) put(k, v) }
fun <T> Iterable<T>.toJson(f: (T) -> Any?) = JSONArray().also { a -> forEach { f(it)?.let(a::put) } }
val OK get() = json("ok" to true)

fun Context.open(i: Intent) = startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
