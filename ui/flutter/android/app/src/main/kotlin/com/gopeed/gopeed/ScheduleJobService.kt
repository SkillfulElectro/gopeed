package com.gopeed.gopeed

import android.app.job.JobParameters
import android.app.job.JobService

class ScheduleJobService : JobService() {
    @Volatile
    private var cancelled = false

    override fun onStartJob(params: JobParameters?): Boolean {
        cancelled = false
        val trigger = params?.extras?.getString(DownloadScheduleManager.EXTRA_TRIGGER)
            ?: DownloadScheduleManager.TRIGGER_RECONCILE
        val appContext = applicationContext
        DownloadScheduleManager.runAsync {
            try {
                if (!cancelled) {
                    DownloadScheduleManager.executeScheduleTrigger(appContext, trigger)
                }
            } finally {
                jobFinished(params, false)
            }
        }
        return true
    }

    override fun onStopJob(params: JobParameters?): Boolean {
        cancelled = true
        return false
    }
}
