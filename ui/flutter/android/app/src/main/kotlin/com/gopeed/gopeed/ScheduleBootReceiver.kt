package com.gopeed.gopeed

import android.app.AlarmManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

class ScheduleBootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val action = intent?.action ?: return
        val appContext = context.applicationContext

        when (action) {
            Intent.ACTION_BOOT_COMPLETED,
            Intent.ACTION_MY_PACKAGE_REPLACED,
            AlarmManager.ACTION_SCHEDULE_EXACT_ALARM_PERMISSION_STATE_CHANGED,
            -> {
                // Only reschedule alarms here; never start a dataSync foreground service from
                // BOOT_COMPLETED (forbidden on Android 15+).
                DownloadScheduleManager.scheduleNext(appContext)
            }
            Intent.ACTION_TIME_CHANGED,
            Intent.ACTION_TIMEZONE_CHANGED,
            -> {
                DownloadScheduleManager.scheduleNext(appContext)
                if (DownloadScheduleManager.isEnabled(appContext)) {
                    DownloadScheduleManager.enqueueJob(
                        appContext,
                        DownloadScheduleManager.TRIGGER_RECONCILE,
                    )
                }
            }
        }
    }
}
