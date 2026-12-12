import 'dart:async';

import 'package:flutter/material.dart' show Icons, MaterialLocalizations, TimeOfDay, showTimePicker;
import 'package:flutter/widgets.dart';
import 'package:shadcn_flutter/shadcn_flutter.dart' as shad;

import '../../../../api/model/downloader_config.dart';
import '../../../../app/application/android_download_schedule.dart';
import '../../../../l10n/l10n.dart';
import '../../../../shared/theme/app_design_tokens.dart';
import '../../../../shared/theme/app_palette.dart';
import '../../../../shared/widgets/app_toast.dart';
import 'settings_item.dart';

typedef ScheduleTimePicker = Future<TimeOfDay?> Function(BuildContext context, TimeOfDay initialTime);

class DownloadScheduleSection extends StatefulWidget {
  const DownloadScheduleSection({
    super.key,
    required this.schedule,
    required this.onChanged,
    this.isAndroidOverride,
    this.loadAndroidStatus,
    this.onOpenExactAlarmSettings,
    this.onOpenBatteryOptimizationSettings,
    this.pickTime,
  });

  final ScheduleConfig schedule;
  final ValueChanged<ScheduleConfig> onChanged;
  final bool? isAndroidOverride;
  final Future<AndroidScheduleStatus> Function()? loadAndroidStatus;
  final Future<void> Function()? onOpenExactAlarmSettings;
  final Future<void> Function()? onOpenBatteryOptimizationSettings;
  final ScheduleTimePicker? pickTime;

  @override
  State<DownloadScheduleSection> createState() => _DownloadScheduleSectionState();
}

class _DownloadScheduleSectionState extends State<DownloadScheduleSection> with WidgetsBindingObserver {
  AndroidScheduleStatus _androidStatus = const AndroidScheduleStatus.supported();
  bool _loadingStatus = false;

