#pragma once

#include <windows.h>
#include <string>

namespace login_startup {
constexpr wchar_t kOptions[] = L"Software\\LifeOS\\Desktop";
constexpr wchar_t kRun[] = L"Software\\Microsoft\\Windows\\CurrentVersion\\Run";
constexpr wchar_t kApproval[] =
    L"Software\\Microsoft\\Windows\\CurrentVersion\\Explorer\\StartupApproved\\Run";

inline std::wstring Executable() {
  wchar_t path[MAX_PATH]{};
  const DWORD length = GetModuleFileNameW(nullptr, path, MAX_PATH);
  return length && length < MAX_PATH ? path : L"";
}

inline bool PolicyAllows(HKEY hive) {
  constexpr wchar_t policy[] =
      L"Software\\Microsoft\\Windows\\CurrentVersion\\Policies\\Explorer";
  DWORD disabled = 0;
  DWORD size = sizeof(disabled);
  const auto status = RegGetValueW(hive, policy, L"DisableCurrentUserRun",
                                   RRF_RT_REG_DWORD, nullptr, &disabled, &size);
  return status == ERROR_FILE_NOT_FOUND ||
         (status == ERROR_SUCCESS && disabled == 0);
}

// Explorer owns StartupApproved. Never write or delete it, including on upgrade.
inline bool WindowsAllows() {
  DWORD approval[3]{};
  DWORD size = sizeof(approval);
  const auto status = RegGetValueW(HKEY_CURRENT_USER, kApproval, L"LifeOS",
                                  RRF_RT_REG_BINARY, nullptr, approval, &size);
  return status == ERROR_FILE_NOT_FOUND ||
         (status == ERROR_SUCCESS && size >= sizeof(DWORD) &&
          (approval[0] == 2 || approval[0] == 6));
}

// Setup runs this once as the installing user. Other users get the default
// when they first open this installation. Never register a development build.
inline void Initialize() {
  wchar_t installed[MAX_PATH]{};
  DWORD size = sizeof(installed);
  if (RegGetValueW(HKEY_LOCAL_MACHINE, kOptions, L"Executable", RRF_RT_REG_SZ,
                   nullptr, installed, &size) != ERROR_SUCCESS ||
      !installed[0] || _wcsicmp(installed, Executable().c_str()) != 0) return;

  DWORD choice = 0;
  size = sizeof(choice);
  const auto status = RegGetValueW(HKEY_CURRENT_USER, kOptions, L"StartAtLogin",
                                   RRF_RT_REG_DWORD, nullptr, &choice, &size);
  // A zero value came from the retired in-app switch. Migrate it once.
  // A missing Run entry after successful registration is an external removal.
  if (status != ERROR_FILE_NOT_FOUND && !(status == ERROR_SUCCESS && choice == 0))
    return;
  if (!PolicyAllows(HKEY_LOCAL_MACHINE) || !PolicyAllows(HKEY_CURRENT_USER) ||
      !WindowsAllows()) return;

  const auto legacy = L"\"" + std::wstring(installed) + L"\"";
  const auto command = legacy + L" --startup";
  if (command.size() >= MAX_PATH) return;
  wchar_t existing[MAX_PATH]{};
  size = sizeof(existing);
  const auto current = RegGetValueW(HKEY_CURRENT_USER, kRun, L"LifeOS",
                                    RRF_RT_REG_SZ, nullptr, existing, &size);
  if (current == ERROR_FILE_NOT_FOUND ||
      (current == ERROR_SUCCESS && _wcsicmp(existing, legacy.c_str()) == 0)) {
    const DWORD bytes = static_cast<DWORD>((command.size() + 1) * sizeof(wchar_t));
    if (RegSetKeyValueW(HKEY_CURRENT_USER, kRun, L"LifeOS", REG_SZ,
                        command.c_str(), bytes) != ERROR_SUCCESS) return;
  } else if (current != ERROR_SUCCESS || _wcsicmp(existing, command.c_str()) != 0) {
    return;
  }
  const DWORD initialized = 1;
  RegSetKeyValueW(HKEY_CURRENT_USER, kOptions, L"StartAtLogin",
                  REG_DWORD, &initialized, sizeof(initialized));
}
}  // namespace login_startup
