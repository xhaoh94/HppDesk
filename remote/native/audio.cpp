// SPDX-License-Identifier: AGPL-3.0-only
// Windows system-audio loopback capture and waveOut playback for hppet remote.
#include "audio.h"

#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#ifndef NOMINMAX
#define NOMINMAX
#endif
#include <windows.h>
#include <audioclient.h>
#include <endpointvolume.h>
#include <mmdeviceapi.h>
#include <mmsystem.h>
#include <objbase.h>

#include <algorithm>
#include <cstdint>
#include <cstring>
#include <deque>
#include <mutex>
#include <new>
#include <vector>

namespace {

template <typename T>
void releaseCom(T *&p) {
    if (p) {
        p->Release();
        p = nullptr;
    }
}

} // namespace

struct hp_audio_capture {
    IAudioClient *client{};
    IAudioCaptureClient *capture{};
    IAudioEndpointVolume *volume{};
    bool comInitialized{};
    bool mutedByUs{};
    bool wasMuted{};
};

hp_audio_capture *hp_audio_capture_start(int mute) {
    auto *c = new (std::nothrow) hp_audio_capture();
    if (!c) {
        return nullptr;
    }
    HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    if (SUCCEEDED(hr)) {
        c->comInitialized = true;
    } else if (hr != RPC_E_CHANGED_MODE) {
        delete c;
        return nullptr;
    }
    auto fail = [&]() -> hp_audio_capture * {
        releaseCom(c->capture);
        releaseCom(c->client);
        if (c->mutedByUs && c->volume) {
            c->volume->SetMute(c->wasMuted, nullptr);
        }
        releaseCom(c->volume);
        if (c->comInitialized) {
            CoUninitialize();
        }
        delete c;
        return nullptr;
    };

    IMMDeviceEnumerator *enumerator = nullptr;
    IMMDevice *device = nullptr;
    if (FAILED(CoCreateInstance(__uuidof(MMDeviceEnumerator), nullptr, CLSCTX_ALL,
                                IID_PPV_ARGS(&enumerator))) ||
        !enumerator ||
        FAILED(enumerator->GetDefaultAudioEndpoint(eRender, eConsole, &device)) ||
        !device) {
        releaseCom(device);
        releaseCom(enumerator);
        return fail();
    }

    if (mute) {
        bool stateKnown = false;
        if (SUCCEEDED(device->Activate(__uuidof(IAudioEndpointVolume), CLSCTX_ALL, nullptr,
                                       reinterpret_cast<void **>(&c->volume))) &&
            c->volume) {
            BOOL muted = FALSE;
            if (SUCCEEDED(c->volume->GetMute(&muted))) {
                stateKnown = true;
                c->wasMuted = muted != FALSE;
                if (!muted) {
                    if (FAILED(c->volume->SetMute(TRUE, nullptr))) {
                        releaseCom(device);
                        releaseCom(enumerator);
                        return fail();
                    }
                    c->mutedByUs = true;
                }
            }
        }
        if (!c->volume || !stateKnown) {
            releaseCom(device);
            releaseCom(enumerator);
            return fail();
        }
    }

    WAVEFORMATEX fmt{};
    fmt.wFormatTag = WAVE_FORMAT_PCM;
    fmt.nChannels = 2;
    fmt.nSamplesPerSec = 48000;
    fmt.wBitsPerSample = 16;
    fmt.nBlockAlign = 4;
    fmt.nAvgBytesPerSec = 192000;
    fmt.cbSize = 0;

    bool ok = SUCCEEDED(device->Activate(__uuidof(IAudioClient), CLSCTX_ALL, nullptr,
                                         reinterpret_cast<void **>(&c->client))) &&
              c->client &&
              SUCCEEDED(c->client->Initialize(
                  AUDCLNT_SHAREMODE_SHARED,
                  AUDCLNT_STREAMFLAGS_LOOPBACK | AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM |
                      AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY,
                  2000000, 0, &fmt, nullptr)) &&
              SUCCEEDED(c->client->GetService(IID_PPV_ARGS(&c->capture))) &&
              c->capture &&
              SUCCEEDED(c->client->Start());
    releaseCom(device);
    releaseCom(enumerator);
    if (!ok) {
        return fail();
    }
    return c;
}

void hp_audio_capture_stop(hp_audio_capture *c) {
    if (!c) {
        return;
    }
    if (c->client) {
        c->client->Stop();
    }
    if (c->mutedByUs && c->volume) {
        c->volume->SetMute(c->wasMuted, nullptr);
    }
    releaseCom(c->capture);
    releaseCom(c->client);
    releaseCom(c->volume);
    if (c->comInitialized) {
        CoUninitialize();
    }
    delete c;
}

