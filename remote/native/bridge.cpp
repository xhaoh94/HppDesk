// hppet remote component. All API calls made by a single locked Go thread.
#include "decoder.h"
#include "audio.h"
#include "rtc/RtcMedia.h"
#include "rtc/Input.h"
#include "media/DesktopSync.h"
#include "media/Desktop.h"
#include "media/TimerResolution.h"
#include <tailrtc.h>
#include <atomic>
#include <condition_variable>
#include <cstdint>
#include <cstring>
#include <deque>
#include <limits>
#include <sddl.h>
#include <thread>
#include <vector>

// 合并连续相对鼠标位移（op 9），减少输入 worker 的锁屏检测与系统注入次数。
static bool mergeRelative(std::vector<uint8_t>& dst,const uint8_t* src,size_t len){
    if(dst.size()!=10||len!=10||dst[0]!=9||src[0]!=9) return false;
    int32_t dx1,dy1,dx2,dy2;
    std::memcpy(&dx1,dst.data()+2,4); std::memcpy(&dy1,dst.data()+6,4);
    std::memcpy(&dx2,src+2,4); std::memcpy(&dy2,src+6,4);
    auto clamp=[](int64_t v){ return v>std::numeric_limits<int32_t>::max()?std::numeric_limits<int32_t>::max():(v<std::numeric_limits<int32_t>::min()?std::numeric_limits<int32_t>::min():static_cast<int32_t>(v)); };
    int32_t dx=clamp(static_cast<int64_t>(dx1)+dx2),dy=clamp(static_cast<int64_t>(dy1)+dy2);
    std::memcpy(dst.data()+2,&dx,4); std::memcpy(dst.data()+6,&dy,4);
    return true;
}

static bool systemWorker(){
    static const bool value=[]{
        HANDLE token=nullptr;
        if(!OpenProcessToken(GetCurrentProcess(),TOKEN_QUERY,&token)) return false;
        DWORD size=0;
        GetTokenInformation(token,TokenUser,nullptr,0,&size);
        bool system=false;
        if(size){
            std::vector<BYTE> buffer(size);
            if(GetTokenInformation(token,TokenUser,buffer.data(),size,&size)){
                auto* user=reinterpret_cast<TOKEN_USER*>(buffer.data());
                BYTE systemSid[SECURITY_MAX_SID_SIZE]{};
                DWORD systemSize=sizeof(systemSid);
                if(CreateWellKnownSid(WinLocalSystemSid,nullptr,systemSid,&systemSize)){
                    system=EqualSid(user->User.Sid,systemSid)!=FALSE;
                }
            }
        }
        CloseHandle(token);
        return system;
    }();
    return value;
}

static int desktop(){
    if(systemWorker()){
        // SYSTEM worker 可进入 Winlogon 桌面（UAC、锁屏）。
        const auto d=tv::checkThreadInputDesktop();
        return (d.attachedToInput || d.mismatch) ? 1 : 0;
    }
    // Windows 11 的锁屏壁纸（时钟、日期）仍在 Default 桌面上渲染，单看输入桌面
    // 会误判为已解锁；WTS 会话锁定标志才能可靠识别锁屏，锁屏后不再注入输入，
    // 并让 Go 侧走系统密码解锁流程。
    if(tv::isCurrentProcessSessionLocked()) return 0;
    auto d=tv::checkThreadInputDesktop();
    return d.attachedToInput && !d.isSecure;
}

// The RTC callback must not perform the comparatively expensive desktop query
// or SendInput call. The worker below records the permission for its whole
// Input operation so the sink does not repeat the same desktop query.
static thread_local bool inputDesktopScopeKnown=false;
static thread_local bool inputDesktopScopeAllowed=false;
struct InputDesktopScope {
    bool known, allowed;
    explicit InputDesktopScope(bool value)
        : known(inputDesktopScopeKnown), allowed(inputDesktopScopeAllowed) {
        inputDesktopScopeKnown=true;
        inputDesktopScopeAllowed=value;
    }
    ~InputDesktopScope() {
        inputDesktopScopeKnown=known;
        inputDesktopScopeAllowed=allowed;
    }
};
static void sendDesktopInputs(void*,UINT count,const INPUT* events){
    const bool allowed=inputDesktopScopeKnown ? inputDesktopScopeAllowed : desktop();
    if(allowed) SendInput(count,const_cast<INPUT*>(events),sizeof(INPUT));
}

