package com.limelight;

/** Running averages of one play session for the history. Pure logic; -1 readings ("no data") are left out. */
final class GbSessionStats {
    private double fps, low, ping, rx;
    private int nFps, nLow, nPing, nRx;
    float worstLoss = -1;

    void sample(float f, float onePercentLow, int pingMs, float lossPct, int rxKbps) {
        if (f >= 0) { fps += f; nFps++; }
        if (onePercentLow >= 0) { low += onePercentLow; nLow++; }
        if (pingMs >= 0) { ping += pingMs; nPing++; }
        if (rxKbps >= 0) { rx += rxKbps; nRx++; }
        if (lossPct >= 0) worstLoss = Math.max(worstLoss, lossPct);
    }

    float avgFps() { return nFps == 0 ? -1 : (float) (fps / nFps); }
    float avgLow() { return nLow == 0 ? -1 : (float) (low / nLow); }
    int avgPing() { return nPing == 0 ? -1 : (int) Math.round(ping / nPing); }
    int avgRxKbps() { return nRx == 0 ? -1 : (int) Math.round(rx / nRx); }
}
