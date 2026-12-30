#pragma once
#include <stdint.h>
#ifdef __cplusplus
extern "C" {
#endif
typedef struct {
    uint64_t packets, bytes, lost, frames;
    double rtt;
    int connected, channel, failed;
} hp_stats;
typedef struct {
    int width, height;
    uintptr_t texture;
} hp_picture;
typedef struct {
    unsigned version;
    void *(*create)(const char *local, const char *peer, int viewer, int control, int codec, int showCursor);
    int (*signal)(void *, const char *remote, char *out, int capacity);
    int (*stream)(void *, int maxWidth, int maxHeight, int fps, int bps, uint32_t screen);
    int (*poll)(void *, hp_picture *, unsigned char *nv12, int cap, int gpu);
    int (*send)(void *, const unsigned char *, int);
    void (*stats)(void *, hp_stats *);
    void (*close)(void *);
    int (*desktop)(void);
    int (*capture)(void *,hp_picture *,unsigned char *,int);
    int (*encoded)(void *,unsigned char *,int,int *);
    int (*publish)(void *,const unsigned char *,int,int,uint32_t);
    int (*audio_start)(void *, int mute);
    void (*audio_stop)(void *);
    int (*audio_read)(void *, int16_t *pcm, int max_samples);
    int (*audio_play_start)(void *, int sample_rate, int channels);
    int (*audio_play_write)(void *, const int16_t *pcm, int samples);
    void (*audio_play_stop)(void *);
    int (*read_message)(void *, unsigned char *data, int cap);
    int (*send_data)(void *, const unsigned char *data, int len);
} hp_api;
#ifdef __cplusplus
}
#endif
