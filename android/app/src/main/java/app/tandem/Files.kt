package app.tandem

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ContentValues
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.util.Log
import android.webkit.MimeTypeMap
import org.json.JSONObject
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.util.concurrent.Executors

object Files {
    private val ctx get() = App.app
    private val queue = Executors.newSingleThreadExecutor()
    fun later(f: () -> Unit) = queue.execute { runCatching(f).onFailure { Log.w("Tandem", "file", it) } }

    /** Saves a file the computer is sending: pictures and videos in the Gallery, the rest in Downloads. */
    fun receive(p: JSONObject) {
        val name = p.optString("name", "file")
        val size = p.getLong("size")
        val w = try { Link.extra("file", "dir" to "down", "transfer" to p.getString("transfer")) } catch (e: Exception) { Log.w("Tandem", "offer", e); return }
        var saved: Uri? = null
        try {
            val mime = p.optString("mime").ifEmpty { MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase()) ?: "application/octet-stream" }
            val copy = { out: OutputStream ->
                val buf = ByteArray(256 shl 10)
                var left = size
                w.socket.soTimeout = 45000
                while (left > 0) {
                    val n = w.input.read(buf, 0, minOf(buf.size.toLong(), left).toInt())
                    if (n < 0) throw IOException("the connection was lost")
                    out.write(buf, 0, n)
                    left -= n
                }
            }
            val folder = p.optString("dir")
            if (folder.isNotEmpty() && Storage.allowed()) { // into the folder that is open on the computer
                val d = Storage.at(folder)
                if (!d.isDirectory) throw IOException("that folder isn’t there any more")
                val f = Storage.free(d, name)
                try { f.outputStream().use(copy) } catch (e: Exception) { f.delete(); throw e }
                android.media.MediaScannerConnection.scanFile(ctx, arrayOf(f.path), arrayOf(mime), null)
            } else if (Build.VERSION.SDK_INT >= 29) {
                val (where, dir) = when {
                    mime.startsWith("image/") -> MediaStore.Images.Media.EXTERNAL_CONTENT_URI to Environment.DIRECTORY_PICTURES
                    mime.startsWith("video/") -> MediaStore.Video.Media.EXTERNAL_CONTENT_URI to Environment.DIRECTORY_MOVIES
                    else -> MediaStore.Downloads.EXTERNAL_CONTENT_URI to Environment.DIRECTORY_DOWNLOADS
                }
                val r = ctx.contentResolver
                val v = ContentValues().apply {
                    put(MediaStore.MediaColumns.DISPLAY_NAME, name); put(MediaStore.MediaColumns.MIME_TYPE, mime)
                    put(MediaStore.MediaColumns.RELATIVE_PATH, "$dir/Tandem"); put(MediaStore.MediaColumns.IS_PENDING, 1)
                }
                val u = r.insert(where, v) ?: throw IOException("the phone couldn’t make the file")
                try {
                    r.openOutputStream(u)!!.use(copy)
                    r.update(u, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
                } catch (e: Exception) { r.delete(u, null, null); throw e }
                saved = u
            } else {
                @Suppress("DEPRECATION") val dir = File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), "Tandem").apply { mkdirs() }
                var f = File(dir, name)
                var i = 2
                while (f.exists()) f = File(dir, name.substringBeforeLast('.') + " (${i++})" + name.substringAfterLast('.', "").let { if (it.isEmpty()) "" else ".$it" })
                try { f.outputStream().use(copy) } catch (e: Exception) { f.delete(); throw e }
                android.media.MediaScannerConnection.scanFile(ctx, arrayOf(f.path), arrayOf(mime), null)
            }
            w.send(json("t" to "ok"))
            val pi = saved?.let { PendingIntent.getActivity(ctx, it.hashCode(), Intent(Intent.ACTION_VIEW).setDataAndType(it, mime).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION), PendingIntent.FLAG_IMMUTABLE) }
            ctx.getSystemService(NotificationManager::class.java).notify(name.hashCode(), Notification.Builder(ctx, "files").setSmallIcon(R.drawable.ic_notify)
                .setContentTitle(name).setContentText("From ${Link.pc}").setContentIntent(pi).setAutoCancel(true).build())
        } catch (e: Exception) {
            Log.w("Tandem", "receive", e)
            runCatching { w.send(json("t" to "no", "why" to (e.message ?: "the phone couldn’t save it"))) }
        } finally {
            w.close()
        }
    }

    /** Sends one file to the computer. Returns null, or what went wrong. */
    fun send(u: Uri): String? {
        val r = ctx.contentResolver
        var name = u.lastPathSegment ?: "file"
        var size = -1L
        runCatching {
            r.query(u, null, null, null, null)?.use {
                if (it.moveToFirst()) {
                    it.str(OpenableColumns.DISPLAY_NAME).ifEmpty { null }?.let { n -> name = n }
                    val i = it.getColumnIndex(OpenableColumns.SIZE)
                    if (i >= 0 && !it.isNull(i)) size = it.getLong(i)
                }
            }
        }
        if ('.' !in name) r.getType(u)?.let { MimeTypeMap.getSingleton().getExtensionFromMimeType(it) }?.let { name += ".$it" }
        // The size has to be known before sending, and some apps get it wrong.
        val real = runCatching { r.openAssetFileDescriptor(u, "r")?.use { it.length } }.getOrNull() ?: -1L
        if (real >= 0) size = real
        var tmp: File? = null
        try {
            if (size < 0) {
                tmp = File.createTempFile("send", null, ctx.cacheDir)
                (r.openInputStream(u) ?: return "That file can’t be read.").use { i -> tmp.outputStream().use { i.copyTo(it) } }
                size = tmp.length()
            }
            val input = (if (tmp != null) tmp.inputStream() else r.openInputStream(u)) ?: return "That file can’t be read."
            return send(input, name, size)
        } catch (e: SecurityException) {
            return "Android didn’t let Tandem read that file."
        } catch (e: Exception) {
            Log.w("Tandem", "send", e)
            return "The connection to your computer was lost."
        } finally {
            tmp?.delete()
        }
    }

    /** Sends something the computer asked for, and tells the computer if that fails. */
    fun deliver(name: String, send: () -> String?) = later { send()?.let { why -> Log.w("Tandem", "$name: $why"); Link.send("note", json("text" to "$name: $why")) } }

    fun send(f: File, name: String): String? = try { send(f.inputStream(), name, f.length()) } catch (e: IOException) { Log.w("Tandem", "send", e); "The connection to your computer was lost." }

    fun send(from: InputStream, name: String, size: Long): String? = from.use {
        val w = Link.extra("file", "dir" to "up", "file" to name, "size" to size)
        try {
            val buf = ByteArray(256 shl 10)
            var left = size
            while (left > 0) {
                val n = it.read(buf, 0, minOf(buf.size.toLong(), left).toInt())
                if (n < 0) return "The file changed while it was being sent."
                w.raw(buf, n)
                left -= n
            }
            w.flush()
            w.socket.soTimeout = 60000
            val a = w.json()
            if (a.optString("t") == "ok") null else a.optString("why", "Your computer couldn’t save it.")
        } finally { w.close() }
    }
}
