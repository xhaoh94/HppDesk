#pragma once
/* SPDX-License-Identifier: AGPL-3.0-only */
#include <stdint.h>
#ifdef __cplusplus
extern "C" {
#endif

typedef struct hp_audio_capture hp_audio_capture;
typedef struct hp_audio_play hp_audio_play;

hp_audio_capture *hp_audio_capture_start(int mute);
void hp_audio_capture_stop(hp_audio_capture *capture);
int hp_audio_capture_read(hp_audio_capture *capture, int16_t *pcm, int max_samples);

hp_audio_play *hp_audio_play_start(int sample_rate, int channels);
int hp_audio_play_write(hp_audio_play *play, const int16_t *pcm, int samples);
void hp_audio_play_stop(hp_audio_play *play);

#ifdef __cplusplus
}
#endif
