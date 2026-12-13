package com.gopeed.gopeed

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder

/**
 * Foreground service used when a scheduled download window opens in the background.
 * Keeps the Android process alive under Doze/background restrictions while Libgopeed
 * runs scheduled downloads, and stops when the stop window fires or scheduling is disabled.
 */
class ScheduleDownloadService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            stopSelf()
            return START_NOT_STICKY
        }

        val trigger = intent?.getStringExtra(DownloadScheduleManager.EXTRA_TRIGGER)
            ?: DownloadScheduleManager.TRIGGER_START

        promoteToForeground()

        val appContext = applicationContext
        DownloadScheduleManager.runAsync {
            DownloadScheduleManager.executeScheduleTrigger(appContext, trigger)
        }

        return START_NOT_STICKY
    }

    override fun onTimeout(startId: Int, fgsType: Int) {
        // Android 15+ enforces a 6-hour limit on dataSync foreground services.
        // Stop cleanly to avoid RemoteServiceException.
        stopSelf()
    }

    private fun promoteToForeground() {
        ensureNotificationChannel()
        val notification = buildNotification()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            startForeground(
                NOTIFICATION_ID,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC,
            )
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun ensureNotificationChannel() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val manager = getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager ?: return
        if (manager.getNotificationChannel(CHANNEL_ID) != null) return
        val channel = NotificationChannel(
            CHANNEL_ID,
            "Scheduled Downloads",
            NotificationManager.IMPORTANCE_LOW,
        ).apply {
            setShowBadge(false)
        }
        manager.createNotificationChannel(channel)
    }

    private fun buildNotification(): Notification {
        val launchIntent = packageManager.getLaunchIntentForPackage(packageName)?.apply {
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP
        }
        val contentIntent = launchIntent?.let {
            PendingIntent.getActivity(
                this,
                0,
                it,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
        }

        val builder = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Notification.Builder(this, CHANNEL_ID)
        } else {
            @Suppress("DEPRECATION")
            Notification.Builder(this)
        }

        builder
            .setContentTitle("Gopeed")
            .setContentText("Scheduled downloads active")
            .setSmallIcon(applicationInfo.icon)
            .setOngoing(true)

        if (contentIntent != null) {
            builder.setContentIntent(contentIntent)
        }

        return builder.build()
    }

    companion object {
        private const val CHANNEL_ID = "gopeed_schedule_service"
        private const val NOTIFICATION_ID = 4203
        private const val ACTION_START = "com.gopeed.gopeed.ACTION_START_SCHEDULE_SERVICE"
        private const val ACTION_STOP = "com.gopeed.gopeed.ACTION_STOP_SCHEDULE_SERVICE"

        fun start(context: Context, trigger: String) {
            val appContext = context.applicationContext
            val intent = Intent(appContext, ScheduleDownloadService::class.java).apply {
                action = ACTION_START
                putExtra(DownloadScheduleManager.EXTRA_TRIGGER, trigger)
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                appContext.startForegroundService(intent)
            } else {
                appContext.startService(intent)
            }
        }

        fun stop(context: Context) {
            val appContext = context.applicationContext
            appContext.stopService(Intent(appContext, ScheduleDownloadService::class.java))
        }
    }
}
