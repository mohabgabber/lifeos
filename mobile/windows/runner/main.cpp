#include <flutter/dart_project.h>
#include <flutter/flutter_view_controller.h>
#include <windows.h>
#include <thread>

#include "flutter_window.h"
#include "quick_tasks.h"
#include "login_startup.h"
#include "utils.h"

int APIENTRY wWinMain(_In_ HINSTANCE instance, _In_opt_ HINSTANCE prev,
                      _In_ wchar_t *command_line, _In_ int show_command) {
  if (_wcsicmp(command_line, L"--register-startup") == 0) {
    login_startup::Initialize();
    return EXIT_SUCCESS;
  }
  const bool probe = _wcsicmp(command_line, L"--verify-update")==0;
  if(probe){
    SetErrorMode(SEM_FAILCRITICALERRORS | SEM_NOGPFAULTERRORBOX);
    std::thread([] { Sleep(18000); ExitProcess(74); }).detach();
  }
  const bool startup = _wcsicmp(command_line, L"--startup") == 0;
  // One tray owner per interactive Windows session. The process holds the
  // mutex handle until all windows, callbacks and the engine have shut down.
  const bool secondary = _wcsicmp(command_line, L"--new-window")==0;
  const HANDLE instance_guard=(secondary || probe) ? nullptr : CreateMutexW(nullptr,FALSE,L"Local\\LifeOS.Desktop.Session");
  if(instance_guard && GetLastError()==ERROR_ALREADY_EXISTS){
    for(int attempt=0;!startup && attempt<40;attempt++){
      HWND existing=FindWindowW(L"FLUTTER_RUNNER_WIN32_WINDOW",L"LifeOS");
      if(existing){
        ShowWindowAsync(existing,IsZoomed(existing)?SW_SHOWMAXIMIZED:SW_RESTORE);
        SetForegroundWindow(existing);
        const int task=quick_tasks::FromCommand(command_line);
        if(task>=0)PostMessageW(existing,quick_tasks::activate,static_cast<WPARAM>(task),0);
        break;
      }
      Sleep(50);
    }
    CloseHandle(instance_guard);
    return EXIT_SUCCESS;
  }
  // Attach to console when present (e.g., 'flutter run') or create a
  // new console when running with a debugger.
  if (!::AttachConsole(ATTACH_PARENT_PROCESS) && ::IsDebuggerPresent()) {
    CreateAndAttachConsole();
  }

  // Initialize COM, so that it is available for use in the library and/or
  // plugins.
  ::CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);

  flutter::DartProject project(L"data");

  std::vector<std::string> command_line_arguments =
      GetCommandLineArguments();

  project.set_dart_entrypoint_arguments(std::move(command_line_arguments));

  if (!probe && !secondary && !startup) login_startup::Initialize();
  FlutterWindow window(project, startup);
  Win32Window::Point origin(10, 10);
  Win32Window::Size size(1280, 720);
  if (!window.Create(secondary ? L"LifeOS Workspace" : L"LifeOS", origin, size)) {
    return EXIT_FAILURE;
  }
  window.SetQuitOnClose(true);

  ::MSG msg;
  while (::GetMessage(&msg, nullptr, 0, 0)) {
    ::TranslateMessage(&msg);
    ::DispatchMessage(&msg);
  }

  ::CoUninitialize();
  return EXIT_SUCCESS;
}
