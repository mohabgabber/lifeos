#pragma once
#include <windows.h>
#include <audiopolicy.h>
#include <endpointvolume.h>
#include <mmdeviceapi.h>
#include <wrl/client.h>

// Run on a Dart worker isolate. Check this process on every active render
// endpoint so explicitly routed headphones don't count as lost speakers.
// Session state is independent of signal level, including quiet dialogue.
// This does not open a microphone, capture samples or change mixer settings.
namespace lifeos_audio {
using Microsoft::WRL::ComPtr;
enum OutputState { kUnknown = -1, kMissing = 0, kRendering = 1, kMuted = 2, kQuiet = 3 };

inline OutputState Scan(bool check_quiet = false, float* measured = nullptr) {
  ComPtr<IMMDeviceEnumerator> devices;
  ComPtr<IMMDeviceCollection> outputs;
  UINT count = 0;
  if (FAILED(CoCreateInstance(__uuidof(MMDeviceEnumerator), nullptr,
      CLSCTX_ALL, IID_PPV_ARGS(&devices))) ||
      FAILED(devices->EnumAudioEndpoints(eRender, DEVICE_STATE_ACTIVE, &outputs)) ||
      FAILED(outputs->GetCount(&count)) || count == 0) return kUnknown;
  bool uncertain = false;
  bool muted = false;
  for (UINT i = 0; i < count; ++i) {
    ComPtr<IMMDevice> device;
    ComPtr<IAudioSessionManager2> manager;
    ComPtr<IAudioSessionEnumerator> sessions;
    int n = 0;
    if (FAILED(outputs->Item(i, &device)) ||
        FAILED(device->Activate(__uuidof(IAudioSessionManager2), CLSCTX_ALL,
            nullptr, reinterpret_cast<void**>(manager.GetAddressOf()))) ||
        FAILED(manager->GetSessionEnumerator(&sessions)) ||
        FAILED(sessions->GetCount(&n))) {
      uncertain = true;
      continue;
    }
    for (int j = 0; j < n; ++j) {
      ComPtr<IAudioSessionControl> session;
      ComPtr<IAudioSessionControl2> owner;
      DWORD pid = 0;
      if (FAILED(sessions->GetSession(j, &session)) || FAILED(session.As(&owner)) ||
          FAILED(owner->GetProcessId(&pid))) {
        uncertain = true;
        continue;
      }
      if (pid != GetCurrentProcessId()) continue;
      AudioSessionState state;
      if (FAILED(session->GetState(&state))) {
        uncertain = true;
        continue;
      }
      if (state != AudioSessionStateActive) continue;
      ComPtr<ISimpleAudioVolume> volume;
      BOOL off = FALSE;
      float level = 1.0f;
      if (SUCCEEDED(session.As(&volume)) && SUCCEEDED(volume->GetMute(&off)) &&
          SUCCEEDED(volume->GetMasterVolume(&level)) && (off || level == 0.0f)) {
        muted = true;
      } else {
        if (check_quiet) {
          // Podcast output check. Do not inspect other applications or use
          // the endpoint meter. Only a run of digital silence is eligible.
          ComPtr<IAudioMeterInformation> meter;
          if (!volume.Get() || FAILED(session.As(&meter))) return kUnknown;
          for (int sample = 0; sample < 32; ++sample) {
            float peak = 0.0f;
            if (FAILED(meter->GetPeakValue(&peak))) return kUnknown;
            if (measured != nullptr) {
              // Read only the maximum amplitude of this process. No samples
              // or endpoint-wide volume information leave the audio service.
              if (peak > *measured && peak <= 1.0f) *measured = peak;
              if (sample >= 7 && *measured > 0.00001f) return kRendering;
            } else if (peak > 0.00001f) {
              return kRendering;
            }
            Sleep(20);
          }
          if (FAILED(session->GetState(&state)) || state != AudioSessionStateActive ||
              FAILED(volume->GetMute(&off)) || off) return kUnknown;
          return kQuiet;
        }
        return kRendering;
      }
    }
  }
  if (muted) return kMuted;
  return uncertain ? kUnknown : kMissing;
}
}  // namespace lifeos_audio

extern "C" __declspec(dllexport) int LifeOSAudioOutput() {
  const HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
  if (FAILED(hr) && hr != RPC_E_CHANGED_MODE) return lifeos_audio::kUnknown;
  const auto result = lifeos_audio::Scan();
  if (SUCCEEDED(hr)) CoUninitialize();
  return static_cast<int>(result);
}
extern "C" __declspec(dllexport) int LifeOSPodcastGap() {
  const HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
  if (FAILED(hr) && hr != RPC_E_CHANGED_MODE) return -1;
  const auto result = lifeos_audio::Scan(true);
  if (SUCCEEDED(hr)) CoUninitialize();
  return static_cast<int>(result);
}

// Reserve -1 through 3 for OutputState. Larger values carry an unsigned
// 16-bit maximum, offset by four to avoid overlap with those states.
extern "C" __declspec(dllexport) int LifeOSPodcastLevel() {
  const HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
  if (FAILED(hr) && hr != RPC_E_CHANGED_MODE) return -1;
  float peak = 0.0f;
  const auto result = lifeos_audio::Scan(true, &peak);
  if (SUCCEEDED(hr)) CoUninitialize();
  if (result == lifeos_audio::kRendering) {
    return 4 + static_cast<int>(peak * 65535.0f);
  }
  return static_cast<int>(result);
}
