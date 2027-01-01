#include "flutter_window.h"
#include "utils.h"
#include <netlistmgr.h>
#include <algorithm>
#include <thread>
#include <mutex>
#include <cmath>
#include <cstring>
#include <mmsystem.h>
#include <flutter_windows.h>

#include <optional>
#include <vector>
#include <map>
#include <shellapi.h>
#include <string>
#include <cwctype>
#include "resource.h"
#include "login_startup.h"
#include "music_output.h"
#include "tray_tasks.h"

namespace {
constexpr UINT kSetupReady = WM_APP + 88;
using SetupReply = std::unique_ptr<flutter::MethodResult<flutter::EncodableValue>>;
std::mutex setup_lock;
SetupReply setup_reply;
std::optional<bool> setup_ready;
// Keep the "running" handle until process exit. Setup acknowledges that it
// reached PrepareToInstall before the client tears down its transports.
HANDLE update_running = nullptr;
bool StartVerifiedSetup(HWND win, const std::wstring& path) {
  GUID nonce{};
  if (FAILED(CoCreateGuid(&nonce))) return false;
  wchar_t guid[40]{};
  if (!StringFromGUID2(nonce, guid, 40)) return false;
  const std::wstring token(guid + 1, 36);
  const auto name = L"Local\\LifeOS.Update." + token;
  HANDLE running = CreateMutexW(nullptr, FALSE, name.c_str());
  if (!running) return false;
  const auto args = L"/SILENT /SP- /NORESTART /LIFEOSUPDATE=1 /LIFEOSHANDOFF=" + token;
  SHELLEXECUTEINFOW exec{};
  exec.cbSize = sizeof(exec);
  exec.fMask = SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC;
  exec.hwnd = win;
  exec.lpVerb = L"open";
  exec.lpFile = path.c_str();
  exec.lpParameters = args.c_str();
  exec.nShow = SW_SHOWNORMAL;
  bool accepted = false;
  if (ShellExecuteExW(&exec)) {
    const auto ready_name = name + L".Ready";
    for (int i = 0; i < 600; ++i) {
      HANDLE ack = OpenMutexW(SYNCHRONIZE, FALSE, ready_name.c_str());
      if (ack) { CloseHandle(ack); accepted = true; break; }
      if (exec.hProcess) {
        if (WaitForSingleObject(exec.hProcess, 100) != WAIT_TIMEOUT) break;
      } else {
        Sleep(100);
      }
    }
    if (exec.hProcess) CloseHandle(exec.hProcess);
  }
  if (accepted) update_running = running;
  else CloseHandle(running);
  return accepted;
}
// Keep the WAV backing store alive until PlaySound has stopped using it.
std::vector<uint8_t> signal_wave;
void StopSignal() {
  if (!signal_wave.empty()) {
    PlaySoundW(nullptr, nullptr, 0);
    signal_wave.clear();
  }
}
bool PlaySignal(const std::vector<uint8_t>& bytes) {
  if (bytes.empty() || bytes.size() % 2 != 0 || bytes.size() > 32000 * 60) return false;
  StopSignal();
  // The shared trainer renders signed 16-bit mono PCM at 16 kHz.
  constexpr uint8_t header[] = {
      'R','I','F','F',0,0,0,0,'W','A','V','E','f','m','t',' ',
      16,0,0,0,1,0,1,0,128,62,0,0,0,125,0,0,2,0,16,0,'d','a','t','a',0,0,0,0};
  signal_wave.assign(header, header + sizeof(header));
  signal_wave.insert(signal_wave.end(), bytes.begin(), bytes.end());
  const uint32_t length = static_cast<uint32_t>(bytes.size());
  const uint32_t riff_size = length + 36;
  std::memcpy(signal_wave.data() + 4, &riff_size, 4);
  std::memcpy(signal_wave.data() + 40, &length, 4);
  return PlaySoundW(reinterpret_cast<LPCWSTR>(signal_wave.data()), nullptr,
                    SND_MEMORY | SND_ASYNC | SND_NODEFAULT) != FALSE;
}

constexpr UINT kTray = WM_APP + 13;
bool Secondary(){return wcsstr(GetCommandLineW(),L" --new-window")!=nullptr;}
bool tracking=false;
using login_startup::kOptions;
ULONGLONG quiet_until = 0;
// A dismissible tray balloon. Never steal focus, close another program,
// install hooks or interfere with the user's input.
bool wellbeing_balloon=false;
bool DailyReminder(HWND window, const std::string& body, bool wellness=false) {
  if ((!tracking && !wellness) || GetTickCount64() < quiet_until || body.size()>640 || body.empty()) return false;
  NOTIFYICONDATAW icon{};
  icon.cbSize=sizeof(icon);
  icon.hWnd=window;
  icon.uID=1;
  icon.uFlags=NIF_INFO|NIF_REALTIME;
  icon.dwInfoFlags=NIIF_INFO|NIIF_RESPECT_QUIET_TIME;
  wcscpy_s(icon.szInfoTitle,L"Daily \u00B7 Take a moment");
  if (!MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS,body.c_str(),-1,
        icon.szInfo,static_cast<int>(_countof(icon.szInfo)))) return false;
  if (!Shell_NotifyIconW(NIM_MODIFY, &icon)) return false;
  wellbeing_balloon=wellness;
  return true;
}
bool Tray(HWND window, DWORD action) {
  if(Secondary())return false;
  NOTIFYICONDATAW icon{};
  icon.cbSize = sizeof(icon);
  icon.hWnd = window;
  icon.uID = 1;
  icon.uFlags = NIF_ICON | NIF_MESSAGE | NIF_TIP;
  icon.uCallbackMessage = kTray;
  icon.hIcon = LoadIcon(GetModuleHandle(nullptr), MAKEINTRESOURCE(IDI_APP_ICON));
  wcscpy_s(icon.szTip, tracking ? L"LifeOS Daily \u00B7 App usage on. Right-click to quit." : L"LifeOS");
  if (action==NIM_DELETE) return Shell_NotifyIconW(NIM_DELETE,&icon)!=0;
  return Shell_NotifyIconW(NIM_MODIFY,&icon)!=0 || Shell_NotifyIconW(NIM_ADD,&icon)!=0;
}

