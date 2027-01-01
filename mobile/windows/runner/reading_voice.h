#pragma once
#include <windows.h>
#include <sapi.h>
#include <cstring>
#include "mini_apps.h"

namespace reading_voice {
inline ISpVoice* voice=nullptr;
inline std::unique_ptr<mini::Channel> channel;
inline std::unique_ptr<flutter::MethodResult<mini::Value>> waiting;
inline UINT_PTR pulse=0;
// Voice output stays in memory. No arbitrary filesystem path crosses the channel.
inline IStream* pcm=nullptr;
inline bool Capture(){
  if(FAILED(CreateStreamOnHGlobal(nullptr, TRUE, &pcm)))return false;
  ISpStream* output=nullptr;
  if(FAILED(CoCreateInstance(CLSID_SpStream, nullptr, CLSCTX_INPROC_SERVER,
      IID_ISpStream, reinterpret_cast<void**>(&output))))return false;
  const WAVEFORMATEX format={WAVE_FORMAT_PCM,1,22050,44100,2,16,0};
  const bool ok=SUCCEEDED(output->SetBaseStream(pcm,SPDFID_WaveFormatEx,&format)) &&
                SUCCEEDED(voice->SetOutput(output,FALSE));
  output->Release();
  return ok;
}
inline std::vector<uint8_t> FinishCapture(bool ok){
  if(voice)voice->SetOutput(nullptr, TRUE);
  std::vector<uint8_t> bytes;
  STATSTG stat{};
  LARGE_INTEGER zero{};
  if(ok && SUCCEEDED(pcm->Stat(&stat,STATFLAG_NONAME)) &&
     stat.cbSize.QuadPart>0 && stat.cbSize.QuadPart<(16u<<20) &&
     SUCCEEDED(pcm->Seek(zero,STREAM_SEEK_SET,nullptr))){
    const DWORD size=stat.cbSize.LowPart;
    const DWORD header[]={0x46464952,36u+size,0x45564157,0x20746d66,16,
                          0x00010001,22050,44100,0x00100002,0x61746164,size};
    bytes.resize(sizeof(header)+size);
    std::memcpy(bytes.data(),header,sizeof(header));
    ULONG count=0;
    if(FAILED(pcm->Read(bytes.data()+sizeof(header),size,&count)) || count!=size)
      bytes.clear();
  }
  pcm->Release();
  pcm=nullptr;
  return bytes;
}
inline void Complete(bool ok){
  if(pulse){KillTimer(nullptr,pulse);pulse=0;}
  if(pcm){
    auto wav=FinishCapture(ok);
    if(waiting){waiting->Success(mini::Value(std::move(wav)));waiting.reset();}
    return;
  }
  if(waiting){waiting->Success(mini::Value(ok));waiting.reset();}
}
inline void Cancel(){
  if(voice)voice->Speak(nullptr,SPF_PURGEBEFORESPEAK,nullptr);
  Complete(false);
}
inline void Stop(){
  Cancel();
  if(voice){voice->Release();voice=nullptr;}
  if(channel){channel->SetMethodCallHandler(nullptr);channel.reset();}
}
inline bool Prepare(const std::string& language){
  if(!voice&&FAILED(CoCreateInstance(CLSID_SpVoice,nullptr,CLSCTX_INPROC_SERVER,IID_ISpVoice,reinterpret_cast<void**>(&voice))))return false;
  ISpObjectTokenCategory* category=nullptr;
  if(FAILED(CoCreateInstance(CLSID_SpObjectTokenCategory,nullptr,CLSCTX_INPROC_SERVER,IID_ISpObjectTokenCategory,reinterpret_cast<void**>(&category))))return false;
  IEnumSpObjectTokens* list=nullptr;
  bool matched=false;
  if(SUCCEEDED(category->SetId(SPCAT_VOICES,FALSE))&&SUCCEEDED(category->EnumTokens(nullptr,nullptr,&list))){
    ISpObjectToken* token=nullptr;
    while(!matched&&list->Next(1,&token,nullptr)==S_OK){
      ISpDataKey* attrs=nullptr;
      if(SUCCEEDED(token->OpenKey(L"Attributes",&attrs))){
        wchar_t *local=nullptr;
        if(SUCCEEDED(attrs->GetStringValue(L"Language",&local))&&local){
          const auto id=static_cast<LANGID>(wcstoul(local,nullptr,16));
          const auto code=PRIMARYLANGID(id);
          if((language=="ar"&&code==LANG_ARABIC)||(language=="en"&&code==LANG_ENGLISH)){
            matched=SUCCEEDED(voice->SetVoice(token));
          }
          CoTaskMemFree(local);
        }
        attrs->Release();
      }
      token->Release();
    }
    list->Release();
  }
  category->Release();
  return matched;
}
inline void CALLBACK Poll(HWND,UINT,UINT_PTR id,DWORD){
  if(id!=pulse||!voice)return;
  const auto done=voice->WaitUntilDone(0);
  if(done!=S_FALSE)Complete(done==S_OK);
}
inline void Attach(flutter::BinaryMessenger* messenger){
  channel=std::make_unique<mini::Channel>(messenger,"lifeos/reading",&flutter::StandardMethodCodec::GetInstance());
  channel->SetMethodCallHandler([](const auto& call,auto result){
    Cancel();
    if(call.method_name()=="stop"){result->Success(mini::Value(true));return;}
    const auto* data=call.arguments()?std::get_if<mini::Map>(call.arguments()):nullptr;
    const bool synthesize=call.method_name()=="synthesize";
    if(!data||(!synthesize && call.method_name()!="speak")){result->NotImplemented();return;}
    const auto text=mini::Wide(mini::Read(*data,"text"));
    if(text.empty()||text.size()>(synthesize?320u:3000u)||!Prepare(mini::Read(*data,"language"))||
        (synthesize && !Capture()) ||
        FAILED(voice->Speak(text.c_str(),SPF_ASYNC|SPF_IS_NOT_XML,nullptr))){
      if(pcm)FinishCapture(false);
      if(synthesize){result->Success(mini::Value());return;}
      result->Success(mini::Value(false));return;
    }
    waiting=std::move(result);
    pulse=SetTimer(nullptr,0,120,Poll);
    if(!pulse)Cancel();
  });
}
}
