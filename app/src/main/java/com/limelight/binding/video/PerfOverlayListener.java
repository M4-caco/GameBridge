package com.limelight.binding.video;

public interface PerfOverlayListener {
    void onPerfUpdate(final String text);

    // PRO2SIR in-game bar, once a second. -1 = no data. lossPct: frames lost on the network in the last second;
    // rxKbps: video received in the last second.
    default void onGbStats(float fps, float onePercentLow, int pingMs, int latencyMs, float lossPct, int rxKbps) {}

    // PRO2SIR frame time graph, once a second: time between the frames that arrived since the last call, in ms.
    default void onGbFrameTimes(float[] ms) {}
}