// Keep only transient handles for sampled apps. Extract the class icon for
// selected targets without retaining a path or querying a window's content.
std::map<std::string,std::pair<HWND,DWORD>> sampled_windows;
std::vector<uint8_t> LimitIcon(const std::string& label) {
  const auto it=sampled_windows.find(label);
  if(it==sampled_windows.end())return {};
  const HWND hwnd=it->second.first;
  DWORD pid=0;
  if(!GetWindowThreadProcessId(hwnd,&pid)||pid!=it->second.second)return {};
  auto icon=reinterpret_cast<HICON>(GetClassLongPtrW(hwnd,GCLP_HICON));
  if(!icon)icon=reinterpret_cast<HICON>(GetClassLongPtrW(hwnd,GCLP_HICONSM));
  if(!icon)return {};
  constexpr int side=48;
  constexpr DWORD size=side*side*4;
  BITMAPINFO info{};
  info.bmiHeader.biSize=sizeof(BITMAPINFOHEADER);
  info.bmiHeader.biWidth=side;
  info.bmiHeader.biHeight=side;
  info.bmiHeader.biPlanes=1;
  info.bmiHeader.biBitCount=32;
  info.bmiHeader.biSizeImage=size;
  void* data=nullptr;
  HDC dc=CreateCompatibleDC(nullptr);
  if(!dc)return {};
  HBITMAP bitmap=CreateDIBSection(dc,&info,DIB_RGB_COLORS,&data,nullptr,0);
  std::vector<uint8_t> bytes;
  if(bitmap&&data){
    const auto prior=SelectObject(dc,bitmap);
    std::memset(data,255,size);
    if(DrawIconEx(dc,0,0,icon,side,side,0,nullptr,DI_NORMAL)){
      GdiFlush();
      BITMAPFILEHEADER prefix{};
      prefix.bfType=0x4d42;
      prefix.bfOffBits=sizeof(BITMAPFILEHEADER)+sizeof(BITMAPINFOHEADER);
      prefix.bfSize=prefix.bfOffBits+size;
      bytes.resize(prefix.bfSize);
      std::memcpy(bytes.data(),&prefix,sizeof(prefix));
      std::memcpy(bytes.data()+sizeof(prefix),&info.bmiHeader,sizeof(info.bmiHeader));
      std::memcpy(bytes.data()+prefix.bfOffBits,data,size);
    }
    SelectObject(dc,prior);
  }
  if(bitmap)DeleteObject(bitmap);
  DeleteDC(dc);
  return bytes;
}