struct Frame {std::vector<uint8_t> data; uint32_t ts; int key;};
struct Session {
    std::string local,peer;
    tailrtc_t *rtc{};
    tailrtc_video_codec_t codec{};
    std::unique_ptr<tv::Desktop> raw;
    tv::ComPtr<ID3D11Texture2D> staging;
    bool captured{};
    bool viewer{},control{},showCursor{},software{},com{},mf{},needsKey{true};
    int errors{};
    std::atomic_bool stopped{},active{};
    std::atomic_int bitrate{};
    std::mutex lock;
    std::deque<Frame> frames;
    std::unique_ptr<Decoder> decoder;
    std::vector<std::unique_ptr<Decoder>> retired;
    std::shared_ptr<tv::StreamStats> stats=std::make_shared<tv::StreamStats>();
    std::unique_ptr<tv::VideoPipeline> video;
    std::unique_ptr<tv::ScopedTimerResolution> timer;
    tv::H264Profile h264Profile{tv::H264Profile::Baseline};
    std::string h264LevelId{"42e03c"};
    std::mutex inputQueueLock;
    std::condition_variable inputQueueWake;
    std::deque<std::vector<uint8_t>> inputUrgent;
    std::vector<uint8_t> inputMotion;
    bool inputWorkerStop{};
    std::thread inputWorker;
    tv::Input input{RECT{},sendDesktopInputs};
    std::mutex cursorLock;
    std::string cursorShape{"default"};
    bool cursorEmbedded{},cursorShapeDirty{true},cursorEmbeddedDirty{true};
    hp_audio_capture *audioCapture{};
    hp_audio_play *audioPlay{};
    std::mutex messageLock;
    std::deque<std::vector<uint8_t>> messages;

    void setCursorShape(const char *shape){
        if(!shape || !control || viewer) return;
        std::lock_guard guard(cursorLock);
        if(cursorShape!=shape){ cursorShape=shape; cursorShapeDirty=true; }
    }
    void setCursorEmbedded(bool embedded){
        if(!control || viewer) return;
        std::lock_guard guard(cursorLock);
        if(cursorEmbedded!=embedded){ cursorEmbedded=embedded; cursorEmbeddedDirty=true; }
    }
    // 与 TailRemote 相同：通过输入数据通道发送 0x10 嵌入标志和 0x11 光标形状，
    // 控制端据此在本地切换箭头/手型/I 形/缩放等光标。
    void flushCursor(){
        if(viewer || !control || !rtc || stopped.load()) return;
        std::lock_guard guard(cursorLock);
        if(cursorEmbeddedDirty){
            const uint8_t f[2]={0x10,cursorEmbedded?uint8_t{1}:uint8_t{0}};
            if(tailrtc_send_datachannel_binary(rtc,f,2)>=0) cursorEmbeddedDirty=false;
        }
        if(cursorShapeDirty){
            const size_t n=std::min<size_t>(cursorShape.size(),255u);
            std::vector<uint8_t> f(2u+n);
            f[0]=0x11; f[1]=static_cast<uint8_t>(n);
            if(n) std::memcpy(f.data()+2,cursorShape.data(),n);
            if(tailrtc_send_datachannel_binary(rtc,f.data(),static_cast<int>(f.size()))>=0) cursorShapeDirty=false;
        }
    }

