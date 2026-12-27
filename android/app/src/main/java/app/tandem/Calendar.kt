package app.tandem

import android.Manifest.permission.READ_CALENDAR
import android.Manifest.permission.WRITE_CALENDAR
import android.content.ContentUris
import android.content.ContentValues
import android.content.Intent
import android.provider.CalendarContract
import android.provider.CalendarContract.Calendars
import android.provider.CalendarContract.Events
import android.provider.CalendarContract.Instances
import org.json.JSONObject
import java.util.Calendar
import java.util.TimeZone

object Agenda {
    fun allowed() = Hub.has(READ_CALENDAR, WRITE_CALENDAR)
    private fun need() = Hub.need(allowed(), "calendar")

    /** All-day events are kept as days in UTC; here they start at midnight where the phone is. */
    private fun here(utc: Long): Long {
        val u = Calendar.getInstance(TimeZone.getTimeZone("UTC")).apply { timeInMillis = utc }
        return Calendar.getInstance().apply { clear(); set(u.get(Calendar.YEAR), u.get(Calendar.MONTH), u.get(Calendar.DAY_OF_MONTH)) }.timeInMillis
    }

    fun list(from: Long, to: Long): Any {
        need()
        val u = Instances.CONTENT_URI.buildUpon().also { ContentUris.appendId(it, from); ContentUris.appendId(it, to) }.build()
        return query(u, arrayOf(Instances.EVENT_ID, Instances.TITLE, Instances.BEGIN, Instances.END, Instances.ALL_DAY, Instances.EVENT_LOCATION, Instances.DISPLAY_COLOR, Instances.CALENDAR_DISPLAY_NAME),
            "${Instances.VISIBLE} = 1 AND (${Instances.STATUS} IS NULL OR ${Instances.STATUS} != ${Instances.STATUS_CANCELED})", null, "${Instances.BEGIN} ASC", 1500) {
            val all = it.num(Instances.ALL_DAY) == 1L
            json("id" to it.num(Instances.EVENT_ID).toString(), "title" to it.str(Instances.TITLE), "start" to it.num(Instances.BEGIN).let { t -> if (all) here(t) else t }, "end" to it.num(Instances.END).let { t -> if (all) here(t) else t },
                "allDay" to all, "where" to it.str(Instances.EVENT_LOCATION), "color" to "#%06x".format(it.num(Instances.DISPLAY_COLOR) and 0xffffff), "cal" to it.str(Instances.CALENDAR_DISPLAY_NAME))
        }.toJson { it }
    }

    fun add(p: JSONObject): Any {
        need()
        val cal = query(Calendars.CONTENT_URI, arrayOf(Calendars._ID, Calendars.IS_PRIMARY, Calendars.ACCOUNT_TYPE), "${Calendars.CALENDAR_ACCESS_LEVEL} >= ${Calendars.CAL_ACCESS_CONTRIBUTOR} AND ${Calendars.VISIBLE} = 1") {
            val rank = (if (it.num(Calendars.IS_PRIMARY) == 1L) 2 else 0) + (if (it.str(Calendars.ACCOUNT_TYPE) == "com.google") 1 else 0)
            rank to it.num(Calendars._ID)
        }.maxByOrNull { it.first }?.second ?: throw Problem("your phone has no calendar to add this to")
        val u = App.app.contentResolver.insert(Events.CONTENT_URI, ContentValues().apply {
            put(Events.CALENDAR_ID, cal); put(Events.TITLE, p.getString("title")); put(Events.DTSTART, p.getLong("start")); put(Events.DTEND, p.getLong("end"))
            put(Events.EVENT_TIMEZONE, TimeZone.getDefault().id); if (p.optString("where").isNotEmpty()) put(Events.EVENT_LOCATION, p.optString("where"))
        }) ?: throw Problem("your phone’s calendar didn’t accept it")
        return json("ok" to true, "id" to u.lastPathSegment)
    }

    fun open(p: JSONObject): Any {
        val u = ContentUris.withAppendedId(Events.CONTENT_URI, p.getString("id").toLong())
        val i = Intent(Intent.ACTION_VIEW).setData(u)
        val at = p.optLong("at")
        if (at > 0) i.putExtra(CalendarContract.EXTRA_EVENT_BEGIN_TIME, at)
        return try { Hub.launch(i) } catch (e: android.content.ActivityNotFoundException) { throw Problem("your phone has no calendar app") }
    }
}
