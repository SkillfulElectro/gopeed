import 'package:flutter/material.dart' show TimeOfDay;
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:gopeed/api/model/downloader_config.dart';
import 'package:gopeed/app/application/android_download_schedule.dart';
import 'package:gopeed/features/settings/presentation/widgets/download_schedule_setting.dart';
import 'package:gopeed/l10n/l10n.dart';
import 'package:gopeed/shared/theme/app_component_themes.dart';
import 'package:gopeed/shared/theme/app_theme.dart';
import 'package:gopeed/shared/widgets/app_toast.dart';
import 'package:shadcn_flutter/shadcn_flutter.dart' as shad;

void main() {
  Widget wrap(Widget child) {
    return shad.ShadcnApp(
      theme: AppTheme.light(),
      materialTheme: AppTheme.materialLight(),
      locale: const Locale('en'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
      home: AppComponentThemes(
        child: Padding(padding: const EdgeInsets.all(16), child: child),
      ),
    );
  }

  testWidgets('toggling enable reveals schedule controls and next day overnight indicator', (tester) async {
    var current = ScheduleConfig(enable: false, startTime: '23:00', stopTime: '06:00');
    await tester.pumpWidget(
      wrap(
        StatefulBuilder(
          builder: (context, setState) => DownloadScheduleSection(
            schedule: current,
            isAndroidOverride: false,
            onChanged: (next) => setState(() => current = next),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('download-schedule-start-time-button')), findsNothing);
    await tester.tap(find.byKey(const ValueKey('download-schedule-enable-switch')));
    await tester.pumpAndSettle();

    expect(current.enable, isTrue);
    expect(find.byKey(const ValueKey('download-schedule-start-time-button')), findsOneWidget);
    expect(find.byKey(const ValueKey('download-schedule-stop-time-button')), findsOneWidget);
    expect(find.textContaining('next day'), findsWidgets);
  });

  testWidgets('rejects selecting equal start and stop times', (tester) async {
    ScheduleConfig? updated;
    await tester.pumpWidget(
      wrap(
        DownloadScheduleSection(
          schedule: ScheduleConfig(enable: true, startTime: '09:00', stopTime: '17:00'),
          isAndroidOverride: false,
          pickTime: (_, _) async => const TimeOfDay(hour: 9, minute: 0),
          onChanged: (next) => updated = next,
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const ValueKey('download-schedule-stop-time-button')));
    await tester.pump();

    expect(updated, isNull);
    expect(find.byType(AppToastContent), findsOneWidget);
    expect(find.text('Start time and stop time cannot be the same.'), findsOneWidget);
  });

  testWidgets('allows toggling active weekdays but keeps at least one day selected', (tester) async {
    var current = ScheduleConfig(enable: true, startTime: '23:00', stopTime: '06:00', days: [1, 2]);
    await tester.pumpWidget(
      wrap(
        StatefulBuilder(
          builder: (context, setState) => DownloadScheduleSection(
            schedule: current,
            isAndroidOverride: false,
            onChanged: (next) => setState(() => current = next),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.byKey(const ValueKey('download-schedule-day-2')));
    await tester.pumpAndSettle();
    expect(current.days, [1]);

    await tester.tap(find.byKey(const ValueKey('download-schedule-day-1')));
    await tester.pumpAndSettle();
    expect(current.days, [1]);
  });

  testWidgets('shows Android reliability actions when exact alarm or battery optimization needs attention', (
    tester,
  ) async {
    var openedExact = false;
    var openedBattery = false;
    await tester.pumpWidget(
      wrap(
        DownloadScheduleSection(
          schedule: ScheduleConfig(enable: true, startTime: '23:00', stopTime: '06:00'),
          isAndroidOverride: true,
          loadAndroidStatus: () async =>
              const AndroidScheduleStatus(canScheduleExactAlarms: false, ignoringBatteryOptimizations: false, sdkInt: 34),
          onOpenExactAlarmSettings: () async => openedExact = true,
          onOpenBatteryOptimizationSettings: () async => openedBattery = true,
          onChanged: (_) {},
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('download-schedule-android-notice')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('download-schedule-exact-alarm-button')));
    await tester.tap(find.byKey(const ValueKey('download-schedule-battery-button')));
    await tester.pumpAndSettle();

    expect(openedExact, isTrue);
    expect(openedBattery, isTrue);
  });
}