    void startInputWorker(){
        if(!control) return;
        inputWorker=std::thread([this]{
            for(;;){
                {
                    std::unique_lock guard(inputQueueLock);
                    inputQueueWake.wait(guard,[this]{
                        return inputWorkerStop || !inputUrgent.empty() || !inputMotion.empty();
                    });
                    if(inputWorkerStop && inputUrgent.empty() && inputMotion.empty()) return;
                }
                // 一次唤醒只做一次桌面/锁屏检测，再批处理当前排队的所有输入，
                // 避免每个鼠标移动包都调用 WTS/OpenInputDesktop 堆积延迟。
                bool allowed=desktop();
                if(allowed && systemWorker()){
                    allowed=tv::syncThreadInputDesktopDetailed().attachedToInput;
                }
                InputDesktopScope scope(allowed);
                for(;;){
                    std::vector<uint8_t> packet;
                    {
                        std::lock_guard guard(inputQueueLock);
                        if(inputUrgent.empty() && inputMotion.empty()) break;
                        if(!inputUrgent.empty()){
                            packet=std::move(inputUrgent.front());
                            inputUrgent.pop_front();
                        }else{
                            packet=std::move(inputMotion);
                            inputMotion.clear();
                        }
                    }
                    if(packet.size()==1 && packet[0]==0){
                        // Clear local state even on the secure desktop, but the
                        // scoped sink prevents any injection there.
                        input.release();
                        continue;
                    }
                    if(!allowed || packet.size()>512 || packet.empty() || packet[0]<1 || packet[0]>9)
                        continue;
                    input.receiveBinary(packet.data(),packet.size());
                }
            }
        });
    }
    void stopInputWorker(){
        if(!inputWorker.joinable()) return;
        {
            std::lock_guard guard(inputQueueLock);
            inputWorkerStop=true;
            inputUrgent.clear();
            inputMotion.clear();
        }
        inputQueueWake.notify_one();
        inputWorker.join();
    }
    void queueInput(const uint8_t* data,size_t len){
        if(!data || len==0 || len>512 || (data[0]!=0 && (data[0]<1 || data[0]>9))) return;
        std::lock_guard guard(inputQueueLock);
        if(inputWorkerStop) return;
        if(data[0]==1){
            inputMotion.assign(data,data+len);
        }else if(data[0]==9 && !inputUrgent.empty() && mergeRelative(inputUrgent.back(),data,len)){
            // 连续相对位移已在队列尾部合并，无需新增队列项。
        }else{
            if(inputUrgent.size()>=128){
                // Match CrossDesk's overflow policy: discard stale control
                // work and repair all held state before accepting the new edge.
                inputUrgent.clear();
                inputUrgent.push_back(std::vector<uint8_t>{0});
            }
            inputUrgent.emplace_back(data,data+len);
        }
        inputQueueWake.notify_one();
    }
    ~Session(){
        stopped=true;
        active=false;
        stopInputWorker();
        input.close();
        video.reset();
        timer.reset();
        staging.Reset();
        raw.reset();
        if (audioPlay) {
            hp_audio_play_stop(audioPlay);
            audioPlay = nullptr;
        }
        if (audioCapture) {
            hp_audio_capture_stop(audioCapture);
            audioCapture = nullptr;
        }
        tailrtc_destroy(rtc);
        decoder.reset();
        retired.clear();
        if(mf) MFShutdown();
        if(com) CoUninitialize();
    }
    void push(const uint8_t *data,size_t len,uint32_t ts,int key){
        std::lock_guard guard(lock);
        if (frames.size()>=5 || key) {
            frames.clear();
            needsKey=true;
            if(!key) tailrtc_request_idr(rtc);
        }
        if(needsKey && !key) return;
        needsKey=false;
        frames.push_back({{data,data+len},ts,key});
    }
    int read(hp_picture &pic,uint8_t *dst,int cap,bool gpu){
        Frame frame;
        {
            std::lock_guard guard(lock);
            if(frames.empty()) return 0;
            frame=std::move(frames.front());
            frames.pop_front();
        }
        if(!gpu && !software){
            if(decoder) retired.push_back(std::move(decoder));
            software=true;
        }
        for(;;){
            HRESULT hr=S_OK;
            if(!decoder){
                if(!frame.key){ tailrtc_request_idr(rtc); return 0; }
                decoder=std::make_unique<Decoder>();
                hr=decoder->open(!software);
            }
            if(SUCCEEDED(hr)) hr=decoder->decode(frame.data.data(),frame.data.size(),frame.ts,pic,dst,cap);
            if(SUCCEEDED(hr)){
                errors=0;
                return pic.width>0?1:0;
            }
            pic={};
            if(software){
                decoder.reset();
                tailrtc_request_idr(rtc);
                return ++errors>3 ? -1 : 0;
            }
            // Keep the previously presented handles valid until the viewer is closed.
            retired.push_back(std::move(decoder));
            software=true;
        }
    }
};