// Return just the foreground executable name. Never request document names,
// command lines, URLs, window captions, keystrokes, or another desktop.
std::string ActiveApp() {
  LASTINPUTINFO input{sizeof(LASTINPUTINFO), 0};
  if (!GetLastInputInfo(&input) || GetTickCount() - input.dwTime >= 120000) return "";
  HDESK desk = OpenInputDesktop(0, FALSE, DESKTOP_READOBJECTS);
  if (!desk) return "";
  wchar_t desktop[128]{};
  DWORD needed = 0;
  bool visible = GetUserObjectInformationW(desk, UOI_NAME, desktop, sizeof(desktop), &needed) &&
                 _wcsicmp(desktop, L"Default") == 0;
  CloseDesktop(desk);
  if (!visible) return "";
  HWND active = GetForegroundWindow();
  DWORD pid = 0;
  if (!active || IsIconic(active) || !IsWindowVisible(active) || !GetWindowThreadProcessId(active, &pid)) return "";
  HANDLE process = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
  if (!process) return "System";
  std::wstring file(32768, 0);
  DWORD size = static_cast<DWORD>(file.size());
  bool found = QueryFullProcessImageNameW(process, 0, file.data(), &size) != 0;
  CloseHandle(process);
  if (!found) return "System";
  file.resize(size);
  auto name = file.substr(file.find_last_of(L"\\/") + 1);
  if (_wcsicmp(name.c_str(), L"LockApp.exe") == 0 || _wcsicmp(name.c_str(), L"LogonUI.exe") == 0) return "";
  if (name.size() > 4 && _wcsicmp(name.c_str()+name.size()-4,L".exe")==0) name.resize(name.size()-4);
  char out[152]{};
  if (!WideCharToMultiByte(CP_UTF8, 0, name.c_str(), -1, out, sizeof(out), nullptr, nullptr)) return "Other";
  if(GetForegroundWindow()!=active || IsIconic(active))return "";
  if(sampled_windows.size()>=128)sampled_windows.erase(sampled_windows.begin());
  sampled_windows[std::string("PC \xC2\xB7 ")+out]={active,pid};
  return out;
}
}
#include <shellapi.h>
#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>

#include "flutter/generated_plugin_registrant.h"
#include "daily_pause.h"
#include "mini_apps.h"
#include "reading_voice.h"

FlutterWindow::FlutterWindow(const flutter::DartProject& project, bool startup)
    : startup_(startup), project_(project) {}

FlutterWindow::~FlutterWindow() {}

void FlutterWindow::RestorePlaybackWindow() {
  if (!saved_style_) return;
  HWND win = GetHandle();
  SetWindowLongPtr(win, GWL_STYLE, saved_style_);
  saved_style_ = 0;
  SetWindowPlacement(win, &saved_placement_);
  SetWindowPos(win, nullptr, 0, 0, 0, 0,
               SWP_FRAMECHANGED | SWP_NOZORDER | SWP_NOMOVE | SWP_NOSIZE);
}

