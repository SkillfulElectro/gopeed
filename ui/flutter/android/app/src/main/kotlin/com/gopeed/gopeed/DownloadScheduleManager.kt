package com.gopeed.gopeed

import android.app.AlarmManager
import android.app.PendingIntent
import android.app.job.JobInfo
import android.app.job.JobScheduler
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.PersistableBundle
import android.os.PowerManager
import android.provider.Settings
import android.net.Uri
import com.gopeed.libgopeed.Libgopeed
import org.json.JSONArray
import org.json.JSONObject
import java.util.Calendar
import java.util.concurrent.Executors

data class ScheduleTransition(
    val triggerAtMillis: Long,
    val action: String,
)

object DownloadScheduleManager {
    private const val PREFS_NAME = "gopeed_download_schedule"
    private const val KEY_ENABLE = "enable"
    private const val KEY_START_TIME = "start_time"
    private const val KEY_STOP_TIME = "stop_time"
    private const val KEY_DAYS = "days"
    private const val KEY_START_CONFIG = "start_config"

    const val ACTION_SCHEDULE_ALARM = "com.gopeed.gopeed.ACTION_SCHEDULE_ALARM"
    const val EXTRA_TRIGGER = "trigger"
    const val TRIGGER_START = "start"
    const val TRIGGER_STOP = "stop"
    const val TRIGGER_RECONCILE = "reconcile"

    private const val ALARM_REQUEST_CODE = 4201
    private const val JOB_ID = 4202

    private val executor = Executors.newSingleThreadExecutor()

    fun runAsync(task: () -> Unit) {
        executor.execute(task)
    }

    fun saveStartConfig(context: Context, startConfigJson: String?) {
        if (startConfigJson.isNullOrBlank()) return
        prefs(context).edit().putString(KEY_START_CONFIG, startConfigJson).apply()
    }

    fun saveScheduleConfig(
        context: Context,
        enable: Boolean,
        startTime: String,
        stopTime: String,
        days: List<Int>,
    ) {
        val normalizedDays = JSONArray()
        days.filter { it in 0..6 }.distinct().sorted().forEach { normalizedDays.put(it) }
        prefs(context).edit()
            .putBoolean(KEY_ENABLE, enable)
            .putString(KEY_START_TIME, startTime.ifBlank { "23:00" })
            .putString(KEY_STOP_TIME, stopTime.ifBlank { "06:00" })
            .putString(KEY_DAYS, normalizedDays.toString())
            .commit()
        if (!enable) {
            ScheduleDownloadService.stop(context.applicationContext)
        }
        scheduleNext(context.applicationContext)
    }

    fun isEnabled(context: Context): Boolean = prefs(context).getBoolean(KEY_ENABLE, false)

