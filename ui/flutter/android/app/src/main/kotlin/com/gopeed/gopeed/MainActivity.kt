package com.gopeed.gopeed

import com.gopeed.libgopeed.Libgopeed
import com.gopeed.libgopeed.InvokeResultListener
import com.gopeed.libgopeed.TaskEventListener
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel
import io.flutter.plugin.common.StandardMethodCodec

class MainActivity : FlutterActivity() {
    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)

        val taskQueue =
            flutterEngine.dartExecutor.binaryMessenger.makeBackgroundTaskQueue()
        val libgopeedChannel = MethodChannel(
            flutterEngine.dartExecutor.binaryMessenger,
            LIBGOPEED_CHANNEL,
            StandardMethodCodec.INSTANCE,
            taskQueue,
        )
        libgopeedChannel.setMethodCallHandler { call, result ->
            when (call.method) {
                "start" -> {
                    try {
                        val cfg = call.argument<String>("cfg")
                        DownloadScheduleManager.saveStartConfig(applicationContext, cfg)
                        result.success(Libgopeed.start(cfg))
                    } catch (error: Exception) {
                        result.error("ERROR", error.message, null)
                    }
                }
                "stop" -> {
                    Libgopeed.stop()
                    result.success(null)
                }
                "getApiServerState" -> result.success(Libgopeed.getAPIServerState())
                "startApiServer" -> result.success(Libgopeed.startAPIServer())
                "stopApiServer" -> result.success(Libgopeed.stopAPIServer())
                "restartApiServer" -> result.success(Libgopeed.restartAPIServer())
                "invoke" -> {
                    try {
                        Libgopeed.invokeAsync(
                            call.argument<String>("method") ?: "",
                            call.argument<String>("path") ?: "",
                            call.argument<String>("query") ?: "",
                            call.argument<String>("body") ?: "",
                            call.argument<Number>("requestID")?.toLong() ?: 0L,
                            object : InvokeResultListener {
                                override fun onResult(requestID: Long, success: Boolean, payload: String?) {
                                    runOnUiThread {
                                        if (success) {
                                            result.success(payload ?: "")
                                        } else {
                                            result.error("ERROR", payload ?: "InvokeAsync failed", null)
                                        }
                                    }
                                }
                            },
                        )
                    } catch (error: Exception) {
                        result.error("ERROR", error.message, null)
                    }
                }
                "subscribeTaskEvents" -> {
                    val mask = call.argument<Number>("mask")?.toLong() ?: 0L
                    if (mask == 0L) {
                        Libgopeed.subscribeTaskEvents(0L, null)
                    } else {
                        Libgopeed.subscribeTaskEvents(
                            mask,
                            object : TaskEventListener {
                                override fun onTaskEvent(payload: String?) {
                                    runOnUiThread {
                                        libgopeedChannel.invokeMethod("taskEvent", payload ?: "")
                                    }
                                }
                            },
                        )
                    }
                    result.success(null)
                }
                else -> result.notImplemented()
            }
        }

        val scheduleChannel = MethodChannel(
            flutterEngine.dartExecutor.binaryMessenger,
            SCHEDULE_CHANNEL,
        )
        scheduleChannel.setMethodCallHandler { call, result ->
            when (call.method) {
                "syncConfig" -> {
                    val enable = call.argument<Boolean>("enable") ?: false
                    val startTime = call.argument<String>("startTime") ?: "23:00"
                    val stopTime = call.argument<String>("stopTime") ?: "06:00"
                    val days = (call.argument<List<Number>>("days") ?: emptyList()).map { it.toInt() }
                    DownloadScheduleManager.saveScheduleConfig(
                        applicationContext,
                        enable = enable,
                        startTime = startTime,
                        stopTime = stopTime,
                        days = days,
                    )
                    result.success(null)
                }
                "getAndroidStatus" -> {
                    result.success(DownloadScheduleManager.getAndroidStatus(applicationContext))
                }
                "openExactAlarmSettings" -> {
                    result.success(DownloadScheduleManager.openExactAlarmSettings(this))
                }
                "openBatteryOptimizationSettings" -> {
                    result.success(DownloadScheduleManager.openBatteryOptimizationSettings(this))
                }
                else -> result.notImplemented()
            }
        }
    }

    private companion object {
        const val LIBGOPEED_CHANNEL = "gopeed.com/libgopeed"
        const val SCHEDULE_CHANNEL = "gopeed/schedule"
    }
}