bool FlutterWindow::OnCreate() {
  if (!Win32Window::OnCreate()) {
    return false;
  }

  RECT frame = GetClientArea();

  // The size here must match the window dimensions to avoid unnecessary surface
  // creation / destruction in the startup path.
  flutter_controller_ = std::make_unique<flutter::FlutterViewController>(
      frame.right - frame.left, frame.bottom - frame.top, project_);
  // Ensure that basic setup of the controller was successful.
  if (!flutter_controller_->engine() || !flutter_controller_->view()) {
    return false;
  }
  RegisterPlugins(flutter_controller_->engine());
  reading_voice::Attach(flutter_controller_->engine()->messenger());
  if(!Secondary())quick_tasks::Attach(flutter_controller_->engine()->messenger());
  mini::Attach(GetHandle(),flutter_controller_->engine()->messenger());
  DragAcceptFiles(GetHandle(), TRUE);
  SetChildContent(flutter_controller_->view()->GetNativeWindow());
  flutter::MethodChannel<> tones(flutter_controller_->engine()->messenger(),
      "lifeos/tones", &flutter::StandardMethodCodec::GetInstance());
  tones.SetMethodCallHandler([](const auto& call, auto result) {
    if (call.method_name() == "play") {
      const auto* bytes = call.arguments()
          ? std::get_if<std::vector<uint8_t>>(call.arguments()) : nullptr;
      if (!bytes || !PlaySignal(*bytes)) {
        result->Error("audio", "Cannot play tone");
        return;
      }
    } else if (call.method_name() == "stop") {
      StopSignal();
    } else {
      result->NotImplemented();
      return;
    }
    result->Success();
  });
  flutter::MethodChannel<> desktop(flutter_controller_->engine()->messenger(),
      "lifeos/window", &flutter::StandardMethodCodec::GetInstance());
  desktop.SetMethodCallHandler([this](const auto& call, auto result) {
    HWND win = GetHandle();
    if (call.method_name() == "allowSpeculation") {
      INetworkCostManager* costManager=nullptr;
      DWORD cost=NLM_CONNECTION_COST_UNKNOWN;
      if (SUCCEEDED(CoCreateInstance(__uuidof(NetworkListManager),nullptr,CLSCTX_ALL,
            IID_PPV_ARGS(&costManager)))) {
        if (FAILED(costManager->GetCost(&cost,nullptr))) cost=NLM_CONNECTION_COST_UNKNOWN;
        costManager->Release();
      }
      result->Success(flutter::EncodableValue(cost==NLM_CONNECTION_COST_UNRESTRICTED));
      return;
    }
    if (call.method_name() == "powerSaving") {
      SYSTEM_POWER_STATUS status{};
      const bool saving = GetSystemPowerStatus(&status) &&
          (status.SystemStatusFlag == 1 ||
           (status.ACLineStatus == 0 && status.BatteryLifePercent <= 15));
      result->Success(flutter::EncodableValue(saving));
      return;
    }
    if (call.method_name() == "tabCaption") {
      const auto* enabled = call.arguments()
          ? std::get_if<bool>(call.arguments()) : nullptr;
      if (enabled && tab_caption_ != *enabled) {
        tab_caption_ = *enabled;
        if (!saved_style_) {
          SetWindowPos(win, nullptr, 0, 0, 0, 0,
                       SWP_FRAMECHANGED | SWP_NOACTIVATE | SWP_NOZORDER |
                       SWP_NOMOVE | SWP_NOSIZE);
        }
      }
      result->Success(flutter::EncodableValue(IsZoomed(win) != FALSE));
      return;
    }
    if (call.method_name() == "isMaximized") {
      result->Success(flutter::EncodableValue(IsZoomed(win) != FALSE));
      return;
    }
    if (call.method_name() == "minimize" ||
        call.method_name() == "toggleMaximize" ||
        call.method_name() == "closeWindow") {
      const WPARAM command = call.method_name() == "closeWindow" ? SC_CLOSE
          : call.method_name() == "minimize" ? SC_MINIMIZE
          : IsZoomed(win) ? SC_RESTORE : SC_MAXIMIZE;
      PostMessageW(win, WM_SYSCOMMAND, command, 0);
      result->Success();
      return;
    }
    if (call.method_name() == "quitFromLastTab") {
      // Use the same explicit quit path as the tray command. A normal
      // WM_CLOSE sends the main window to the notification area.
      result->Success(flutter::EncodableValue(PostMessageW(win, WM_APP + 37, 0, 0) != FALSE));
      return;
    }
    if(call.method_name()=="pane") {
      auto args=call.arguments()?std::get_if<flutter::EncodableList>(call.arguments()):nullptr;
      if(!args||args->size()!=3||!std::holds_alternative<std::string>((*args)[1])||
         !std::holds_alternative<std::string>((*args)[2])){result->Error("invalid","Invalid pane");return;}
      const std::string id=std::get<std::string>((*args)[1]);
      const std::string action=std::get<std::string>((*args)[2]);
      HWND pane=GetAncestor(reinterpret_cast<HWND>(static_cast<intptr_t>((*args)[0].LongValue())),GA_ROOT);
      DWORD pid=0;
      if(!pane||pane==win||!GetWindowThreadProcessId(pane,&pid)||pid!=GetCurrentProcessId()||
         id.empty()||id.size()>32||id.find_first_not_of("abcdefghijklmnopqrstuvwxyz")!=std::string::npos){
        result->Error("invalid","Unknown pane");return;
      }
      const std::wstring key=L"Placement."+std::wstring(id.begin(),id.end());
      WINDOWPLACEMENT p{};p.length=sizeof(p);DWORD size=sizeof(p);
      if(action=="restore" && RegGetValueW(HKEY_CURRENT_USER,kOptions,key.c_str(),RRF_RT_REG_BINARY,nullptr,&p,&size)==ERROR_SUCCESS &&
         p.length==sizeof(p)&&size==sizeof(p)&&MonitorFromRect(&p.rcNormalPosition,MONITOR_DEFAULTTONULL)){
        p.showCmd=p.showCmd==SW_SHOWMAXIMIZED?SW_SHOWMAXIMIZED:SW_SHOWNORMAL;SetWindowPlacement(pane,&p);
      }else if(action=="save" && GetWindowPlacement(pane,&p)){
        RegSetKeyValueW(HKEY_CURRENT_USER,kOptions,key.c_str(),REG_BINARY,&p,sizeof(p));
      }else if(action=="drag"){
        POINT cursor{};
        if (GetCursorPos(&cursor)) {
          ReleaseCapture();
          PostMessageW(pane, WM_NCLBUTTONDOWN, HTCAPTION, MAKELPARAM(cursor.x,cursor.y));
        }
      }else if(action=="present"){
        if(IsIconic(win)) ShowWindow(win,SW_RESTORE);
        else if(!IsWindowVisible(win)) ShowWindow(win,SW_SHOW);
        SetForegroundWindow(win);
      }else if(action=="pin"||action=="unpin"){
        SetWindowPos(pane,action=="pin"?HWND_TOPMOST:HWND_NOTOPMOST,0,0,0,0,SWP_NOSIZE|SWP_NOMOVE|SWP_NOACTIVATE);
      }else if(action=="left"||action=="right"){
        MONITORINFO m{};m.cbSize=sizeof(m);
        if(GetMonitorInfo(MonitorFromWindow(pane,MONITOR_DEFAULTTONEAREST),&m)){
          const RECT b=m.rcWork;
          const int half=(b.right-b.left)/2;
          ShowWindow(pane,SW_RESTORE);
          SetWindowPos(pane,nullptr,b.left+(action=="right"?half:0),b.top,half,b.bottom-b.top,SWP_NOZORDER);
        }
      }
      result->Success();return;
    }
    if (call.method_name() == "install") {
      auto value = call.arguments() ? std::get_if<std::string>(call.arguments()) : nullptr;
      if (value && value->size() < 32768) {
        int size = MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, value->c_str(), -1, nullptr, 0);
        if (size > 0) {
          std::wstring path(size, 0);
          MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, value->c_str(), -1, path.data(), size);
          std::lock_guard<std::mutex> guard(setup_lock);
          if (!setup_reply) {
            // Shell extensions, UAC and antivirus may hold ShellExecute for
            // seconds. Reply on the platform thread before exiting LifeOS.
            setup_reply = std::move(result);
            try {
              std::thread([win, path]() {
                const HRESULT hr = CoInitializeEx(nullptr, COINIT_APARTMENTTHREADED);
                const bool ok = StartVerifiedSetup(win, path);
                if (SUCCEEDED(hr)) CoUninitialize();
                std::lock_guard<std::mutex> lock(setup_lock);
                setup_ready = ok;
                PostMessageW(win, kSetupReady, 0, 0);
              }).detach();
            } catch (...) {
              setup_reply->Success(flutter::EncodableValue(false));
              setup_reply.reset();
            }
            return;
          }
        }
      }
      result->Success(flutter::EncodableValue(false));
      return;
    }
    if (call.method_name() == "dragWindow" && tab_caption_ && !saved_style_) {
      POINT p{};
      if (GetCursorPos(&p)) {
        ReleaseCapture();
        PostMessageW(win, WM_NCLBUTTONDOWN, HTCAPTION, MAKELPARAM(p.x,p.y));
      }
    } else if (call.method_name() == "fullscreen" && !saved_style_) {
      MONITORINFO monitor{};
      monitor.cbSize = sizeof(monitor);
      saved_placement_.length = sizeof(saved_placement_);
      if (GetWindowPlacement(win, &saved_placement_) &&
          GetMonitorInfo(MonitorFromWindow(win, MONITOR_DEFAULTTONEAREST), &monitor)) {
        saved_style_ = GetWindowLongPtr(win, GWL_STYLE);
        SetWindowLongPtr(win, GWL_STYLE, saved_style_ & ~static_cast<LONG_PTR>(WS_OVERLAPPEDWINDOW));
        const auto r = monitor.rcMonitor;
        SetWindowPos(win, HWND_TOP, r.left, r.top, r.right-r.left, r.bottom-r.top, SWP_FRAMECHANGED);
      }
    } else if (call.method_name() == "restore" && saved_style_) {
      RestorePlaybackWindow();
    } else if (call.method_name() == "exitForUpdate") {
      PostMessageW(win, WM_APP + 37, 0, 0);
    }
    result->Success();
  });
  flutter::MethodChannel<> activity(flutter_controller_->engine()->messenger(),
      "lifeos/pc-usage", &flutter::StandardMethodCodec::GetInstance());
  activity.SetMethodCallHandler([this](const auto& call, auto result) {
    if(call.method_name()=="interactionAge"){
      LASTINPUTINFO li{sizeof(LASTINPUTINFO),0};
      const auto age=GetLastInputInfo(&li)?GetTickCount()-li.dwTime:60000UL;
      result->Success(flutter::EncodableValue(static_cast<int>(std::min<DWORD>(60000UL,age))));
      return;
    }
    if(call.method_name()=="limitIcons"){
      flutter::EncodableMap icons;
      auto labels=call.arguments()?std::get_if<flutter::EncodableList>(call.arguments()):nullptr;
      if(tracking&&labels&&labels->size()<=40)for(const auto& item:*labels){
        if(const auto* key=std::get_if<std::string>(&item)){
          auto image=LimitIcon(*key);
          if(!image.empty())icons.emplace(item,flutter::EncodableValue(std::move(image)));
        }
      }
      result->Success(flutter::EncodableValue(icons));
      return;
    }
    if(call.method_name()=="limitAction") {
      const auto action=daily_pause::TakeAction();
      if(action=="review"){ShowWindow(GetHandle(),SW_RESTORE);SetForegroundWindow(GetHandle());}
      result->Success(flutter::EncodableValue(action));
      return;
    }
    if(call.method_name()=="pauseCard" || call.method_name()=="pauseReview") {
      std::vector<std::string> values;
      const auto* input=call.arguments()?std::get_if<flutter::EncodableList>(call.arguments()):nullptr;
      if(input)for(const auto& item:*input) {
        if(const auto* text=std::get_if<std::string>(&item))values.push_back(*text);
      }
      result->Success(flutter::EncodableValue(call.method_name()=="pauseReview" ? daily_pause::SetReview(values) : daily_pause::Show(values)));
      return;
    }
    if(call.method_name()=="clearCard"){
      daily_pause::Close();
      result->Success();
      return;
    }
    if (call.method_name() == "wellbeingNotice") {
      const auto* body=call.arguments()?std::get_if<std::string>(call.arguments()):nullptr;
      result->Success(flutter::EncodableValue(body && DailyReminder(GetHandle(),*body,true)));
      return;
    }
    if (call.method_name() == "remind") {
      const auto* body=call.arguments() ? std::get_if<std::string>(call.arguments()) : nullptr;
      result->Success(flutter::EncodableValue(body && DailyReminder(GetHandle(),*body)));
      return;
    }
    if (call.method_name() == "sample") {
      result->Success(flutter::EncodableValue(tracking ? ActiveApp() : std::string()));
      return;
    }
    if (call.method_name() == "start") {
      tracking=true;
      tracking=Tray(GetHandle(),NIM_MODIFY);
    } else if (call.method_name() == "stop") {
      if (tracking) {
        tracking=false;
        Tray(GetHandle(), NIM_MODIFY);
      }
      daily_pause::Close();
      sampled_windows.clear();
      quiet_until=0;
    } else { result->NotImplemented(); return; }
    result->Success(flutter::EncodableValue(tracking));
  });
  flutter::MethodChannel<> privacy(flutter_controller_->engine()->messenger(),
      "lifeos/mesh-privacy", &flutter::StandardMethodCodec::GetInstance());
  privacy.SetMethodCallHandler([this](const auto& call, auto result) {
    if (call.method_name() != "protect" && call.method_name() != "release") {
      result->NotImplemented();
      return;
    }
    const DWORD wanted = call.method_name() == "protect" ? 0x11u : WDA_NONE;
    DWORD current = 0;
    bool success = SetWindowDisplayAffinity(GetHandle(), wanted) &&
        GetWindowDisplayAffinity(GetHandle(), &current) && current == wanted;
    result->Success(flutter::EncodableValue(success));
  });

  flutter_controller_->engine()->SetNextFrameCallback([&]() {
    // Let Setup commit only after the installed engine and Dart isolate
    // have actually rasterized a frame. No tray or profile in probe mode.
    if (GetCommandLineArguments() == std::vector<std::string>{"--verify-update"}) {
      ExitProcess(73);
    }
    // A manual launch may already have restored this window during startup.
    // If Explorer cannot create the icon, show the window so it stays reachable.
    const bool tray_ready = Tray(GetHandle(), NIM_MODIFY);
    const bool start_hidden = startup_ && tray_ready && !IsWindowVisible(GetHandle());
    WINDOWPLACEMENT position{};
    position.length = sizeof(position);
    DWORD size = sizeof(position);
    if(RegGetValueW(HKEY_CURRENT_USER,kOptions,L"Placement",RRF_RT_REG_BINARY,nullptr,&position,&size)==ERROR_SUCCESS &&
       size==sizeof(position)&&position.length==sizeof(position)&&MonitorFromRect(&position.rcNormalPosition,MONITOR_DEFAULTTONULL)){
      if (start_hidden) {
        const auto& rect = position.rcNormalPosition;
        SetWindowPos(GetHandle(), nullptr, rect.left, rect.top,
                     rect.right - rect.left, rect.bottom - rect.top,
                     SWP_NOACTIVATE | SWP_NOZORDER);
      } else {
        position.showCmd=position.showCmd==SW_SHOWMAXIMIZED?SW_SHOWMAXIMIZED:SW_SHOWNORMAL;
        SetWindowPlacement(GetHandle(),&position);
      }
    }
    if (!start_hidden) this->Show();
  });

  // Flutter can complete the first frame before the "show window" callback is
  // registered. The following call ensures a frame is pending to ensure the
  // window is shown. It is a no-op if the first frame hasn't completed yet.
  flutter_controller_->ForceRedraw();

  return true;
}