static void *create(const char *local,const char *peer,int viewer,int control,int codec,int showCursor){
    if(codec<0 || codec>TAILRTC_CODEC_AV1)return nullptr;
    auto s=std::make_unique<Session>();
    HRESULT hr=CoInitializeEx(nullptr,COINIT_MULTITHREADED);
    if(FAILED(hr)) return nullptr;
    s->com=true;
    if(FAILED(MFStartup(MF_VERSION,MFSTARTUP_LITE))) return nullptr;
    s->mf=true;
    s->timer=std::make_unique<tv::ScopedTimerResolution>(1);
    s->local=local; s->peer=peer; s->viewer=viewer!=0; s->control=control!=0;
    s->showCursor=showCursor!=0;
    s->stats->showCursor=s->showCursor;
    tailrtc_config_t c{};
    c.video_codec=s->codec=static_cast<tailrtc_video_codec_t>(codec);
    c.user_data=s.get();
    c.bind_ipv4=s->local.c_str(); c.peer_ipv4=s->peer.c_str(); c.mtu=1200;
    c.on_disconnected=[](void *ud){static_cast<Session*>(ud)->stopped=true;};
    c.on_request_keyframe=[](void *ud){static_cast<Session*>(ud)->stats->forceKeyFrame=true;};
    c.on_target_bitrate=[](void *ud,uint32_t b){static_cast<Session*>(ud)->bitrate=(int)b;};
    if(viewer){
        c.on_video=[](void *ud,const uint8_t *p,size_t n,uint32_t t,int k){
            static_cast<Session*>(ud)->push(p,n,t,k);
        };
        c.on_datachannel_message=[](void *ud,const uint8_t *p,size_t n){
            auto &s=*static_cast<Session*>(ud);
            if(!n || n>2048 || s.stopped) return;
            std::lock_guard guard(s.messageLock);
            if(s.messages.size()>=32) s.messages.pop_front();
            s.messages.emplace_back(p,p+n);
        };
    }else if(control){
        c.on_datachannel_message=[](void *ud,const uint8_t *p,size_t n){
            auto &s=*static_cast<Session*>(ud);
            if(!n || !s.control || !s.active || s.stopped) return;
            // Android 控制端不负责解锁 Windows。把输入复制到独立
            // worker；安全桌面检查和 SendInput 都不能阻塞 RTC I/O 线程。
            if(n==1 && p[0]==0) {
                s.queueInput(p,n);
                return;
            }
            if(n<=512 && p[0]>=1 && p[0]<=9) s.queueInput(p,n);
        };
    }
    s->rtc=tailrtc_create(&c);
    if(!s->rtc) return nullptr;
    s->startInputWorker();
    return s.release();
}
static std::string h264LevelFromSDP(const char *sdp){
    if(!sdp) return {};
    const std::string text(sdp);
    size_t at=text.find("profile-level-id=");
    if(at==std::string::npos) return {};
    at+=17;
    size_t end=at;
    while(end<text.size() && ((text[end]>='0'&&text[end]<='9')||(text[end]>='a'&&text[end]<='f')||(text[end]>='A'&&text[end]<='F'))) ++end;
    if(end-at<4) return {};
    return text.substr(at,std::min<size_t>(6,end-at));
}
static int signalSDP(void *handle,const char *desc,char *out,int cap){
    auto &s=*static_cast<Session*>(handle);
    if(s.viewer) return desc?tailrtc_apply_answer(s.rtc,desc):tailrtc_create_offer(s.rtc,out,cap);
    if(auto id=h264LevelFromSDP(desc);!id.empty()){
        s.h264LevelId=id;
        s.h264Profile=tv::h264ProfileFromLevelId(id);
    }
    const char *ip=s.local.c_str();
    return tailrtc_handle_offer(s.rtc,desc,&ip,1,out,cap);
}
static int stream(void *handle,int width,int height,int fps,int bps,uint32_t screen){
    auto &s=*static_cast<Session*>(handle);
    if(s.viewer || s.stopped || !desktop() || width<2 || width>3840 || height<2 || height>2160 ||
       (fps!=24 && fps!=30 && fps!=60 && fps!=120) || bps<1000000 || bps>50000000) return -1;
    s.active=false;
    s.input.release();
    s.video.reset();
    auto displays=tv::displays();
    const auto id=std::string("DISPLAY")+std::to_string(screen);
    auto it=std::find_if(displays.begin(),displays.end(),[&](const auto &d){return screen ? d.id==id : d.primary;});
    if(it==displays.end()) return -2;
    s.input.setBounds(it->bounds);
    s.stats->captureFps=fps;
    s.stats->showCursor=s.showCursor;
    s.stats->forceKeyFrame=true;
    s.stats->maxBitrate=bps;
    tailrtc_set_bitrate_limits(s.rtc,300000,bps);
    // Match the receiver's negotiated envelope, without upscaling the selected output.
    const auto limits=s.codec==TAILRTC_CODEC_H264 ? tv::resolveH264Limits(s.h264LevelId)
        : s.codec==TAILRTC_CODEC_H265 ? tv::resolveHevcLimits("")
        : tv::CaptureLimits{1,3840*2160,3840*2160*120,3840};
    tv::CaptureFitPolicy policy{limits,width,height};
    const bool nativeHevc=s.codec==TAILRTC_CODEC_H265 && tv::supportsHardwareHEVC();
    if(s.codec!=TAILRTC_CODEC_H264 && !nativeHevc){
        auto bounds=it->bounds;
        auto size=tv::fittedPixelSize(bounds.right-bounds.left,bounds.bottom-bounds.top,fps,policy.limits,width,height);
        s.staging.Reset();
        s.captured=false;
        s.raw=tv::Desktop::create(*it,nullptr,size.width,size.height,false);
        if(!s.raw)return -2;
        s.active=true;
        return 0;
    }
    s.video=std::make_unique<tv::VideoPipeline>(*it,s.stats,
        nativeHevc ? tv::VideoCodec::H265 : tv::VideoCodec::H264,
        nativeHevc ? tv::H264Profile::Baseline : s.h264Profile,policy,bps,
        [&s](const tv::EncodedPacket &p,uint32_t ts){
            if(s.stopped || !desktop()){ s.stopped=true; return; }
            s.flushCursor();
            tailrtc_video_frame_t f{};
            f.codec=s.codec; f.data=p.data; f.len=p.size; f.rtp_timestamp_90khz=ts; f.is_keyframe=p.key;
            if(tailrtc_send_video_frame_ex(s.rtc,&f)<0) s.stats->forceKeyFrame=true;
        },[&s](RECT bounds){s.input.setBounds(bounds);},[&s](){s.stopped=true;},
        [&s](bool embedded){s.setCursorEmbedded(embedded);s.flushCursor();},
        [&s](const char *shape){s.setCursorShape(shape);s.flushCursor();});
    s.active=true;
    return nativeHevc ? 1 : 0;
}
// Reuse the same selected-output capture, scaling, desktop isolation and input
// bounds for the software codecs. Only the locked media thread calls capture.
static int capture(void *handle,hp_picture *pic,uint8_t *dst,int cap){
    auto &s=*static_cast<Session*>(handle);
    if(!s.raw||s.stopped||!desktop())return -1;
    if(systemWorker()) tv::syncThreadInputDesktop();
    auto &d=*s.raw;
    const auto result=d.captureFrame(0,s.showCursor);
    if(result==tv::CaptureResult::Frame)s.captured=true;
    else if(result!=tv::CaptureResult::Timeout)return -1;
    s.setCursorShape(d.cursorShape());
    s.setCursorEmbedded(d.cursorEmbedded());
    s.flushCursor();
    if(!s.captured)return 0;
    const int w=d.width(),h=d.height();
    if(w<2||h<2||w>3840||h>2160||w%2||h%2||cap<w*h*3/2||!desktop())return -1;
    if(auto *data=d.nv12Data()){
        memcpy(dst,data,w*h*3/2);
    }else{
        auto *surface=d.texture();
        if(!surface || !d.device())return -1;
        D3D11_TEXTURE2D_DESC desc{};
        surface->GetDesc(&desc);
        if(desc.Format!=DXGI_FORMAT_NV12||desc.Width!=UINT(w)||desc.Height!=UINT(h))return -1;
        if(!s.staging){
            desc.BindFlags=desc.MiscFlags=0;
            desc.Usage=D3D11_USAGE_STAGING;
            desc.CPUAccessFlags=D3D11_CPU_ACCESS_READ;
            if(FAILED(d.device()->CreateTexture2D(&desc,nullptr,&s.staging)))return -1;
        }
        tv::ComPtr<ID3D11DeviceContext> ctx;
        d.device()->GetImmediateContext(&ctx);
        ctx->CopyResource(s.staging.Get(),surface);
        D3D11_MAPPED_SUBRESOURCE src{};
        if(FAILED(ctx->Map(s.staging.Get(),0,D3D11_MAP_READ,0,&src)))return -1;
        for(int i=0;i<h*3/2;i++)memcpy(dst+i*w,static_cast<const uint8_t*>(src.pData)+i*src.RowPitch,w);
        ctx->Unmap(s.staging.Get(),0);
    }
    *pic={w,h,0};
    return 1;
}
static int encoded(void *handle,uint8_t *dst,int cap,int *key){
    auto &s=*static_cast<Session*>(handle);
    std::lock_guard guard(s.lock);
    if(s.frames.empty())return 0;
    auto &f=s.frames.front();
    if(f.data.size()>size_t(cap))return -1;
    int n=int(f.data.size());
    memcpy(dst,f.data.data(),n);
    *key=f.key;
    s.frames.pop_front();
    return n;
}
static int publish(void *handle,const uint8_t *data,int n,int key,uint32_t ts){
    auto &s=*static_cast<Session*>(handle);
    if(s.viewer||s.stopped||n<1||!desktop())return -1;
    tailrtc_video_frame_t f{};
    f.codec=s.codec;f.data=data;f.len=n;f.is_keyframe=key;f.rtp_timestamp_90khz=ts;
    return tailrtc_send_video_frame_ex(s.rtc,&f);
}
static int poll(void *handle,hp_picture *pic,uint8_t *dst,int cap,int gpu){
    *pic={};
    return static_cast<Session*>(handle)->read(*pic,dst,cap,gpu!=0);
}
static int sendInput(void *handle,const uint8_t *p,int n){
    auto &s=*static_cast<Session*>(handle);
    if(!s.viewer || !s.control || s.stopped || n<=0 || n>512) return -1;
    if(p[0]==1){
        // Motion is lossy by design. A channel-opening race or a full
        // latest-value slot must never tear down the video session.
        (void)tailrtc_send_datachannel_motion_binary(s.rtc,p,n);
        return 0;
    }
    return tailrtc_send_datachannel_binary(s.rtc,p,n);
}
static void stats(void *handle,hp_stats *out){
    auto &s=*static_cast<Session*>(handle);
    tailrtc_stats_t st{};
    tailrtc_get_stats(s.rtc,&st);
    *out={st.rx_packets,st.rx_bytes,st.rx_lost,st.rx_frames,st.rtt_ms,
          st.connected,st.datachannel_open,s.stopped.load()};
    if(int b=s.bitrate.exchange(0);b>0 && s.video) s.video->setTargetBitrate(std::min(b,s.stats->maxBitrate));
}
static int audioStart(void *handle,int mute){
    auto &s=*static_cast<Session*>(handle);
    if(s.stopped) return -1;
    if(s.audioCapture){ hp_audio_capture_stop(s.audioCapture); s.audioCapture=nullptr; }
    s.audioCapture=hp_audio_capture_start(mute?1:0);
    return s.audioCapture?0:-1;
}
static void audioStop(void *handle){
    auto &s=*static_cast<Session*>(handle);
    if(s.audioCapture){ hp_audio_capture_stop(s.audioCapture); s.audioCapture=nullptr; }
}
static int audioRead(void *handle,int16_t *pcm,int maxSamples){
    auto &s=*static_cast<Session*>(handle);
    return hp_audio_capture_read(s.audioCapture,pcm,maxSamples);
}
static int audioPlayStart(void *handle,int rate,int channels){
    auto &s=*static_cast<Session*>(handle);
    if(s.audioPlay){ hp_audio_play_stop(s.audioPlay); s.audioPlay=nullptr; }
    s.audioPlay=hp_audio_play_start(rate,channels);
    return s.audioPlay?0:-1;
}
static int audioPlayWrite(void *handle,const int16_t *pcm,int samples){
    auto &s=*static_cast<Session*>(handle);
    return hp_audio_play_write(s.audioPlay,pcm,samples);
}
static void audioPlayStop(void *handle){
    auto &s=*static_cast<Session*>(handle);
    if(s.audioPlay){ hp_audio_play_stop(s.audioPlay); s.audioPlay=nullptr; }
}
static int readMessage(void *handle,uint8_t *out,int cap){
    auto &s=*static_cast<Session*>(handle);
    if(!out || cap<=0) return 0;
    std::lock_guard guard(s.messageLock);
    while(!s.messages.empty()){
        auto &m=s.messages.front();
        if(m.size()>size_t(cap)){ s.messages.pop_front(); continue; }
        int n=int(m.size());
        memcpy(out,m.data(),m.size());
        s.messages.pop_front();
        return n;
    }
    return 0;
}
static int sendData(void *handle,const uint8_t *data,int len){
    auto &s=*static_cast<Session*>(handle);
    if(!s.rtc || s.viewer || s.stopped || !data || len<=0 || len>2048) return -1;
    return tailrtc_send_datachannel_binary(s.rtc,data,size_t(len));
}
static void destroy(void *handle){delete static_cast<Session*>(handle);}
extern "C" __declspec(dllexport) const hp_api *hppet_remote_v5(){
    static const hp_api api={5,create,signalSDP,stream,poll,sendInput,stats,destroy,desktop,capture,encoded,publish,
                             audioStart,audioStop,audioRead,audioPlayStart,audioPlayWrite,audioPlayStop,readMessage,sendData};
    return &api;
}
