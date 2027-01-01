#pragma once
#include "quick_tasks.h"
#include <shobjidl.h>
#include <propvarutil.h>
#include <wrl/client.h>
#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>
#pragma comment(lib, "propsys.lib")
namespace quick_tasks {
using Microsoft::WRL::ComPtr;
inline bool Publish(const flutter::EncodableList& selected){
 ComPtr<ICustomDestinationList> list;
 if(FAILED(CoCreateInstance(CLSID_DestinationList,nullptr,CLSCTX_INPROC_SERVER,IID_PPV_ARGS(list.GetAddressOf()))))return false;
 ComPtr<IObjectArray> removed;
 UINT slots=0;
 if(FAILED(list->BeginList(&slots,IID_PPV_ARGS(removed.GetAddressOf()))))return false;
 const bool success=[&](){
  ComPtr<IObjectCollection> links;
  if(FAILED(CoCreateInstance(CLSID_EnumerableObjectCollection,nullptr,CLSCTX_INPROC_SERVER,IID_PPV_ARGS(links.GetAddressOf()))))return false;
  wchar_t path[32768]{};
  if(!GetModuleFileNameW(nullptr,path,static_cast<DWORD>(std::size(path))))return false;
  const PROPERTYKEY title_key={{0xf29f85e0,0x4ff9,0x1068,{0xab,0x91,0x08,0x00,0x2b,0x27,0xb3,0xd9}},2};
  for(const auto& item:selected){
   auto key=std::get_if<std::string>(&item);
   if(!key)continue;
   const auto found=std::find(actions.begin(),actions.end(),*key);
   if(found==actions.end())continue;
   const auto i=static_cast<size_t>(found-actions.begin());
   ComPtr<IShellLinkW> link;
   ComPtr<IPropertyStore> store;
   if(FAILED(CoCreateInstance(CLSID_ShellLink,nullptr,CLSCTX_INPROC_SERVER,IID_PPV_ARGS(link.GetAddressOf())))||
      FAILED(link->SetPath(path))||FAILED(link->SetArguments((L"--quick="+std::to_wstring(i)).c_str()))||
      FAILED(link->SetIconLocation(path,0))||FAILED(link.As(&store)))return false;
   PROPVARIANT pv{};
   if(FAILED(InitPropVariantFromString(titles[i],&pv)))return false;
   const auto result=store->SetValue(title_key,pv);
   PropVariantClear(&pv);
   if(FAILED(result)||FAILED(store->Commit())||FAILED(links->AddObject(link.Get())))return false;
  }
  if(!selected.empty()&&FAILED(list->AddUserTasks(links.Get())))return false;
  return SUCCEEDED(list->CommitList());
 }();
 if(!success)list->AbortList();
 return success;
}

inline bool music=false, playing=false, focus=false, paused=false;
inline std::wstring agenda, shield;
inline ULONGLONG until=0,nudgeUntil=0,passUntil=0;
inline void Attach(flutter::BinaryMessenger* messenger){
 flutter::MethodChannel<> channel(messenger,"lifeos/tray",&flutter::StandardMethodCodec::GetInstance());
 channel.SetMethodCallHandler([](const auto& call,auto result){
  const auto* value=call.arguments();
  if(call.method_name()=="configure"){
   const auto* items=value ? std::get_if<flutter::EncodableList>(value):nullptr;
   result->Success(flutter::EncodableValue(items&&Publish(*items)));
   return;
  }
  if(call.method_name()=="pass"){
   const bool* on=value?std::get_if<bool>(value):nullptr;
   passUntil=(on&&*on)?GetTickCount64()+15000:0;
   result->Success();return;
  }
  if(call.method_name()=="nudge"){nudgeUntil=GetTickCount64()+80000;result->Success();return;}
  if(call.method_name()=="summary"){
   const auto* data=value ? std::get_if<flutter::EncodableMap>(value):nullptr;
   if(!data){until=0;nudgeUntil=0;passUntil=0;result->Success();return;}
   auto text=[data](const char* name){
    auto it=data->find(flutter::EncodableValue(name));
    if(it==data->end())return std::string{};
    auto s=std::get_if<std::string>(&it->second);
    return s?s->substr(0,32):std::string{};
   };
   const auto event=text("agenda"),status=text("shield");
   agenda=std::wstring(event.begin(),event.end());
   shield=std::wstring(status.begin(),status.end());
   music=!text("music").empty();
   playing=text("music")=="Pause";
   focus=!text("timer").empty();
   paused=text("timer")=="Resume";
   until=GetTickCount64()+90000;
   result->Success();
   return;
  }
  result->NotImplemented();
 });
}

inline void Invoke(flutter::BinaryMessenger* messenger,const char* command){
 flutter::MethodChannel<> channel(messenger,"lifeos/tray",&flutter::StandardMethodCodec::GetInstance());
 channel.InvokeMethod(command,nullptr);
}
inline void Populate(HMENU menu){
 const bool active=GetTickCount64()<until;
 if(GetTickCount64()<nudgeUntil){
  AppendMenuW(menu,MF_STRING,16,L"Break reminder · Done");
  AppendMenuW(menu,MF_STRING,17,L"Snooze for 10 min");
  AppendMenuW(menu,MF_STRING,18,L"Skip reminder");
  AppendMenuW(menu,MF_SEPARATOR,0,nullptr);
 }
 if(GetTickCount64()<passUntil)AppendMenuW(menu,MF_STRING,19,L"End app session");
 if(active&&music){
  AppendMenuW(menu,MF_STRING,10,playing?L"Pause music":L"Play music");
  AppendMenuW(menu,MF_STRING,11,L"Next track");
 }
 if(active&&focus){
  AppendMenuW(menu,MF_STRING,12,paused?L"Resume timer":L"Pause timer");
  AppendMenuW(menu,MF_STRING,13,L"Finish timer");
 }else AppendMenuW(menu,MF_STRING,14,L"Start focus");
 AppendMenuW(menu,MF_STRING,15,active&&!agenda.empty()?(L"Next event  ·  "+agenda).c_str():L"Agenda");
 AppendMenuW(menu,MF_SEPARATOR,0,nullptr);
 AppendMenuW(menu,MF_STRING,8,L"Add task");
 AppendMenuW(menu,MF_STRING,9,L"Add expense");
 AppendMenuW(menu,MF_STRING,4,L"Quick capture");
 AppendMenuW(menu,MF_STRING,5,L"Mini apps");
 AppendMenuW(menu,MF_STRING,6,L"Daily");
 AppendMenuW(menu,MF_STRING,7,active&&!shield.empty()?(L"Shield  ·  "+shield).c_str():L"Shield");
}
}
