package com.gopeed.gopeed

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.PowerManager

class ScheduleAlarmReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        if (intent?.action != DownloadScheduleManager.ACTION_SCHEDULE_ALARM) return
        val appContext = context.applicationContext
        val trigger = intent.getStringExtra(DownloadScheduleManager.EXTRA_TRIGGER)
            ?: DownloadScheduleManager.TRIGGER_RECONCILE

        val pendingResult = goAsync()
        val powerManager = appContext.getSystemService(Context.POWER_SERVICE) as? PowerManager
        val wakeLock = powerManager?.newWakeLock(
            PowerManager.PARTIAL_WAKE_LOCK,
            "gopeed:schedule_alarm",
        )?.apply {
            setReferenceCounted(false)
            acquire(15_000L)
        }

        DownloadScheduleManager.runAsync {
            try {
                DownloadScheduleManager.executeScheduleTrigger(appContext, trigger)
                if (trigger == DownloadScheduleManager.TRIGGER_START) {
                    DownloadScheduleManager.enqueueJob(appContext, trigger)
                }
            } finally {
                try {
                    if (wakeLock?.isHeld == true) {
                        wakeLock.release()
                    }
                } catch (_: Exception) {
                }
                pendingResult.finish()
            }
        }
    }
}