  bool get _isAndroid => widget.isAndroidOverride ?? AndroidDownloadSchedule.isSupported;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    unawaited(_refreshAndroidStatus());
  }

  @override
  void didUpdateWidget(covariant DownloadScheduleSection oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.schedule.enable != widget.schedule.enable || oldWidget.isAndroidOverride != widget.isAndroidOverride) {
      unawaited(_refreshAndroidStatus());
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      unawaited(_refreshAndroidStatus());
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  Future<void> _refreshAndroidStatus() async {
    if (!_isAndroid || !widget.schedule.enable || _loadingStatus) return;
    _loadingStatus = true;
    try {
      final loader = widget.loadAndroidStatus ?? AndroidDownloadSchedule.getAndroidStatus;
      final status = await loader();
      if (!mounted) return;
      setState(() => _androidStatus = status);
    } finally {
      _loadingStatus = false;
    }
  }

  TimeOfDay _parseTimeOfDay(String raw, TimeOfDay fallback) {
    final minutes = parseScheduleClockMinutes(raw);
    if (minutes == null) return fallback;
    return TimeOfDay(hour: minutes ~/ 60, minute: minutes % 60);
  }

  String _formatLocalizedTime(BuildContext context, TimeOfDay time) {
    final materialL10n = MaterialLocalizations.maybeOf(context);
    if (materialL10n != null) {
      final always24h = MediaQuery.maybeAlwaysUse24HourFormatOf(context) ?? false;
      return materialL10n.formatTimeOfDay(time, alwaysUse24HourFormat: always24h);
    }
    return formatScheduleClock24h(time.hour, time.minute);
  }

  Future<void> _pickScheduleTime({required bool isStart}) async {
    final initial = isStart
        ? _parseTimeOfDay(widget.schedule.startTime, const TimeOfDay(hour: 23, minute: 0))
        : _parseTimeOfDay(widget.schedule.stopTime, const TimeOfDay(hour: 6, minute: 0));
    final picker = widget.pickTime ?? ((ctx, time) => showTimePicker(context: ctx, initialTime: time));
    final picked = await picker(context, initial);
    if (picked == null || !mounted) return;

    final formatted = formatScheduleClock24h(picked.hour, picked.minute);
    final candidateStart = isStart ? formatted : widget.schedule.startTime;
    final candidateStop = isStart ? widget.schedule.stopTime : formatted;

    if (!isValidScheduleWindow(candidateStart, candidateStop)) {
      showAppToast(context, context.l10n.downloadScheduleSameTimeError, type: AppToastType.error);
      return;
    }

    final next = widget.schedule.copy()
      ..startTime = candidateStart
      ..stopTime = candidateStop
      ..normalize();
    widget.onChanged(next);
  }

  void _toggleDay(int day) {
    final current = Set<int>.from(widget.schedule.days);
    if (current.contains(day)) {
      if (current.length <= 1) {
        return;
      }
      current.remove(day);
    } else {
      current.add(day);
    }
    final next = widget.schedule.copy()
      ..days = (current.toList()..sort())
      ..normalize();
    widget.onChanged(next);
  }

  String _weekdayLabel(AppLocalizations l10n, int day) {
    return switch (day) {
      0 => l10n.downloadScheduleDaySun,
      1 => l10n.downloadScheduleDayMon,
      2 => l10n.downloadScheduleDayTue,
      3 => l10n.downloadScheduleDayWed,
      4 => l10n.downloadScheduleDayThu,
      5 => l10n.downloadScheduleDayFri,
      6 => l10n.downloadScheduleDaySat,
      _ => '',
    };
  }

  Future<void> _openExactAlarmSettings() async {
    final handler = widget.onOpenExactAlarmSettings ?? AndroidDownloadSchedule.openExactAlarmSettings;
    await handler();
    await _refreshAndroidStatus();
  }

  Future<void> _openBatteryOptimizationSettings() async {
    final handler =
        widget.onOpenBatteryOptimizationSettings ?? AndroidDownloadSchedule.openBatteryOptimizationSettings;
    await handler();
    await _refreshAndroidStatus();
  }

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    final schedule = widget.schedule.copy()..normalize();
    final startTod = _parseTimeOfDay(schedule.startTime, const TimeOfDay(hour: 23, minute: 0));
    final stopTod = _parseTimeOfDay(schedule.stopTime, const TimeOfDay(hour: 6, minute: 0));
    final startDisplay = _formatLocalizedTime(context, startTod);
    final stopDisplay = _formatLocalizedTime(context, stopTod);
    final stopLabel = schedule.isOvernight ? '$stopDisplay (${context.l10n.downloadScheduleNextDay})' : stopDisplay;
    final needsExactAlarm = _isAndroid && schedule.enable && !_androidStatus.canScheduleExactAlarms;
    final needsBatteryOpt = _isAndroid && schedule.enable && !_androidStatus.ignoringBatteryOptimizations;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SettingsItem(
          title: context.l10n.downloadScheduleEnable,
          subtitle: context.l10n.downloadScheduleDescription,
          child: shad.Switch(
            key: const ValueKey('download-schedule-enable-switch'),
            value: schedule.enable,
            onChanged: (value) {
              final next = schedule.copy()
                ..enable = value
                ..normalize();
              widget.onChanged(next);
            },
          ),
        ),
        if (schedule.enable) ...[
          Container(height: 1, margin: const EdgeInsets.symmetric(vertical: 12), color: palette.border),
          SettingsItem(
            title: context.l10n.downloadScheduleStartTime,
            child: shad.SecondaryButton(
              key: const ValueKey('download-schedule-start-time-button'),
              onPressed: () => unawaited(_pickScheduleTime(isStart: true)),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(Icons.schedule_outlined, size: 15, color: palette.textSecondary),
                  const SizedBox(width: 6),
                  Text(startDisplay),
                ],
              ),
            ),
          ),
          Container(height: 1, margin: const EdgeInsets.symmetric(vertical: 12), color: palette.border),
          SettingsItem(
            title: context.l10n.downloadScheduleStopTime,
            child: shad.SecondaryButton(
              key: const ValueKey('download-schedule-stop-time-button'),
              onPressed: () => unawaited(_pickScheduleTime(isStart: false)),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Icon(Icons.pause_circle_outline, size: 15, color: palette.textSecondary),
                  const SizedBox(width: 6),
                  Text(stopLabel),
                ],
              ),
            ),
          ),
          Container(height: 1, margin: const EdgeInsets.symmetric(vertical: 12), color: palette.border),
          SettingsItem(
            title: context.l10n.downloadScheduleDays,
            stacked: true,
            child: Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                for (final day in ScheduleConfig.allDays)
                  _ScheduleDayChip(
                    key: ValueKey('download-schedule-day-$day'),
                    label: _weekdayLabel(context.l10n, day),
                    selected: schedule.days.contains(day),
                    onTap: () => _toggleDay(day),
                  ),
              ],
            ),
          ),
          const SizedBox(height: 10),
          Text(
            key: const ValueKey('download-schedule-summary'),
            context.l10n.downloadScheduleWindowSummary(startDisplay, stopLabel),
            style: TextStyle(color: palette.textSecondary, fontSize: 12, height: 1.35),
          ),
          if (needsExactAlarm || needsBatteryOpt) ...[
            const SizedBox(height: 12),
            Container(
              key: const ValueKey('download-schedule-android-notice'),
              width: double.infinity,
              padding: const EdgeInsets.all(12),
              decoration: BoxDecoration(
                color: palette.surfaceSoft,
                borderRadius: BorderRadius.circular(AppDesignTokens.controlRadius),
                border: Border.all(color: palette.border),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Icon(Icons.info_outline, size: 16, color: palette.textSecondary),
                      const SizedBox(width: 8),
                      Expanded(
                        child: Text(
                          context.l10n.downloadScheduleAndroidReliabilityHint,
                          style: TextStyle(color: palette.textSecondary, fontSize: 12, height: 1.35),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 10),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: [
                      if (needsExactAlarm)
                        shad.SecondaryButton(
                          key: const ValueKey('download-schedule-exact-alarm-button'),
                          onPressed: () => unawaited(_openExactAlarmSettings()),
                          child: Text(context.l10n.downloadScheduleGrantExactAlarm),
                        ),
                      if (needsBatteryOpt)
                        shad.SecondaryButton(
                          key: const ValueKey('download-schedule-battery-button'),
                          onPressed: () => unawaited(_openBatteryOptimizationSettings()),
                          child: Text(context.l10n.downloadScheduleIgnoreBatteryOptimization),
                        ),
                    ],
                  ),
                ],
              ),
            ),
          ],
        ],
      ],
    );
  }
}

class _ScheduleDayChip extends StatelessWidget {
  const _ScheduleDayChip({super.key, required this.label, required this.selected, required this.onTap});

  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final palette = AppPalette.of(context);
    return shad.Clickable(
      onPressed: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
        decoration: BoxDecoration(
          color: selected ? palette.brandSoft : palette.surfaceSoft,
          borderRadius: BorderRadius.circular(AppDesignTokens.controlRadius),
          border: Border.all(color: selected ? palette.brand : palette.border),
        ),
        child: Text(
          label,
          style: TextStyle(
            color: selected ? palette.textPrimary : palette.textSecondary,
            fontSize: 12,
            fontWeight: selected ? FontWeight.w700 : FontWeight.w500,
          ),
        ),
      ),
    );
  }
}
