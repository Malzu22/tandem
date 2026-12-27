package app.tandem

import android.content.ContentUris
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import android.provider.MediaStore
import android.util.Size
import org.json.JSONArray

object Photos {
    private val ALL = MediaStore.Files.getContentUri("external")
    private fun allowed() = Hub.need(Hub.photosAllowed(), "photos")

    fun list(offset: Int, limit: Int): JSONArray {
        allowed()
        val out = JSONArray()
        App.app.contentResolver.query(ALL, arrayOf("_id", "_display_name", "media_type", "datetaken", "date_added", "duration", "width", "height", "_size"),
            "media_type IN (1,3)", null, "date_added DESC, _id DESC")?.use { c ->
            if (!c.moveToPosition(offset)) return out
            do {
                val taken = c.num("datetaken")
                out.put(json("id" to (if (c.num("media_type") == 3L) "v" else "i") + c.num("_id"), "name" to c.str("_display_name"), "video" to (c.num("media_type") == 3L),
                    "date" to if (taken > 0) taken else c.num("date_added") * 1000, "secs" to c.num("duration") / 1000, "w" to c.num("width"), "h" to c.num("height"), "size" to c.num("_size")))
            } while (out.length() < limit && c.moveToNext())
        }
        return out
    }

    private fun uri(id: String): Uri = ContentUris.withAppendedId(if (id.startsWith("v")) MediaStore.Video.Media.EXTERNAL_CONTENT_URI else MediaStore.Images.Media.EXTERNAL_CONTENT_URI, id.drop(1).toLong())

    fun thumb(id: String, size: Int): Bitmap {
        allowed()
        try {
            if (Build.VERSION.SDK_INT >= 29) return App.app.contentResolver.loadThumbnail(uri(id), Size(size, size), null)
            @Suppress("DEPRECATION")
            val b = if (id.startsWith("v")) MediaStore.Video.Thumbnails.getThumbnail(App.app.contentResolver, id.drop(1).toLong(), MediaStore.Video.Thumbnails.MINI_KIND, null)
            else MediaStore.Images.Thumbnails.getThumbnail(App.app.contentResolver, id.drop(1).toLong(), MediaStore.Images.Thumbnails.MINI_KIND, null)
            return b ?: throw Problem("gone")
        } catch (e: java.io.IOException) { throw Problem("gone") }
    }

    fun big(id: String, size: Int): Bitmap { allowed(); return decode(uri(id), size) }

    fun decode(u: Uri, size: Int): Bitmap {
        val r = App.app.contentResolver
        try {
            if (Build.VERSION.SDK_INT >= 28) return ImageDecoder.decodeBitmap(ImageDecoder.createSource(r, u)) { d, info, _ ->
                d.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                val s = maxOf(info.size.width, info.size.height).toFloat() / size
                if (s > 1) d.setTargetSize((info.size.width / s).toInt().coerceAtLeast(1), (info.size.height / s).toInt().coerceAtLeast(1))
            }
            val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            r.openInputStream(u).use { BitmapFactory.decodeStream(it, null, o) }
            var n = 1
            while (maxOf(o.outWidth, o.outHeight) / (n * 2) >= size) n *= 2
            return r.openInputStream(u).use { BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = n }) } ?: throw Problem("gone")
        } catch (e: java.io.IOException) { throw Problem("gone") }
    }

    fun send(id: String): Any {
        allowed()
        Files.deliver("Photo") { Files.send(uri(id)) }
        return OK
    }
}