int hp_audio_capture_read(hp_audio_capture *c, int16_t *pcm, int max_samples) {
    if (!c) {
        return 0;
    }
    if (!c->capture || !pcm || max_samples <= 0) {
        return -1;
    }
    int written = 0;
    UINT32 next = 0;
    while (written + 2 <= max_samples) {
        HRESULT hr = c->capture->GetNextPacketSize(&next);
        if (FAILED(hr)) {
            return -1;
        }
        if (next == 0) {
            break;
        }
        BYTE *data = nullptr;
        UINT32 frames = 0;
        DWORD flags = 0;
        UINT64 position = 0;
        UINT64 qpc = 0;
        hr = c->capture->GetBuffer(&data, &frames, &flags, &position, &qpc);
        if (FAILED(hr)) {
            return -1;
        }
        if (frames == 0) {
            c->capture->ReleaseBuffer(0);
            continue;
        }
        int room_frames = (max_samples - written) / 2;
        int copy_frames = frames > static_cast<UINT32>(room_frames) ? room_frames
                                                                    : static_cast<int>(frames);
        if (copy_frames > 0) {
            if (flags & AUDCLNT_BUFFERFLAGS_SILENT) {
                std::memset(pcm + written, 0,
                            static_cast<size_t>(copy_frames) * 2 * sizeof(int16_t));
            } else {
                std::memcpy(pcm + written, data,
                            static_cast<size_t>(copy_frames) * 2 * sizeof(int16_t));
            }
            written += copy_frames * 2;
        }
        c->capture->ReleaseBuffer(frames);
        if (copy_frames < static_cast<int>(frames)) {
            break;
        }
    }
    return written;
}

struct AudioBlock {
    WAVEHDR hdr{};
    std::vector<int16_t> pcm;
};

struct hp_audio_play {
    HWAVEOUT out{};
    std::mutex lock;
    std::deque<AudioBlock *> blocks;
};

hp_audio_play *hp_audio_play_start(int sample_rate, int channels) {
    if (sample_rate < 8000 || sample_rate > 192000 || channels < 1 || channels > 2) {
        return nullptr;
    }
    auto *p = new (std::nothrow) hp_audio_play();
    if (!p) {
        return nullptr;
    }
    WAVEFORMATEX fmt{};
    fmt.wFormatTag = WAVE_FORMAT_PCM;
    fmt.nChannels = static_cast<WORD>(channels);
    fmt.nSamplesPerSec = static_cast<DWORD>(sample_rate);
    fmt.wBitsPerSample = 16;
    fmt.nBlockAlign = static_cast<WORD>(channels * 2);
    fmt.nAvgBytesPerSec = fmt.nSamplesPerSec * fmt.nBlockAlign;
    MMRESULT rc = waveOutOpen(&p->out, WAVE_MAPPER, &fmt, 0, 0, CALLBACK_NULL);
    if (rc != MMSYSERR_NOERROR) {
        delete p;
        return nullptr;
    }
    return p;
}

int hp_audio_play_write(hp_audio_play *p, const int16_t *pcm, int samples) {
    if (!p || !pcm || samples <= 0) {
        return -1;
    }
    std::lock_guard<std::mutex> guard(p->lock);
    if (!p->out) {
        return -1;
    }
    while (!p->blocks.empty()) {
        AudioBlock *b = p->blocks.front();
        if ((b->hdr.dwFlags & WHDR_DONE) == 0) {
            break;
        }
        waveOutUnprepareHeader(p->out, &b->hdr, sizeof(WAVEHDR));
        delete b;
        p->blocks.pop_front();
    }
    if (p->blocks.size() >= 8) {
        // Keep latency bounded; drop the newest frame instead of growing delay.
        return 0;
    }
    auto *b = new (std::nothrow) AudioBlock();
    if (!b) {
        return -1;
    }
    b->pcm.assign(pcm, pcm + samples);
    b->hdr.lpData = reinterpret_cast<LPSTR>(b->pcm.data());
    b->hdr.dwBufferLength = static_cast<DWORD>(samples * sizeof(int16_t));
    if (waveOutPrepareHeader(p->out, &b->hdr, sizeof(WAVEHDR)) != MMSYSERR_NOERROR) {
        delete b;
        return -1;
    }
    if (waveOutWrite(p->out, &b->hdr, sizeof(WAVEHDR)) != MMSYSERR_NOERROR) {
        waveOutUnprepareHeader(p->out, &b->hdr, sizeof(WAVEHDR));
        delete b;
        return -1;
    }
    p->blocks.push_back(b);
    return 0;
}

void hp_audio_play_stop(hp_audio_play *p) {
    if (!p) {
        return;
    }
    {
        std::lock_guard<std::mutex> guard(p->lock);
        if (p->out) {
            waveOutReset(p->out);
            while (!p->blocks.empty()) {
                AudioBlock *b = p->blocks.front();
                p->blocks.pop_front();
                waveOutUnprepareHeader(p->out, &b->hdr, sizeof(WAVEHDR));
                delete b;
            }
            waveOutClose(p->out);
            p->out = nullptr;
        }
    }
    delete p;
}
