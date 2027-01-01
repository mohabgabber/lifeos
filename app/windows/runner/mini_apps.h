#pragma once

#include <windows.h>
#include <flutter/method_channel.h>
#include <flutter/standard_method_codec.h>
#include <algorithm>
#include <array>
#include <cstdint>
#include <memory>
#include <map>
#include <utility>
#include <iterator>
#include <string>
#include <vector>

// Independent top-level tool windows, sharing the authenticated Flutter engine.
// They do not launch another instance, host players or hold API credentials.
namespace mini {
using Value = flutter::EncodableValue;
using Map = flutter::EncodableMap;
using Channel = flutter::MethodChannel<Value>;
inline std::unique_ptr<Channel> pipe;
inline HWND main_window = nullptr;
inline bool clearing = false;
inline bool hidden = false;
inline std::string profile;
struct Layout {
  WINDOWPLACEMENT shape{};
  BYTE opacity=255;
  bool pinned=true;
};
constexpr wchar_t kClass[] = L"LifeOS.Companion.v1";
constexpr UINT kShortcut = WM_APP+185;

inline std::wstring Wide(const std::string& s) {
  if(s.empty())return {};
  const int count=MultiByteToWideChar(CP_UTF8,MB_ERR_INVALID_CHARS,s.c_str(),-1,nullptr,0);
  if(count<=1||count>16384)return {};
  std::wstring w(static_cast<size_t>(count),L'\0');
  MultiByteToWideChar(CP_UTF8,MB_ERR_INVALID_CHARS,s.c_str(),-1,w.data(),count);
  w.resize(static_cast<size_t>(count-1));return w;
}
inline std::string Narrow(const std::wstring& w){
  if(w.empty())return {};
  const int len=WideCharToMultiByte(CP_UTF8,0,w.c_str(),-1,nullptr,0,nullptr,nullptr);
  if(len<=1)return {};
  std::string s(static_cast<size_t>(len),'\0');
  WideCharToMultiByte(CP_UTF8,0,w.c_str(),-1,s.data(),len,nullptr,nullptr);
  s.resize(static_cast<size_t>(len-1));return s;
}
inline std::string Read(const Map& data,const char* key) {
  const auto it=data.find(Value(key));
  if(it!=data.end()){
    const auto* s=std::get_if<std::string>(&it->second);
    if(s)return *s;
  }
  return {};
}
inline int64_t Integer(const Map& data,const char* key){
  const auto it=data.find(Value(key)); if(it==data.end())return 0;
  if(const auto* v=std::get_if<int32_t>(&it->second))return *v;
  if(const auto* v=std::get_if<int64_t>(&it->second))return *v;
  return 0;
}
inline int64_t Now(){
  FILETIME ft{};
  GetSystemTimeAsFileTime(&ft);
  ULARGE_INTEGER v{};
  v.LowPart=ft.dwLowDateTime;v.HighPart=ft.dwHighDateTime;
  return static_cast<int64_t>(v.QuadPart / 10000ULL)-11644473600000LL;
}
struct Tool {
  Tool(std::string name,COLORREF tint):id(std::move(name)),accent(tint){}
  std::string id;
  COLORREF accent;
  HWND hwnd=nullptr,edit=nullptr;
  WNDPROC edit_proc=nullptr;
  std::wstring caption,title,detail,left,right;
  int64_t until=0,end=0,stamp=0;
  bool pinned=true;
  BYTE opacity=255;
  std::array<RECT,4> targets{};
  int hover=-1,pressed=-1;
  int Hit(LPARAM lp) const {
    const POINT point{static_cast<short>(LOWORD(lp)),static_cast<short>(HIWORD(lp))};
    for(int i=0;i<4;++i)if(PtInRect(&targets[i],point))return i;
    return -1;
  }
  std::map<std::string,Layout> layouts;
  std::wstring PositionKey() const {return L"Mini."+Wide(profile)+L"."+Wide(id);}
  void Remember(){
    if(!hwnd||clearing||hidden)return;
    Layout l{};
    l.shape.length=sizeof(WINDOWPLACEMENT);
    if(!GetWindowPlacement(hwnd,&l.shape))return;
    l.shape.showCmd=SW_SHOWNORMAL;
    l.pinned=pinned;l.opacity=opacity;
    layouts[profile]=l;
    // Per-Windows-user, geometric preferences only. No window text or identifiers.
    RegSetKeyValueW(HKEY_CURRENT_USER,L"Software\\LifeOS\\Desktop",PositionKey().c_str(),
      REG_BINARY,&l.shape,sizeof(l.shape));
  }
  void Restore(){
    if(!hwnd)return;
    const auto found=layouts.find(profile);
    Layout saved{};
    if(found!=layouts.end()){
      saved=found->second;
    }else{
      DWORD bytes=sizeof(saved.shape);
      if(RegGetValueW(HKEY_CURRENT_USER,L"Software\\LifeOS\\Desktop",PositionKey().c_str(),
          RRF_RT_REG_BINARY,nullptr,&saved.shape,&bytes)!=ERROR_SUCCESS||
          bytes!=sizeof(saved.shape)||saved.shape.length!=sizeof(saved.shape))return;
      const RECT& r=saved.shape.rcNormalPosition;
      const auto w=static_cast<int64_t>(r.right)-r.left;
      const auto h=static_cast<int64_t>(r.bottom)-r.top;
      if(w<240||h<180||w>16384||h>16384)return;
      saved.shape.flags=0;saved.shape.showCmd=SW_SHOWNORMAL;
    }
    if(MonitorFromRect(&saved.shape.rcNormalPosition,MONITOR_DEFAULTTONULL)){
      SetWindowPlacement(hwnd,&saved.shape);
    }
    if(pinned!=saved.pinned)Pin();
    opacity=saved.opacity;
    SetLayeredWindowAttributes(hwnd,0,opacity,LWA_ALPHA);
  }
  void Reset(){
    title=L"Open LifeOS to refresh";detail=L"Use the full app to unlock this view.";
    left=L"Open";right=L"Refresh";
    if(id=="daily"){title=L"Ready to focus";left=L"Focus";right=L"Agenda";}
    if(id=="calculator"){title=L"42 * 8   or   10 km mi";detail=L"km ⇄ mi   kg ⇄ lb   C ⇄ F   cm ⇄ in";left=L"Calculate";right=L"Open";}
    if(id=="learning"){title=L"Open a deck in Academy";detail=L"Review a card here while studying.";left=L"Cards";right=L"Open";}
    until=end=stamp=0;
  }
  int S(int v) const{return MulDiv(v,static_cast<int>(GetDpiForWindow(hwnd)),96);}
  void Pin(){
    pinned=!pinned;
    SetWindowPos(hwnd,pinned?HWND_TOPMOST:HWND_NOTOPMOST,0,0,0,0,SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE);
    InvalidateRect(hwnd,nullptr,FALSE);
  }
  void Fade(){
    opacity=static_cast<BYTE>(opacity==255?216:opacity==216?180:255);
    SetLayeredWindowAttributes(hwnd,0,opacity,LWA_ALPHA);
    InvalidateRect(hwnd,nullptr,FALSE);
  }
  void Act(bool second){
    if(!pipe||hidden)return;
    if(until>0&&Now()>=until)Reset();
    const auto& label=second?right:left;
    const bool open=label==L"Open"&&id!="markets"&&id!="agenda";
    const bool show=label==L"Open"||(id=="projects"&&label!=L"Next")||label==L"Agenda"||label==L"Cards"||label==L"Focus"||label==L"Add event"||label==L"Watchlist";
    if(show){
      ShowWindow(main_window,IsIconic(main_window)?SW_RESTORE:SW_SHOW);
      SetForegroundWindow(main_window);
    }
    Map request{{Value("id"),Value(id)},{Value("action"),Value(open?"open":label==L"Refresh"?"refresh":second?"right":"left")}};
    if(stamp)request[Value("stamp")]=Value(stamp);
    if(edit&&!second){
      wchar_t body[4098]{};
      GetWindowTextW(edit,body,static_cast<int>(std::size(body)));
      request[Value("text")]=Value(Narrow(body));
    }
    pipe->InvokeMethod("action",std::make_unique<Value>(request));
  }
  void Draw(){
    PAINTSTRUCT ps{};
    HDC target=BeginPaint(hwnd,&ps);
    RECT rc{};GetClientRect(hwnd,&rc);
    const int w=static_cast<int>(rc.right), h=static_cast<int>(rc.bottom);
    if(w<2||h<2){EndPaint(hwnd,&ps);return;}
    HDC dc=CreateCompatibleDC(target);auto bitmap=CreateCompatibleBitmap(target,w,h);
    const auto prior=SelectObject(dc,bitmap);
    SetBkMode(dc,TRANSPARENT);
    const int m=S(16),b=S(35),mid=w/2;
    auto paint=[&](RECT r,COLORREF color,int radius=0){
      auto brush=CreateSolidBrush(color);auto old=SelectObject(dc,brush);
      auto pen=SelectObject(dc,GetStockObject(NULL_PEN));
      RoundRect(dc,r.left,r.top,r.right,r.bottom,radius,radius);
      SelectObject(dc,pen);SelectObject(dc,old);DeleteObject(brush);
    };
    auto text=[&](RECT r,const std::wstring& line,int px,COLORREF color,bool center=false,bool wrap=false){
      auto font=CreateFontW(-S(px),0,0,0,px<14?FW_MEDIUM:FW_SEMIBOLD,FALSE,FALSE,FALSE,DEFAULT_CHARSET,
        OUT_DEFAULT_PRECIS,CLIP_DEFAULT_PRECIS,CLEARTYPE_QUALITY,DEFAULT_PITCH,L"Segoe UI");
      auto old=SelectObject(dc,font);SetTextColor(dc,color);
      DrawTextW(dc,line.c_str(),-1,&r,DT_NOPREFIX|DT_END_ELLIPSIS|(wrap?DT_WORDBREAK:DT_SINGLELINE|DT_VCENTER)|(center?DT_CENTER:DT_LEFT));
      SelectObject(dc,old);DeleteObject(font);
    };
    const auto fg=RGB(240,246,255);
    const COLORREF base=RGB(15,23,36);
    const auto tint=[&](int weight){
      return RGB(15+(GetRValue(accent)-15)*weight/100,
                 23+(GetGValue(accent)-23)*weight/100,
                 36+(GetBValue(accent)-36)*weight/100);
    };
    auto fill=[&](int index,int normal){
      return tint(normal+(hover==index?(pressed==index?-7:8):0));
    };
    paint(rc,base);
    const int band=S(96);
    const auto oldBrush=SelectObject(dc,GetStockObject(DC_BRUSH));
    for(int y=0;y<band;++y){
      SetDCBrushColor(dc,tint(13*(band-y)/band));
      PatBlt(dc,0,y,w,1,PATCOPY);
    }
    SelectObject(dc,oldBrush);
    paint({m,S(17),m+S(10),S(27)},accent,S(10));
    text({m+S(18),S(5),w-S(148),S(40)},caption,14,accent);
    targets[2]={w-S(148),S(6),w-S(78),S(37)};
    targets[3]={w-S(78),S(6),w-S(6),S(37)};
    targets[2].right-=S(6);
    targets[3].right-=S(6);
    paint(targets[2],fill(2,pinned?20:9),S(19));
    paint(targets[3],fill(3,9),S(19));
    text(targets[2],pinned?L"Unpin":L"Pin",13,pinned?accent:fg,true);
    text(targets[3],std::to_wstring(opacity*100/255)+L"%",13,fg,true);
    std::wstring label=title;
    if(end>0){
      const auto seconds=std::max<int64_t>(0,(end-Now()+999)/1000);
      label=std::to_wstring(seconds/60)+L":"+(seconds%60<10?L"0":L"")+std::to_wstring(seconds%60)+L"   "+label;
    }
    const int stop=h-b-m-S(10);
    const int split=edit?S(74):S(42)+(stop-S(42))/2;
    text({m,S(42),w-m,split},label,18,fg,false,!edit);
    text({m,split,w-m,edit?S(98):stop},detail,13,RGB(183,201,223),false,true);
    targets[0]={m,h-b-m,mid-S(4),h-m};targets[1]={mid+S(4),h-b-m,w-m,h-m};
    paint(targets[0],fill(0,92),S(22));paint(targets[1],fill(1,16),S(22));
    text(targets[0],left,14,RGB(14,23,38),true);text(targets[1],right,14,fg,true);
    BitBlt(target,0,0,w,h,dc,0,0,SRCCOPY);
    SelectObject(dc,prior); DeleteObject(bitmap); DeleteDC(dc);EndPaint(hwnd,&ps);
  }
};
inline std::array<Tool,7> tools{{
  {"daily",RGB(112,224,204)},{"music",RGB(213,162,249)},{"calculator",RGB(160,193,247)},
  {"markets",RGB(122,197,255)},{"projects",RGB(181,169,252)},{"learning",RGB(175,196,255)},{"agenda",RGB(132,230,187)}
}};
inline Value Visible(){
  flutter::EncodableList ids;
  for(auto& t:tools)if(t.hwnd)ids.emplace_back(t.id);
  return Value(ids);
}
inline LRESULT CALLBACK EditProcedure(HWND hwnd,UINT msg,WPARAM wp,LPARAM lp){
  auto* t=reinterpret_cast<Tool*>(GetWindowLongPtrW(hwnd,GWLP_USERDATA));
  if(!t||!t->edit_proc)return DefWindowProcW(hwnd,msg,wp,lp);
  if(msg==WM_KEYDOWN&&(wp==VK_ESCAPE||(wp==VK_RETURN&&t->id=="calculator")||
     (GetKeyState(VK_CONTROL)<0&&(wp=='P'||wp=='T'||wp==VK_RETURN)))){
    PostMessageW(t->hwnd,kShortcut,wp,0);return 0;
  }
  if(msg==WM_CHAR&&((t->id=="calculator"&&wp==VK_RETURN)||wp==10||wp==16||wp==20))return 0;
  return CallWindowProcW(t->edit_proc,hwnd,msg,wp,lp);
}
inline LRESULT CALLBACK Procedure(HWND hwnd,UINT msg,WPARAM wp,LPARAM lp){
  auto* t=reinterpret_cast<Tool*>(GetWindowLongPtrW(hwnd,GWLP_USERDATA));
  if(msg==WM_NCCREATE){
    auto cs=reinterpret_cast<CREATESTRUCTW*>(lp);
    t=static_cast<Tool*>(cs->lpCreateParams);
    t->hwnd=hwnd;
    SetWindowLongPtrW(hwnd,GWLP_USERDATA,reinterpret_cast<LONG_PTR>(t));
  }
  if(!t)return DefWindowProcW(hwnd,msg,wp,lp);
  switch(msg){
    case WM_GETMINMAXINFO:{
      auto mm=reinterpret_cast<MINMAXINFO*>(lp);mm->ptMinTrackSize={t->S(315),t->S(258)};
      return 0;
    }
    case WM_CREATE:
      if(t->id=="calculator"){
        const DWORD style=WS_CHILD|WS_VISIBLE|WS_TABSTOP|WS_BORDER|
          ES_AUTOHSCROLL;
        t->edit=CreateWindowExW(0,L"EDIT",L"",style,0,0,0,0,hwnd,nullptr,GetModuleHandle(nullptr),nullptr);
        if(t->edit){
          SendMessageW(t->edit,EM_SETLIMITTEXT,100,0);
          SendMessageW(t->edit,WM_SETFONT,reinterpret_cast<WPARAM>(GetStockObject(DEFAULT_GUI_FONT)),TRUE);
          SetWindowLongPtrW(t->edit,GWLP_USERDATA,reinterpret_cast<LONG_PTR>(t));
          t->edit_proc=reinterpret_cast<WNDPROC>(SetWindowLongPtrW(t->edit,GWLP_WNDPROC,reinterpret_cast<LONG_PTR>(&EditProcedure)));
        }
      }
      SetTimer(hwnd,1,1000,nullptr);return 0;
    case WM_DPICHANGED:{
      auto r=reinterpret_cast<RECT*>(lp);
      SetWindowPos(hwnd,nullptr,r->left,r->top,r->right-r->left,r->bottom-r->top,SWP_NOZORDER|SWP_NOACTIVATE);return 0;
    }
    case WM_EXITSIZEMOVE:t->Remember();break;
    case WM_SIZE:
      if(t->edit&&wp!=SIZE_MINIMIZED){
        MoveWindow(t->edit,t->S(16),t->S(100),std::max(1,LOWORD(lp)-t->S(32)),
          t->id=="calculator"?t->S(34):std::max(t->S(32),HIWORD(lp)-t->S(164)),TRUE);
      }
      InvalidateRect(hwnd,nullptr,FALSE);return 0;
    case WM_ERASEBKGND:return 1;
    case WM_PAINT:t->Draw();return 0;
    case WM_TIMER:
      if(t->until>0&&Now()>=t->until){t->Reset();InvalidateRect(hwnd,nullptr,FALSE);}
      else if(t->end>0)InvalidateRect(hwnd,nullptr,FALSE);
      return 0;
    case WM_MOUSEMOVE:{
      const int hit=t->Hit(lp);
      if(hit>=0) SetCursor(LoadCursorW(nullptr,IDC_HAND));
      if(hit!=t->hover){
        TRACKMOUSEEVENT ev{sizeof(TRACKMOUSEEVENT),TME_LEAVE,hwnd,0};
        TrackMouseEvent(&ev);
        t->hover=hit; InvalidateRect(hwnd,nullptr,FALSE);
      }
      return 0;
    }
    case WM_MOUSELEAVE:t->hover=-1;InvalidateRect(hwnd,nullptr,FALSE);return 0;
    case WM_CAPTURECHANGED:t->pressed=-1;InvalidateRect(hwnd,nullptr,FALSE);return 0;
    case WM_LBUTTONDOWN:{
      t->pressed=t->Hit(lp);
      if(t->pressed>=0){SetCapture(hwnd);InvalidateRect(hwnd,nullptr,FALSE);}
      else{ReleaseCapture();SendMessageW(hwnd,WM_NCLBUTTONDOWN,HTCAPTION,0);}
      return 0;
    }
    case WM_LBUTTONUP:{
      const int index=t->pressed;
      if(GetCapture()==hwnd) ReleaseCapture();
      if(index<0||index!=t->Hit(lp))return 0;
      if(index<2)t->Act(index==1);
      else if(index==2)t->Pin();
      else t->Fade();
      return 0;
    }
    case WM_KEYDOWN:
    case kShortcut:
      if(wp==VK_ESCAPE){DestroyWindow(hwnd);return 0;}
      if(wp==VK_RETURN||wp==VK_SPACE){t->Act(false);return 0;}
      if(wp==VK_RIGHT){t->Act(true);return 0;}
      if(msg==kShortcut||GetKeyState(VK_CONTROL)<0){
        if(wp=='P'){t->Pin();return 0;}
        if(wp=='T'){t->Fade();return 0;}
      }
      break;
    case WM_DESTROY:t->Remember();break;
    case WM_NCDESTROY:
      t->pressed=t->hover=-1;t->hwnd=nullptr;t->edit=nullptr;t->edit_proc=nullptr;t->Reset();
      if(!clearing&&pipe)pipe->InvokeMethod("visible",std::make_unique<Value>(Visible()));
      break;
  }
  return DefWindowProcW(hwnd,msg,wp,lp);
}
inline void Close(){
  for(auto& t:tools)t.Remember();
  clearing=true;
  for(auto& t:tools){
    if(t.hwnd)DestroyWindow(t.hwnd);
    t.layouts.clear();t.opacity=255;t.pinned=true;
  }
  profile.clear();hidden=false;
  clearing=false;
}
inline void Stop(){
  Close();
  if(pipe)pipe->SetMethodCallHandler(nullptr);
  pipe.reset();main_window=nullptr;
}
inline void Attach(HWND host,flutter::BinaryMessenger* messenger){
  main_window=host;
  WNDCLASSW cls{};cls.lpfnWndProc=Procedure;cls.hInstance=GetModuleHandle(nullptr);
  cls.hCursor=LoadCursor(nullptr,IDC_ARROW);cls.lpszClassName=kClass;
  RegisterClassW(&cls);
  pipe=std::make_unique<Channel>(messenger,"lifeos/companion",&flutter::StandardMethodCodec::GetInstance());
  pipe->SetMethodCallHandler([](const auto& call,auto result){
    const auto& method=call.method_name();
    if(method=="visible"){result->Success(Visible());return;}
    if(method=="close"){Close();result->Success();return;}
    const auto* data=call.arguments()?std::get_if<Map>(call.arguments()):nullptr;
    if(!data){result->NotImplemented();return;}
    if(method=="veil"){
      hidden=Integer(*data,"hidden")!=0;
      for(auto& t:tools)if(t.hwnd)ShowWindow(t.hwnd,hidden?SW_HIDE:SW_SHOWNOACTIVATE);
      result->Success();return;
    }
    if(method=="environment"){
      const auto next=Read(*data,"name");
      if(profile!=next){
        for(auto& t:tools)t.Remember();
        profile=next;
        for(auto& t:tools)t.Restore();
      }
      result->Success();return;
    }
    const auto id=Read(*data,"id");
    for(auto& t:tools){
      if(t.id!=id)continue;
      if(method=="toggle"){
        if(t.hwnd)DestroyWindow(t.hwnd);
        else{
          t.Reset();t.caption=Wide(Read(*data,"title"));
          MONITORINFO monitor{};monitor.cbSize=sizeof(monitor);
          GetMonitorInfoW(MonitorFromWindow(main_window,MONITOR_DEFAULTTONEAREST),&monitor);
          int offset=0;for(const auto& current:tools)if(current.hwnd)offset+=22;
          const int dpi=static_cast<int>(GetDpiForWindow(main_window));
          const int w=MulDiv(394,dpi,96),h=MulDiv(280,dpi,96);
          const auto style=WS_OVERLAPPEDWINDOW|WS_CLIPCHILDREN;
          const DWORD ex=WS_EX_LAYERED|WS_EX_TOOLWINDOW|(t.pinned?WS_EX_TOPMOST:0);
          auto win=CreateWindowExW(ex,kClass,(L"LifeOS   ·   "+t.caption).c_str(),style,
            std::max<int>(monitor.rcWork.left,monitor.rcWork.right-w-24-offset),
            std::max<int>(monitor.rcWork.top,monitor.rcWork.bottom-h-24-offset),
            w,h,nullptr,nullptr,GetModuleHandle(nullptr),&t);
          if(!win){result->Error("window","Could not open the mini app.");return;}
          SetLayeredWindowAttributes(win,0,t.opacity,LWA_ALPHA);
          t.Restore();
          ShowWindow(win,hidden?SW_HIDE:SW_SHOWNORMAL);
          if(t.edit)SetFocus(t.edit);
        }
        result->Success(Visible());return;
      }
      if(method=="update"&&t.hwnd){
        t.Reset();
        const auto until=Integer(*data,"until");
        if(until>Now()){
          t.until=until;t.stamp=Integer(*data,"stamp");t.end=Integer(*data,"end");
          t.title=Wide(Read(*data,"title"));t.detail=Wide(Read(*data,"detail"));
          t.left=Wide(Read(*data,"left"));t.right=Wide(Read(*data,"right"));
        }
        InvalidateRect(t.hwnd,nullptr,FALSE);
      }
    }
    result->Success();
  });
}
}  // namespace mini
