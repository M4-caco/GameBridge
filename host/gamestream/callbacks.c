#include "Limelight.h"
#include "_cgo_export.h"

static int videoSetup(int format, int width, int height, int rate, void* context, int flags) { return 0; }
static int audioInit(int config, const POPUS_MULTISTREAM_CONFIGURATION opus, void* context, int flags) {
    gsAudioInit(opus->sampleRate, opus->samplesPerFrame);
    return 0;
}

int gsStart(const char* address, const char* version, const char* gfe, const char* rtsp, int codecs, PSTREAM_CONFIGURATION config) {
    SERVER_INFORMATION server;
    CONNECTION_LISTENER_CALLBACKS cl;
    DECODER_RENDERER_CALLBACKS dr;
    AUDIO_RENDERER_CALLBACKS ar;
    LiInitializeServerInformation(&server);
    LiInitializeConnectionCallbacks(&cl);
    LiInitializeVideoCallbacks(&dr);
    LiInitializeAudioCallbacks(&ar);
    server.address = address;
    server.serverInfoAppVersion = version;
    server.serverInfoGfeVersion = gfe;
    server.rtspSessionUrl = rtsp;
    server.serverCodecModeSupport = codecs;
    cl.stageFailed = gsStageFailed;
    cl.connectionTerminated = gsEnded;
    dr.setup = videoSetup;
    dr.submitDecodeUnit = gsVideo;
    dr.capabilities = CAPABILITY_DIRECT_SUBMIT; // no waiting line of its own
    ar.init = audioInit;
    ar.decodeAndPlaySample = gsAudio;
    ar.capabilities = CAPABILITY_DIRECT_SUBMIT;
    return LiStartConnection(&server, config, &cl, &dr, &ar, 0, 0, 0, 0);
}
