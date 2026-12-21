package com.limelight.binding.video;

public interface PerfOverlayListener {
    void onPerfUpdate(final String text);

    // PRO2SIR in-game bar: frames per second arriving from the PC and the 1% low, once a second.
    default void onGbStats(float fps, float onePercentLow, int pingMs, int latencyMs) {}
}
