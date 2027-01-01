import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

void main() {
  final runner = File('windows/runner/flutter_window.cpp').readAsStringSync();
  final main = File('windows/runner/main.cpp').readAsStringSync();
  final login = File('windows/runner/login_startup.h').readAsStringSync();

  test('Installer registers the installed copy once for the original user', () {
    final installer = File('windows/LifeOS.iss').readAsStringSync();
    expect(
      installer,
      contains('ValueName: "Executable"; ValueData: "{app}\\LifeOS.exe"'),
    );
    expect(
      installer,
      contains(
        '--register-startup"; WorkingDir: "{app}"; Flags: waituntilterminated runasoriginaluser',
      ),
    );
    expect(
      main,
      contains(
        'if (!probe && !secondary && !startup) login_startup::Initialize()',
      ),
    );
    expect(login, contains('_wcsicmp(installed, Executable().c_str()) != 0'));
    expect(login, contains('legacy + L" --startup"'));
    expect(login, contains('status == ERROR_SUCCESS && choice == 0'));
    expect(login, contains('current == ERROR_FILE_NOT_FOUND'));
  });

  test('Installer checks a frame before committing without touching startup registration', () {
    final installer = File('windows/LifeOS.iss').readAsStringSync();
    final window = File('windows/runner/flutter_window.cpp').readAsStringSync();
    expect(installer, contains('AfterInstall: CheckDesktopBoot'));
    expect(installer, contains('Code <> 73'));
    expect(installer, contains('BootFailed := True'));
    expect(main, contains('ExitProcess(74)'));
    expect(window, contains('ExitProcess(73)'));
    final probe = window.indexOf('ExitProcess(73)');
    expect(probe, greaterThan(window.indexOf('SetNextFrameCallback')));
    expect(probe, lessThan(window.indexOf('const bool tray_ready')));
  });

  test(
    'Sign-in respects both policies and leaves Windows approval untouched',
    () {
      final registration = login.indexOf(
        'RegSetKeyValueW(HKEY_CURRENT_USER, kRun',
      );
      expect(registration, greaterThan(0));
      final checks = login.substring(
        login.indexOf('inline void Initialize()'),
        registration,
      );
      for (final check in [
        '!PolicyAllows(HKEY_LOCAL_MACHINE)',
        '!PolicyAllows(HKEY_CURRENT_USER)',
        '!WindowsAllows()',
      ]) {
        expect(checks, contains(check));
      }
      expect(login, contains('L"DisableCurrentUserRun"'));
      expect(login, contains('RegGetValueW(HKEY_CURRENT_USER, kApproval'));
      expect(
        login,
        isNot(contains(RegExp(r'Reg(?:Set|Delete)\w*W\([^,]+,\s*kApproval'))),
      );
    },
  );

  test(
    'One primary tray survives normal close and allows an explicit quit',
    () {
      expect(
        runner,
        isNot(contains(RegExp(r'"(setTray|setStartup|windowOptions)"'))),
      );
      expect(runner, contains('if(Secondary())return false;'));
      expect(
        runner,
        contains('startup_ && tray_ready && !IsWindowVisible(GetHandle())'),
      );
      expect(runner, contains('if (!start_hidden) this->Show()'));
      final close = runner.substring(
        runner.indexOf('case WM_CLOSE:'),
        runner.indexOf('case kTray:'),
      );
      expect(
        close,
        contains(
          RegExp(
            r'if \(Tray\(hwnd, NIM_MODIFY\)\) \{\s*ShowWindow\(hwnd, SW_HIDE\)',
          ),
        ),
      );
      expect(runner, contains('RegisterWindowMessageW(L"TaskbarCreated")'));
      expect(
        runner,
        contains(RegExp(r'case WM_APP \+ 37:\s*DestroyWindow\(hwnd\)')),
      );
    },
  );
}
