// One process per live stream. One input frame produces one output frame.
// Encode: packed RGBA -> length-prefixed Annex B. Decode: inverse to RGB24.
// The two local processes share no files or device state.
#include <libavcodec/avcodec.h>
#include <libswscale/swscale.h>
#include <libavutil/intreadwrite.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static int encode(AVCodecContext *c, AVFrame *frame, AVPacket *pkt) {
    int w = c->width, h = c->height, stride = w * 4;
    size_t bytes = (size_t)stride * h;
    uint8_t *pixels = av_malloc(bytes + AV_INPUT_BUFFER_PADDING_SIZE);
    struct SwsContext *sc = sws_getContext(w,h,AV_PIX_FMT_RGBA,w,h,AV_PIX_FMT_YUV420P,
                                           SWS_FAST_BILINEAR,NULL,NULL,NULL);
    frame->width = w;
    frame->height = h;
    frame->format = AV_PIX_FMT_YUV420P;
    if (!pixels || !sc || av_frame_get_buffer(frame,32) < 0) return 1;
    int64_t pts = 0;
    while (fread(pixels,1,bytes,stdin) == bytes) {
        if (av_frame_make_writable(frame) < 0 ||
            sws_scale(sc,(const uint8_t *const[]){pixels},&stride,0,h,frame->data,frame->linesize) != h)
            return 1;
        frame->pts = pts++;
        if (avcodec_send_frame(c,frame) < 0 || avcodec_receive_packet(c,pkt) < 0) return 1;
        uint8_t len[4];
        AV_WB32(len,pkt->size);
        if (fwrite(len,1,4,stdout) != 4 || fwrite(pkt->data,1,pkt->size,stdout) != (size_t)pkt->size ||
            fflush(stdout)) return 1;
        av_packet_unref(pkt);
    }
    av_free(pixels);
    sws_freeContext(sc);
    return ferror(stdin);
}

static int decode(AVCodecContext *c, AVFrame *frame, AVPacket *pkt, int w, int h) {
    int stride = w * 3;
    size_t bytes = (size_t)stride * h;
    uint8_t *pixels = av_malloc(bytes + AV_INPUT_BUFFER_PADDING_SIZE);
    struct SwsContext *sc = sws_getContext(w,h,AV_PIX_FMT_YUV420P,w,h,AV_PIX_FMT_RGB24,
                                           SWS_FAST_BILINEAR,NULL,NULL,NULL);
    if (!pixels || !sc) return 1;
    uint8_t len[4];
    while (fread(len,1,4,stdin) == 4) {
        uint32_t n = AV_RB32(len);
        if (!n || n > (4u<<20) || av_new_packet(pkt,n) < 0 || fread(pkt->data,1,n,stdin) != n)
            return 1;
        if (avcodec_send_packet(c,pkt) < 0 || avcodec_receive_frame(c,frame) < 0 ||
            frame->width != w || frame->height != h || frame->format != AV_PIX_FMT_YUV420P)
            return 1;
        if (sws_scale(sc,(const uint8_t *const*)frame->data,frame->linesize,0,h,
                      (uint8_t *[]){pixels},&stride) != h ||
            fwrite(pixels,1,bytes,stdout) != bytes || fflush(stdout)) return 1;
        av_frame_unref(frame);
        av_packet_unref(pkt);
    }
    av_free(pixels);
    sws_freeContext(sc);
    return ferror(stdin);
}

int main(int argc, char **argv) {
    if (argc != 4) return 1;
    int enc = !strcmp(argv[1],"encode"), w = atoi(argv[2]), h = atoi(argv[3]);
    if ((!enc && strcmp(argv[1],"decode")) || w<32 || h<32 || w>896 || h>896 || w%32 || h%32)
        return 1;
    av_log_set_level(AV_LOG_ERROR);
    const AVCodec *codec = enc ? avcodec_find_encoder_by_name("libx265") : avcodec_find_decoder(AV_CODEC_ID_HEVC);
    if (!codec) return 1;
    AVCodecContext *c = avcodec_alloc_context3(codec);
    AVFrame *frame = av_frame_alloc();
    AVPacket *packet = av_packet_alloc();
    if (!c || !frame || !packet) return 1;
    AVDictionary *opts = NULL;
    c->thread_count = 1;
    c->max_pixels = 1024 * 1024;
    if (enc) {
        c->width = w;
        c->height = h;
        c->pix_fmt = AV_PIX_FMT_YUV420P;
        c->time_base = (AVRational){1,5};
        c->framerate = (AVRational){5,1};
        c->gop_size = 50;
        c->max_b_frames = 0;
        av_dict_set(&opts,"preset","ultrafast",0);
        av_dict_set(&opts,"tune","zerolatency",0);
        av_dict_set(&opts,"x265-params","pools=2:frame-threads=1:log-level=error:crf=22:vbv-maxrate=1800:vbv-bufsize=900",0);
    }
    if (avcodec_open2(c,codec,&opts) < 0) return 1;
    av_dict_free(&opts);
    int result = enc ? encode(c,frame,packet) : decode(c,frame,packet,w,h);
    av_packet_free(&packet);
    av_frame_free(&frame);
    avcodec_free_context(&c);
    return result;
}
