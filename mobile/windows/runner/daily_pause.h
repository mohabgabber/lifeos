#pragma once
#include <algorithm>
#include <cstdlib>
#include "resource.h"

// A modeless pause card for one explicitly selected foreground program.
// Only an explicit Leave minimizes that program. Do not suppress OS input.
// Switching applications dismisses it immediately. Never suppress OS input.
namespace daily_pause {
inline HWND card = nullptr;
inline HWND owner = nullptr;
inline std::wstring headline, cue, challenge, commitment, answers[3];
inline std::string action_result;
inline std::string review_id, review_result;
inline std::wstring review_back;
inline ULONGLONG review_until=0;
inline constexpr const wchar_t* grades[]={L"Again",L"Hard",L"Good",L"Easy"};
inline std::string TakeAction() {
  if(!review_result.empty()){
    auto result=review_result;
    review_result.clear();
    return result;
  }
  auto result = action_result;
  action_result.clear();
  return result.empty() && card ? "pending" : result;
}
inline std::string challenge_type;
inline int sequence[3]{}, sequence_at=0;
inline ULONGLONG remember_until=0;
inline bool missed = false;
inline int allowance = 5;
inline int duration = 5;
inline bool over = false;
inline bool solved = false;
inline ULONGLONG ready = 0;
inline HFONT normal = nullptr, emphasis = nullptr, hero = nullptr;
inline HBRUSH base = nullptr;
inline int insetX=0,insetY=0;
inline COLORREF accent=RGB(116,213,188);
inline int dpi = 96;
inline int Scale(int points) { return MulDiv(points, dpi, 96); }

inline void Close() {
  if (card) DestroyWindow(card);
}

inline void Caption(HWND h, const wchar_t* title, int y, int height, bool bold = false) {
  HWND label = CreateWindowExW(0, L"STATIC", title, WS_CHILD | WS_VISIBLE | SS_NOPREFIX | SS_CENTER,
      insetX+Scale(22), insetY+Scale(y), Scale(376), Scale(height), h, nullptr, GetModuleHandle(nullptr), nullptr);
  if(y==193)SetWindowLongPtrW(label,GWLP_ID,54);
  SendMessageW(label, WM_SETFONT, reinterpret_cast<WPARAM>(y==44 ? hero : bold ? emphasis : normal), TRUE);
}
inline void Button(HWND h, const wchar_t* text, int id, int x, int y, int w) {
  HWND control = CreateWindowExW(0, L"BUTTON", text, WS_CHILD | WS_VISIBLE | WS_TABSTOP | BS_OWNERDRAW,
      insetX+Scale(x), insetY+Scale(y), Scale(w), Scale(37), h, reinterpret_cast<HMENU>(static_cast<INT_PTR>(id)),
      GetModuleHandle(nullptr), nullptr);
  SendMessageW(control, WM_SETFONT, reinterpret_cast<WPARAM>(normal), TRUE);
}
inline WNDPROC input_proc=nullptr;
inline LRESULT CALLBACK InputProc(HWND edit, UINT message, WPARAM w, LPARAM l) {
  if(message==WM_KEYDOWN&&(w==VK_RETURN||w==VK_ESCAPE)){
    const HWND root=GetParent(edit);
    if(w==VK_ESCAPE||solved)PostMessageW(root,WM_COMMAND,w==VK_ESCAPE?12:10,0);
    return 0;
  }
  return CallWindowProcW(input_proc,edit,message,w,l);
}
inline void ClearReview(HWND h,const wchar_t* message){
  review_until=0;
  review_back.clear();
  solved=true;
  for(int i:{53,56,60,61,62,63})if(HWND child=GetDlgItem(h,i))DestroyWindow(child);
  SetDlgItemTextW(h,54,message);
  ShowWindow(GetDlgItem(h,54),SW_SHOW);
}
inline std::wstring ReviewText(const std::string& text){
  if(text.empty()||text.size()>65536)return {};
  const auto length=MultiByteToWideChar(CP_UTF8,MB_ERR_INVALID_CHARS,text.c_str(),-1,nullptr,0);
  if(length<=1)return {};
  std::wstring out(length,L'\0');
  MultiByteToWideChar(CP_UTF8,MB_ERR_INVALID_CHARS,text.c_str(),-1,out.data(),length);
  out.resize(length-1);
  return out;
}
inline bool SetReview(const std::vector<std::string>& values){
  if(!card||over||challenge_type!="Academy"||review_until||values.size()!=3||
     review_id.empty()||values[0]!=review_id)return false;
  const auto front=ReviewText(values[1]);
  review_back=ReviewText(values[2]);
  if(front.empty()||review_back.empty())return false;
  HWND text=CreateWindowExW(0,L"EDIT",front.c_str(),
    WS_CHILD|WS_VISIBLE|ES_MULTILINE|ES_READONLY|ES_CENTER|WS_VSCROLL|ES_AUTOVSCROLL,
    insetX+Scale(22),insetY+Scale(176),Scale(376),Scale(76),card,
    reinterpret_cast<HMENU>(static_cast<INT_PTR>(56)),GetModuleHandle(nullptr),nullptr);
  if(!text)return false;
  ShowWindow(GetDlgItem(card,54),SW_HIDE);
  SendMessageW(text,WM_SETFONT,reinterpret_cast<WPARAM>(normal),TRUE);
  Button(card,L"Reveal answer",53,22,257,376);
  EnableWindow(GetDlgItem(card,10),FALSE);
  solved=false;
  review_until=GetTickCount64()+120000;
  return true;
}
inline LRESULT CALLBACK WindowProc(HWND h, UINT message, WPARAM w, LPARAM l) {
  switch(message) {
    case WM_CREATE: {
      base = CreateSolidBrush(RGB(0,0,0));
      normal = CreateFontW(-Scale(16),0,0,0,FW_NORMAL,0,0,0,DEFAULT_CHARSET,0,0,
                         CLEARTYPE_QUALITY,0,L"Segoe UI");
      emphasis = CreateFontW(-Scale(21),0,0,0,FW_SEMIBOLD,0,0,0,DEFAULT_CHARSET,0,0,
                         CLEARTYPE_QUALITY,0,L"Segoe UI");
      hero = CreateFontW(-Scale(36),0,0,0,FW_BOLD,0,0,0,DEFAULT_CHARSET,0,0,
                         CLEARTYPE_QUALITY,0,L"Segoe UI");
      Caption(h,L"Relax.",44,48,true);
      Caption(h,L"Do you really want to be here?",94,34,true);
      Caption(h,headline.c_str(),132,49);
      if(over){
        Caption(h,cue.c_str(),193,90);
      } else if(!commitment.empty()){
        const bool math=challenge_type=="Arithmetic";
        Caption(h,math?challenge.c_str():commitment.c_str(),185,62,math);
        HWND edit=CreateWindowExW(0,L"EDIT",L"",WS_CHILD|WS_VISIBLE|WS_TABSTOP|ES_CENTER|ES_AUTOHSCROLL|(math?ES_NUMBER:0),
          insetX+Scale(52),insetY+Scale(250),Scale(316),Scale(30),h,reinterpret_cast<HMENU>(static_cast<INT_PTR>(50)),GetModuleHandle(nullptr),nullptr);
        SendMessageW(edit,WM_SETFONT,reinterpret_cast<WPARAM>(emphasis),TRUE);
        SendMessageW(edit,EM_SETLIMITTEXT,math?6:255,0);
        input_proc=reinterpret_cast<WNDPROC>(SetWindowLongPtrW(edit,GWLP_WNDPROC,reinterpret_cast<LONG_PTR>(InputProc)));
      } else {
        if(challenge_type=="Memory"){
          sequence_at=0;
          const auto stamp=GetTickCount64();
          const int first=static_cast<int>(stamp%3);
          sequence[0]=first;sequence[1]=(first+1+static_cast<int>(stamp/3%2))%3;
          sequence[2]=3-first-sequence[1];
          challenge=L"Remember  ";
          for(int item:sequence)challenge+=std::to_wstring(item+1)+L"   ";
          remember_until=stamp+3000;
        }
        if(challenge_type=="Intention")challenge=L"Choose why you are opening this app";
        if(challenge_type=="Academy")challenge=L"Take a moment to pause.";
        if(challenge_type=="Pause" && !cue.empty())challenge=cue;
        Caption(h,challenge.c_str(),193,52);
      }
      if(!solved&&!over&&commitment.empty()){
        for(int i=0;i<3;++i)Button(h,answers[i].c_str(),20+i,22+i*128,250,118);
      }
      if(!over){
        Button(h,L"Continue",10,52,305,316);
        EnableWindow(GetDlgItem(h,10),FALSE);
      }
      Button(h,L"Leave this app",12,52,351,316);
      Button(h,L"Emergency access · 2 min",11,52,405,316);
      if (!SetTimer(h,1,200,nullptr)) return -1;
      return 0;
    }
    case WM_ERASEBKGND: {
      RECT rect{};
      GetClientRect(h,&rect);
      const auto dc=reinterpret_cast<HDC>(w);
      FillRect(dc,&rect,base);
      // Static gradients only repaint on exposure, even on high-DPI monitors.
      const auto glow=[&](int cx,int cy,int radius,int r,int g,int b){
        for(int i=80;i>0;--i){
          const int a=(80-i)*(80-i);
          const auto brush=CreateSolidBrush(RGB(r*a/6400,g*a/6400,b*a/6400));
          const auto previous=SelectObject(dc,brush);
          const auto pen=SelectObject(dc,GetStockObject(NULL_PEN));
          const int d=radius*i/80;
          Ellipse(dc,cx-d,cy-d,cx+d,cy+d);
          SelectObject(dc,pen);SelectObject(dc,previous);DeleteObject(brush);
        }
      };
      const int radius=static_cast<int>(std::min(rect.right,rect.bottom))*2/3;
      glow(0,0,radius,19,95,98);
      glow(rect.right,rect.bottom,radius,60,36,121);
      glow(0,rect.bottom,radius/2,32,54,108);
      RECT center{insetX,insetY,insetX+Scale(420),insetY+Scale(444)};
      FillRect(dc,&center,base);
      const auto icon=LoadIconW(GetModuleHandle(nullptr),MAKEINTRESOURCEW(IDI_APP_ICON));
      if(icon)DrawIconEx(dc,insetX+Scale(193),insetY,icon,Scale(34),Scale(34),0,nullptr,DI_NORMAL);
      return 1;
    }
    case WM_DRAWITEM: {
      auto item=reinterpret_cast<const DRAWITEMSTRUCT*>(l);
      if(!item||item->CtlType!=ODT_BUTTON)break;
      const auto dc=item->hDC;
      RECT rect=item->rcItem;
      const bool quiet=item->CtlID==11||item->CtlID==12;
      const bool primary=item->CtlID==10&&!(item->itemState&ODS_DISABLED);
      FillRect(dc,&rect,base);
      if(!quiet){
        const auto brush=CreateSolidBrush(primary?accent:RGB(22,34,43));
        const auto prev=SelectObject(dc,brush);
        const auto pen=SelectObject(dc,GetStockObject(NULL_PEN));
        RoundRect(dc,rect.left,rect.top,rect.right,rect.bottom,Scale(24),Scale(24));
        SelectObject(dc,prev);SelectObject(dc,pen);DeleteObject(brush);
      }
      wchar_t caption[128]{};
      GetWindowTextW(item->hwndItem,caption,128);
      auto font=SelectObject(dc,normal);
      SetBkMode(dc,TRANSPARENT);
      SetTextColor(dc,primary?RGB(9,21,29):(item->CtlID==11||(item->itemState&ODS_DISABLED))?RGB(160,170,185):RGB(231,240,246));
      DrawTextW(dc,caption,-1,&rect,DT_SINGLELINE|DT_CENTER|DT_VCENTER|DT_NOPREFIX);
      if(item->itemState&ODS_FOCUS)DrawFocusRect(dc,&rect);
      SelectObject(dc,font);
      return TRUE;
    }
    case WM_CTLCOLOREDIT:
      SetBkColor(reinterpret_cast<HDC>(w), RGB(20,32,45));
      SetTextColor(reinterpret_cast<HDC>(w), accent);
      SetDCBrushColor(reinterpret_cast<HDC>(w),RGB(20,32,45));
      return reinterpret_cast<LRESULT>(GetStockObject(DC_BRUSH));
    case WM_CTLCOLORSTATIC:
      SetBkColor(reinterpret_cast<HDC>(w), RGB(0,0,0));
      SetTextColor(reinterpret_cast<HDC>(w), RGB(231,240,247));
      return reinterpret_cast<LRESULT>(base);
    case WM_MOUSEACTIVATE:
      return MA_ACTIVATE;
    case WM_DISPLAYCHANGE:
    case WM_SETTINGCHANGE:
      DestroyWindow(h);
      return 0;
    case WM_TIMER: {
      if(review_until&&GetTickCount64()>=review_until)ClearReview(h,L"Review closed.");
      if(challenge_type=="Memory"&&remember_until&&GetTickCount64()>=remember_until){
        remember_until=0;
        SetDlgItemTextW(h,54,L"Repeat the sequence");
      }
      if(challenge_type=="Breathe")SetDlgItemTextW(h,54,(GetTickCount64()/4000)%2?L"Breathe out slowly":L"Breathe in gently");
      RECT frame{};
      if (!GetWindowRect(owner,&frame)|| !tracking || !IsWindow(owner) || !IsWindowVisible(owner) || IsIconic(owner) || (GetForegroundWindow()!=owner && GetForegroundWindow()!=h) || GetTickCount64()<quiet_until) {
        DestroyWindow(h);
      } else if (!over && GetTickCount64()<ready) {
        const auto tick=GetTickCount64();
        const auto seconds=tick>=ready?0ULL:(ready-tick+999ULL)/1000ULL;
        const auto line=std::wstring(L"Pause for ")+std::to_wstring(seconds)+L" s";
        SetDlgItemTextW(h,10,line.c_str());
      } else if (!over && GetTickCount64()>=ready && !IsWindowEnabled(GetDlgItem(h,10))) {
        if(solved) {
          const auto line=std::wstring(L"Continue for up to ")+std::to_wstring(duration)+L" min";
          SetDlgItemTextW(h,10,line.c_str());
          EnableWindow(GetDlgItem(h,10),TRUE);
        } else {
          SetDlgItemTextW(h,10,challenge_type=="Arithmetic"?L"Type your answer":commitment.empty()?L"Choose an answer":L"Type the phrase as shown");
        }
      }
      return 0;
    }
    case WM_COMMAND: {
      const int action = LOWORD(w);
      if(challenge_type=="Academy" && review_until){
        if(action==53 && !review_back.empty()){
          SetDlgItemTextW(h,56,review_back.c_str());
          review_back.clear();
          DestroyWindow(GetDlgItem(h,53));
          for(int i=0;i<4;++i)Button(h,grades[i],60+i,22+i*96,257,88);
          return 0;
        }
        if(action>=60&&action<=63&&review_back.empty()){
          review_result="grade|"+review_id+"|"+std::to_string(action-60);
          ClearReview(h,L"Review submitted");
          return 0;
        }
      }
      if(action==50&&HIWORD(w)==EN_CHANGE&&!commitment.empty()){
        wchar_t answer[256]{};
        GetDlgItemTextW(h,50,answer,256);
        solved=commitment==answer;
        if(!solved&&wcslen(answer)>=commitment.size())missed=true;
        SecureZeroMemory(answer,sizeof(answer));
        if(!solved)EnableWindow(GetDlgItem(h,10),FALSE);
        else if(!over&&GetTickCount64()>=ready) {
          SetDlgItemTextW(h,10,L"Continue");
          EnableWindow(GetDlgItem(h,10),TRUE);
        }
      } else if (action>=20 && action<=22) {
        if(challenge_type=="Memory"){
          if(remember_until||solved)return 0;
          if(sequence[sequence_at]!=action-20){
            sequence_at=0;
            remember_until=GetTickCount64()+3000;
            SetDlgItemTextW(h,54,challenge.c_str());
            return 0;
          }
          ++sequence_at;
          if(sequence_at<3){SetDlgItemTextW(h,54,sequence_at==1?L"1 of 3":L"2 of 3");return 0;}
          solved=true;
        }
        if (solved||challenge_type=="Intention") {
          solved = true;
          for(int i=0;i<3;++i) EnableWindow(GetDlgItem(h,20+i),FALSE);
          SetDlgItemTextW(h,action,L"Correct");
        } else {
          SetDlgItemTextW(h,action,L"Try again");
        }
      } else if(action==11 || action==12 || (action==10 && solved && !over && GetTickCount64()>=ready)) {
        action_result=action==12?"exit":action==11?"emergency":std::to_string(duration);
        if(action==10&&challenge_type=="Arithmetic")action_result+=missed?"|retry":"|first";
        if(action==12 && (owner==GetForegroundWindow()||h==GetForegroundWindow()))ShowWindowAsync(owner,SW_MINIMIZE);
        DestroyWindow(h);
      }
      return 0;
    }
    case WM_NCDESTROY:
      KillTimer(h,1);
      DeleteObject(base);
      DeleteObject(normal);
      DeleteObject(emphasis);
      DeleteObject(hero);
      review_id.clear();
      review_back.clear();
      review_until=0;
      commitment.clear();
      card = nullptr;
      owner = nullptr;
      break;
  }
  return DefWindowProcW(h,message,w,l);
}
inline std::wstring Display(const std::string& input) {
  wchar_t text[320]{};
  if(!MultiByteToWideChar(CP_UTF8,MB_ERR_INVALID_CHARS,input.c_str(),-1,text,320))return {};
  return text;
}
// Use the active monitor work area only. Switching away always dismisses it.
inline bool Show(const std::vector<std::string>& values) {
  if(!tracking || GetTickCount64()<quiet_until || (values.size()!=9 && values.size()!=11 && values.size()!=12 && values.size()!=13 && values.size()!=14) || values[0].empty())return false;
  HWND selected=GetForegroundWindow();
  if(!selected || ActiveApp()!=values[0] || GetForegroundWindow()!=selected)return false;
  if(card && owner==selected)return true;
  Close();
  RECT frame{};
  MONITORINFO screen{};
  screen.cbSize=sizeof(screen);
  if(!GetWindowRect(selected,&frame) ||
      !GetMonitorInfoW(MonitorFromWindow(selected,MONITOR_DEFAULTTONEAREST),&screen))return false;
  WNDCLASSW wc{};
  wc.hInstance=GetModuleHandle(nullptr);
  wc.lpfnWndProc=WindowProc;
  wc.hCursor=LoadCursor(nullptr,IDC_ARROW);
  wc.lpszClassName=L"LifeOS.Daily.Pause";
  if (!RegisterClassW(&wc) && GetLastError()!=ERROR_CLASS_ALREADY_EXISTS)return false;
  dpi=static_cast<int>(GetDpiForWindow(selected));
  if(dpi<=0)dpi=96;
  const auto area=screen.rcWork;
  const int width=static_cast<int>(area.right-area.left);
  const int height=static_cast<int>(area.bottom-area.top);
  dpi=std::min(dpi,std::min(MulDiv(width-4,96,420),MulDiv(height-4,96,444)));
  if(dpi<60)return false;
  const LONG left=area.left,top=area.top;
  insetX=(width-Scale(420))/2;
  insetY=(height-Scale(444))/2;
  missed=false;
  accent=RGB(116,213,188);
  if(values.size()==14&&values[13].size()==7&&values[13][0]=='#'){
    const auto tint=std::strtoul(values[13].c_str()+1,nullptr,16);
    accent=RGB((tint>>16)&255,(tint>>8)&255,tint&255);
  }
  owner=selected;
  over=values[1]=="over";
  headline=Display(values[2]);
  cue=Display(values[3]);
  challenge=Display(values[4]);
  for(int i=0;i<3;++i)answers[i]=Display(values[5+i]);
  challenge_type=!over&&values.size()>=13?values[12]:std::string{};
  review_id=challenge_type=="Academy"?values[8]:"";
  commitment=!over&&values.size()>=12?Display(values[11]):std::wstring{};
  solved=commitment.empty()&&challenge_type!="Memory"&&challenge_type!="Intention";
  action_result.clear();
  allowance=values.size()>=11?std::clamp(std::atoi(values[10].c_str()),1,1440):5;
  duration=allowance;
  const int delay=values.size()>=11?std::clamp(std::atoi(values[9].c_str()),0,120):5;
  ready=GetTickCount64()+static_cast<ULONGLONG>(delay)*1000ULL;
  card=CreateWindowExW(WS_EX_TOOLWINDOW|WS_EX_TOPMOST,wc.lpszClassName,L"LifeOS Daily",
      WS_POPUP,left,top,width,height,nullptr,nullptr,wc.hInstance,nullptr);
  if(!card)return false;
  ShowWindow(card,SW_SHOWNOACTIVATE);
  // Never steal keyboard input from the foreground app. Focus the field
  // only after a deliberate click inside this window.
  return true;
}
}
