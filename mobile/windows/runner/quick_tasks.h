#pragma once
#include <windows.h>
#include <array>
#include <string>
namespace quick_tasks {
constexpr UINT activate = WM_APP + 102;
constexpr std::array<const wchar_t*,9> titles{
 L"Quick capture",L"Add task",L"Add expense",L"Focus",L"Activity timer",
 L"Daily",L"Agenda",L"Shield",L"Mini apps"};
constexpr std::array<const char*,9> actions{
 "capture","task","expense","focus","timer","daily","agenda","shield","mini"};
inline int FromCommand(const std::wstring& command) {
 for(size_t i=0;i<actions.size();++i){
  if(command==L"--quick="+std::to_wstring(i))return static_cast<int>(i);
 }
 return -1;
}
}
