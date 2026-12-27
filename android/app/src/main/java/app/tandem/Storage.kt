package app.tandem

import android.Manifest.permission.READ_EXTERNAL_STORAGE
import android.Manifest.permission.WRITE_EXTERNAL_STORAGE
import android.graphics.Bitmap
import android.media.MediaScannerConnection
import android.media.ThumbnailUtils
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.util.Size
import org.json.JSONArray
import java.io.File

/** Looks through the phone's own storage, the way a file manager does. */
object Storage {
    private val root: File get() = @Suppress("DEPRECATION") Environment.getExternalStorageDirectory()

    fun allowed() = if (Build.VERSION.SDK_INT >= 30) Environment.isExternalStorageManager() else Hub.has(READ_EXTERNAL_STORAGE, WRITE_EXTERNAL_STORAGE)
    private fun need() = Hub.need(allowed(), "files")

    /** Only what's inside the storage, however the path is written. */
    fun at(path: String): File {
        val f = File(root, path).canonicalFile
        val r = root.canonicalFile
        if (f != r && !f.path.startsWith(r.path + "/")) throw Problem("gone")
        return f
    }

    private fun path(f: File) = f.path.removePrefix(root.canonicalPath).trimStart('/')

    fun list(p: String): Any {
        need()
        val d = at(p)
        val l = d.listFiles() ?: throw Problem(if (d.exists()) "Android keeps this folder to itself" else "gone")
        val out = JSONArray()
        for (f in l) {
            if (f.name.startsWith(".")) continue
            out.put(json("name" to f.name, "date" to f.lastModified()).apply { if (f.isDirectory) put("dir", true).put("count", f.list()?.count { !it.startsWith(".") } ?: 0) else put("size", f.length()) })
            if (out.length() >= 3000) break
        }
        return json("path" to path(d), "items" to out)
    }

    fun get(p: String): Any {
        need()
        val f = at(p)
        if (!f.isFile) throw Problem("gone")
        Files.later { Files.send(f, f.name)?.let { App.toast(it) } }
        return OK
    }

    private fun tell(vararg f: File) = MediaScannerConnection.scanFile(App.app, f.map { it.path }.toTypedArray(), null, null)

    fun delete(p: String): Any {
        need()
        val f = at(p)
        if (path(f).isEmpty() || !f.exists()) throw Problem("gone")
        if ('/' !in path(f) && f.isDirectory && f.name in setOf("DCIM", "Pictures", "Download", "Documents", "Movies", "Music", "Android", "Ringtones", "Alarms", "Notifications", "Podcasts")) throw Problem("this folder belongs to Android")
        val all = f.walkTopDown().filter { it.isFile }.take(2000).toList()
        if (!f.deleteRecursively()) throw Problem("your phone didn’t delete all of it")
        tell(*all.toTypedArray())
        return OK
    }

    private fun clean(n: String) = n.replace(Regex("[\\\\/:*?\"<>|\\p{Cntrl}]"), "_").trim().trimStart('.').take(120).ifEmpty { throw Problem("give it a name") }

    fun rename(p: String, to: String): Any {
        need()
        val f = at(p)
        val g = File(f.parentFile, clean(to))
        if (path(f).isEmpty() || !f.exists()) throw Problem("gone")
        if (g.exists()) throw Problem("there’s already something with that name")
        if (!f.renameTo(g)) throw Problem("your phone didn’t rename it")
        tell(f, g)
        return OK
    }

    fun folder(p: String): Any {
        need()
        val f = at(p)
        val g = File(f.parentFile, clean(f.name))
        if (g.exists()) throw Problem("there’s already something with that name")
        if (!g.mkdirs()) throw Problem("a folder can’t be made here")
        return OK
    }

    fun picture(p: String, size: Int): Bitmap {
        need()
        val f = at(p)
        if (!f.isFile) throw Problem("gone")
        try {
            if (Build.VERSION.SDK_INT >= 29) return if (Regex("(?i).*\\.(mp4|mov|mkv|webm|3gp|avi)").matches(f.name)) ThumbnailUtils.createVideoThumbnail(f, Size(size, size), null) else ThumbnailUtils.createImageThumbnail(f, Size(size, size), null)
            return Photos.decode(Uri.fromFile(f), size)
        } catch (e: java.io.IOException) { throw Problem("gone") }
    }

    /** A name in this folder that nothing has yet. */
    fun free(dir: File, name: String): File {
        val n = clean(name)
        var f = File(dir, n)
        var i = 2
        while (f.exists()) f = File(dir, n.substringBeforeLast('.') + " (${i++})" + n.substringAfterLast('.', "").let { if (it.isEmpty()) "" else ".$it" })
        return f
    }
}