    fun scheduleNext(context: Context, nowMillis: Long = System.currentTimeMillis()) {
        val appContext = context.applicationContext
        val alarmManager = appContext.getSystemService(Context.ALARM_SERVICE) as? AlarmManager ?: return

        cancelExistingAlarm(appContext, alarmManager)

        val p = prefs(appContext)
        if (!p.getBoolean(KEY_ENABLE, false)) {
            return
        }
        val startTime = p.getString(KEY_START_TIME, "23:00") ?: "23:00"
        val stopTime = p.getString(KEY_STOP_TIME, "06:00") ?: "06:00"
        val days = parseDays(p.getString(KEY_DAYS, null))

        val next = computeNextTransition(startTime, stopTime, days, nowMillis) ?: return
        val intent = Intent(appContext, ScheduleAlarmReceiver::class.java).apply {
            action = ACTION_SCHEDULE_ALARM
            putExtra(EXTRA_TRIGGER, next.action)
        }
        val pendingIntent = PendingIntent.getBroadcast(
            appContext,
            ALARM_REQUEST_CODE,
            intent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        scheduleAlarmCompat(alarmManager, next.triggerAtMillis, pendingIntent)
    }

    private fun cancelExistingAlarm(context: Context, alarmManager: AlarmManager) {
        val intent = Intent(context, ScheduleAlarmReceiver::class.java).apply {
            action = ACTION_SCHEDULE_ALARM
        }
        val existing = PendingIntent.getBroadcast(
            context,
            ALARM_REQUEST_CODE,
            intent,
            PendingIntent.FLAG_NO_CREATE or PendingIntent.FLAG_IMMUTABLE,
        )
        if (existing != null) {
            alarmManager.cancel(existing)
            existing.cancel()
        }
    }

    private fun scheduleAlarmCompat(
        alarmManager: AlarmManager,
        triggerAtMillis: Long,
        pendingIntent: PendingIntent,
    ) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            if (alarmManager.canScheduleExactAlarms()) {
                try {
                    alarmManager.setExactAndAllowWhileIdle(
                        AlarmManager.RTC_WAKEUP,
                        triggerAtMillis,
                        pendingIntent,
                    )
                    return
                } catch (_: SecurityException) {
                    // Fall through to inexact Doze-safe alarm.
                }
            }
            alarmManager.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, triggerAtMillis, pendingIntent)
            return
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) {
            try {
                alarmManager.setExactAndAllowWhileIdle(
                    AlarmManager.RTC_WAKEUP,
                    triggerAtMillis,
                    pendingIntent,
                )
            } catch (_: SecurityException) {
                alarmManager.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, triggerAtMillis, pendingIntent)
            }
            return
        }
        alarmManager.setExact(AlarmManager.RTC_WAKEUP, triggerAtMillis, pendingIntent)
    }

    fun enqueueJob(context: Context, trigger: String) {
        val appContext = context.applicationContext
        val scheduler = appContext.getSystemService(Context.JOB_SCHEDULER_SERVICE) as? JobScheduler ?: return
        val extras = PersistableBundle().apply {
            putString(EXTRA_TRIGGER, trigger)
        }
        val builder = JobInfo.Builder(
            JOB_ID,
            ComponentName(appContext, ScheduleJobService::class.java),
        )
            .setExtras(extras)
            .setOverrideDeadline(0L)
            .setMinimumLatency(0L)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S && trigger == TRIGGER_START) {
            // Only request expedited if battery optimization or quota allows; fall back cleanly.
            try {
                builder.setExpedited(true)
            } catch (_: IllegalArgumentException) {
            }
        }
        try {
            scheduler.schedule(builder.build())
        } catch (_: Exception) {
            // If expedited quota is exceeded, reschedule as standard immediate job.
            val fallback = JobInfo.Builder(
                JOB_ID,
                ComponentName(appContext, ScheduleJobService::class.java),
            )
                .setExtras(extras)
                .setOverrideDeadline(0L)
                .setMinimumLatency(0L)
                .build()
            scheduler.schedule(fallback)
        }
    }

    fun executeScheduleTrigger(context: Context, trigger: String) {
        val appContext = context.applicationContext
        try {
            ensureLibgopeedStartedAndSync(appContext, trigger)
        } finally {
            val nextNow = if (trigger == TRIGGER_START || trigger == TRIGGER_STOP) {
                System.currentTimeMillis() + 15_000L
            } else {
                System.currentTimeMillis()
            }
            scheduleNext(appContext, nextNow)
        }
    }

    private fun ensureLibgopeedStartedAndSync(context: Context, trigger: String) {
        try {
            Libgopeed.syncSchedule(trigger)
            return
        } catch (_: Exception) {
            // Cold start path: Downloader is not initialized in this process yet.
        }
        val startCfg = resolveStartConfigJson(context)
        try {
            Libgopeed.start(startCfg)
            Libgopeed.syncSchedule(trigger)
        } catch (_: Exception) {
            // Never crash background receiver/job if storage or core init fails.
        }
    }

    private fun resolveStartConfigJson(context: Context): String {
        val saved = prefs(context).getString(KEY_START_CONFIG, null)
        if (!saved.isNullOrBlank()) {
            return saved
        }
        val fallback = JSONObject().apply {
            put("network", "unix")
            put("address", "${context.cacheDir.absolutePath}/gopeed.sock")
            put("storage", "bolt")
            put("storageDir", context.filesDir.absolutePath)
            put("tempDir", context.cacheDir.absolutePath)
            put("refreshInterval", 0)
        }
        return fallback.toString()
    }

    fun getAndroidStatus(context: Context): Map<String, Any> {
        val appContext = context.applicationContext
        val alarmManager = appContext.getSystemService(Context.ALARM_SERVICE) as? AlarmManager
        val powerManager = appContext.getSystemService(Context.POWER_SERVICE) as? PowerManager
        val canExact = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S && alarmManager != null) {
            alarmManager.canScheduleExactAlarms()
        } else {
            true
        }
        val ignoringBattery = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M && powerManager != null) {
            powerManager.isIgnoringBatteryOptimizations(appContext.packageName)
        } else {
            true
        }
        return mapOf(
            "canScheduleExactAlarms" to canExact,
            "ignoringBatteryOptimizations" to ignoringBattery,
            "sdkInt" to Build.VERSION.SDK_INT,
        )
    }

    fun openExactAlarmSettings(context: Context): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.S) return false
        val intent = Intent(Settings.ACTION_REQUEST_SCHEDULE_EXACT_ALARM).apply {
            data = Uri.parse("package:${context.packageName}")
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        return startActivitySafe(context, intent)
    }

    fun openBatteryOptimizationSettings(context: Context): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.M) return false
        val intent = Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        return startActivitySafe(context, intent)
    }

    private fun startActivitySafe(context: Context, intent: Intent): Boolean {
        return try {
            context.startActivity(intent)
            true
        } catch (_: Exception) {
            false
        }
    }

    fun computeNextTransition(
        startTime: String,
        stopTime: String,
        days: Set<Int>,
        nowMillis: Long,
    ): ScheduleTransition? {
        val start = parseClock(startTime) ?: return null
        val stop = parseClock(stopTime) ?: return null
        if (start.first == stop.first && start.second == stop.second) {
            return null
        }
        val startMinutes = start.first * 60 + start.second
        val stopMinutes = stop.first * 60 + stop.second
        val overnight = stopMinutes < startMinutes

        var earliestMillis: Long? = null
        var earliestAction: String? = null

        val baseCal = Calendar.getInstance().apply {
            timeInMillis = nowMillis
            set(Calendar.HOUR_OF_DAY, 0)
            set(Calendar.MINUTE, 0)
            set(Calendar.SECOND, 0)
            set(Calendar.MILLISECOND, 0)
        }

        for (offset in -1..8) {
            val anchor = (baseCal.clone() as Calendar).apply { add(Calendar.DAY_OF_YEAR, offset) }
            // Calendar.SUNDAY == 1 .. Calendar.SATURDAY == 7 -> 0..6
            val weekday = anchor.get(Calendar.DAY_OF_WEEK) - 1
            if (days.isNotEmpty() && !days.contains(weekday)) {
                continue
            }
            val winStart = (anchor.clone() as Calendar).apply {
                set(Calendar.HOUR_OF_DAY, start.first)
                set(Calendar.MINUTE, start.second)
            }.timeInMillis

            val winEnd = (anchor.clone() as Calendar).apply {
                if (overnight) add(Calendar.DAY_OF_YEAR, 1)
                set(Calendar.HOUR_OF_DAY, stop.first)
                set(Calendar.MINUTE, stop.second)
            }.timeInMillis

            if (winStart > nowMillis && (earliestMillis == null || winStart < earliestMillis)) {
                earliestMillis = winStart
                earliestAction = TRIGGER_START
            }
            if (winEnd > nowMillis && (earliestMillis == null || winEnd < earliestMillis)) {
                earliestMillis = winEnd
                earliestAction = TRIGGER_STOP
            }
        }

        return if (earliestMillis != null && earliestAction != null) {
            ScheduleTransition(earliestMillis, earliestAction)
        } else {
            null
        }
    }

    private fun parseClock(value: String): Pair<Int, Int>? {
        val parts = value.trim().split(":")
        if (parts.size != 2) return null
        val h = parts[0].toIntOrNull() ?: return null
        val m = parts[1].toIntOrNull() ?: return null
        if (h !in 0..23 || m !in 0..59) return null
        return h to m
    }

    private fun parseDays(raw: String?): Set<Int> {
        if (raw.isNullOrBlank()) return emptySet()
        return try {
            val arr = JSONArray(raw)
            val result = mutableSetOf<Int>()
            for (i in 0 until arr.length()) {
                val day = arr.optInt(i, -1)
                if (day in 0..6) result.add(day)
            }
            result
        } catch (_: Exception) {
            emptySet()
        }
    }

    private fun prefs(context: Context) =
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
}