void FlutterWindow::OnDestroy() {
  reading_voice::Stop();
  mini::Stop();
  StopSignal();
  daily_pause::Close();
  if(GetHandle())Tray(GetHandle(),NIM_DELETE);
  if (flutter_controller_) {
    flutter_controller_ = nullptr;
  }

  Win32Window::OnDestroy();
}

LRESULT
FlutterWindow::MessageHandler(HWND hwnd, UINT const message,
                              WPARAM const wparam,
                              LPARAM const lparam) noexcept {
  // Keep the overlapped window styles for native resizing, snapping, Alt+Space
  // and the work-area bounds on maximize. Only reclaim the caption itself.
  if (message == WM_NCCALCSIZE && tab_caption_ && !saved_style_) {
    RECT* client = wparam
        ? &reinterpret_cast<NCCALCSIZE_PARAMS*>(lparam)->rgrc[0]
        : reinterpret_cast<RECT*>(lparam);
    const RECT outer = *client;
    DefWindowProcW(hwnd, message, wparam, lparam);
    // Use the OS-computed frame thickness at this monitor's DPI on all sides.
    client->top = outer.top + (client->left - outer.left);
    return 0;
  }
  if (message == WM_DESTROY) Tray(hwnd, NIM_DELETE);
  if(message==WM_EXITSIZEMOVE||message==WM_CLOSE||message==WM_APP+37){
    WINDOWPLACEMENT position{};position.length=sizeof(position);
    if(GetWindowPlacement(hwnd,&position)){
      RegSetKeyValueW(HKEY_CURRENT_USER,kOptions,L"Placement",REG_BINARY,&position,sizeof(position));
    }
  }
  // Explorer sends paths only. The active, unlocked destination must accept
  // and confirm the selection before LifeOS opens files for upload.
  if (message == WM_DROPFILES) {
    const auto drop = reinterpret_cast<HDROP>(wparam);
    const UINT count = DragQueryFileW(drop, 0xFFFFFFFF, nullptr, 0);
    flutter::EncodableList paths;
    for (UINT i = 0; i < count && count <= 300; ++i) {
      const auto len = DragQueryFileW(drop, i, nullptr, 0);
      if (len == 0 || len > 32767) continue;
      std::vector<wchar_t> buf(len + 1);
      if (DragQueryFileW(drop, i, buf.data(), len + 1) != len) continue;
      const int n = WideCharToMultiByte(CP_UTF8, WC_ERR_INVALID_CHARS,
          buf.data(), static_cast<int>(len), nullptr, 0, nullptr, nullptr);
      if (n <= 0) continue;
      std::string path(static_cast<size_t>(n), 0);
      WideCharToMultiByte(CP_UTF8, WC_ERR_INVALID_CHARS, buf.data(),
          static_cast<int>(len), path.data(), n, nullptr, nullptr);
      paths.emplace_back(path);
    }
    POINT location{};
    const bool hit = DragQueryPoint(drop, &location) != FALSE;
    DragFinish(drop);
    if (flutter_controller_) {
      flutter::MethodChannel<> files(flutter_controller_->engine()->messenger(),
          "lifeos/drop", &flutter::StandardMethodCodec::GetInstance());
      flutter::EncodableMap payload{{flutter::EncodableValue("files"),flutter::EncodableValue(paths)}};
      if(hit){
        payload[flutter::EncodableValue("x")]=flutter::EncodableValue(static_cast<int>(location.x));
        payload[flutter::EncodableValue("y")]=flutter::EncodableValue(static_cast<int>(location.y));
      }
      files.InvokeMethod("files", std::make_unique<flutter::EncodableValue>(payload));
    }
    return 0;
  }
  // Give Flutter, including plugins, an opportunity to handle window messages.
  if (flutter_controller_) {
    std::optional<LRESULT> result =
        flutter_controller_->HandleTopLevelWindowProc(hwnd, message, wparam,
                                                      lparam);
    if (result) {
      return *result;
    }
  }

  static const UINT restored = RegisterWindowMessageW(L"TaskbarCreated");
  if (message == restored && !Secondary() && !Tray(hwnd, NIM_ADD) &&
      !IsWindowVisible(hwnd)) {
    ShowWindow(hwnd, SW_SHOWMINNOACTIVE);
  }
  switch (message) {
    case kSetupReady: {
      std::lock_guard<std::mutex> lock(setup_lock);
      if (setup_ready.has_value() && setup_reply) {
        setup_reply->Success(flutter::EncodableValue(*setup_ready));
        setup_reply.reset();
        setup_ready.reset();
      }
      return 0;
    }
    case WM_APP + 37:
      DestroyWindow(hwnd);
      return 0;
    case WM_CLOSE:
      if (Tray(hwnd, NIM_MODIFY)) {
        ShowWindow(hwnd, SW_HIDE);
        return 0;
      }
      break;
    case quick_tasks::activate:
      if(flutter_controller_&&wparam<quick_tasks::actions.size()){
        quick_tasks::Invoke(flutter_controller_->engine()->messenger(),quick_tasks::actions[wparam]);
      }
      return 0;
    case kTray: {
      if (lparam == NIN_BALLOONUSERCLICK && wellbeing_balloon && flutter_controller_) {
        wellbeing_balloon=false;
        if(!IsWindowVisible(hwnd)||IsIconic(hwnd)) ShowWindow(hwnd,SW_RESTORE);
        SetForegroundWindow(hwnd);
        quick_tasks::Invoke(flutter_controller_->engine()->messenger(),"guidedBreak");
      } else if (lparam == WM_LBUTTONUP) {
        ShowWindow(hwnd, SW_RESTORE);
        SetForegroundWindow(hwnd);
      } else if (lparam == WM_RBUTTONUP) {
        POINT point{};
        GetCursorPos(&point);
        auto menu = CreatePopupMenu();
        AppendMenuW(menu, MF_STRING, 1, L"Open LifeOS");
        quick_tasks::Populate(menu);
        AppendMenuW(menu, MF_SEPARATOR, 0, nullptr);
        if(tracking)AppendMenuW(menu, MF_STRING, 3, GetTickCount64()<quiet_until ? L"Resume reminders" : L"Pause reminders for an hour");
        AppendMenuW(menu, MF_STRING, 2, tracking?L"Quit and stop recording app time":L"Quit LifeOS");
        SetForegroundWindow(hwnd);
        auto choice = TrackPopupMenu(menu, TPM_RETURNCMD | TPM_RIGHTBUTTON,
                                    point.x, point.y, 0, hwnd, nullptr);
        DestroyMenu(menu);
        if (choice == 1) { ShowWindow(hwnd, SW_RESTORE); SetForegroundWindow(hwnd); }
        PostMessageW(hwnd, WM_NULL, 0, 0);
        if(choice>=4&&choice<=19&&flutter_controller_){
          const bool inline_control=(choice>=10&&choice<=13)||choice>=16;
          if(choice>=16&&choice<=18)quick_tasks::nudgeUntil=0;
          if(!inline_control){
            if(!IsWindowVisible(hwnd)||IsIconic(hwnd)) ShowWindow(hwnd,IsZoomed(hwnd)?SW_SHOWMAXIMIZED:SW_RESTORE);
            SetForegroundWindow(hwnd);
          }
          const char* commands[]={"capture","mini","daily","shield","task","expense","transport","next","pause","finish","focus","agenda","done","snooze","skip","endPass"};
          quick_tasks::Invoke(flutter_controller_->engine()->messenger(),commands[choice-4]);
        }
        if (choice == 2) PostMessageW(hwnd,WM_APP+37,0,0);
        if (choice == 3) quiet_until = GetTickCount64()<quiet_until ? 0 : GetTickCount64()+3600000ULL;
      }
      return 0;
    }
    case WM_GETMINMAXINFO: {
      auto limits = reinterpret_cast<MINMAXINFO*>(lparam);
      limits->ptMinTrackSize = {780, 560};
      return 0;
    }
    case WM_FONTCHANGE:
      flutter_controller_->engine()->ReloadSystemFonts();
      break;
  }

  return Win32Window::MessageHandler(hwnd, message, wparam, lparam);
}
