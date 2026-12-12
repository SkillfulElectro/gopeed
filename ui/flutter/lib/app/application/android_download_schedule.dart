import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import '../../api/model/downloader_config.dart';

class AndroidScheduleStatus {
  const AndroidScheduleStatus({
    required this.canScheduleExactAlarms,
    required this.ignoringBatteryOptimizations,
    required this.sdkInt,
  });

  const AndroidScheduleStatus.supported()
    : canScheduleExactAlarms = true,
      ignoringBatteryOptimizations = true,
      sdkInt = 0;

  final bool canScheduleExactAlarms;
  final bool ignoringBatteryOptimizations;
  final int sdkInt;
}

class AndroidDownloadSchedule {
  const AndroidDownloadSchedule._();

  static const MethodChannel _channel = MethodChannel('gopeed/schedule');

  static bool get isSupported => !kIsWeb && defaultTargetPlatform == TargetPlatform.android;

  static Future<void> syncConfig(ScheduleConfig schedule) async {
    if (!isSupported) return;
    try {
      await _channel.invokeMethod<void>('syncConfig', <String, dynamic>{
        'enable': schedule.enable,
        'startTime': schedule.startTime,
        'stopTime': schedule.stopTime,
        'days': schedule.days,
      });
    } on MissingPluginException {
      // Ignore in widget tests or when platform channel is unbound.
    } on PlatformException {
      // Avoid blocking settings save if native alarm sync fails.
    }
  }

  static Future<AndroidScheduleStatus> getAndroidStatus() async {
    if (!isSupported) return const AndroidScheduleStatus.supported();
    try {
      final raw = await _channel.invokeMapMethod<String, dynamic>('getAndroidStatus');
      if (raw == null) return const AndroidScheduleStatus.supported();
      return AndroidScheduleStatus(
        canScheduleExactAlarms: raw['canScheduleExactAlarms'] as bool? ?? true,
        ignoringBatteryOptimizations: raw['ignoringBatteryOptimizations'] as bool? ?? true,
        sdkInt: (raw['sdkInt'] as num?)?.toInt() ?? 0,
      );
    } on MissingPluginException {
      return const AndroidScheduleStatus.supported();
    } on PlatformException {
      return const AndroidScheduleStatus.supported();
    }
  }

  static Future<void> openExactAlarmSettings() async {
    if (!isSupported) return;
    try {
      await _channel.invokeMethod<bool>('openExactAlarmSettings');
    } on MissingPluginException {
      // No-op in tests.
    } on PlatformException {
      // No-op when system intent cannot open.
    }
  }

  static Future<void> openBatteryOptimizationSettings() async {
    if (!isSupported) return;
    try {
      await _channel.invokeMethod<bool>('openBatteryOptimizationSettings');
    } on MissingPluginException {
      // No-op in tests.
    } on PlatformException {
      // No-op when system intent cannot open.
    }
  }
}
