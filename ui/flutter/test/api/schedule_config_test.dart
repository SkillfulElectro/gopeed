import 'package:flutter_test/flutter_test.dart';
import 'package:gopeed/api/model/downloader_config.dart';

void main() {
  test('legacy config without schedule defaults cleanly and disabled', () {
    final decoded = DownloaderConfig.fromJson(const {'downloadDir': '/downloads', 'maxRunning': 3});
    expect(decoded.schedule.enable, isFalse);
    expect(decoded.schedule.startTime, '23:00');
    expect(decoded.schedule.stopTime, '06:00');
    expect(decoded.schedule.days, [0, 1, 2, 3, 4, 5, 6]);
  });

  test('schedule config round-trips and normalizes times and days', () {
    final config = DownloaderConfig()
      ..schedule = ScheduleConfig(
        enable: true,
        startTime: '9:05',
        stopTime: '17:30',
        days: [5, 1, 5, 9, -1],
      );
    final decoded = DownloaderConfig.fromJson(config.toJson());
    expect(decoded.schedule.enable, isTrue);
    expect(decoded.schedule.startTime, '09:05');
    expect(decoded.schedule.stopTime, '17:30');
    expect(decoded.schedule.days, [1, 5]);
    expect(decoded.schedule.isOvernight, isFalse);
    expect(decoded.schedule.isValidWindow, isTrue);
  });

  test('rejects equal start and stop times', () {
    expect(isValidScheduleWindow('08:00', '08:00'), isFalse);
    expect(isValidScheduleWindow('25:00', '08:00'), isFalse);
    expect(isValidScheduleWindow('23:00', '06:00'), isTrue);
    expect(isOvernightSchedule('23:00', '06:00'), isTrue);
  });

  test('evaluates daytime window boundaries and weekday filters', () {
    // 2026-01-05 is Monday (weekday == 1 -> schedule day 1)
    expect(
      isWithinScheduleWindow(
        now: DateTime(2026, 1, 5, 8, 59),
        enable: true,
        startTime: '09:00',
        stopTime: '17:00',
        days: const [1],
      ),
      isFalse,
    );
    expect(
      isWithinScheduleWindow(
        now: DateTime(2026, 1, 5, 9, 0),
        enable: true,
        startTime: '09:00',
        stopTime: '17:00',
        days: const [1],
      ),
      isTrue,
    );
    expect(
      isWithinScheduleWindow(
        now: DateTime(2026, 1, 5, 17, 0),
        enable: true,
        startTime: '09:00',
        stopTime: '17:00',
        days: const [1],
      ),
      isFalse,
    );
    expect(
      isWithinScheduleWindow(
        now: DateTime(2026, 1, 6, 12, 0), // Tuesday
        enable: true,
        startTime: '09:00',
        stopTime: '17:00',
        days: const [1],
      ),
      isFalse,
    );
  });

  test('evaluates overnight window with previous-day weekday spillover', () {
    // Friday = 5 (2026-01-09), Saturday = 6 (2026-01-10)
    const days = [5];
    expect(
      isWithinScheduleWindow(
        now: DateTime(2026, 1, 9, 23, 0),
        enable: true,
        startTime: '23:00',
        stopTime: '06:00',
        days: days,
      ),
      isTrue,
    );
    expect(
      isWithinScheduleWindow(
        now: DateTime(2026, 1, 10, 5, 59),
        enable: true,
        startTime: '23:00',
        stopTime: '06:00',
        days: days,
      ),
      isTrue,
    );
    expect(
      isWithinScheduleWindow(
        now: DateTime(2026, 1, 10, 6, 0),
        enable: true,
        startTime: '23:00',
        stopTime: '06:00',
        days: days,
      ),
      isFalse,
    );
    expect(
      isWithinScheduleWindow(
        now: DateTime(2026, 1, 10, 23, 30),
        enable: true,
        startTime: '23:00',
        stopTime: '06:00',
        days: days,
      ),
      isFalse,
    );
  });
}
